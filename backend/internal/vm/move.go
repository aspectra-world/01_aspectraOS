package vm

// Moving a VM to another aspectraOS server.
//
// The receiving server opens a door for one hour and shows a code. The code
// holds its addresses, a one-time secret and the fingerprint of a certificate
// made only for this move, so both sides know whom they talk to and nobody in
// between can read the disk. The VM is off while it is copied; it stays on the
// old server, switched off, until the user deletes it there.

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/jobs"
)

const (
	movePrefix = "aosvm-"
	moveWindow = time.Hour
	sumFile    = "sha256"
)

// MovePort is where the receiving server listens (0 = any, in tests).
var MovePort = 8377

type moveCode struct {
	Addrs []string `json:"a"`
	Token string   `json:"t"`
	Print string   `json:"f"`
}

func (c moveCode) String() string {
	b, _ := json.Marshal(c)
	return movePrefix + base64.RawURLEncoding.EncodeToString(b)
}

func parseMoveCode(s string) (moveCode, error) {
	var c moveCode
	raw, ok := strings.CutPrefix(strings.Join(strings.Fields(s), ""), movePrefix)
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if !ok || err != nil || json.Unmarshal(b, &c) != nil || len(c.Token) != 64 || len(c.Print) != 64 || len(c.Addrs) == 0 || len(c.Addrs) > 20 {
		return c, errors.New("Der Code ist unvollständig – auf dem anderen Server noch einmal kopieren")
	}
	return c, nil
}

// Receiving is what the page shows while the door is open.
type Receiving struct {
	Code  string `json:"code"`
	Until int64  `json:"until"`
}

type door struct {
	Receiving
	mu    sync.Mutex // one VM at a time
	close func()
}

// Receive opens the door for one VM and returns the code.
func (s *Service) Receive(hosts []string, user string) (Receiving, error) {
	if err := s.need(); err != nil {
		return Receiving{}, err
	}
	s.StopReceiving()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Receiving{}, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	tpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "aspectraOS"}, NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().Add(48 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return Receiving{}, err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", MovePort))
	if err != nil {
		return Receiving{}, fmt.Errorf("Port %d ist belegt", MovePort)
	}
	secret := make([]byte, 32)
	rand.Read(secret)
	sum := sha256.Sum256(der)
	c := moveCode{Token: hex.EncodeToString(secret), Print: hex.EncodeToString(sum[:])}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	for _, h := range hosts {
		c.Addrs = append(c.Addrs, net.JoinHostPort(h, port))
	}
	d := &door{Receiving: Receiving{Code: c.String(), Until: time.Now().Add(moveWindow).Unix()}}
	auth := func(h func(http.ResponseWriter, *http.Request, *door)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+c.Token)) != 1 {
				http.Error(w, "Der Code gilt nicht mehr", http.StatusForbidden)
				return
			}
			h(w, r, d)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /offer", auth(s.moveOffer))
	mux.HandleFunc("PUT /vm", auth(func(w http.ResponseWriter, r *http.Request, d *door) { s.moveTake(w, r, d, user) }))
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 20 * time.Second,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}}
	var once sync.Once
	d.close = func() { once.Do(func() { ln.Close(); go srv.Shutdown(context.Background()) }) } // a running transfer ends in peace
	s.doorMu.Lock()
	s.door = d
	s.doorMu.Unlock()
	go srv.ServeTLS(ln, "", "")
	time.AfterFunc(moveWindow, func() { s.closeDoor(d) })
	s.publish()
	return d.Receiving, nil
}

func (s *Service) closeDoor(d *door) {
	s.doorMu.Lock()
	if s.door == d {
		s.door = nil
	}
	s.doorMu.Unlock()
	d.close()
	s.publish()
}

// StopReceiving closes the door.
func (s *Service) StopReceiving() {
	s.doorMu.Lock()
	d := s.door
	s.doorMu.Unlock()
	if d != nil {
		s.closeDoor(d)
	}
}

func (s *Service) receiving() *Receiving {
	s.doorMu.Lock()
	defer s.doorMu.Unlock()
	if s.door == nil {
		return nil
	}
	r := s.door.Receiving
	return &r
}

type offer struct {
	VM   VM    `json:"vm"`
	Size int64 `json:"size"`
}

type offerReply struct {
	Host string `json:"host"`
}

// fits adapts the settings of a VM from elsewhere to this server.
func (s *Service) fits(v VM) (VM, []string, error) {
	notes := []string{}
	if v.GPU != nil || len(v.USB) > 0 {
		v.GPU, v.USB = nil, nil
		notes = append(notes, "Grafikkarte und USB-Geräte bitte hier neu auswählen")
	}
	if v.ISO != "" && !fileExists(filepath.Join(s.isoDir(), filepath.Base(v.ISO))) {
		v.ISO = ""
	}
	if v.Net == "bridge" && (s.Bridge == nil || !s.Bridge()) {
		v.Net = "nat"
		notes = append(notes, "Die Netzwerkbrücke ist hier aus, darum läuft sie hinter dem Server (NAT)")
	}
	if s.HostMem != nil {
		if mem, cpus := s.HostMem(); cpus > 0 {
			if v.CPUs > cpus {
				v.CPUs = cpus
				notes = append(notes, fmt.Sprintf("Weniger Kerne, weil dieser Server nur %d hat", cpus))
			}
			if v.MemoryMB > mem {
				return v, nil, fmt.Errorf("Der andere Server hat nur %d MB Arbeitsspeicher, die VM braucht %d MB", mem, v.MemoryMB)
			}
		}
	}
	if v.TPM && !TPMAvailable() {
		return v, nil, errors.New("Auf dem anderen Server fehlt TPM – dort bei einer Windows-VM „Installieren“ antippen")
	}
	v.Moved = ""
	return v, notes, s.validate(&v)
}

func (s *Service) moveOffer(w http.ResponseWriter, r *http.Request, _ *door) {
	var o offer
	err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&o)
	if err == nil {
		_, _, err = s.fits(o.VM)
	}
	if err == nil && len(s.list()) >= 20 {
		err = errors.New("Auf dem anderen Server sind schon 20 virtuelle Maschinen")
	}
	if free := diskFree(s.Dir); err == nil && free > 0 && free < o.Size+2<<30 {
		err = fmt.Errorf("Auf dem anderen Server ist zu wenig Platz: %.1f GB nötig, %.1f GB frei", float64(o.Size)/(1<<30)+2, float64(free)/(1<<30))
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	host, _ := os.Hostname()
	json.NewEncoder(w).Encode(offerReply{host})
}

// moveTake receives the files of the VM and puts them in place.
func (s *Service) moveTake(w http.ResponseWriter, r *http.Request, d *door, user string) {
	if !d.mu.TryLock() {
		http.Error(w, "Es wird schon eine VM übertragen", http.StatusConflict)
		return
	}
	defer d.mu.Unlock()
	done := make(chan error, 1)
	_, err := s.Jobs.Start("vm-receive", "vm-receive", "manual", user, func(j *jobs.Job) (err error) {
		defer func() { done <- err; s.publish() }()
		return s.take(r.Context(), j, r.Body, r.ContentLength, r.URL.Query().Get("start") == "1")
	})
	if err == nil {
		err = <-done
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Write([]byte("ok"))
	go s.closeDoor(d) // the code worked once
}

func moveFile(name string) bool {
	return name == "vm.json" || name == "disk.qcow2" || name == "efivars.fd" || (path.Dir(name) == "tpm" && !strings.HasPrefix(path.Base(name), "."))
}

func (s *Service) take(ctx context.Context, j *jobs.Job, body io.Reader, size int64, start bool) error {
	j.Step("VM empfangen", 5)
	os.MkdirAll(s.Dir, 0o755)
	dir, err := os.MkdirTemp(s.Dir, ".incoming-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	sum := sha256.New()
	tr := tar.NewReader(&progress{r: body, total: size, step: func(p int) { j.Step(fmt.Sprintf("VM empfangen (%d %%)", p), 5+p*80/100) }})
	complete := false
	for !complete {
		h, err := tr.Next()
		if err != nil {
			return errors.New("Übertragung abgebrochen")
		}
		if h.Name == sumFile {
			want, _ := io.ReadAll(io.LimitReader(tr, 64))
			if string(want) != hex.EncodeToString(sum.Sum(nil)) {
				return errors.New("Die Daten sind nicht heil angekommen – bitte noch einmal")
			}
			complete = true
			continue
		}
		if h.Typeflag != tar.TypeReg || !moveFile(h.Name) {
			return errors.New("Unerwartete Datei in der Übertragung")
		}
		p := filepath.Join(dir, filepath.FromSlash(h.Name))
		os.MkdirAll(filepath.Dir(p), 0o700)
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		io.WriteString(sum, h.Name)
		_, err = io.Copy(io.MultiWriter(f, sum), tr)
		if e := f.Sync(); err == nil {
			err = e
		}
		f.Close()
		if err != nil {
			return errors.New("Übertragung abgebrochen")
		}
	}
	j.Step("Prüfen", 88)
	var v VM
	b, err := os.ReadFile(filepath.Join(dir, "vm.json"))
	if err != nil || json.Unmarshal(b, &v) != nil {
		return errors.New("Einstellungen der VM fehlen")
	}
	v, notes, err := s.fits(v)
	if err != nil {
		return err
	}
	disk := filepath.Join(dir, "disk.qcow2")
	out, err := s.Exec(ctx, 5*time.Minute, "qemu-img", "info", "--output=json", disk)
	if err != nil {
		return errors.New("Festplatte der VM ist nicht lesbar")
	}
	// a disk image can name other files of this server as its content
	if strings.Contains(out, `"backing-filename"`) || strings.Contains(out, `"data-file"`) {
		return errors.New("Festplatte der VM verweist auf andere Dateien")
	}
	if out, err := s.Exec(ctx, 6*time.Hour, "qemu-img", "check", disk); err != nil {
		j.Logf("%s", out)
		return errors.New("Festplatte der VM ist beschädigt")
	}
	if _, err := s.load(v.ID); err == nil || !idRe.MatchString(v.ID) {
		v.ID = newID()
	}
	b, _ = json.MarshalIndent(v, "", " ")
	if err := os.WriteFile(filepath.Join(dir, "vm.json"), b, 0o600); err != nil {
		return err
	}
	j.Step("Einrichten", 95)
	if err := s.RestoreFrom(ctx, v.ID, dir); err != nil {
		return err
	}
	j.Logf("VM %s ist angekommen", v.Name)
	for _, n := range notes {
		j.Logf("Hinweis: %s", n)
	}
	if start {
		if err := s.Start(ctx, v.ID); err != nil { // it is here all the same
			j.Logf("Noch nicht gestartet: %v", err)
		}
	}
	return nil
}

// moveClient trusts exactly the certificate named in the code.
func moveClient(c moveCode) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext, TLSHandshakeTimeout: 10 * time.Second,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, // checked right here instead
			VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
				if len(raw) > 0 {
					if sum := sha256.Sum256(raw[0]); subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(c.Print)) == 1 {
						return nil
					}
				}
				return errors.New("falsches Zertifikat")
			}},
	}}
}

func moveCall(cl *http.Client, c moveCode, method, url string, body io.Reader, size int64) ([]byte, error) {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = size
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != 200 {
		return nil, moveRefused(strings.TrimSpace(string(b)))
	}
	return b, nil
}

type moveRefused string

func (e moveRefused) Error() string { return string(e) }

func (s *Service) moveFiles(id string) (names []string, size int64) {
	root := s.vmDir(id)
	filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if rel = filepath.ToSlash(rel); moveFile(rel) {
			if fi, err := e.Info(); err == nil {
				names = append(names, rel)
				size += fi.Size()
			}
		}
		return nil
	})
	return names, size
}

// tarSize is the exact length of the stream, for the progress on both sides.
func tarSize(root string, names []string) int64 {
	n := int64(512 + 512 + 1024) // checksum entry and the end
	for _, f := range names {
		if fi, err := os.Stat(filepath.Join(root, f)); err == nil {
			n += 512 + (fi.Size()+511)/512*512
		}
	}
	return n
}

// GNU format: one header block per file, also above 8 GB.
func (s *Service) sendFiles(w io.Writer, root string, names []string) error {
	tw := tar.NewWriter(w)
	sum := sha256.New()
	for _, n := range names {
		f, err := os.Open(filepath.Join(root, n))
		if err != nil {
			return err
		}
		fi, err := f.Stat()
		if err == nil {
			err = tw.WriteHeader(&tar.Header{Name: n, Mode: 0o600, Size: fi.Size(), Typeflag: tar.TypeReg, Format: tar.FormatGNU})
		}
		if err == nil {
			io.WriteString(sum, n)
			_, err = io.Copy(io.MultiWriter(tw, sum), f)
		}
		f.Close()
		if err != nil {
			return err
		}
	}
	h := hex.EncodeToString(sum.Sum(nil))
	if err := tw.WriteHeader(&tar.Header{Name: sumFile, Mode: 0o600, Size: int64(len(h)), Typeflag: tar.TypeReg, Format: tar.FormatGNU}); err != nil {
		return err
	}
	if _, err := io.WriteString(tw, h); err != nil {
		return err
	}
	return tw.Close()
}

// Move sends a VM to the server that made the code.
func (s *Service) Move(ctx context.Context, id, code, user string) (jobs.Info, error) {
	if err := s.need(); err != nil {
		return jobs.Info{}, err
	}
	c, err := parseMoveCode(code)
	if err != nil {
		return jobs.Info{}, err
	}
	v, err := s.load(id)
	if err != nil {
		return jobs.Info{}, err
	}
	if r := s.receiving(); r != nil && r.Code == c.String() {
		return jobs.Info{}, errors.New("Das ist der Code dieses Servers – er gehört auf den anderen")
	}
	if err := s.busy(id); err != nil {
		return jobs.Info{}, err
	}
	// ask first: nothing is switched off for a move that cannot work
	cl := moveClient(c)
	_, size := s.moveFiles(id)
	q, _ := json.Marshal(offer{v, size})
	base, host := "", ""
	for _, a := range c.Addrs {
		b, err := moveCall(cl, c, "POST", "https://"+a+"/offer", bytes.NewReader(q), int64(len(q)))
		var no moveRefused
		if errors.As(err, &no) {
			return jobs.Info{}, no
		}
		if err == nil {
			var rep offerReply
			json.Unmarshal(b, &rep)
			base, host = "https://"+a, rep.Host
			break
		}
	}
	if base == "" {
		return jobs.Info{}, errors.New("Der andere Server ist nicht erreichbar, oder der Code ist abgelaufen")
	}
	return s.Jobs.Start("vm-move", "vm:"+id, "manual", user, func(j *jobs.Job) (err error) {
		ctx := context.Background()
		defer s.publish()
		j.Step("VM herunterfahren", 3)
		was, err := s.PowerDown(ctx, id)
		if err != nil {
			return err
		}
		release, err := s.Hold(ctx, id, nil) // off, and nobody starts it meanwhile
		if err != nil {
			return err
		}
		held := true
		free := func() {
			if held {
				held = false
				release(ctx)
			}
		}
		defer func() {
			free()
			if err != nil && was { // back to how it was
				if e := s.Start(ctx, id); e != nil {
					j.Logf("Nicht wieder gestartet: %v", e)
				}
			}
		}()
		names, _ := s.moveFiles(id)
		total := tarSize(s.vmDir(id), names)
		pr, pw := io.Pipe()
		go func() { pw.CloseWithError(s.sendFiles(pw, s.vmDir(id), names)) }()
		url := base + "/vm"
		if was {
			url += "?start=1"
		}
		body := &progress{r: pr, total: total, step: func(p int) { j.Step(fmt.Sprintf("Übertragen (%d %%)", p), 5+p*85/100) }}
		_, err = moveCall(cl, c, "PUT", url, body, total)
		pr.Close()
		if err != nil {
			var no moveRefused
			if !errors.As(err, &no) {
				err = errors.New("Verbindung zum anderen Server abgerissen")
			}
			return err
		}
		if host == "" {
			host = "einem anderen Server"
		}
		// the same address must not be in the network twice
		v, err := s.load(id)
		if err != nil {
			return err
		}
		v.Autostart, v.Moved = false, host
		if err := s.store(v); err != nil {
			return err
		}
		j.Logf("%s läuft jetzt auf %s. Hier bleibt sie ausgeschaltet liegen, bis du sie löschst.", v.Name, host)
		return nil
	})
}
