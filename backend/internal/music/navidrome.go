// Package music connects the music widget: Navidrome (Subsonic API) plays in
// the browser through aspectrad; Spotify is remote-controlled through its Web
// API. Accounts are per user; passwords and tokens never reach the browser.
package music

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

type Service struct {
	Store *store.Store
	HTTP  *http.Client // API calls (short timeout)
	Audio *http.Client // streams (no timeout)

	SpotifyAccounts string // https://accounts.spotify.com
	SpotifyAPI      string // https://api.spotify.com

	spotify *spotifyState
}

func New(st *store.Store) *Service {
	return &Service{Store: st, HTTP: &http.Client{Timeout: 12 * time.Second}, Audio: &http.Client{},
		SpotifyAccounts: "https://accounts.spotify.com", SpotifyAPI: "https://api.spotify.com", spotify: newSpotifyState()}
}

func (s *Service) load(uid int64, name string, out any) bool {
	raw := s.Store.Setting(fmt.Sprintf("music.u%d.%s", uid, name), "")
	return raw != "" && json.Unmarshal([]byte(raw), out) == nil
}

func (s *Service) save(uid int64, name string, v any) error {
	if v == nil {
		return s.Store.SetSetting(fmt.Sprintf("music.u%d.%s", uid, name), "")
	}
	b, _ := json.Marshal(v)
	return s.Store.SetSetting(fmt.Sprintf("music.u%d.%s", uid, name), string(b))
}

// ForgetUser removes a deleted user's music accounts.
func (s *Service) ForgetUser(uid int64) {
	s.save(uid, "navidrome", nil)
	s.save(uid, "spotify", nil)
}

// ---------- Navidrome / Subsonic ----------

type navidrome struct {
	URL      string `json:"url"`
	User     string `json:"user"`
	Password string `json:"password"`
}

// Problem codes the UI translates.
var (
	ErrNotConfigured = errors.New("not-configured")
	ErrLogin         = errors.New("Anmeldung bei Navidrome fehlgeschlagen – Benutzer oder Passwort prüfen")
	ErrUnreachable   = errors.New("Navidrome ist unter dieser Adresse nicht erreichbar")
	idRe             = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

func ValidID(id string) bool { return idRe.MatchString(id) }

func normalize(raw string) (string, error) {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" || p.User != nil {
		return "", errors.New("Adresse muss mit http:// oder https:// beginnen")
	}
	return u, nil
}

// subsonic URL with token authentication (md5(password+salt) – the password itself is not sent).
func (n navidrome) url(method string, q url.Values) string {
	salt := make([]byte, 8)
	rand.Read(salt)
	s := hex.EncodeToString(salt)
	sum := md5.Sum([]byte(n.Password + s))
	if q == nil {
		q = url.Values{}
	}
	q.Set("u", n.User)
	q.Set("t", hex.EncodeToString(sum[:]))
	q.Set("s", s)
	q.Set("v", "1.16.1")
	q.Set("c", "aspectraOS")
	q.Set("f", "json")
	return n.URL + "/rest/" + method + "?" + q.Encode()
}

func (s *Service) subsonic(ctx context.Context, n navidrome, method string, q url.Values, out any) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", n.url(method, q), nil)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer resp.Body.Close()
	var env struct {
		R json.RawMessage `json:"subsonic-response"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&env) != nil || env.R == nil {
		return ErrUnreachable
	}
	var head struct {
		Status string `json:"status"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	json.Unmarshal(env.R, &head)
	if head.Status != "ok" {
		if head.Error != nil && (head.Error.Code == 40 || head.Error.Code == 41) {
			return ErrLogin
		}
		return errors.New("Navidrome meldet einen Fehler")
	}
	if out != nil {
		return json.Unmarshal(env.R, out)
	}
	return nil
}

func (s *Service) nav(uid int64) (navidrome, error) {
	var n navidrome
	if !s.load(uid, "navidrome", &n) || n.URL == "" {
		return n, ErrNotConfigured
	}
	return n, nil
}

// ConnectNavidrome checks the login and stores it for this user.
func (s *Service) ConnectNavidrome(ctx context.Context, uid int64, rawURL, user, password string) error {
	u, err := normalize(rawURL)
	if err != nil {
		return err
	}
	user = strings.TrimSpace(user)
	if user == "" || len(user) > 100 || len(password) > 200 {
		return errors.New("Benutzer und Passwort angeben")
	}
	if password == "" { // keep the stored one when only the address changes
		old, _ := s.nav(uid)
		password = old.Password
	}
	n := navidrome{URL: u, User: user, Password: password}
	if err := s.subsonic(ctx, n, "ping", nil, nil); err != nil {
		return err
	}
	return s.save(uid, "navidrome", n)
}

func (s *Service) DisconnectNavidrome(uid int64) error { return s.save(uid, "navidrome", nil) }

type Song struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Album    string `json:"album"`
	Duration int    `json:"duration"`
	Cover    string `json:"cover,omitempty"`
}

type subSong struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Album    string `json:"album"`
	Duration int    `json:"duration"`
	CoverArt string `json:"coverArt"`
}

func songs(l []subSong) []Song {
	out := make([]Song, 0, len(l))
	for _, x := range l {
		if ValidID(x.ID) {
			c := ""
			if ValidID(x.CoverArt) {
				c = x.CoverArt
			}
			out = append(out, Song{ID: x.ID, Title: x.Title, Artist: x.Artist, Album: x.Album, Duration: x.Duration, Cover: c})
		}
	}
	return out
}

type Playlist struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Songs int    `json:"songs"`
}

func (s *Service) Playlists(ctx context.Context, uid int64) ([]Playlist, error) {
	n, err := s.nav(uid)
	if err != nil {
		return nil, err
	}
	var r struct {
		Playlists struct {
			Playlist []struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				SongCount int    `json:"songCount"`
			} `json:"playlist"`
		} `json:"playlists"`
	}
	if err := s.subsonic(ctx, n, "getPlaylists", nil, &r); err != nil {
		return nil, err
	}
	out := []Playlist{}
	for _, p := range r.Playlists.Playlist {
		if ValidID(p.ID) {
			out = append(out, Playlist{p.ID, p.Name, p.SongCount})
		}
	}
	return out, nil
}

// Queue: songs of a playlist, or random songs.
func (s *Service) Queue(ctx context.Context, uid int64, playlist string) ([]Song, error) {
	n, err := s.nav(uid)
	if err != nil {
		return nil, err
	}
	if playlist != "" {
		if !ValidID(playlist) {
			return nil, errors.New("ungültige Playlist")
		}
		var r struct {
			Playlist struct {
				Entry []subSong `json:"entry"`
			} `json:"playlist"`
		}
		if err := s.subsonic(ctx, n, "getPlaylist", url.Values{"id": {playlist}}, &r); err != nil {
			return nil, err
		}
		return songs(r.Playlist.Entry), nil
	}
	var r struct {
		RandomSongs struct {
			Song []subSong `json:"song"`
		} `json:"randomSongs"`
	}
	if err := s.subsonic(ctx, n, "getRandomSongs", url.Values{"size": {"50"}}, &r); err != nil {
		return nil, err
	}
	return songs(r.RandomSongs.Song), nil
}

// Media forwards a song stream (with Range, so seeking works) or a cover picture.
func (s *Service) Media(w http.ResponseWriter, r *http.Request, uid int64, kind, id string) error {
	n, err := s.nav(uid)
	if err != nil {
		return err
	}
	if !ValidID(id) {
		return errors.New("ungültige ID")
	}
	var target string
	client := s.HTTP
	switch kind {
	case "stream":
		target, client = n.url("stream", url.Values{"id": {id}}), s.Audio
	case "cover":
		target = n.url("getCoverArt", url.Values{"id": {id}, "size": {"300"}})
	default:
		return errors.New("unbekannt")
	}
	req, _ := http.NewRequestWithContext(r.Context(), "GET", target, nil)
	if rg := r.Header.Get("Range"); rg != "" {
		req.Header.Set("Range", rg)
	}
	resp, err := client.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	if resp.StatusCode >= 300 || !(strings.HasPrefix(ct, "audio/") || strings.HasPrefix(ct, "image/") || ct == "application/octet-stream") {
		return ErrUnreachable // Subsonic sends errors as JSON with status 200
	}
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
	return nil
}
