// Package photos is a narrow server-side proxy to the Immich API. The API key
// never leaves the server; only allow-listed read operations are forwarded.
package photos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/store"
)

type Service struct {
	Store      *store.Store
	DefaultURL func() string // URL of the locally installed Immich app, or ""
	Map        *MapTiles     // pieces of the globe's map; nil = only the built-in ones
	hc         *http.Client
}

func New(s *store.Store, def func() string) *Service {
	return &Service{Store: s, DefaultURL: def, hc: &http.Client{Timeout: 60 * time.Second}}
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidID(id string) bool { return uuidRe.MatchString(id) }

type Config struct {
	URL    string `json:"url"`
	APIKey string `json:"-"`
}

// Mode: "shared" – one Immich connection (set by an administrator) for all
// users; "personal" – every user connects their own Immich account.
func (s *Service) Mode() string {
	if s.Store.Setting("photos.mode", "shared") == "personal" {
		return "personal"
	}
	return "shared"
}

func (s *Service) SetMode(m string) error {
	if m != "shared" && m != "personal" {
		return errors.New("unbekannter Modus")
	}
	return s.Store.SetSetting("photos.mode", m)
}

// keys: the setting names holding URL and API key for the request's user.
func (s *Service) keys(ctx context.Context) (urlKey, apiKey string) {
	if s.Mode() == "personal" {
		uid := int64(0)
		if sess := auth.FromContext(ctx); sess != nil {
			uid = sess.User.ID
		}
		return fmt.Sprintf("photos.u%d.url", uid), fmt.Sprintf("photos.u%d.apikey", uid)
	}
	return "photos.url", "photos.apikey"
}

func (s *Service) config(ctx context.Context) Config {
	uk, ak := s.keys(ctx)
	c := Config{URL: s.Store.Setting(uk, ""), APIKey: s.Store.Setting(ak, "")}
	if c.URL == "" && s.DefaultURL != nil {
		c.URL = s.DefaultURL()
	}
	if s.Mode() == "personal" && auth.FromContext(ctx) == nil {
		c.APIKey = "" // no user, no account
	}
	return c
}

// Configured: a connection with URL and API key exists for the user in ctx
// (the shared one, or in personal mode their own). No network call.
func (s *Service) Configured(ctx context.Context) bool {
	c := s.config(ctx)
	return c.URL != "" && c.APIKey != ""
}

// AdoptShared makes the shared connection a user's own (when switching to
// personal mode, the administrator who set it up keeps their photos).
func (s *Service) AdoptShared(uid int64) {
	uk, ak := fmt.Sprintf("photos.u%d.url", uid), fmt.Sprintf("photos.u%d.apikey", uid)
	if s.Store.Setting(ak, "") != "" {
		return
	}
	if key := s.Store.Setting("photos.apikey", ""); key != "" {
		s.Store.SetSetting(uk, s.Store.Setting("photos.url", ""))
		s.Store.SetSetting(ak, key)
	}
}

// ForgetUser removes a deleted user's own connection.
func (s *Service) ForgetUser(uid int64) {
	s.Store.SetSetting(fmt.Sprintf("photos.u%d.url", uid), "")
	s.Store.SetSetting(fmt.Sprintf("photos.u%d.apikey", uid), "")
}

type Status struct {
	Configured bool   `json:"configured"` // URL + key present
	Reachable  bool   `json:"reachable"`
	Authorized bool   `json:"authorized"`
	URL        string `json:"url"`
	Version    string `json:"version"`
	User       string `json:"user"`
	ImmichApp  bool   `json:"immichInstalled"`
	Mode       string `json:"mode"` // shared | personal
	MapOnline  bool   `json:"mapOnline"`
	Error      string `json:"error,omitempty"`
}

func (s *Service) Status(ctx context.Context) Status {
	c := s.config(ctx)
	st := Status{URL: c.URL, Configured: c.URL != "" && c.APIKey != "", ImmichApp: s.DefaultURL != nil && s.DefaultURL() != "", Mode: s.Mode(), MapOnline: s.MapOnline()}
	if c.URL == "" {
		return st
	}
	var ver struct{ Major, Minor, Patch int }
	if err := s.getJSON(ctx, c, "/api/server/version", &ver); err != nil {
		st.Error = "Immich nicht erreichbar: " + err.Error()
		return st
	}
	st.Reachable = true
	st.Version = fmt.Sprintf("%d.%d.%d", ver.Major, ver.Minor, ver.Patch)
	if c.APIKey == "" {
		return st
	}
	var me struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := s.getJSON(ctx, c, "/api/users/me", &me); err != nil {
		st.Error = "API-Schlüssel ungültig oder ohne Berechtigung"
		return st
	}
	st.Authorized, st.User = true, me.Name
	return st
}

func normalizeURL(u string) (string, error) {
	u = strings.TrimRight(strings.TrimSpace(u), "/")
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" || p.User != nil {
		return "", errors.New("URL muss mit http:// oder https:// beginnen")
	}
	return strings.TrimSuffix(u, "/api"), nil
}

// Configure validates the credentials against Immich before storing them.
func (s *Service) Configure(ctx context.Context, rawURL, key string) (Status, error) {
	u, err := normalizeURL(rawURL)
	if err != nil {
		return Status{}, err
	}
	uk, ak := s.keys(ctx)
	key = strings.TrimSpace(key)
	if key == "" {
		key = s.Store.Setting(ak, "") // keep existing key when only URL changes
	}
	if len(key) < 20 || len(key) > 200 {
		return Status{}, errors.New("API-Schlüssel fehlt oder hat ein ungültiges Format")
	}
	c := Config{URL: u, APIKey: key}
	var me struct{ Name string }
	if err := s.getJSON(ctx, c, "/api/users/me", &me); err != nil {
		return Status{}, fmt.Errorf("Anmeldung bei Immich fehlgeschlagen: %v", err)
	}
	s.Store.SetSetting(uk, u)
	s.Store.SetSetting(ak, key)
	return s.Status(ctx), nil
}

func (s *Service) Disconnect(ctx context.Context) {
	uk, ak := s.keys(ctx)
	s.Store.SetSetting(uk, "")
	s.Store.SetSetting(ak, "")
}

func (s *Service) req(ctx context.Context, c Config, method, path string, body any) (*http.Response, error) {
	if c.URL == "" {
		return nil, errors.New("Immich ist nicht eingerichtet")
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(ctx, method, c.URL+path, rd)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Accept", "application/json")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if c.APIKey != "" {
		r.Header.Set("x-api-key", c.APIKey)
	}
	resp, err := s.hc.Do(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		resp.Body.Close()
		return nil, fmt.Errorf("Immich antwortet mit HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func (s *Service) getJSON(ctx context.Context, c Config, path string, out any) error {
	resp, err := s.req(ctx, c, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}

// Forward copies an allow-listed JSON API response to w.
func (s *Service) forward(w http.ResponseWriter, r *http.Request, method, path string, body any) {
	resp, err := s.req(r.Context(), s.config(r.Context()), method, path, body)
	if err != nil {
		http.Error(w, `{"error":`+jsonString(err.Error())+`}`, http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	io.Copy(w, io.LimitReader(resp.Body, 64<<20))
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

type SearchRequest struct {
	Page        int      `json:"page"`
	Size        int      `json:"size"`
	Type        string   `json:"type"`  // IMAGE | VIDEO | ""
	Query       string   `json:"query"` // smart (CLIP) search, needs ML
	FileName    string   `json:"fileName"`
	PersonIDs   []string `json:"personIds"`
	AlbumIDs    []string `json:"albumIds"` // Immich ≥ 3 no longer embeds assets in /albums/{id}
	City        string   `json:"city"`
	Favorite    bool     `json:"favorite"`
	TakenAfter  string   `json:"takenAfter"`
	TakenBefore string   `json:"takenBefore"`
}

func (s *Service) Search(w http.ResponseWriter, r *http.Request) {
	var q SearchRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&q); err != nil {
		http.Error(w, `{"error":"ungültige Anfrage"}`, http.StatusBadRequest)
		return
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.Size < 1 || q.Size > 250 {
		q.Size = 120
	}
	// visibility "timeline" leaves out archived assets and the hidden video
	// halves of Live Photos (iPhone HEIC + MOV), which would otherwise show up
	// as separate short videos
	body := map[string]any{"page": q.Page, "size": q.Size, "withExif": true, "visibility": "timeline"}
	if q.Type == "IMAGE" || q.Type == "VIDEO" {
		body["type"] = q.Type
	}
	if q.FileName != "" {
		body["originalFileName"] = trim(q.FileName, 200)
	}
	if q.City != "" {
		body["city"] = trim(q.City, 200)
	}
	if q.Favorite {
		body["isFavorite"] = true
	}
	for _, t := range []struct{ k, v string }{{"takenAfter", q.TakenAfter}, {"takenBefore", q.TakenBefore}} {
		if _, err := time.Parse(time.RFC3339, t.v); err == nil {
			body[t.k] = t.v
		}
	}
	ids := []string{}
	for _, p := range q.PersonIDs {
		if ValidID(p) {
			ids = append(ids, p)
		}
	}
	if len(ids) > 0 {
		body["personIds"] = ids
	}
	albums := []string{}
	for _, a := range q.AlbumIDs {
		if ValidID(a) {
			albums = append(albums, a)
		}
	}
	if len(albums) > 0 {
		body["albumIds"] = albums
	}
	path := "/api/search/metadata"
	if strings.TrimSpace(q.Query) != "" {
		path = "/api/search/smart"
		body["query"] = trim(q.Query, 300)
	} else {
		body["order"] = "desc"
	}
	s.forward(w, r, http.MethodPost, path, body)
}

func trim(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Random: up to 100 random photos (wall tablet photo frame).
func (s *Service) Random(w http.ResponseWriter, r *http.Request) {
	s.forward(w, r, http.MethodPost, "/api/search/random", map[string]any{"size": 100, "type": "IMAGE", "visibility": "timeline"})
}

func (s *Service) Albums(w http.ResponseWriter, r *http.Request) {
	s.forward(w, r, http.MethodGet, "/api/albums", nil)
}

func (s *Service) Album(w http.ResponseWriter, r *http.Request, id string) {
	s.forward(w, r, http.MethodGet, "/api/albums/"+id, nil)
}

func (s *Service) People(w http.ResponseWriter, r *http.Request) {
	s.forward(w, r, http.MethodGet, "/api/people?withHidden=false", nil)
}

func (s *Service) Cities(w http.ResponseWriter, r *http.Request) {
	s.forward(w, r, http.MethodGet, "/api/search/cities", nil)
}

func (s *Service) Asset(w http.ResponseWriter, r *http.Request, id string) {
	s.forward(w, r, http.MethodGet, "/api/assets/"+id, nil)
}

// Media streams thumbnails, previews, originals and video with Range support.
func (s *Service) Media(w http.ResponseWriter, r *http.Request, kind, id string) {
	var path string
	switch kind {
	case "thumbnail":
		path = "/api/assets/" + id + "/thumbnail?size=thumbnail"
	case "preview":
		path = "/api/assets/" + id + "/thumbnail?size=preview"
	case "fullsize": // full resolution, converted (HEIC/RAW → JPEG); Immich falls back to preview
		path = "/api/assets/" + id + "/thumbnail?size=fullsize"
	case "original":
		path = "/api/assets/" + id + "/original"
	case "video":
		path = "/api/assets/" + id + "/video/playback"
	case "person":
		path = "/api/people/" + id + "/thumbnail"
	default:
		http.NotFound(w, r)
		return
	}
	c := s.config(r.Context())
	if c.URL == "" {
		http.Error(w, "not configured", http.StatusServiceUnavailable)
		return
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, c.URL+path, nil)
	req.Header.Set("x-api-key", c.APIKey)
	for _, h := range []string{"Range", "If-None-Match", "If-Modified-Since"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	hc := &http.Client{} // no timeout: videos may stream for a long time
	resp, err := hc.Do(req)
	if err != nil {
		http.Error(w, "Immich nicht erreichbar", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified", "Content-Disposition"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	if r.URL.Query().Get("download") == "1" && resp.StatusCode == http.StatusOK {
		name := "foto-" + id[:8] + ".jpg"
		if kind == "original" {
			name = ""
		}
		if name != "" {
			w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		} else {
			w.Header().Set("Content-Disposition", strings.Replace(resp.Header.Get("Content-Disposition"), "inline", "attachment", 1))
		}
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/") && !strings.HasPrefix(ct, "video/") {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

// ---------- timeline (month buckets, used for the time rail) ----------

var bucketRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(T[0-9:.]+Z?)?$`)

// timelineQuery builds the allow-listed filter for /api/timeline/*.
func timelineQuery(r *http.Request) (url.Values, bool) {
	q := url.Values{"visibility": {"timeline"}}
	in := r.URL.Query()
	if v := in.Get("albumId"); v != "" {
		if !ValidID(v) {
			return nil, false
		}
		q.Set("albumId", v)
		q.Del("visibility")
	}
	if v := in.Get("personId"); v != "" {
		if !ValidID(v) {
			return nil, false
		}
		q.Set("personId", v)
	}
	if in.Get("favorite") == "1" {
		q.Set("isFavorite", "true")
	}
	q.Set("order", "desc")
	return q, true
}

func (s *Service) Buckets(w http.ResponseWriter, r *http.Request) {
	q, ok := timelineQuery(r)
	if !ok {
		http.Error(w, `{"error":"ungültige Anfrage"}`, http.StatusBadRequest)
		return
	}
	s.forward(w, r, http.MethodGet, "/api/timeline/buckets?"+q.Encode(), nil)
}

func (s *Service) Bucket(w http.ResponseWriter, r *http.Request) {
	q, ok := timelineQuery(r)
	b := r.URL.Query().Get("timeBucket")
	if !ok || !bucketRe.MatchString(b) {
		http.Error(w, `{"error":"ungültige Anfrage"}`, http.StatusBadRequest)
		return
	}
	q.Set("timeBucket", b)
	s.forward(w, r, http.MethodGet, "/api/timeline/bucket?"+q.Encode(), nil)
}

// SetFavorite marks or unmarks one asset as favorite in Immich.
func (s *Service) SetFavorite(w http.ResponseWriter, r *http.Request, id string, fav bool) {
	resp, err := s.req(r.Context(), s.config(r.Context()), http.MethodPut, "/api/assets", map[string]any{"ids": []string{id}, "isFavorite": fav})
	if err != nil {
		http.Error(w, `{"error":`+jsonString(err.Error())+`}`, http.StatusBadGateway)
		return
	}
	resp.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"ok":true}`))
}

func (s *Service) PersonStats(w http.ResponseWriter, r *http.Request, id string) {
	s.forward(w, r, http.MethodGet, "/api/people/"+id+"/statistics", nil)
}
