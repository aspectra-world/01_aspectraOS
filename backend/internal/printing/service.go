package printing

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// Publisher sends live events to the browsers (aspectrad's hub).
type Publisher interface{ Publish(kind string, data any) }

type Service struct {
	// SharedHA returns aspectra Home's Home Assistant address and token ("" when not connected);
	// Printing uses it when it has no connection of its own.
	SharedHA func() (url, token string)
	db       *sql.DB
	log      *slog.Logger
	hub      Publisher
	Printers *Printers
	ftp      FTP
	cameras  *Cameras
	archive  *archive
	photos   *photos
	library  *library
	spools   *spools
	ha       *homeAssistant
	autoOff  *autoOff
	cloud    *cloudClient
	start    starter
	found    *discovery
	events   *printEvents

	// OnEvent receives print events (finished, failed, cooled) for notifications and automations.
	OnEvent EventFunc

	mu       sync.Mutex
	pubAt    map[int64]time.Time
	tlCache  map[int64]tlCache
	pending  *pendingSignIn
	stopTick chan struct{}
}

type tlCache struct {
	at     time.Time
	videos []RemoteVideo
}

type Options struct {
	DataDir string
	Log     *slog.Logger
	Hub     Publisher
	// tests
	Connect Connector
	FTP     FTP
	Ports   [3]int // MQTT, FTP, camera
	HTTP    *http.Client
}

func New(o Options) (*Service, error) {
	dir := filepath.Join(o.DataDir, "printing")
	db, err := openDB(dir)
	if err != nil {
		return nil, err
	}
	for _, d := range []string{"archive", "archive/photos", "library"} {
		os.MkdirAll(filepath.Join(dir, d), 0o700)
	}
	hc := o.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	s := &Service{db: db, log: o.Log, hub: o.Hub, ftp: o.FTP, pubAt: map[int64]time.Time{}, tlCache: map[int64]tlCache{}, stopTick: make(chan struct{})}
	if s.ftp == nil {
		s.ftp = bambuFTP{}
	}
	connect := o.Connect
	if connect == nil {
		connect = ConnectMQTT
	}
	s.Printers = newPrinters(db, o.Log, connect, s.cloudAccount)
	s.Printers.ports = o.Ports
	s.cameras = newCameras(s.Printers.Access, o.Log)
	s.cameras.mode = s.cameraMode
	s.archive = &archive{s: s, dir: filepath.Join(dir, "archive"), trays: map[int64][]Tray{}}
	s.photos = &photos{db: db, dir: filepath.Join(dir, "archive", "photos")}
	s.library = &library{db: db, dir: filepath.Join(dir, "library")}
	s.spools = &spools{db: db}
	s.ha = &homeAssistant{s: s, hc: hc}
	s.autoOff = &autoOff{s: s, lastState: map[int64]string{}}
	s.cloud = &cloudClient{hc: hc}
	s.start.starting = map[int64]bool{}
	s.found = newDiscovery(o.Log, s.Printers.Found)

	// before any printer connects, so no report is missed
	s.Printers.OnReport(s.archive.observe)
	s.Printers.OnReport(s.recordErrors)
	s.Printers.OnReport(s.autoOff.observe)
	s.Printers.OnReport(func(_ int64, sn Snapshot) { s.spools.followTrays(sn.Trays) })
	s.events = &printEvents{s: s, last: map[int64]string{}, cooling: map[int64]bool{}}
	s.Printers.OnReport(s.events.observe)
	s.Printers.OnReport(s.publish)
	return s, nil
}

// publish sends a printer's live state to the browsers, at most every 2 s per printer.
func (s *Service) publish(id int64, sn Snapshot) {
	if s.hub == nil {
		return
	}
	s.mu.Lock()
	if time.Since(s.pubAt[id]) < 2*time.Second {
		s.mu.Unlock()
		return
	}
	s.pubAt[id] = time.Now()
	s.mu.Unlock()
	s.hub.Publish("printer", map[string]any{"id": id, "live": sn})
}

// Start connects the printers and records temperatures once a minute.
func (s *Service) Start(ctx context.Context) {
	s.Printers.Start()
	s.found.Start(ctx)
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for minute := 0; ; minute++ {
			select {
			case <-ctx.Done():
				return
			case <-s.stopTick:
				return
			case <-t.C:
				s.sampleTemperatures()
				if minute%60 == 0 {
					s.remindMaintenance()
				}
			}
		}
	}()
}

func (s *Service) Stop() {
	select {
	case <-s.stopTick:
	default:
		close(s.stopTick)
	}
	s.Printers.Stop()
	s.cameras.Stop()
	s.db.Close()
}

// Idle waits for background archive work (tests).
func (s *Service) Idle() { s.archive.idle() }

// Card is a short state for the home screen.
type Card struct {
	Printers []CardPrinter `json:"printers"`
	Waiting  int           `json:"waiting"`
	Due      int           `json:"maintenanceDue"`
}

type CardPrinter struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Online   bool     `json:"online"`
	State    string   `json:"state"`
	Job      string   `json:"job"`
	Progress *float64 `json:"progress"`
	Remain   *float64 `json:"remainingMinutes"`
}

func (s *Service) Card() Card {
	c := Card{Printers: []CardPrinter{}, Waiting: waitingCount(s.db)}
	for _, p := range s.Printers.List() {
		cp := CardPrinter{ID: p.ID, Name: p.Name}
		if sn := s.Printers.Snapshot(p.ID); sn != nil {
			cp.Online = sn.Connection == "online"
			if sn.Status != nil {
				cp.State, cp.Job, cp.Progress, cp.Remain = sn.Status.State, sn.Status.Job, sn.Status.Progress, sn.Status.RemainingMinutes
			}
		}
		c.Printers = append(c.Printers, cp)
	}
	for _, t := range listMaintenance(s.db) {
		if t.State == "due" {
			c.Due++
		}
	}
	return c
}

// cameraMode: A1 and P1 always stream JPEGs on port 6000 – they have no RTSP
// and report ipcam.rtsp_url "disable", which must not switch their camera off.
// Other printers: what they report, else what their model has.
func (s *Service) cameraMode(id int64) string {
	model := ""
	if p := s.Printers.Get(id); p != nil {
		model = Model(p.Serial)
	}
	switch model {
	case "A1", "A1 mini", "P1":
		return ""
	}
	if sn := s.Printers.Snapshot(id); sn != nil && sn.Status != nil && sn.Status.Camera != "" {
		return sn.Status.Camera
	}
	switch model {
	case "P2S", "H2", "X1":
		return "rtsp"
	}
	return ""
}

// CameraStatus: whether the printer's camera needs ffmpeg and whether it is there.
func (s *Service) CameraStatus(id int64) map[string]any {
	mode := s.cameraMode(id)
	_, err := exec.LookPath("ffmpeg")
	out := map[string]any{"mode": mode, "ffmpeg": err == nil, "error": "", "frameAge": -1}
	if at, problem := s.cameras.State(id); !at.IsZero() || problem != "" {
		out["error"] = problem
		if !at.IsZero() {
			out["frameAge"] = int(time.Since(at).Seconds())
		}
	}
	return out
}
