package printing

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

// The camera of an A1 or P1 in LAN mode: TLS on port 6000, an 80-byte login
// (user "bblp", the access code), then one JPEG after the other, each behind a
// 16-byte header with its length. One connection per printer, opened when
// someone watches and closed a while after the last viewer left.

const (
	cameraIdle         = 30 * time.Second
	cameraReconnect    = 3 * time.Second
	cameraMaxReconnect = 60 * time.Second
	maxFrame           = 4 << 20
)

var cameraReadTimeout = 15 * time.Second // tests shorten it

func loginPacket(accessCode string) []byte {
	p := make([]byte, 80)
	binary.LittleEndian.PutUint32(p[0:], 0x40)
	binary.LittleEndian.PutUint32(p[4:], 0x3000)
	copy(p[16:48], "bblp")
	copy(p[48:80], accessCode)
	return p
}

var errOutOfStep = errors.New("camera stream out of step")

// readFrames reads JPEG frames until the stream ends; only whole JPEGs (SOI…EOI) are passed on.
func readFrames(r io.Reader, onFrame func([]byte)) error {
	head := make([]byte, 16)
	for {
		if _, err := io.ReadFull(r, head); err != nil {
			return err
		}
		size := binary.LittleEndian.Uint32(head[0:4])
		if size == 0 || size > maxFrame {
			return errOutOfStep
		}
		frame := make([]byte, size)
		if _, err := io.ReadFull(r, frame); err != nil {
			return err
		}
		if len(frame) > 4 && frame[0] == 0xff && frame[1] == 0xd8 && frame[len(frame)-2] == 0xff && frame[len(frame)-1] == 0xd9 {
			onFrame(frame)
		}
	}
}

type feed struct {
	mu       sync.Mutex
	viewers  map[int]func([]byte)
	next     int
	last     []byte
	lastAt   time.Time
	conn     net.Conn
	stopProc func() // RTSP: stops ffmpeg
	closed   bool
	idle     *time.Timer
	failures int
	err      string
}

type Cameras struct {
	mu     sync.Mutex
	feeds  map[int64]*feed
	access func(id int64) *Access
	// mode: "rtsp" (P2S/X1/H2, RTSPS on 322 via ffmpeg), "disabled" (LAN liveview off), "" (port 6000)
	mode   func(id int64) string
	log    *slog.Logger
	dial   func(a Access) (net.Conn, error)
	ffmpeg string // binary; tests point it elsewhere
}

func newCameras(access func(int64) *Access, log *slog.Logger) *Cameras {
	return &Cameras{feeds: map[int64]*feed{}, access: access, log: log, dial: func(a Access) (net.Conn, error) {
		d := &net.Dialer{Timeout: 15 * time.Second}
		return tls.DialWithDialer(d, "tcp", fmt.Sprintf("%s:%d", a.Host, a.cameraPort()), cameraTLS())
	}}
}

// cameraTLS: the printer's camera server is a small embedded TLS stack with a
// self-signed certificate; besides Go's defaults it may only speak RSA key
// exchange, which Go no longer offers unless asked for.
func cameraTLS() *tls.Config {
	suites := []uint16{}
	for _, cs := range tls.CipherSuites() {
		suites = append(suites, cs.ID)
	}
	suites = append(suites, tls.TLS_RSA_WITH_AES_128_GCM_SHA256, tls.TLS_RSA_WITH_AES_256_GCM_SHA384,
		tls.TLS_RSA_WITH_AES_128_CBC_SHA, tls.TLS_RSA_WITH_AES_256_CBC_SHA)
	return &tls.Config{InsecureSkipVerify: true, CipherSuites: suites} //nolint:gosec // home network, self-signed printer certificate
}

// cameraError turns what went wrong on port 6000 into something a person can act on.
func cameraError(err error, stage string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	var ne net.Error
	switch {
	case errors.Is(err, net.ErrClosed):
		return err
	case strings.Contains(msg, "connection refused"):
		return errors.New("Der Drucker nimmt auf Port 6000 keine Kamera-Verbindung an – am Drucker unter Einstellungen → Netzwerk „LAN Only Liveview“ einschalten")
	case stage == "dial" && errors.As(err, &ne) && ne.Timeout(), strings.Contains(msg, "no route to host"), strings.Contains(msg, "host is down"):
		return errors.New("Der Drucker antwortet nicht (Adresse im Heimnetz prüfen)")
	case stage == "dial":
		return fmt.Errorf("Verschlüsselte Verbindung zur Kamera fehlgeschlagen: %v", err)
	case stage == "first" && errors.As(err, &ne) && ne.Timeout():
		return errors.New("Mit der Kamera verbunden, aber sie sendet keine Bilder – „LAN Only Liveview“ am Drucker an? Ist die Kamera am Drucker eingeschaltet?")
	case stage == "first" && (errors.Is(err, io.EOF) || strings.Contains(msg, "reset by peer") || strings.Contains(msg, "broken pipe")):
		return errors.New("Die Kamera hat die Anmeldung abgelehnt – stimmt der Zugangscode (Einstellungen am Drucker → WLAN/Netzwerk)?")
	}
	return err
}

// subscribe adds a viewer (under the same lock that may create the feed, so a
// new connection never starts without its first viewer) and returns the feed,
// the stop func, and the last picture.
func (c *Cameras) subscribe(id int64, viewer func([]byte)) (*feed, func(), []byte) {
	c.mu.Lock()
	f := c.feeds[id]
	if f == nil {
		a := c.access(id)
		if a == nil {
			c.mu.Unlock()
			return nil, nil, nil
		}
		f = &feed{viewers: map[int]func([]byte){}}
		c.feeds[id] = f
		defer func(a Access) { go c.run(id, f, a) }(*a)
	}
	f.mu.Lock()
	if f.idle != nil {
		f.idle.Stop()
	}
	key := f.next
	f.next++
	f.viewers[key] = viewer
	last := f.last
	lastAt := f.lastAt
	f.mu.Unlock()
	c.mu.Unlock()
	stop := func() {
		f.mu.Lock()
		delete(f.viewers, key)
		f.mu.Unlock()
		c.release(id, f)
	}
	if last != nil && time.Since(lastAt) > 5*time.Second {
		return f, stop, nil
	}
	return f, stop, last
}

func (c *Cameras) run(id int64, f *feed, a Access) {
	for {
		if now := c.access(id); now != nil {
			a = *now // the printer may have a new address (DHCP) or access code since the last try
		}
		var err error
		mode := ""
		if c.mode != nil {
			mode = c.mode(id)
		}
		switch mode {
		case "disabled":
			err = errors.New("Kamera am Drucker ausgeschaltet: Einstellungen → Netzwerk → „LAN Only Liveview“ einschalten")
		case "rtsp":
			err = c.rtsp(f, a)
		default:
			err = c.port6000(f, a)
		}
		f.mu.Lock()
		if err != nil && !errors.Is(err, net.ErrClosed) {
			f.err = err.Error()
		}
		// someone still watching: the printer drops the stream now and then — connect again,
		// less and less often while it keeps failing
		if len(f.viewers) == 0 || f.closed {
			f.mu.Unlock()
			c.mu.Lock()
			if c.feeds[id] == f {
				delete(c.feeds, id)
			}
			c.mu.Unlock()
			return
		}
		delay := cameraReconnect << min(f.failures, 5)
		if delay > cameraMaxReconnect {
			delay = cameraMaxReconnect
		}
		f.failures++
		f.mu.Unlock()
		if err != nil {
			c.log.Warn("camera connection ended", "printer", id, "err", err)
		}
		time.Sleep(delay)
	}
}

func (f *feed) deliver(jpeg []byte) {
	f.mu.Lock()
	f.last, f.lastAt, f.err, f.failures = jpeg, time.Now(), "", 0
	vs := make([]func([]byte), 0, len(f.viewers))
	for _, v := range f.viewers {
		vs = append(vs, v)
	}
	f.mu.Unlock()
	for _, v := range vs {
		v(jpeg)
	}
}

// rtsp runs ffmpeg: RTSPS (H.264, 1080p) from port 322 in, MJPEG (5 fps, 1280 px) out.
func (c *Cameras) rtsp(f *feed, a Access) error {
	bin := c.ffmpeg
	if bin == "" {
		bin = "ffmpeg"
	}
	if _, err := exec.LookPath(bin); err != nil {
		return errors.New("ffmpeg fehlt – für die Kamera von P2S, X1 und H2 nötig")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return net.ErrClosed
	}
	f.stopProc = cancel
	f.mu.Unlock()
	src := fmt.Sprintf("rtsps://bblp:%s@%s:%d/streaming/live/1", url.PathEscape(a.AccessCode), a.Host, or(a.RTSPPort, 322))
	cmd := exec.CommandContext(ctx, bin, "-nostdin", "-hide_banner", "-loglevel", "error", "-rtsp_transport", "tcp", "-timeout", "15000000",
		"-i", src, "-an", "-vf", "fps=5,scale='min(1280,iw)':-2", "-q:v", "6", "-f", "mjpeg", "pipe:1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	readErr := readMJPEG(out, f.deliver)
	cmd.Wait()
	if msg := strings.TrimSpace(stderr.String()); msg != "" && ctx.Err() == nil {
		// never log the URL with the access code
		if a.AccessCode != "" {
			msg = strings.ReplaceAll(msg, a.AccessCode, "***")
		}
		return rtspError(msg, a.Host)
	}
	if ctx.Err() != nil {
		return net.ErrClosed
	}
	return readErr
}

// rtspError turns ffmpeg's output into something a person can act on.
func rtspError(msg, host string) error {
	has := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(msg, p) })
	}
	switch {
	case has("No route to host", "Host is down", "Network is unreachable", "Connection timed out", "Operation timed out"):
		return fmt.Errorf("Der Server erreicht den Drucker unter %s nicht. Ist er eingeschaltet und im selben Netz wie der Server? aspectraOS versucht es weiter.", host)
	case has("Connection refused"):
		return errors.New("Der Drucker nimmt auf Port 322 keine Kamera-Verbindung an – am Drucker unter Einstellungen → Netzwerk „LAN Only Liveview“ einschalten")
	case has("401 Unauthorized", "403 Forbidden"):
		return errors.New("Die Kamera hat die Anmeldung abgelehnt – stimmt der Zugangscode (Einstellungen am Drucker → WLAN/Netzwerk)?")
	}
	return errors.New(msg)
}

// readMJPEG splits ffmpeg's MJPEG output (JPEGs back to back) at SOI/EOI.
func readMJPEG(r io.Reader, onFrame func([]byte)) error {
	buf := make([]byte, 0, 512<<10)
	chunk := make([]byte, 64<<10)
	for {
		n, err := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		for {
			start := bytes.Index(buf, []byte{0xff, 0xd8})
			if start < 0 {
				buf = buf[:0]
				break
			}
			end := bytes.Index(buf[start+2:], []byte{0xff, 0xd9})
			if end < 0 {
				buf = buf[start:]
				if len(buf) > maxFrame {
					return errOutOfStep
				}
				break
			}
			frame := bytes.Clone(buf[start : start+2+end+2])
			buf = buf[start+2+end+2:]
			onFrame(frame)
		}
		if err != nil {
			return err
		}
	}
}

// port6000 is the A1/P1 camera: TLS, 80-byte login, length-prefixed JPEGs.
func (c *Cameras) port6000(f *feed, a Access) error {
	conn, err := c.dial(a)
	if err != nil {
		return cameraError(err, "dial")
	}
	defer conn.Close()
	f.mu.Lock()
	f.conn = conn
	closed := f.closed
	f.mu.Unlock()
	if closed {
		return net.ErrClosed
	}
	conn.SetDeadline(time.Now().Add(cameraReadTimeout))
	if _, err = conn.Write(loginPacket(a.AccessCode)); err != nil {
		return cameraError(err, "first")
	}
	got := false
	err = readFrames(&deadlineReader{conn}, func(j []byte) { got = true; f.deliver(j) })
	if !got {
		return cameraError(err, "first")
	}
	return err
}

func (c *Cameras) release(id int64, f *feed) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.viewers) > 0 {
		return
	}
	if f.idle != nil {
		f.idle.Stop()
	}
	f.idle = time.AfterFunc(cameraIdle, func() {
		f.mu.Lock()
		if len(f.viewers) == 0 {
			f.closed = true
			if f.conn != nil {
				f.conn.Close()
			}
			if f.stopProc != nil {
				f.stopProc()
			}
		}
		f.mu.Unlock()
	})
}

// State: the age of the newest picture and why the camera fails ("" while fine or unknown).
func (c *Cameras) State(id int64) (lastFrame time.Time, problem string) {
	c.mu.Lock()
	f := c.feeds[id]
	c.mu.Unlock()
	if f == nil {
		return time.Time{}, ""
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastAt, f.err
}

// Watch delivers frames as they come; the returned func stops watching. nil for an unknown printer.
func (c *Cameras) Watch(id int64, viewer func([]byte)) func() {
	f, stop, _ := c.subscribe(id, viewer)
	if f == nil {
		return nil
	}
	f.mu.Lock()
	last := f.last
	f.mu.Unlock()
	if last != nil {
		viewer(last)
	}
	return stop
}

// Snapshot: the last picture if fresh (< 5 s), else the next that comes; nil after the timeout.
func (c *Cameras) Snapshot(id int64, timeout time.Duration) []byte {
	ch := make(chan []byte, 1)
	var once sync.Once
	f, stop, fresh := c.subscribe(id, func(j []byte) { once.Do(func() { ch <- j }) })
	if f == nil {
		return nil
	}
	defer stop()
	if fresh != nil {
		return bytes.Clone(fresh)
	}
	select {
	case j := <-ch:
		return bytes.Clone(j)
	case <-time.After(timeout):
		return nil
	}
}

func (c *Cameras) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, f := range c.feeds {
		f.mu.Lock()
		f.closed = true
		if f.conn != nil {
			f.conn.Close()
		}
		if f.stopProc != nil {
			f.stopProc()
		}
		f.mu.Unlock()
	}
	c.feeds = map[int64]*feed{}
}

// deadlineReader extends the read deadline with every read: a camera that stops sending ends the stream.
type deadlineReader struct{ c net.Conn }

func (d *deadlineReader) Read(p []byte) (int, error) {
	d.c.SetReadDeadline(time.Now().Add(cameraReadTimeout))
	return d.c.Read(p)
}
