// printersim simulates a Bambu Lab A1 in LAN mode for tests and demos:
// MQTT over TLS (8883, user "bblp", access code), FTPS with implicit TLS (990)
// that – like the real printer – only accepts data connections resuming the
// control connection's TLS session, and the camera stream (TLS, 6000).
//
//	SIM_CODE=12345678 SIM_SERIAL=03919A3B0000001 printersim
//
// A print started over MQTT ("project_file") runs in SIM_PRINT_SECONDS (60).
package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log"
	"math/big"
	"net"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
)

var (
	code     = env("SIM_CODE", "12345678")
	serial   = env("SIM_SERIAL", "03919A3B0000001")
	model    = env("SIM_MODEL", "A1") // A1 or P2S
	printDur = func() time.Duration {
		s, _ := strconv.Atoi(env("SIM_PRINT_SECONDS", "60"))
		return time.Duration(s) * time.Second
	}()
)

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// ---------- printer state ----------

type printer struct {
	mu       sync.Mutex
	state    string
	job      string
	file     string
	started  time.Time
	paused   time.Duration
	pausedAt time.Time
	progress float64
	nozzle   float64
	bed      float64
	speed    int
	light    bool
	hms      []any // active health messages (a rejection stays until the next accepted start)
	printErr uint64
	server   *mqtt.Server
}

func (p *printer) report(full bool) map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	nozzleT, bedT := 0.0, 0.0
	if p.state == "RUNNING" || p.state == "PREPARE" || p.state == "PAUSE" {
		nozzleT, bedT = 220, 65
	}
	remain := int((1 - p.progress/100) * printDur.Minutes() * 60) // "minutes" scaled to the simulated duration
	r := map[string]any{
		"gcode_state": p.state, "mc_percent": int(p.progress), "mc_remaining_time": remain / 60,
		"subtask_name": p.job, "gcode_file": p.file, "layer_num": int(p.progress * 1.2), "total_layer_num": 120,
		"nozzle_temper": p.nozzle, "nozzle_target_temper": nozzleT, "bed_temper": p.bed, "bed_target_temper": bedT,
		"spd_lvl": p.speed, "cooling_fan_speed": "15", "wifi_signal": "-48dBm", "hms": append([]any{}, p.hms...), "print_error": p.printErr,
		"lights_report": []any{map[string]any{"node": "chamber_light", "mode": map[bool]string{true: "on", false: "off"}[p.light]}},
	}
	if model != "P2S" { // like a real A1/P1: no RTSP, camera on port 6000
		r["ipcam"] = map[string]any{"ipcam_dev": "1", "rtsp_url": "disable"}
	}
	if model == "P2S" {
		r["ipcam"] = map[string]any{"rtsp_url": "rtsps://" + serial + "/streaming/live/1"}
		r["device"] = map[string]any{"ctc": map[string]any{"info": map[string]any{"temp": 29}}, "bed": map[string]any{"info": map[string]any{"temp": 3604535}}}
	}
	if full && model == "P2S" {
		r["ams"] = map[string]any{"ams": []any{
			map[string]any{"id": "0", "humidity_raw": 31, "tray": []any{
				map[string]any{"id": "0", "tray_type": "PLA", "tray_color": "E53935FF", "remain": 80, "tag_uid": "A1B2C3D4E5F60708", "tray_weight": "1000"},
				map[string]any{"id": "1", "tray_type": "PLA", "tray_color": "1E88E5FF", "remain": 45, "tray_weight": "1000"},
				map[string]any{"id": "2", "tray_type": ""}, map[string]any{"id": "3", "tray_type": ""},
			}},
			map[string]any{"id": "128", "tray": []any{map[string]any{"id": "0", "tray_type": "PETG", "tray_color": "212121FF", "remain": 60}}},
		}}
		r["vir_slot"] = []any{map[string]any{"id": "255", "tray_type": ""}}
	} else if full {
		r["ams"] = map[string]any{"ams": []any{map[string]any{"id": "0", "tray": []any{
			map[string]any{"id": "0", "tray_type": "PLA", "tray_color": "E53935FF", "tray_sub_brands": "PLA Basic", "remain": 80, "tag_uid": "A1B2C3D4E5F60708", "tray_weight": "1000"},
			map[string]any{"id": "1", "tray_type": "PLA", "tray_color": "1E88E5FF", "tray_sub_brands": "PLA Basic", "remain": 45, "tag_uid": "0000000000000000", "tray_weight": "1000"},
			map[string]any{"id": "2", "tray_type": "PETG", "tray_color": "212121FF", "remain": -1},
			map[string]any{"id": "3", "tray_type": ""},
		}}}}
		r["vt_tray"] = map[string]any{"id": "254", "tray_type": ""}
	}
	return map[string]any{"print": r}
}

func (p *printer) publish(full bool) {
	b, _ := json.Marshal(p.report(full))
	p.server.Publish("device/"+serial+"/report", b, false, 0)
}

func (p *printer) tick() {
	for range time.Tick(time.Second) {
		p.mu.Lock()
		target := 25.0
		if p.state == "RUNNING" || p.state == "PREPARE" || p.state == "PAUSE" {
			target = 220
		}
		p.nozzle += (target - p.nozzle) * 0.3
		bedTarget := map[bool]float64{true: 65, false: 25}[target > 100]
		p.bed += (bedTarget - p.bed) * 0.2
		switch p.state {
		case "PREPARE":
			if time.Since(p.started) > 3*time.Second {
				p.state = "RUNNING"
			}
		case "RUNNING":
			p.progress = min(100, float64(time.Since(p.started)-p.paused)/float64(printDur)*100)
			if p.progress >= 100 {
				p.state = "FINISH"
				saveTimelapse(p.job)
			}
		}
		p.mu.Unlock()
		p.publish(false)
	}
}

func (p *printer) command(payload []byte) {
	var m map[string]map[string]any
	if json.Unmarshal(payload, &m) != nil {
		return
	}
	if _, ok := m["pushing"]; ok {
		p.publish(true)
		return
	}
	if info, ok := m["info"]; ok && info["command"] == "get_version" {
		b, _ := json.Marshal(map[string]any{"info": map[string]any{"command": "get_version", "module": []any{map[string]any{"name": "ota", "sw_ver": "01.04.00.00"}}}})
		p.server.Publish("device/"+serial+"/report", b, false, 0)
		return
	}
	if sys, ok := m["system"]; ok && sys["command"] == "ledctrl" {
		p.mu.Lock()
		p.light = sys["led_mode"] == "on"
		p.mu.Unlock()
		p.publish(false)
		return
	}
	pr, ok := m["print"]
	if !ok {
		return
	}
	p.mu.Lock()
	switch pr["command"] {
	case "project_file":
		if model == "P2S" {
			if code, why := p2sCheck(pr); code != "" {
				log.Printf("P2S refused project_file: %s", why)
				p.mu.Unlock()
				p.reject(code)
				return
			}
		}
		url, _ := pr["url"].(string)
		f := strings.TrimPrefix(url, "ftp://")
		if _, exists := fs.get(f); exists && p.state != "RUNNING" && p.state != "PAUSE" {
			p.hms, p.printErr = nil, 0
			p.state, p.job, p.file, p.started, p.paused, p.progress = "PREPARE", fmt.Sprint(pr["subtask_name"]), "/data/Metadata/plate_1.gcode", time.Now(), 0, 0
			log.Printf("print started: %s (ams %v)", p.job, pr["ams_mapping"])
		} else {
			log.Printf("project_file refused: file %q missing or busy", f)
		}
	case "pause":
		if p.state == "RUNNING" {
			p.state, p.pausedAt = "PAUSE", time.Now()
		}
	case "resume":
		if p.state == "PAUSE" {
			p.state = "RUNNING"
			p.paused += time.Since(p.pausedAt)
		}
	case "stop":
		if p.state == "RUNNING" || p.state == "PAUSE" || p.state == "PREPARE" {
			p.state = "FAILED"
		}
	case "print_speed":
		p.speed, _ = strconv.Atoi(fmt.Sprint(pr["param"]))
	}
	p.mu.Unlock()
	p.publish(false)
}

// ---------- MQTT ----------

type authHook struct{ mqtt.HookBase }

func (h *authHook) ID() string { return "bblp-auth" }
func (h *authHook) Provides(b byte) bool {
	return bytes.Contains([]byte{mqtt.OnConnectAuthenticate, mqtt.OnACLCheck}, []byte{b})
}
func (h *authHook) OnConnectAuthenticate(cl *mqtt.Client, pk packets.Packet) bool {
	ok := string(pk.Connect.Username) == "bblp" && string(pk.Connect.Password) == code
	// as Bambu's cloud broker: "u_<uid>" with the account's token
	if uid := os.Getenv("SIM_CLOUD_UID"); uid != "" && string(pk.Connect.Username) == "u_"+uid {
		ok = string(pk.Connect.Password) == os.Getenv("SIM_CLOUD_TOKEN")
	}
	if !ok {
		log.Printf("MQTT login refused for %q", pk.Connect.Username)
	}
	return ok
}
func (h *authHook) OnACLCheck(*mqtt.Client, string, bool) bool { return true }

// ---------- in-memory storage ----------

type store struct {
	mu    sync.Mutex
	files map[string]file
}
type file struct {
	data []byte
	mod  time.Time
}

var fs = &store{files: map[string]file{}}

func (s *store) get(p string) (file, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.files[path.Clean("/"+p)]
	return f, ok
}
func (s *store) put(p string, d []byte) {
	s.mu.Lock()
	s.files[path.Clean("/"+p)] = file{d, time.Now()}
	s.mu.Unlock()
}
func (s *store) list(dir string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir = path.Clean("/" + dir)
	var out []string
	for k := range s.files {
		if path.Dir(k) == dir {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func saveTimelapse(job string) {
	fs.put("/timelapse/video_"+time.Now().Format("2006-01-02_15-04-05")+".mp4", []byte("\x00\x00\x00\x18ftypmp42 simulated timelapse of "+job))
}

// ---------- FTPS (implicit TLS, session reuse required on data connections) ----------

func serveFTP(ln net.Listener, conf *tls.Config) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go ftpSession(tls.Server(c, conf), conf)
	}
}

func ftpSession(c *tls.Conn, conf *tls.Config) {
	defer c.Close()
	w := bufio.NewWriter(c)
	r := bufio.NewReader(c)
	reply := func(format string, a ...any) { fmt.Fprintf(w, format+"\r\n", a...); w.Flush() }
	reply("220 Bambu simulated FTPS")
	var dataLn net.Listener
	user, loggedIn := "", false
	openData := func() (net.Conn, error) {
		if dataLn == nil {
			return nil, fmt.Errorf("no PASV")
		}
		dataLn.(*net.TCPListener).SetDeadline(time.Now().Add(10 * time.Second))
		raw, err := dataLn.Accept()
		dataLn.Close()
		dataLn = nil
		if err != nil {
			return nil, err
		}
		tc := tls.Server(raw, conf)
		if err := tc.Handshake(); err != nil {
			raw.Close()
			return nil, err
		}
		// vsftpd require_ssl_reuse: like the printer, refuse data connections without resumed session
		if !tc.ConnectionState().DidResume {
			tc.Close()
			return nil, fmt.Errorf("TLS session not reused")
		}
		return tc, nil
	}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd, arg, _ := strings.Cut(line, " ")
		cmd = strings.ToUpper(cmd)
		if !loggedIn && cmd != "USER" && cmd != "PASS" && cmd != "QUIT" {
			reply("530 Please login")
			continue
		}
		switch cmd {
		case "USER":
			user = arg
			reply("331 Password required")
		case "PASS":
			if user == "bblp" && arg == code {
				loggedIn = true
				reply("230 Logged in")
			} else {
				reply("530 Login incorrect")
			}
		case "FEAT":
			reply("211-Features:\r\n PASV\r\n UTF8\r\n211 End")
		case "TYPE", "PBSZ", "PROT", "OPTS":
			reply("200 OK")
		case "PWD":
			reply(`257 "/"`)
		case "CWD":
			reply("250 OK")
		case "PASV":
			ln, err := net.Listen("tcp", ":0")
			if err != nil {
				reply("425 no data port")
				continue
			}
			dataLn = ln
			host := c.LocalAddr().(*net.TCPAddr).IP.To4()
			if host == nil {
				host = net.IPv4(127, 0, 0, 1).To4()
			}
			port := ln.Addr().(*net.TCPAddr).Port
			reply("227 Entering Passive Mode (%d,%d,%d,%d,%d,%d)", host[0], host[1], host[2], host[3], port/256, port%256)
		case "LIST":
			reply("150 Listing") // like vsftpd: 150 first, then the data connection's TLS handshake
			dc, err := openData()
			if err != nil {
				reply("425 %v", err)
				continue
			}
			for _, k := range fs.list(arg) {
				f, _ := fs.get(k)
				fmt.Fprintf(dc, "-rw-r--r-- 1 root root %d %s %s\r\n", len(f.data), f.mod.Format("Jan _2 15:04"), path.Base(k))
			}
			dc.Close()
			reply("226 Done")
		case "RETR":
			f, ok := fs.get(arg)
			if !ok {
				reply("550 Not found")
				continue
			}
			reply("150 Sending")
			dc, err := openData()
			if err != nil {
				reply("425 %v", err)
				continue
			}
			dc.Write(f.data)
			dc.Close()
			reply("226 Done")
		case "STOR":
			reply("150 Receiving")
			dc, err := openData()
			if err != nil {
				reply("425 %v", err)
				continue
			}
			data, _ := io.ReadAll(io.LimitReader(dc, 300<<20))
			dc.Close()
			fs.put(arg, data)
			log.Printf("FTPS stored %s (%d bytes)", arg, len(data))
			reply("226 Stored")
		case "SIZE":
			if f, ok := fs.get(arg); ok {
				reply("213 %d", len(f.data))
			} else {
				reply("550 Not found")
			}
		case "QUIT":
			reply("221 Bye")
			return
		default:
			reply("502 Not implemented")
		}
	}
}

// ---------- camera ----------

func serveCamera(ln net.Listener, p *printer) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			login := make([]byte, 80)
			if _, err := io.ReadFull(c, login); err != nil || string(bytes.TrimRight(login[48:80], "\x00")) != code {
				return
			}
			if model == "P2S" { // the P2S answers the old login but sends no pictures
				c.Write([]byte{8, 0, 0, 0, 0x3f, 1, 3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
				time.Sleep(time.Minute)
				return
			}
			for {
				p.mu.Lock()
				prog, state := p.progress, p.state
				p.mu.Unlock()
				frame := cameraFrame(prog, state)
				head := make([]byte, 16)
				binary.LittleEndian.PutUint32(head, uint32(len(frame)))
				if _, err := c.Write(append(head, frame...)); err != nil {
					return
				}
				time.Sleep(500 * time.Millisecond)
			}
		}(c)
	}
}

// cameraFrame draws a simple scene: bed, a growing part, a moving nozzle.
func cameraFrame(progress float64, state string) []byte {
	const w, h = 640, 360
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	t := float64(time.Now().UnixMilli()%4000) / 4000
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{30, 32, 38, 255}
			if y > 260 {
				c = color.RGBA{60, 62, 70, 255} // bed
			}
			partH := int(progress / 100 * 120)
			if x > 270 && x < 370 && y > 260-partH && y <= 260 {
				c = color.RGBA{229, 57, 53, 255}
			}
			nx := 270 + int(100*t)
			if state == "RUNNING" && x > nx-12 && x < nx+12 && y > 230-partH && y < 255-partH {
				c = color.RGBA{200, 200, 205, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, &jpeg.Options{Quality: 70})
	return b.Bytes()
}

// ---------- main ----------

func selfSigned() tls.Certificate {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: serial}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(10, 0, 0)}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func main() {
	cert := selfSigned()
	conf := &tls.Config{Certificates: []tls.Certificate{cert}, MaxVersion: tls.VersionTLS12}

	srv := mqtt.New(&mqtt.Options{InlineClient: true})
	srv.AddHook(new(authHook), nil)
	if err := srv.AddListener(listeners.NewTCP(listeners.Config{ID: "tls", Address: ":" + env("SIM_MQTT_PORT", "8883"), TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}})); err != nil {
		log.Fatal(err)
	}
	p := &printer{state: "IDLE", nozzle: 25, bed: 25, speed: 2, server: srv}
	if err := srv.Subscribe("device/"+serial+"/request", 1, func(_ *mqtt.Client, _ packets.Subscription, pk packets.Packet) { p.command(pk.Payload) }); err != nil {
		log.Fatal(err)
	}
	go srv.Serve()
	go p.tick()

	ftpLn, err := net.Listen("tcp", ":"+env("SIM_FTP_PORT", "990"))
	if err != nil {
		log.Fatal(err)
	}
	go serveFTP(ftpLn, conf)
	camLn, err := tls.Listen("tcp", ":"+env("SIM_CAMERA_PORT", "6000"), &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		log.Fatal(err)
	}
	go serveCamera(camLn, p)
	go announce()
	log.Printf("simulated Bambu A1 %s ready (MQTT 8883, FTPS 990, camera 6000)", serial)
	select {}
}

// announce sends the printer's NOTIFY every 3 s by broadcast to port 2021, as
// real printers do in every mode; aspectraOS takes the address from it.
func announce() {
	ip := ""
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil {
			ip = n.IP.String()
			break
		}
	}
	c, err := net.ListenPacket("udp4", ":0")
	if err != nil || ip == "" {
		return
	}
	msg := fmt.Sprintf("NOTIFY * HTTP/1.1\r\nHOST: 239.255.255.250:1990\r\nServer: UPnP/1.0\r\nLocation: %s\r\nNT: urn:bambulab-com:device:3dprinter:1\r\nUSN: %s\r\nCache-Control: max-age=1800\r\nDevModel.bambu.com: N7\r\nDevName.bambu.com: Sim\r\nDevConnect.bambu.com: cloud\r\nDevBind.bambu.com: occupied\r\n\r\n", ip, serial)
	to := &net.UDPAddr{IP: net.IPv4bcast, Port: 2021}
	for {
		c.WriteTo([]byte(msg), to)
		time.Sleep(3 * time.Second)
	}
}

// p2sCheck applies what a real P2S demands of project_file (bambu-printer-mcp PR #15):
// file in /cache, "file" set, MD5 of the plate's G-code, mapping as long as the
// project's filaments plus ams_mapping2, 0/1 flags, a task id. "" = accepted.
func p2sCheck(pr map[string]any) (string, string) {
	url, _ := pr["url"].(string)
	file, _ := pr["file"].(string)
	if !strings.HasPrefix(url, "ftp:///cache/") || file == "" || path.Base(url) != file {
		return "0500_4002", "path " + url + " / file " + file
	}
	f, ok := fs.get(strings.TrimPrefix(url, "ftp://"))
	if !ok {
		return "0500_4002", "file missing"
	}
	param, _ := pr["param"].(string)
	gcode, n := plateGcode(f.data, param)
	if fmt.Sprint(pr["md5"]) != fmt.Sprintf("%x", md5.Sum(gcode)) {
		return "0500_0500_0001_0007", "md5"
	}
	for _, k := range []string{"bed_leveling", "flow_cali", "timelapse", "vibration_cali"} {
		if _, isNum := pr[k].(float64); !isNum {
			return "0500_0500_0001_0007", k + " must be 0/1"
		}
	}
	if pr["task_id"] == "0" || pr["task_id"] == nil {
		return "0500_0500_0001_0007", "task id"
	}
	m, _ := pr["ams_mapping"].([]any)
	m2, _ := pr["ams_mapping2"].([]any)
	if len(m) != n || len(m2) != n {
		return "0700_8012", fmt.Sprintf("mapping %d/%d, project has %d filaments", len(m), len(m2), n)
	}
	return "", ""
}

func plateGcode(file []byte, param string) ([]byte, int) {
	zr, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		return nil, 0
	}
	for _, zf := range zr.File {
		if zf.Name == param {
			rc, _ := zf.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			n := 0
			for _, line := range strings.Split(string(b), "\n") {
				if v, ok := strings.CutPrefix(line, "; filament_colour = "); ok {
					n = len(strings.Split(strings.TrimSpace(v), ";"))
				}
			}
			return b, n
		}
	}
	return nil, 0
}

// reject reports an HMS / print error like the printer does; it stays in the reports.
func (p *printer) reject(code string) {
	parts := strings.Split(code, "_")
	p.mu.Lock()
	if len(parts) == 4 {
		attr, _ := strconv.ParseUint(parts[0]+parts[1], 16, 32)
		c, _ := strconv.ParseUint(parts[2]+parts[3], 16, 32)
		p.hms = []any{map[string]any{"attr": attr, "code": c}}
	} else {
		p.printErr, _ = strconv.ParseUint(parts[0]+parts[1], 16, 32)
	}
	p.mu.Unlock()
	p.publish(false)
}
