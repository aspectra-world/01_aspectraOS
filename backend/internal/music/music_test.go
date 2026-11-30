package music

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"aspectra.local/aspectrad/internal/store"
)

func newService(t *testing.T) *Service {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	return New(st)
}

// fakeSubsonic accepts user "mia" with password "geheim" (token auth only).
func fakeSubsonic(t *testing.T) *httptest.Server {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		sum := md5.Sum([]byte("geheim" + q.Get("s")))
		ok := q.Get("u") == "mia" && q.Get("t") == hex.EncodeToString(sum[:]) && q.Get("p") == ""
		resp := func(v map[string]any) {
			v["status"] = "ok"
			json.NewEncoder(w).Encode(map[string]any{"subsonic-response": v})
		}
		if !ok {
			json.NewEncoder(w).Encode(map[string]any{"subsonic-response": map[string]any{"status": "failed", "error": map[string]any{"code": 40, "message": "Wrong username or password"}}})
			return
		}
		switch r.URL.Path {
		case "/rest/ping":
			resp(map[string]any{})
		case "/rest/getPlaylists":
			resp(map[string]any{"playlists": map[string]any{"playlist": []any{map[string]any{"id": "pl1", "name": "Küche", "songCount": 2}}}})
		case "/rest/getPlaylist":
			resp(map[string]any{"playlist": map[string]any{"entry": []any{
				map[string]any{"id": "s1", "title": "Eins", "artist": "A", "album": "X", "duration": 180, "coverArt": "al-1"},
				map[string]any{"id": "../evil", "title": "Böse"},
			}}})
		case "/rest/getRandomSongs":
			resp(map[string]any{"randomSongs": map[string]any{"song": []any{map[string]any{"id": "s2", "title": "Zwei"}}}})
		case "/rest/stream":
			if r.Header.Get("Range") == "bytes=10-" {
				w.Header().Set("Content-Range", "bytes 10-19/20")
				w.Header().Set("Content-Type", "audio/mpeg")
				w.WriteHeader(206)
				w.Write([]byte("0123456789"))
				return
			}
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Write([]byte("01234567890123456789"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestNavidrome(t *testing.T) {
	s := newService(t)
	sub := fakeSubsonic(t)
	ctx := context.Background()
	if err := s.ConnectNavidrome(ctx, 1, sub.URL, "mia", "falsch"); err != ErrLogin {
		t.Errorf("wrong password: %v", err)
	}
	if err := s.ConnectNavidrome(ctx, 1, sub.URL+"/", "mia", "geheim"); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(1); !st.Navidrome.Connected || st.Navidrome.User != "mia" {
		t.Errorf("status %+v", st)
	}
	if st := s.Status(2); st.Navidrome.Connected {
		t.Error("another user sees the account")
	}
	b, _ := json.Marshal(s.Status(1))
	if strings.Contains(string(b), "geheim") {
		t.Error("password in the status")
	}
	pl, err := s.Playlists(ctx, 1)
	if err != nil || len(pl) != 1 || pl[0].Name != "Küche" {
		t.Errorf("playlists %v %v", pl, err)
	}
	q, err := s.Queue(ctx, 1, "pl1")
	if err != nil || len(q) != 1 || q[0].Cover != "al-1" {
		t.Errorf("queue drops invalid ids: %v %v", q, err)
	}
	if q, _ := s.Queue(ctx, 1, ""); len(q) != 1 || q[0].ID != "s2" {
		t.Errorf("random %v", q)
	}
	// stream with Range (seeking)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/x", nil)
	r.Header.Set("Range", "bytes=10-")
	if err := s.Media(w, r, 1, "stream", "s1"); err != nil || w.Code != 206 || w.Body.String() != "0123456789" || w.Header().Get("Content-Range") == "" {
		t.Errorf("range stream: %v %d %q", err, w.Code, w.Body.String())
	}
	if err := s.Media(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil), 1, "stream", "../etc"); err == nil {
		t.Error("bad id streamed")
	}
	if _, err := s.Playlists(ctx, 2); err != ErrNotConfigured {
		t.Errorf("user without account: %v", err)
	}
	// changing only the address keeps the password
	if err := s.ConnectNavidrome(ctx, 1, sub.URL, "mia", ""); err != nil {
		t.Errorf("keep password: %v", err)
	}
	s.ForgetUser(1)
	if s.Status(1).Navidrome.Connected {
		t.Error("forgotten user still connected")
	}
}

// fakeSpotify: accounts (authorize/token with PKCE) and the Web API.
type fakeSpotify struct {
	mu        sync.Mutex
	challenge string
	calls     []string
	premium   bool
	access    string
}

func (f *fakeSpotify) server(t *testing.T) *httptest.Server {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/api/token":
			r.ParseForm()
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				if r.Form.Get("code") != "good-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge || r.Form.Get("client_secret") != "" {
					w.WriteHeader(400)
					return
				}
			case "refresh_token":
				if r.Form.Get("refresh_token") != "R1" {
					w.WriteHeader(400)
					return
				}
			}
			f.access = "A" + r.Form.Get("grant_type")[:1]
			json.NewEncoder(w).Encode(map[string]any{"access_token": f.access, "refresh_token": "R1", "expires_in": 3600})
			return
		case r.Header.Get("Authorization") != "Bearer "+f.access:
			w.WriteHeader(401)
			return
		case r.URL.Path == "/v1/me":
			json.NewEncoder(w).Encode(map[string]any{"display_name": "Mia", "id": "mia1"})
		case r.URL.Path == "/v1/me/player" && r.Method == "GET":
			json.NewEncoder(w).Encode(map[string]any{"is_playing": true, "progress_ms": 1000, "device": map[string]any{"name": "Küche", "volume_percent": 40},
				"item": map[string]any{"name": "Song", "duration_ms": 200000, "artists": []any{map[string]any{"name": "A"}, map[string]any{"name": "B"}},
					"album": map[string]any{"name": "Alb", "images": []any{map[string]any{"url": "https://i.scdn.co/image/abc", "width": 300}}}}})
		default:
			f.calls = append(f.calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
			if !f.premium {
				w.WriteHeader(403)
				return
			}
			w.WriteHeader(204)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestSpotify(t *testing.T) {
	s := newService(t)
	f := &fakeSpotify{}
	sp := f.server(t)
	s.SpotifyAccounts, s.SpotifyAPI = sp.URL, sp.URL
	ctx := context.Background()
	if _, err := s.SpotifyLogin(1, "https://aspectra/cb"); err == nil {
		t.Error("login without client id")
	}
	if s.SetSpotifyClient(1, "not-an-id") == nil {
		t.Error("bad client id accepted")
	}
	if err := s.SetSpotifyClient(1, "0123456789ABCDEF0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	login, err := s.SpotifyLogin(1, "https://aspectra/cb")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(login)
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != "https://aspectra/cb" || !strings.Contains(q.Get("scope"), "user-modify-playback-state") {
		t.Errorf("authorize url %s", login)
	}
	f.challenge = q.Get("code_challenge")
	if err := s.SpotifyCallback(ctx, "wrong-state", "good-code"); err == nil {
		t.Error("unknown state accepted")
	}
	if err := s.SpotifyCallback(ctx, q.Get("state"), "good-code"); err != nil {
		t.Fatal(err)
	}
	if err := s.SpotifyCallback(ctx, q.Get("state"), "good-code"); err == nil {
		t.Error("state used twice")
	}
	if st := s.Status(1); !st.Spotify.Connected || st.Spotify.Name != "Mia" {
		t.Errorf("status %+v", st)
	}
	b, _ := json.Marshal(s.Status(1))
	if strings.Contains(string(b), "R1") || strings.Contains(string(b), "Aa") {
		t.Error("tokens in the status")
	}
	p, err := s.SpotifyState(ctx, 1)
	if err != nil || !p.Playing || p.Artist != "A, B" || p.Device != "Küche" || !strings.HasPrefix(p.Image, "/api/music/spotify/cover?u=") {
		t.Fatalf("state %+v %v", p, err)
	}
	// free account: Spotify refuses control
	if err := s.SpotifyControl(ctx, 1, "pause", ""); err == nil || !strings.Contains(err.Error(), "Premium") {
		t.Errorf("premium error: %v", err)
	}
	f.premium = true
	for _, c := range [][2]string{{"pause", ""}, {"next", ""}, {"volume", "55"}, {"shuffle", "1"}} {
		if err := s.SpotifyControl(ctx, 1, c[0], c[1]); err != nil {
			t.Errorf("%v: %v", c, err)
		}
	}
	for _, c := range [][2]string{{"volume", "150"}, {"shuffle", "x"}, {"delete", ""}, {"device", "../x"}} {
		if s.SpotifyControl(ctx, 1, c[0], c[1]) == nil {
			t.Errorf("%v accepted", c)
		}
	}
	if !strings.Contains(strings.Join(f.calls, " "), "PUT /v1/me/player/volume?volume_percent=55") {
		t.Errorf("calls %v", f.calls)
	}
	// expired access token is refreshed
	var a spotifyAccount
	s.load(1, "spotify", &a)
	a.Access = "old"
	a.Expires = a.Expires.AddDate(-1, 0, 0)
	s.save(1, "spotify", a)
	if _, err := s.SpotifyState(ctx, 1); err != nil {
		t.Errorf("after refresh: %v", err)
	}
	// covers only from Spotify's image host
	if s.Cover(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), "http://169.254.169.254/latest") == nil {
		t.Error("cover from another host")
	}
}
