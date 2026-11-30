package music

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Spotify: every user registers their own app in the Spotify developer
// dashboard (client id, redirect URI shown in aspectraOS) and signs in once
// (Authorization Code with PKCE – no client secret). aspectrad keeps the
// tokens and controls playback on the user's Spotify devices (Premium needed).

type spotifyAccount struct {
	ClientID string    `json:"clientId"`
	Refresh  string    `json:"refresh,omitempty"`
	Access   string    `json:"access,omitempty"`
	Expires  time.Time `json:"expires,omitempty"`
	Name     string    `json:"name,omitempty"`
}

type pendingLogin struct {
	uid      int64
	verifier string
	redirect string
	until    time.Time
}

type spotifyState struct {
	mu      sync.Mutex
	pending map[string]pendingLogin
}

func newSpotifyState() *spotifyState { return &spotifyState{pending: map[string]pendingLogin{}} }

var (
	ErrSpotifyNotConnected = errors.New("spotify-not-connected")
	clientIDRe             = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

const spotifyScopes = "user-read-playback-state user-modify-playback-state user-read-currently-playing"

func randString(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// SetSpotifyClient stores the client id of the user's Spotify app (sign-out of the old one).
func (s *Service) SetSpotifyClient(uid int64, clientID string) error {
	clientID = strings.ToLower(strings.TrimSpace(clientID))
	if !clientIDRe.MatchString(clientID) {
		return errors.New("Die Client-ID besteht aus 32 Zeichen (0–9, a–f) – zu finden im Spotify Developer Dashboard unter deiner App")
	}
	return s.save(uid, "spotify", spotifyAccount{ClientID: clientID})
}

func (s *Service) DisconnectSpotify(uid int64) error { return s.save(uid, "spotify", nil) }

// SpotifyLogin returns the address to send the browser to; redirect is the callback URL of this server.
func (s *Service) SpotifyLogin(uid int64, redirect string) (string, error) {
	var a spotifyAccount
	if !s.load(uid, "spotify", &a) || a.ClientID == "" {
		return "", errors.New("Zuerst die Client-ID deiner Spotify-App eintragen")
	}
	verifier := randString(48)
	sum := sha256.Sum256([]byte(verifier))
	state := randString(24)
	s.spotify.mu.Lock()
	for k, p := range s.spotify.pending {
		if time.Now().After(p.until) {
			delete(s.spotify.pending, k)
		}
	}
	s.spotify.pending[state] = pendingLogin{uid: uid, verifier: verifier, redirect: redirect, until: time.Now().Add(10 * time.Minute)}
	s.spotify.mu.Unlock()
	q := url.Values{"client_id": {a.ClientID}, "response_type": {"code"}, "redirect_uri": {redirect}, "scope": {spotifyScopes},
		"state": {state}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}}
	return s.SpotifyAccounts + "/authorize?" + q.Encode(), nil
}

// SpotifyCallback finishes the sign-in. The state identifies the user, so the
// session cookie (SameSite=Strict, not sent on this redirect) is not needed.
func (s *Service) SpotifyCallback(ctx context.Context, state, code string) error {
	s.spotify.mu.Lock()
	p, ok := s.spotify.pending[state]
	delete(s.spotify.pending, state)
	s.spotify.mu.Unlock()
	if !ok || time.Now().After(p.until) || code == "" || len(code) > 2048 {
		return errors.New("Anmeldung bei Spotify abgelaufen – bitte erneut versuchen")
	}
	var a spotifyAccount
	if !s.load(p.uid, "spotify", &a) || a.ClientID == "" {
		return errors.New("Spotify ist nicht eingerichtet")
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {p.redirect}, "client_id": {a.ClientID}, "code_verifier": {p.verifier}}
	if err := s.token(ctx, &a, form); err != nil {
		return err
	}
	var me struct {
		DisplayName string `json:"display_name"`
		ID          string `json:"id"`
	}
	if s.api(ctx, &a, "GET", "/v1/me", nil, &me) == nil {
		a.Name = me.DisplayName
		if a.Name == "" {
			a.Name = me.ID
		}
	}
	return s.save(p.uid, "spotify", a)
}

func (s *Service) token(ctx context.Context, a *spotifyAccount, form url.Values) error {
	req, _ := http.NewRequestWithContext(ctx, "POST", s.SpotifyAccounts+"/api/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return errors.New("Spotify nicht erreichbar")
	}
	defer resp.Body.Close()
	var t struct {
		Access    string `json:"access_token"`
		Refresh   string `json:"refresh_token"`
		ExpiresIn int    `json:"expires_in"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&t) != nil || t.Access == "" {
		return errors.New("Spotify hat die Anmeldung abgelehnt")
	}
	a.Access, a.Expires = t.Access, time.Now().Add(time.Duration(t.ExpiresIn-60)*time.Second)
	if t.Refresh != "" {
		a.Refresh = t.Refresh
	}
	return nil
}

// api calls the Spotify Web API for an account, refreshing the token when needed.
func (s *Service) api(ctx context.Context, a *spotifyAccount, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	req, _ := http.NewRequestWithContext(ctx, method, s.SpotifyAPI+path, rd)
	req.Header.Set("Authorization", "Bearer "+a.Access)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return errors.New("Spotify nicht erreichbar")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 204:
		return nil
	case resp.StatusCode == 401:
		return ErrSpotifyNotConnected
	case resp.StatusCode == 403:
		return errors.New("Spotify erlaubt das nur mit Premium")
	case resp.StatusCode == 404:
		return errors.New("Kein aktives Spotify-Gerät – Spotify auf einem Gerät öffnen oder unten eins wählen")
	case resp.StatusCode >= 300:
		return fmt.Errorf("Spotify meldet Fehler %d", resp.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
	}
	return nil
}

// account loads a user's signed-in account with a fresh access token.
func (s *Service) account(ctx context.Context, uid int64) (*spotifyAccount, error) {
	var a spotifyAccount
	if !s.load(uid, "spotify", &a) || a.Refresh == "" {
		return nil, ErrSpotifyNotConnected
	}
	if a.Access == "" || time.Now().After(a.Expires) {
		if err := s.token(ctx, &a, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {a.Refresh}, "client_id": {a.ClientID}}); err != nil {
			return nil, ErrSpotifyNotConnected
		}
		s.save(uid, "spotify", a)
	}
	return &a, nil
}

type PlayerState struct {
	Playing  bool   `json:"playing"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Album    string `json:"album"`
	Image    string `json:"image,omitempty"` // proxied through aspectrad
	Progress int    `json:"progress"`        // ms
	Duration int    `json:"duration"`
	Device   string `json:"device,omitempty"`
	Volume   *int   `json:"volume,omitempty"`
	Shuffle  bool   `json:"shuffle"`
}

func (s *Service) SpotifyState(ctx context.Context, uid int64) (*PlayerState, error) {
	a, err := s.account(ctx, uid)
	if err != nil {
		return nil, err
	}
	var p struct {
		IsPlaying  bool `json:"is_playing"`
		ProgressMs int  `json:"progress_ms"`
		Shuffle    bool `json:"shuffle_state"`
		Device     struct {
			Name   string `json:"name"`
			Volume *int   `json:"volume_percent"`
		} `json:"device"`
		Item *struct {
			Name       string `json:"name"`
			DurationMs int    `json:"duration_ms"`
			Artists    []struct {
				Name string `json:"name"`
			} `json:"artists"`
			Album struct {
				Name   string `json:"name"`
				Images []struct {
					URL   string `json:"url"`
					Width int    `json:"width"`
				} `json:"images"`
			} `json:"album"`
		} `json:"item"`
	}
	if err := s.api(ctx, a, "GET", "/v1/me/player", nil, &p); err != nil {
		return nil, err
	}
	st := &PlayerState{Playing: p.IsPlaying, Progress: p.ProgressMs, Shuffle: p.Shuffle, Device: p.Device.Name, Volume: p.Device.Volume}
	if p.Item != nil {
		st.Title, st.Duration, st.Album = p.Item.Name, p.Item.DurationMs, p.Item.Album.Name
		names := []string{}
		for _, ar := range p.Item.Artists {
			names = append(names, ar.Name)
		}
		st.Artist = strings.Join(names, ", ")
		if imgs := p.Item.Album.Images; len(imgs) > 0 {
			best := imgs[0]
			for _, im := range imgs {
				if im.Width >= 200 && im.Width < best.Width {
					best = im
				}
			}
			if strings.HasPrefix(best.URL, "https://i.scdn.co/image/") {
				st.Image = "/api/music/spotify/cover?u=" + url.QueryEscape(best.URL)
			}
		}
	}
	return st, nil
}

// SpotifyControl: play, pause, next, previous, volume (0–100), shuffle (0/1), device (transfer).
func (s *Service) SpotifyControl(ctx context.Context, uid int64, action, value string) error {
	a, err := s.account(ctx, uid)
	if err != nil {
		return err
	}
	switch action {
	case "play":
		return s.api(ctx, a, "PUT", "/v1/me/player/play", nil, nil)
	case "pause":
		return s.api(ctx, a, "PUT", "/v1/me/player/pause", nil, nil)
	case "next":
		return s.api(ctx, a, "POST", "/v1/me/player/next", nil, nil)
	case "previous":
		return s.api(ctx, a, "POST", "/v1/me/player/previous", nil, nil)
	case "volume":
		var v int
		if _, err := fmt.Sscanf(value, "%d", &v); err != nil || v < 0 || v > 100 {
			return errors.New("Lautstärke 0–100")
		}
		return s.api(ctx, a, "PUT", fmt.Sprintf("/v1/me/player/volume?volume_percent=%d", v), nil, nil)
	case "shuffle":
		if value != "0" && value != "1" {
			return errors.New("ungültig")
		}
		return s.api(ctx, a, "PUT", "/v1/me/player/shuffle?state="+map[string]string{"0": "false", "1": "true"}[value], nil, nil)
	case "device":
		if !regexp.MustCompile(`^[A-Za-z0-9]{8,64}$`).MatchString(value) {
			return errors.New("ungültiges Gerät")
		}
		return s.api(ctx, a, "PUT", "/v1/me/player", map[string]any{"device_ids": []string{value}, "play": true}, nil)
	}
	return errors.New("unbekannter Befehl")
}

type Device struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Active bool   `json:"active"`
}

func (s *Service) SpotifyDevices(ctx context.Context, uid int64) ([]Device, error) {
	a, err := s.account(ctx, uid)
	if err != nil {
		return nil, err
	}
	var r struct {
		Devices []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Type     string `json:"type"`
			IsActive bool   `json:"is_active"`
		} `json:"devices"`
	}
	if err := s.api(ctx, a, "GET", "/v1/me/player/devices", nil, &r); err != nil {
		return nil, err
	}
	out := []Device{}
	for _, d := range r.Devices {
		out = append(out, Device{d.ID, d.Name, d.Type, d.IsActive})
	}
	return out, nil
}

// Cover forwards an album picture from Spotify's image host only.
func (s *Service) Cover(w http.ResponseWriter, r *http.Request, u string) error {
	if !strings.HasPrefix(u, "https://i.scdn.co/image/") || len(u) > 200 || strings.ContainsAny(u, "?#") {
		return errors.New("ungültiges Bild")
	}
	req, _ := http.NewRequestWithContext(r.Context(), "GET", u, nil)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return errors.New("Bild nicht erreichbar")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		return errors.New("Bild nicht erreichbar")
	}
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	io.Copy(w, io.LimitReader(resp.Body, 4<<20))
	return nil
}

type Status struct {
	Navidrome struct {
		Connected bool   `json:"connected"`
		URL       string `json:"url,omitempty"`
		User      string `json:"user,omitempty"`
	} `json:"navidrome"`
	Spotify struct {
		ClientID  string `json:"clientId,omitempty"`
		Connected bool   `json:"connected"`
		Name      string `json:"name,omitempty"`
	} `json:"spotify"`
}

func (s *Service) Status(uid int64) Status {
	var st Status
	if n, err := s.nav(uid); err == nil {
		st.Navidrome.Connected, st.Navidrome.URL, st.Navidrome.User = true, n.URL, n.User
	}
	var a spotifyAccount
	if s.load(uid, "spotify", &a) {
		st.Spotify.ClientID, st.Spotify.Connected, st.Spotify.Name = a.ClientID, a.Refresh != "", a.Name
	}
	return st
}
