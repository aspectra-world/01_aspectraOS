// Package files connects each user to their own Nextcloud (or any WebDAV
// server): browse, preview, download, upload, create folders, move, delete
// and share links. Credentials are an app password per user that never
// leaves the server; the browser only talks to aspectrad.
package files

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

type Config struct {
	Kind     string `json:"kind"` // nextcloud | webdav
	URL      string `json:"url"`  // Nextcloud base address, or the WebDAV root
	User     string `json:"user"`
	Password string `json:"password,omitempty"`
}

type Entry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Dir      bool   `json:"dir"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
	Type     string `json:"type,omitempty"`
	FileID   string `json:"fileId,omitempty"`
	Preview  bool   `json:"preview"`
}

type Quota struct {
	Used int64 `json:"used"`
	Free int64 `json:"free"` // -1 = unknown/unlimited
}

var (
	ErrNotConnected = errors.New("Noch nicht mit einer Cloud verbunden")
	ErrAuth         = errors.New("Die Cloud hat die Anmeldung abgelehnt – bitte neu verbinden")
	ErrNotFound     = errors.New("Datei oder Ordner nicht gefunden")
	ErrExists       = errors.New("Es gibt schon eine Datei mit diesem Namen")
	ErrFull         = errors.New("Der Speicher in der Cloud ist voll")
	ErrUnreachable  = errors.New("Die Cloud ist nicht erreichbar")
	ErrBadPath      = errors.New("Ungültiger Pfad")
)

type pending struct {
	token, endpoint, base string
	expires               time.Time
}

type Service struct {
	st      *store.Store
	hc      *http.Client // metadata calls
	stream  *http.Client // downloads and uploads: no overall timeout
	mu      sync.Mutex
	pending map[int64]pending
}

func New(st *store.Store) *Service {
	return &Service{st: st, hc: &http.Client{Timeout: 30 * time.Second}, stream: &http.Client{}, pending: map[int64]pending{}}
}

func key(uid int64) string { return "files.user." + strconv.FormatInt(uid, 10) }

func (s *Service) config(uid int64) (Config, bool) {
	var c Config
	raw := s.st.Setting(key(uid), "")
	if raw == "" || json.Unmarshal([]byte(raw), &c) != nil || c.URL == "" {
		return Config{}, false
	}
	return c, true
}

// Status is the public view (no password).
func (s *Service) Status(uid int64) (Config, bool) {
	c, ok := s.config(uid)
	c.Password = ""
	return c, ok
}

func normalizeBase(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return "", errors.New("Adresse muss mit https:// beginnen, z. B. https://cloud.example.de")
	}
	return raw, nil
}

// Save stores credentials after checking them against the server.
func (s *Service) Save(ctx context.Context, uid int64, c Config) (Config, error) {
	if c.Kind != "nextcloud" && c.Kind != "webdav" {
		return Config{}, errors.New("Unbekannte Art")
	}
	base, err := normalizeBase(c.URL)
	if err != nil {
		return Config{}, err
	}
	if c.Kind == "nextcloud" {
		base = strings.TrimSuffix(strings.Split(base, "/remote.php")[0], "/index.php")
	}
	c.URL, c.User = base, strings.TrimSpace(c.User)
	if c.User == "" || c.Password == "" {
		return Config{}, errors.New("Benutzer und App-Passwort fehlen")
	}
	if _, err := s.list(ctx, c, "/"); err != nil {
		return Config{}, err
	}
	b, _ := json.Marshal(c)
	if err := s.st.SetSetting(key(uid), string(b)); err != nil {
		return Config{}, err
	}
	c.Password = ""
	return c, nil
}

// Disconnect forgets the credentials (and revokes the Nextcloud app password).
func (s *Service) Disconnect(ctx context.Context, uid int64) {
	if c, ok := s.config(uid); ok && c.Kind == "nextcloud" {
		req, _ := http.NewRequestWithContext(ctx, "DELETE", c.URL+"/ocs/v2.php/core/apppassword", nil)
		req.SetBasicAuth(c.User, c.Password)
		req.Header.Set("OCS-APIRequest", "true")
		if resp, err := s.hc.Do(req); err == nil {
			resp.Body.Close()
		}
	}
	s.st.SetSetting(key(uid), "")
}

// ---- Nextcloud login flow v2: the user approves aspectraOS in Nextcloud ----

func (s *Service) LoginStart(ctx context.Context, uid int64, rawBase string) (string, error) {
	base, err := normalizeBase(rawBase)
	if err != nil {
		return "", err
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/index.php/login/v2", nil)
	req.Header.Set("User-Agent", "aspectraOS")
	resp, err := s.hc.Do(req)
	if err != nil {
		return "", ErrUnreachable
	}
	defer resp.Body.Close()
	var out struct {
		Poll  struct{ Token, Endpoint string }
		Login string
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out) != nil || out.Poll.Token == "" {
		return "", errors.New("Das ist keine Nextcloud (Anmeldung nicht möglich)")
	}
	bu, _ := url.Parse(base)
	pu, err1 := url.Parse(out.Poll.Endpoint)
	lu, err2 := url.Parse(out.Login)
	if err1 != nil || err2 != nil || pu.Host != bu.Host || lu.Host != bu.Host || (lu.Scheme != "https" && lu.Scheme != "http") {
		return "", errors.New("Unerwartete Antwort der Nextcloud")
	}
	s.mu.Lock()
	s.pending[uid] = pending{out.Poll.Token, out.Poll.Endpoint, base, time.Now().Add(20 * time.Minute)}
	s.mu.Unlock()
	return out.Login, nil
}

// LoginPoll returns true once the user approved the login in Nextcloud.
func (s *Service) LoginPoll(ctx context.Context, uid int64) (bool, error) {
	s.mu.Lock()
	p, ok := s.pending[uid]
	s.mu.Unlock()
	if !ok || time.Now().After(p.expires) {
		return false, errors.New("Anmeldung abgelaufen – bitte neu starten")
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", p.endpoint, strings.NewReader(url.Values{"token": {p.token}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.hc.Do(req)
	if err != nil {
		return false, ErrUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return false, nil
	}
	var out struct{ Server, LoginName, AppPassword string }
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out) != nil || out.AppPassword == "" {
		return false, errors.New("Anmeldung fehlgeschlagen")
	}
	s.mu.Lock()
	delete(s.pending, uid)
	s.mu.Unlock()
	srv := p.base
	if su, err := url.Parse(out.Server); err == nil && su.Host == mustHost(p.base) {
		srv = strings.TrimRight(out.Server, "/")
	}
	_, err = s.Save(ctx, uid, Config{Kind: "nextcloud", URL: srv, User: out.LoginName, Password: out.AppPassword})
	return err == nil, err
}

func mustHost(raw string) string { u, _ := url.Parse(raw); return u.Host }

// ---- WebDAV ----

// Clean checks a path from the browser: absolute, no "..", no control characters.
func Clean(p string) (string, error) {
	if p == "" {
		p = "/"
	}
	if len(p) > 1024 || strings.ContainsAny(p, "\x00\r\n\\") {
		return "", ErrBadPath
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", ErrBadPath
		}
	}
	return path.Clean(p), nil
}

func davRoot(c Config) string {
	if c.Kind == "nextcloud" {
		return c.URL + "/remote.php/dav/files/" + url.PathEscape(c.User)
	}
	return c.URL
}

func escape(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

func (s *Service) do(ctx context.Context, c Config, client *http.Client, method, p string, body io.Reader, hdr map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, davRoot(c)+escape(p), body)
	if err != nil {
		return nil, ErrBadPath
	}
	req.SetBasicAuth(c.User, c.Password)
	req.Header.Set("User-Agent", "aspectraOS")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrUnreachable
	}
	if err := statusErr(resp.StatusCode); err != nil {
		resp.Body.Close()
		return nil, err
	}
	return resp, nil
}

func statusErr(code int) error {
	switch {
	case code == 401 || code == 403:
		return ErrAuth
	case code == 404 || code == 409:
		return ErrNotFound
	case code == 405 || code == 412:
		return ErrExists
	case code == 507:
		return ErrFull
	case code == 423:
		return errors.New("Die Datei ist gerade gesperrt")
	case code >= 400:
		return fmt.Errorf("Die Cloud meldet Fehler %d", code)
	}
	return nil
}

const propfind = `<?xml version="1.0"?><d:propfind xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns" xmlns:nc="http://nextcloud.org/ns"><d:prop>` +
	`<d:displayname/><d:getcontentlength/><d:getlastmodified/><d:resourcetype/><d:getcontenttype/><oc:fileid/><oc:size/><nc:has-preview/>` +
	`<d:quota-used-bytes/><d:quota-available-bytes/></d:prop></d:propfind>`

type props struct {
	Length     int64     `xml:"getcontentlength"`
	Modified   string    `xml:"getlastmodified"`
	Collection *struct{} `xml:"resourcetype>collection"`
	Type       string    `xml:"getcontenttype"`
	FileID     string    `xml:"fileid"`
	Size       int64     `xml:"size"`
	HasPreview string    `xml:"has-preview"`
	QuotaUsed  string    `xml:"quota-used-bytes"`
	QuotaFree  string    `xml:"quota-available-bytes"`
}

type multistatus struct {
	Responses []struct {
		Href     string `xml:"href"`
		Propstat []struct {
			Prop   props  `xml:"prop"`
			Status string `xml:"status"`
		} `xml:"propstat"`
	} `xml:"response"`
}

type item struct {
	path string
	props
}

func (s *Service) propfind(ctx context.Context, c Config, p, depth string) ([]item, error) {
	resp, err := s.do(ctx, c, s.hc, "PROPFIND", p, strings.NewReader(propfind), map[string]string{"Depth": depth, "Content-Type": "application/xml"})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var ms multistatus
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&ms); err != nil {
		return nil, errors.New("Unerwartete Antwort der Cloud")
	}
	root, _ := url.Parse(davRoot(c))
	var out []item
	for _, r := range ms.Responses {
		var pr props
		for _, ps := range r.Propstat {
			if !strings.Contains(ps.Status, " 200") {
				continue
			}
			x := ps.Prop
			if x.Length != 0 {
				pr.Length = x.Length
			}
			if x.Modified != "" {
				pr.Modified = x.Modified
			}
			if x.Collection != nil {
				pr.Collection = x.Collection
			}
			if x.Type != "" {
				pr.Type = x.Type
			}
			if x.FileID != "" {
				pr.FileID = x.FileID
			}
			if x.Size != 0 {
				pr.Size = x.Size
			}
			if x.HasPreview != "" {
				pr.HasPreview = x.HasPreview
			}
			if x.QuotaUsed != "" {
				pr.QuotaUsed, pr.QuotaFree = x.QuotaUsed, x.QuotaFree
			}
		}
		hu, err := url.Parse(r.Href)
		if err != nil {
			continue
		}
		rel := strings.TrimPrefix(hu.Path, root.Path)
		if rel == hu.Path && root.Path != "" && root.Path != "/" {
			continue // outside the root
		}
		cp, err := Clean(rel)
		if err != nil {
			continue
		}
		out = append(out, item{cp, pr})
	}
	return out, nil
}

func (s *Service) list(ctx context.Context, c Config, p string) ([]Entry, error) {
	items, err := s.propfind(ctx, c, p, "1")
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for _, it := range items {
		if it.path == p {
			continue
		}
		e := Entry{Name: path.Base(it.path), Path: it.path, Dir: it.Collection != nil, Size: it.Length, Type: it.Type, FileID: it.FileID, Preview: it.HasPreview == "true"}
		if e.Dir {
			e.Size, e.Type = it.Size, ""
		}
		if t, err := http.ParseTime(it.Modified); err == nil {
			e.Modified = t.Unix()
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

func (s *Service) conf(uid int64) (Config, error) {
	c, ok := s.config(uid)
	if !ok {
		return Config{}, ErrNotConnected
	}
	return c, nil
}

func (s *Service) List(ctx context.Context, uid int64, p string) ([]Entry, error) {
	c, err := s.conf(uid)
	if err != nil {
		return nil, err
	}
	if p, err = Clean(p); err != nil {
		return nil, err
	}
	return s.list(ctx, c, p)
}

func (s *Service) Quota(ctx context.Context, uid int64) (Quota, error) {
	c, err := s.conf(uid)
	if err != nil {
		return Quota{}, err
	}
	items, err := s.propfind(ctx, c, "/", "0")
	if err != nil || len(items) == 0 {
		return Quota{}, err
	}
	q := Quota{Free: -1}
	q.Used, _ = strconv.ParseInt(items[0].QuotaUsed, 10, 64)
	if f, err := strconv.ParseInt(items[0].QuotaFree, 10, 64); err == nil && f >= 0 {
		q.Free = f
	}
	return q, nil
}

var safeInline = []string{"image/", "video/", "audio/", "application/pdf", "text/plain"}

// Download streams a file to the browser (with Range for videos).
func (s *Service) Download(w http.ResponseWriter, r *http.Request, uid int64, p string, inline bool) error {
	c, err := s.conf(uid)
	if err != nil {
		return err
	}
	if p, err = Clean(p); err != nil {
		return err
	}
	hdr := map[string]string{}
	if rg := r.Header.Get("Range"); rg != "" {
		hdr["Range"] = rg
	}
	resp, err := s.do(r.Context(), c, s.stream, "GET", p, nil, hdr)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	disp := "attachment"
	if inline && slices.ContainsFunc(safeInline, func(x string) bool { return strings.HasPrefix(ct, x) }) && !strings.Contains(ct, "svg") {
		disp = "inline"
	}
	w.Header().Set("Content-Disposition", disp+"; filename*=UTF-8''"+url.PathEscape(path.Base(p)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'")
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
	return nil
}

// Upload stores body at dir/name. Without overwrite an existing file is an error.
func (s *Service) Upload(ctx context.Context, uid int64, p string, body io.Reader, size int64, overwrite bool) error {
	c, err := s.conf(uid)
	if err != nil {
		return err
	}
	if p, err = Clean(p); err != nil || p == "/" {
		return ErrBadPath
	}
	if !overwrite {
		if resp, err := s.do(ctx, c, s.hc, "HEAD", p, nil, nil); err == nil {
			resp.Body.Close()
			return ErrExists
		} else if err != ErrNotFound {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, "PUT", davRoot(c)+escape(p), body)
	if err != nil {
		return ErrBadPath
	}
	if size >= 0 {
		req.ContentLength = size
	}
	req.SetBasicAuth(c.User, c.Password)
	req.Header.Set("User-Agent", "aspectraOS")
	resp, err := s.stream.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	resp.Body.Close()
	return statusErr(resp.StatusCode)
}

func (s *Service) Mkdir(ctx context.Context, uid int64, p string) error {
	c, err := s.conf(uid)
	if err != nil {
		return err
	}
	if p, err = Clean(p); err != nil || p == "/" {
		return ErrBadPath
	}
	resp, err := s.do(ctx, c, s.hc, "MKCOL", p, nil, nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func (s *Service) Move(ctx context.Context, uid int64, from, to string) error {
	c, err := s.conf(uid)
	if err != nil {
		return err
	}
	f, err1 := Clean(from)
	t, err2 := Clean(to)
	if err1 != nil || err2 != nil || f == "/" || t == "/" || strings.HasPrefix(t+"/", f+"/") {
		return ErrBadPath
	}
	resp, err := s.do(ctx, c, s.hc, "MOVE", f, nil, map[string]string{"Destination": davRoot(c) + escape(t), "Overwrite": "F"})
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// Delete removes files or folders (Nextcloud keeps them in its trash bin).
func (s *Service) Delete(ctx context.Context, uid int64, paths []string) error {
	c, err := s.conf(uid)
	if err != nil {
		return err
	}
	if len(paths) == 0 || len(paths) > 500 {
		return ErrBadPath
	}
	for _, p := range paths {
		if p, err = Clean(p); err != nil || p == "/" {
			return ErrBadPath
		}
		resp, err := s.do(ctx, c, s.hc, "DELETE", p, nil, nil)
		if err != nil {
			return fmt.Errorf("%s: %w", path.Base(p), err)
		}
		resp.Body.Close()
	}
	return nil
}

var fileIDRe = regexp.MustCompile(`^\d{1,20}$`)

// Preview proxies a Nextcloud thumbnail.
func (s *Service) Preview(w http.ResponseWriter, r *http.Request, uid int64, fileID string, size int) error {
	c, err := s.conf(uid)
	if err != nil {
		return err
	}
	if c.Kind != "nextcloud" || !fileIDRe.MatchString(fileID) {
		return ErrNotFound
	}
	if size < 32 || size > 1024 {
		size = 256
	}
	u := fmt.Sprintf("%s/index.php/core/preview?fileId=%s&x=%d&y=%d&a=1", c.URL, fileID, size, size)
	req, _ := http.NewRequestWithContext(r.Context(), "GET", u, nil)
	req.SetBasicAuth(c.User, c.Password)
	resp, err := s.hc.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		return ErrNotFound
	}
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	io.Copy(w, io.LimitReader(resp.Body, 16<<20))
	return nil
}

// Share creates a public read-only link (Nextcloud), optionally expiring.
func (s *Service) Share(ctx context.Context, uid int64, p string, expireDays int) (string, error) {
	c, err := s.conf(uid)
	if err != nil {
		return "", err
	}
	if c.Kind != "nextcloud" {
		return "", errors.New("Links teilen geht nur mit Nextcloud")
	}
	if p, err = Clean(p); err != nil || p == "/" {
		return "", ErrBadPath
	}
	form := url.Values{"path": {p}, "shareType": {"3"}, "permissions": {"1"}}
	if expireDays > 0 && expireDays <= 365 {
		form.Set("expireDate", time.Now().AddDate(0, 0, expireDays).Format("2006-01-02"))
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", c.URL+"/ocs/v2.php/apps/files_sharing/api/v1/shares?format=json", bytes.NewBufferString(form.Encode()))
	req.SetBasicAuth(c.User, c.Password)
	req.Header.Set("OCS-APIRequest", "true")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.hc.Do(req)
	if err != nil {
		return "", ErrUnreachable
	}
	defer resp.Body.Close()
	var out struct {
		OCS struct {
			Meta struct{ Message string }
			Data struct{ URL string }
		}
	}
	json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	if resp.StatusCode != 200 || out.OCS.Data.URL == "" {
		if e := statusErr(resp.StatusCode); e == ErrAuth {
			return "", e
		}
		msg := out.OCS.Meta.Message
		if msg == "" {
			msg = "Teilen fehlgeschlagen"
		}
		return "", errors.New(msg)
	}
	return out.OCS.Data.URL, nil
}
