// Package notify sends events from the bus to the household's phones and
// inboxes: ntfy (with a camera picture as attachment), Gotify, e-mail (SMTP)
// and webhooks. Which events, quiet hours and a cooldown per event are set by
// administrators; secrets stay on the server.
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/store"
)

type Channel struct {
	ID      string `json:"id"`
	Type    string `json:"type"` // ntfy | gotify | email | webhook
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	URL     string `json:"url,omitempty"`   // ntfy server, Gotify server, webhook target
	Topic   string `json:"topic,omitempty"` // ntfy
	Token   string `json:"token,omitempty"` // ntfy access token, Gotify app token, webhook signing secret
	// e-mail
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
}

type Config struct {
	Channels []Channel       `json:"channels"`
	Events   map[string]bool `json:"events"` // kind → on
	Motion   []string        `json:"motion"` // binary_sensor entities that notify (with camera picture)
	Quiet    struct {
		From string `json:"from"` // "22:00", "" = none
		To   string `json:"to"`
	} `json:"quiet"`
}

// Default events: problems on, routine off.
var Defaults = map[string]bool{
	events.UpdateFailed: true, events.UpdateSucceeded: false, events.ContainerDied: true, events.ContainerUnhealthy: true,
	events.DiskFull: true, events.PrintFinished: true, events.PrintFailed: true, events.HostOffline: true, events.HostOnline: false,
	events.BackupFailed: true, events.BackupSucceeded: false, events.MonitorDown: true, events.MonitorUp: true, events.Motion: true,
	events.DiskHealth: true, events.UPSOnBattery: true, events.UPSLowBattery: true, events.UPSOnline: true, events.Doorbell: true,
	events.PresenceArrived: false, events.PresenceLeft: false, events.PriceCheapest: false, events.CleanupDone: false,
	events.TimerDone: true, events.AlarmRing: false, events.ParcelOut: true, events.ParcelDelivered: true,
	events.VMProblem: true, events.PrintMaintenance: true,
}

// Snapshot returns a camera picture for a motion sensor's device (nil: none).
type Snapshot func(ctx context.Context, sensor string) []byte

type Service struct {
	Store          *store.Store
	Log            *slog.Logger
	HTTP           *http.Client
	Snapshot       Snapshot
	CameraSnapshot func(ctx context.Context, camera string) []byte // doorbell: the configured camera
	// Push sends to the devices that switched on push in aspectraOS (Web Push); returns how many got it.
	Push func(e events.Event) int

	mu   sync.Mutex
	last map[string]time.Time // cooldown per kind+key
}

func New(st *store.Store, log *slog.Logger) *Service {
	return &Service{Store: st, Log: log, HTTP: &http.Client{Timeout: 15 * time.Second}, last: map[string]time.Time{}}
}

func (s *Service) Config() Config {
	c := Config{Events: map[string]bool{}}
	json.Unmarshal([]byte(s.Store.Setting("notify.config", "{}")), &c)
	for k, v := range Defaults {
		if _, ok := c.Events[k]; !ok {
			c.Events[k] = v
		}
	}
	if c.Channels == nil {
		c.Channels = []Channel{}
	}
	if c.Motion == nil {
		c.Motion = []string{}
	}
	return c
}

// Public: the config without secrets (passwords and tokens as "set").
func (s *Service) Public() Config {
	c := s.Config()
	for i := range c.Channels {
		if c.Channels[i].Token != "" {
			c.Channels[i].Token = "••••"
		}
		if c.Channels[i].Password != "" {
			c.Channels[i].Password = "••••"
		}
	}
	return c
}

var (
	idRe    = regexp.MustCompile(`^[a-z0-9]{1,24}$`)
	topicRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	hhmm    = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	entRe   = regexp.MustCompile(`^binary_sensor\.[a-z0-9_]{1,200}$`)
	mailRe  = regexp.MustCompile(`^[^@\s,]{1,64}@[^@\s,]{1,190}$`)
)

func httpURL(u string) bool {
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != "" && p.User == nil
}

// Save validates and stores the config; "••••" keeps a stored secret.
func (s *Service) Save(in Config) (Config, error) {
	old := s.Config()
	keep := map[string]Channel{}
	for _, c := range old.Channels {
		keep[c.ID] = c
	}
	if len(in.Channels) > 10 || len(in.Motion) > 30 {
		return Config{}, errors.New("zu viele Einträge")
	}
	for i := range in.Channels {
		c := &in.Channels[i]
		c.URL, c.Name = strings.TrimRight(strings.TrimSpace(c.URL), "/"), strings.TrimSpace(c.Name)
		if !idRe.MatchString(c.ID) || c.Name == "" || len(c.Name) > 40 {
			return Config{}, errors.New("ungültiger Kanal")
		}
		if c.Token == "••••" {
			c.Token = keep[c.ID].Token
		}
		if c.Password == "••••" {
			c.Password = keep[c.ID].Password
		}
		switch c.Type {
		case "ntfy":
			if !httpURL(c.URL) || !topicRe.MatchString(c.Topic) {
				return Config{}, fmt.Errorf("%s: Server-Adresse und Thema (Buchstaben, Ziffern, - und _) angeben", c.Name)
			}
		case "gotify":
			if !httpURL(c.URL) || c.Token == "" {
				return Config{}, fmt.Errorf("%s: Gotify-Adresse und App-Token angeben", c.Name)
			}
		case "webhook":
			if !httpURL(c.URL) {
				return Config{}, fmt.Errorf("%s: Adresse muss mit http:// oder https:// beginnen", c.Name)
			}
		case "email":
			if c.Host == "" || c.Port < 1 || c.Port > 65535 || !mailRe.MatchString(c.From) || c.To == "" {
				return Config{}, fmt.Errorf("%s: SMTP-Server, Port, Absender und Empfänger angeben", c.Name)
			}
			for _, to := range strings.Split(c.To, ",") {
				if !mailRe.MatchString(strings.TrimSpace(to)) {
					return Config{}, fmt.Errorf("%s: ungültiger Empfänger %q", c.Name, to)
				}
			}
		default:
			return Config{}, errors.New("unbekannte Art")
		}
	}
	for k := range in.Events {
		if _, ok := Defaults[k]; !ok {
			return Config{}, errors.New("unbekanntes Ereignis")
		}
	}
	for _, e := range in.Motion {
		if !entRe.MatchString(e) {
			return Config{}, errors.New("ungültiger Melder")
		}
	}
	if (in.Quiet.From != "" || in.Quiet.To != "") && (!hhmm.MatchString(in.Quiet.From) || !hhmm.MatchString(in.Quiet.To)) {
		return Config{}, errors.New("Ruhezeit als HH:MM angeben")
	}
	b, _ := json.Marshal(in)
	if err := s.Store.SetSetting("notify.config", string(b)); err != nil {
		return Config{}, err
	}
	return s.Public(), nil
}

func quietNow(c Config, now time.Time) bool {
	if c.Quiet.From == "" {
		return false
	}
	cur := now.Format("15:04")
	if c.Quiet.From <= c.Quiet.To {
		return cur >= c.Quiet.From && cur < c.Quiet.To
	}
	return cur >= c.Quiet.From || cur < c.Quiet.To // over midnight
}

// Handle is the bus listener.
func (s *Service) Handle(e events.Event) {
	c := s.Config()
	kind := e.Kind
	if kind == events.HomeState {
		return
	}
	if kind == events.Motion {
		found := false
		for _, m := range c.Motion {
			found = found || m == e.Key
		}
		if !found {
			return
		}
	}
	if !c.Events[kind] {
		return
	}
	// errors break through quiet hours; routine waits for the morning (dropped)
	if quietNow(c, time.Now()) && e.Level != "error" {
		return
	}
	cool := 10 * time.Minute
	switch kind {
	case events.Motion:
		cool = 2 * time.Minute
	case events.Doorbell:
		cool = 30 * time.Second
	}
	s.mu.Lock()
	k := kind + "|" + e.Key
	if t, ok := s.last[k]; ok && time.Since(t) < cool {
		s.mu.Unlock()
		return
	}
	s.last[k] = time.Now()
	s.mu.Unlock()

	var pic []byte
	if kind == events.Motion && s.Snapshot != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		pic = s.Snapshot(ctx, e.Key)
		cancel()
	}
	if kind == events.Doorbell && e.Data["camera"] != "" && s.CameraSnapshot != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		pic = s.CameraSnapshot(ctx, e.Data["camera"])
		cancel()
	}
	for _, ch := range c.Channels {
		if !ch.Enabled {
			continue
		}
		if err := s.send(ch, e, pic); err != nil {
			s.Log.Warn("notification not sent", "channel", ch.Name, "type", ch.Type, "err", err)
		}
	}
	if s.Push != nil {
		s.Push(e)
	}
}

// Send delivers a message of an automation through every enabled channel (no event filter, no quiet hours).
func (s *Service) Send(level, title, body string) error {
	var last error
	sent := 0
	for _, ch := range s.Config().Channels {
		if !ch.Enabled {
			continue
		}
		if err := s.send(ch, events.Event{Kind: "automation", Level: level, Title: title, Body: body, At: time.Now()}, nil); err != nil {
			last = err
		} else {
			sent++
		}
	}
	if s.Push != nil {
		sent += s.Push(events.Event{Kind: "automation", Level: level, Title: title, Body: body, At: time.Now()})
	}
	if sent == 0 && last == nil {
		return errors.New("kein Benachrichtigungskanal eingerichtet")
	}
	return last
}

// Test sends a test message through one stored channel.
func (s *Service) Test(id string) error {
	for _, ch := range s.Config().Channels {
		if ch.ID == id {
			return s.send(ch, events.Event{Kind: "test", Level: "info", Title: "aspectraOS", Body: "Testnachricht: Benachrichtigungen kommen an.", At: time.Now()}, nil)
		}
	}
	return errors.New("Kanal nicht gefunden")
}

func priority(level string) (ntfy string, gotify int) {
	switch level {
	case "error":
		return "high", 8
	case "warning":
		return "default", 5
	}
	return "low", 2
}

func (s *Service) send(ch Channel, e events.Event, pic []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch ch.Type {
	case "ntfy":
		prio, _ := priority(e.Level)
		u := ch.URL + "/" + ch.Topic
		var body io.Reader = strings.NewReader(e.Body)
		method := "POST"
		if pic != nil { // picture as attachment, text in the Message header
			method, body = "PUT", bytes.NewReader(pic)
		}
		req, _ := http.NewRequestWithContext(ctx, method, u, body)
		req.Header.Set("Title", headerSafe(e.Title))
		req.Header.Set("Priority", prio)
		req.Header.Set("Tags", tag(e))
		if pic != nil {
			req.Header.Set("Filename", "kamera.jpg")
			req.Header.Set("Message", headerSafe(e.Body))
		}
		if ch.Token != "" {
			req.Header.Set("Authorization", "Bearer "+ch.Token)
		}
		return s.do(req)
	case "gotify":
		_, prio := priority(e.Level)
		b, _ := json.Marshal(map[string]any{"title": e.Title, "message": e.Body, "priority": prio})
		req, _ := http.NewRequestWithContext(ctx, "POST", ch.URL+"/message", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Gotify-Key", ch.Token)
		return s.do(req)
	case "webhook":
		b, _ := json.Marshal(map[string]any{"event": e.Kind, "level": e.Level, "title": e.Title, "body": e.Body, "key": e.Key, "data": e.Data, "at": e.At.Unix()})
		req, _ := http.NewRequestWithContext(ctx, "POST", ch.URL, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "aspectraOS")
		if ch.Token != "" { // receivers can check the body was sent by aspectraOS
			m := hmac.New(sha256.New, []byte(ch.Token))
			m.Write(b)
			req.Header.Set("X-Aspectra-Signature", "sha256="+hex.EncodeToString(m.Sum(nil)))
		}
		return s.do(req)
	case "email":
		return sendMail(ch, e)
	}
	return errors.New("unbekannte Art")
}

func (s *Service) do(req *http.Request) error {
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return errors.New("nicht erreichbar")
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("Antwort %d", resp.StatusCode)
	}
	return nil
}

func headerSafe(s string) string {
	s = strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func tag(e events.Event) string {
	switch {
	case e.Level == "error":
		return "warning"
	case strings.HasPrefix(e.Kind, "print."):
		return "printer"
	case e.Kind == events.Motion:
		return "camera"
	case strings.HasPrefix(e.Kind, "backup."):
		return "floppy_disk"
	}
	return "bell"
}

// sendMail: STARTTLS on 587/25 (required when offered), TLS from the start on 465.
func sendMail(ch Channel, e events.Event) error {
	addr := net.JoinHostPort(ch.Host, fmt.Sprint(ch.Port))
	to := []string{}
	for _, t := range strings.Split(ch.To, ",") {
		to = append(to, strings.TrimSpace(t))
	}
	msg := "From: aspectraOS <" + ch.From + ">\r\nTo: " + strings.Join(to, ", ") + "\r\nSubject: " + mimeHeader("aspectraOS: "+e.Title) +
		"\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\nDate: " + e.At.Format(time.RFC1123Z) + "\r\n\r\n" +
		e.Body + "\r\n\r\n– aspectraOS, " + e.At.Format("02.01.2006 15:04") + "\r\n"
	var auth smtp.Auth
	if ch.User != "" {
		auth = smtp.PlainAuth("", ch.User, ch.Password, ch.Host)
	}
	if ch.Port == 465 {
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 15 * time.Second}, "tcp", addr, &tls.Config{ServerName: ch.Host, MinVersion: tls.VersionTLS12})
		if err != nil {
			return errors.New("SMTP-Server nicht erreichbar")
		}
		c, err := smtp.NewClient(conn, ch.Host)
		if err != nil {
			return err
		}
		defer c.Close()
		if auth != nil {
			if err := c.Auth(auth); err != nil {
				return errors.New("SMTP-Anmeldung fehlgeschlagen")
			}
		}
		return writeMail(c, ch.From, to, msg)
	}
	return smtp.SendMail(addr, auth, ch.From, to, []byte(msg))
}

func writeMail(c *smtp.Client, from string, to []string, msg string) error {
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, t := range to {
		if err := c.Rcpt(t); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func mimeHeader(s string) string {
	for _, r := range s {
		if r > 127 {
			return "=?UTF-8?B?" + b64(s) + "?="
		}
	}
	return s
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
