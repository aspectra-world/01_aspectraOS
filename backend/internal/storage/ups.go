package storage

// UPS through NUT: either a UPS on this server's USB port (aspectraOS sets up
// the NUT driver and server) or a NUT server elsewhere (e.g. a Synology).
// On battery for too long, with a low battery or too little runtime left,
// aspectraOS shuts the chosen Docker hosts and then itself down cleanly.

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/store"
)

type UPSConfig struct {
	Mode       string   `json:"mode"` // off | usb | remote
	Driver     string   `json:"driver"`
	Host       string   `json:"host"` // remote NUT server
	Port       int      `json:"port"`
	Name       string   `json:"name"`         // UPS name on that server
	AfterMin   int      `json:"afterMinutes"` // 0: only at low battery
	MinRuntime int      `json:"minRuntime"`   // seconds; 0: off
	Hosts      []string `json:"hosts"`        // Docker hosts (agents) to shut down first
}

type UPSStatus struct {
	Configured   bool     `json:"configured"`
	Reachable    bool     `json:"reachable"`
	Error        string   `json:"error,omitempty"`
	Status       string   `json:"status"` // online | battery | low | unknown
	Raw          string   `json:"raw"`    // ups.status, e.g. "OL CHRG"
	Charge       *int     `json:"charge,omitempty"`
	Runtime      *int     `json:"runtime,omitempty"` // seconds
	Load         *int     `json:"load,omitempty"`
	Model        string   `json:"model"`
	Since        int64    `json:"since"` // on battery since
	ShuttingDown bool     `json:"shuttingDown"`
	Voltage      *float64 `json:"inputVoltage,omitempty"`
}

var UPSDrivers = []string{"usbhid-ups", "nutdrv_qx", "blazer_usb"}

func UPSInstalled() bool { _, err := exec.LookPath("upsc"); return err == nil }

type UPS struct {
	St       *store.Store
	Etc      string
	Run      Runner
	Bus      *events.Bus
	Log      *slog.Logger
	Now      func() time.Time
	Poweroff func() error                                 // this server (nil: only logged)
	HostOff  func(ctx context.Context, host string) error // a Docker host via its agent
	mu       sync.Mutex
	st       UPSStatus
	onBatt   time.Time
	done     bool // shutdown started
}

func (u *UPS) Config() UPSConfig {
	c := UPSConfig{Mode: "off", Driver: "usbhid-ups", Port: 3493, Name: "ups", AfterMin: 5, MinRuntime: 300, Hosts: []string{}}
	json.Unmarshal([]byte(u.St.Setting("ups", "")), &c)
	if c.Hosts == nil {
		c.Hosts = []string{}
	}
	return c
}

var upsNameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)

func (u *UPS) Save(ctx context.Context, c UPSConfig) (UPSConfig, error) {
	switch c.Mode {
	case "off":
	case "usb":
		if !slices.Contains(UPSDrivers, c.Driver) {
			return c, errors.New("Unbekannter Treiber")
		}
		c.Host, c.Port, c.Name = "127.0.0.1", 3493, "ups"
	case "remote":
		c.Host = strings.TrimSpace(c.Host)
		if c.Host == "" || strings.ContainsAny(c.Host, " /@:") && net.ParseIP(c.Host) == nil {
			return c, errors.New("Adresse des NUT-Servers fehlt")
		}
		if c.Port == 0 {
			c.Port = 3493
		}
		if c.Port < 1 || c.Port > 65535 || !upsNameRe.MatchString(c.Name) {
			return c, errors.New("Port oder Name der USV ungültig")
		}
	default:
		return c, errors.New("Unbekannte Art")
	}
	if c.Mode != "off" && !UPSInstalled() && u.Etc == "/etc" {
		return c, errors.New("NUT ist noch nicht installiert")
	}
	if c.AfterMin < 0 || c.AfterMin > 240 || c.MinRuntime < 0 || c.MinRuntime > 7200 {
		return c, errors.New("Zeiten ungültig")
	}
	if c.Hosts == nil {
		c.Hosts = []string{}
	}
	b, _ := json.Marshal(c)
	if err := u.St.SetSetting("ups", string(b)); err != nil {
		return c, err
	}
	if err := u.setupLocal(ctx, c); err != nil {
		return c, err
	}
	u.mu.Lock()
	u.st, u.onBatt, u.done = UPSStatus{}, time.Time{}, false
	u.mu.Unlock()
	return c, nil
}

// Reapply sets the NUT services up again from the saved configuration (after installing NUT).
func (u *UPS) Reapply(ctx context.Context) error { return u.setupLocal(ctx, u.Config()) }

// setupLocal writes the NUT driver/server configuration for a USB UPS (or switches it off).
func (u *UPS) setupLocal(ctx context.Context, c UPSConfig) error {
	run := func(name string, args ...string) {
		if u.Run != nil {
			u.Run(ctx, time.Minute, name, args...)
		}
	}
	if c.Mode != "usb" {
		if UPSInstalled() || u.Etc != "/etc" {
			run("systemctl", "disable", "--now", "nut-server", "nut-driver.target")
		}
		return nil
	}
	pw := make([]byte, 12)
	rand.Read(pw)
	files := map[string]string{
		"nut/nut.conf":   "# Managed by aspectraOS\nMODE=standalone\n",
		"nut/ups.conf":   fmt.Sprintf("# Managed by aspectraOS\nmaxretry = 3\n\n[ups]\n  driver = %s\n  port = auto\n  desc = \"aspectraOS\"\n", c.Driver),
		"nut/upsd.conf":  "# Managed by aspectraOS\nLISTEN 127.0.0.1 3493\n",
		"nut/upsd.users": fmt.Sprintf("# Managed by aspectraOS\n[aspectra]\n  password = %s\n  upsmon primary\n", hex.EncodeToString(pw)),
	}
	for p, content := range files {
		full := filepath.Join(u.Etc, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(content), 0o640); err != nil {
			return err
		}
	}
	run("chgrp", "nut", filepath.Join(u.Etc, "nut/upsd.users"), filepath.Join(u.Etc, "nut/ups.conf"))
	run("upsdrvsvcctl", "resync")
	run("systemctl", "enable", "--now", "nut-driver.target", "nut-server")
	run("systemctl", "restart", "nut-driver.target", "nut-server")
	return nil
}

// ParseUPSC reads `upsc` output (key: value lines).
func ParseUPSC(out string) map[string]string {
	m := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), ":"); ok {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return m
}

func intPtr(s string) *int {
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		i := int(f)
		return &i
	}
	return nil
}

func (u *UPS) Status() UPSStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	st := u.st
	st.Configured = u.Config().Mode != "off"
	return st
}

// Poll reads the UPS once and acts.
func (u *UPS) Poll(ctx context.Context) {
	c := u.Config()
	if c.Mode == "off" {
		return
	}
	now := u.Now()
	out, err := u.Run(ctx, 10*time.Second, "upsc", fmt.Sprintf("%s@%s:%d", c.Name, c.Host, c.Port))
	st := UPSStatus{Configured: true, Status: "unknown"}
	if err != nil {
		st.Error = strings.TrimSpace(out)
		if st.Error == "" {
			st.Error = err.Error()
		}
		u.mu.Lock()
		st.Since, st.ShuttingDown = u.st.Since, u.done
		u.st = st
		u.mu.Unlock()
		return
	}
	m := ParseUPSC(out)
	st.Reachable, st.Raw = true, m["ups.status"]
	st.Charge, st.Runtime, st.Load = intPtr(m["battery.charge"]), intPtr(m["battery.runtime"]), intPtr(m["ups.load"])
	if v, err := strconv.ParseFloat(m["input.voltage"], 64); err == nil {
		st.Voltage = &v
	}
	st.Model = strings.TrimSpace(m["device.mfr"] + " " + m["device.model"])
	if st.Model == "" {
		st.Model = strings.TrimSpace(m["ups.mfr"] + " " + m["ups.model"])
	}
	flags := strings.Fields(st.Raw)
	switch {
	case slices.Contains(flags, "LB"):
		st.Status = "low"
	case slices.Contains(flags, "OB"):
		st.Status = "battery"
	case slices.Contains(flags, "OL"):
		st.Status = "online"
	}
	u.mu.Lock()
	was := u.st.Status
	if st.Status == "battery" || st.Status == "low" {
		if u.onBatt.IsZero() {
			u.onBatt = now
		}
		st.Since = u.onBatt.Unix()
	} else {
		u.onBatt = time.Time{}
	}
	var ev *events.Event
	shutdown := false
	switch {
	case st.Status == "online" && (was == "battery" || was == "low") && !u.done:
		ev = &events.Event{Kind: events.UPSOnline, Level: "success", Title: "Strom ist wieder da", Body: "Die USV läuft wieder am Netz.", Key: "ups"}
	case st.Status == "battery" && was != "battery" && was != "low":
		body := "Der Server läuft auf Batterie."
		if st.Runtime != nil {
			body += fmt.Sprintf(" Reicht noch etwa %d Minuten.", *st.Runtime/60)
		}
		ev = &events.Event{Kind: events.UPSOnBattery, Level: "warning", Title: "Stromausfall", Body: body, Key: "ups"}
	}
	if (st.Status == "battery" || st.Status == "low") && !u.done {
		why := ""
		switch {
		case st.Status == "low":
			why = "Batterie fast leer"
		case c.MinRuntime > 0 && st.Runtime != nil && *st.Runtime < c.MinRuntime:
			why = fmt.Sprintf("nur noch %d Minuten Restlaufzeit", *st.Runtime/60)
		case c.AfterMin > 0 && now.Sub(u.onBatt) >= time.Duration(c.AfterMin)*time.Minute:
			why = fmt.Sprintf("seit %d Minuten auf Batterie", c.AfterMin)
		}
		if why != "" {
			u.done, shutdown = true, true
			ev = &events.Event{Kind: events.UPSLowBattery, Level: "error", Title: "aspectraOS fährt herunter", Body: "Stromausfall: " + why + ".", Key: "ups"}
		}
	}
	st.ShuttingDown = u.done
	u.st = st
	u.mu.Unlock()
	if ev != nil && u.Bus != nil {
		u.Bus.Publish(*ev)
	}
	if shutdown {
		go u.shutdown(c)
	}
}

func (u *UPS) shutdown(c UPSConfig) {
	time.Sleep(5 * time.Second) // let the notification go out
	var wg sync.WaitGroup
	for _, h := range c.Hosts {
		if u.HostOff == nil {
			break
		}
		wg.Add(1)
		go func(h string) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := u.HostOff(ctx, h); err != nil && u.Log != nil {
				u.Log.Warn("ups: could not shut down docker host", "host", h, "err", err)
			}
		}(h)
	}
	wg.Wait()
	if u.Log != nil {
		u.Log.Warn("ups: shutting down")
	}
	if u.Poweroff != nil {
		if err := u.Poweroff(); err != nil && u.Log != nil {
			u.Log.Error("ups: poweroff failed", "err", err)
		}
	}
}

// Start polls every 5 seconds.
func (u *UPS) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				u.Poll(ctx)
			}
		}
	}()
}
