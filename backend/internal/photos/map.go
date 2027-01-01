package photos

// The globe: where photos were taken, and the map under them.
//
// The browser only ever talks to this server. Map pieces come from two public
// sources that need no account, are fetched from here and kept on disk:
//
//	earth    satellite picture of the whole planet (NASA Blue Marble Next Generation, public domain);
//	         the first zoom levels are built in and work without the internet
//	streets  vector map down to single buildings (OpenFreeMap, data © OpenStreetMap)
//
// An administrator can switch the online part off ("photos.map.online").

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed earth/*.jpg
var earth embed.FS

const (
	earthURL   = "https://gibs.earthdata.nasa.gov/wmts/epsg3857/best/BlueMarble_NextGeneration/default/GoogleMapsCompatible_Level8/%d/%d/%d.jpeg"
	streetsURL = "https://tiles.openfreemap.org"

	EarthZoom   = 8
	StreetsZoom = 14

	mapKeep = 60 * 24 * time.Hour // older pieces are fetched anew
	mapMax  = 500 << 20           // bytes on disk
)

// MapTiles fetches and keeps the pieces of the map.
type MapTiles struct {
	Dir     string // cache folder ("" = keep nothing)
	Earth   string // address pattern z, y, x
	Streets string // base address
	Max     int64

	hc    http.Client
	sem   chan struct{}
	mu    sync.Mutex
	tiles string // current address pattern of the street tiles
	at    time.Time
	added int64
	prune sync.Mutex
}

func NewMapTiles(dir string) *MapTiles {
	return &MapTiles{Dir: dir, Earth: earthURL, Streets: streetsURL, Max: mapMax, hc: http.Client{Timeout: 20 * time.Second}, sem: make(chan struct{}, 12)}
}

// MapOnline: pieces that are not built in may be fetched from the internet.
func (s *Service) MapOnline() bool { return s.Store.Setting("photos.map.online", "1") == "1" }

func (s *Service) SetMapOnline(on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	return s.Store.SetSetting("photos.map.online", v)
}

var errMapGone = errors.New("not found")

func (m *MapTiles) get(ctx context.Context, u string) ([]byte, error) {
	select {
	case m.sem <- struct{}{}:
		defer func() { <-m.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "aspectraOS")
	resp, err := m.hc.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNoContent:
		return nil, nil
	case http.StatusNotFound:
		return nil, errMapGone
	default:
		return nil, fmt.Errorf("Kartendienst antwortet mit HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err == nil && len(b) > 8<<20 {
		err = errors.New("Kartenteil zu groß")
	}
	return b, err
}

// streetTiles is the address of the current street tiles; the data set, and
// with it the address, changes weekly.
func (m *MapTiles) streetTiles(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tiles != "" && time.Since(m.at) < 12*time.Hour {
		return m.tiles, nil
	}
	b, err := m.get(ctx, m.Streets+"/planet")
	var tj struct{ Tiles []string }
	if err == nil {
		err = json.Unmarshal(b, &tj)
	}
	// only ever from the same service, whatever the answer says
	if err == nil && (len(tj.Tiles) == 0 || !strings.HasPrefix(tj.Tiles[0], m.Streets+"/")) {
		err = errors.New("unerwartete Antwort des Kartendienstes")
	}
	if err != nil {
		if m.tiles != "" {
			return m.tiles, nil // yesterday's address is better than none
		}
		return "", err
	}
	m.tiles, m.at = tj.Tiles[0], time.Now()
	return m.tiles, nil
}

// cached answers from disk, or fetches and keeps. When the service cannot be
// reached an old piece is still a good one.
func (m *MapTiles) cached(name string, fetch func() ([]byte, error)) ([]byte, error) {
	p := filepath.Join(m.Dir, name)
	st, serr := os.Stat(p)
	if m.Dir != "" && serr == nil && time.Since(st.ModTime()) < mapKeep {
		if b, err := os.ReadFile(p); err == nil {
			return b, nil
		}
	}
	b, err := fetch()
	if errors.Is(err, errMapGone) {
		b, err = nil, nil
	}
	if err != nil {
		if m.Dir != "" && serr == nil {
			return os.ReadFile(p)
		}
		return nil, err
	}
	if m.Dir != "" && os.MkdirAll(filepath.Dir(p), 0o755) == nil {
		if f, err := os.CreateTemp(filepath.Dir(p), ".new-*"); err == nil {
			_, werr := f.Write(b)
			if cerr := f.Close(); werr != nil || cerr != nil || os.Rename(f.Name(), p) != nil {
				os.Remove(f.Name())
			} else {
				m.grown(int64(len(b)))
			}
		}
	}
	return b, nil
}

func (m *MapTiles) grown(n int64) {
	m.mu.Lock()
	m.added += n
	due := m.added > m.Max/10
	if due {
		m.added = 0
	}
	m.mu.Unlock()
	if due {
		go m.Prune()
	}
}

// Prune removes the oldest pieces when the cache is over its limit.
func (m *MapTiles) Prune() {
	m.prune.Lock()
	defer m.prune.Unlock()
	type file struct {
		p    string
		size int64
		at   time.Time
	}
	var all []file
	var sum int64
	filepath.WalkDir(m.Dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				all = append(all, file{p, i.Size(), i.ModTime()})
				sum += i.Size()
			}
		}
		return nil
	})
	if sum <= m.Max {
		return
	}
	slices.SortFunc(all, func(a, b file) int { return a.at.Compare(b.at) })
	for _, f := range all {
		if sum <= m.Max*8/10 {
			return
		}
		if os.Remove(f.p) == nil {
			sum -= f.size
		}
	}
}

// Tile serves one piece of the map: layer earth or streets.
func (s *Service) Tile(w http.ResponseWriter, r *http.Request, layer, zs, xs, ys string) {
	z, e1 := strconv.Atoi(zs)
	x, e2 := strconv.Atoi(xs)
	y, e3 := strconv.Atoi(ys)
	top := map[string]int{"earth": EarthZoom, "streets": StreetsZoom}
	limit, known := top[layer]
	if e1 != nil || e2 != nil || e3 != nil || !known || z < 0 || z > limit || x < 0 || y < 0 || x >= 1<<z || y >= 1<<z {
		http.NotFound(w, r)
		return
	}
	m := s.Map
	kind := "image/jpeg"
	var b []byte
	var err error
	if layer == "earth" {
		b, err = earth.ReadFile(fmt.Sprintf("earth/%d_%d_%d.jpg", z, x, y))
	} else {
		kind, err = "application/x-protobuf", fs.ErrNotExist
	}
	if err != nil {
		if !s.MapOnline() || m == nil {
			http.NotFound(w, r)
			return
		}
		dir := layer
		if layer == "earth" {
			dir = "earth2" // "earth" holds the picture of 0.14.0
		}
		b, err = m.cached(fmt.Sprintf("%s/%d/%d_%d", dir, z, x, y), func() ([]byte, error) {
			if layer == "earth" {
				return m.get(r.Context(), fmt.Sprintf(m.Earth, z, y, x))
			}
			t, err := m.streetTiles(r.Context())
			if err != nil {
				return nil, err
			}
			return m.get(r.Context(), strings.NewReplacer("{z}", zs, "{x}", xs, "{y}", ys).Replace(t))
		})
	}
	mapAnswer(w, b, err, kind)
}

var fontRe = regexp.MustCompile(`^Noto Sans (Regular|Bold|Italic)$`)
var rangeRe = regexp.MustCompile(`^\d{1,5}-\d{1,5}$`)

// Font serves the letters of the map's labels.
func (s *Service) Font(w http.ResponseWriter, r *http.Request, stack, rng string) {
	rng = strings.TrimSuffix(rng, ".pbf")
	if !fontRe.MatchString(stack) || !rangeRe.MatchString(rng) || !s.MapOnline() || s.Map == nil {
		http.NotFound(w, r)
		return
	}
	b, err := s.Map.cached("font/"+stack+"/"+rng, func() ([]byte, error) {
		return s.Map.get(r.Context(), s.Map.Streets+"/fonts/"+url.PathEscape(stack)+"/"+rng+".pbf")
	})
	mapAnswer(w, b, err, "application/x-protobuf")
}

func mapAnswer(w http.ResponseWriter, b []byte, err error, kind string) {
	if err != nil {
		http.Error(w, "Karte nicht erreichbar", http.StatusBadGateway)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=604800")
	if len(b) == 0 { // nothing here (open sea)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(b)
}

// MapPhoto is one photo on the globe.
type MapPhoto struct {
	ID      string  `json:"id"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	City    string  `json:"city,omitempty"`
	Country string  `json:"country,omitempty"`
}

// ErrMapRight: the API key was made without the right to read the map.
var ErrMapRight = errors.New("Der API-Schlüssel darf die Karte nicht lesen. Lege in Immich einen Schlüssel mit der Berechtigung „map.read“ (oder allen) an und trage ihn hier ein.")

// Markers lists where the photos were taken.
func (s *Service) Markers(ctx context.Context) ([]MapPhoto, error) {
	var raw []struct {
		ID            string
		Lat, Lon      float64
		City, Country *string
	}
	if err := s.getJSON(ctx, s.config(ctx), "/api/map/markers?isArchived=false", &raw); err != nil {
		if strings.HasSuffix(err.Error(), "HTTP 403") {
			return nil, ErrMapRight
		}
		return nil, err
	}
	out := make([]MapPhoto, 0, len(raw))
	for _, p := range raw {
		// 0/0 is what cameras without a fix write
		if !ValidID(p.ID) || (p.Lat == 0 && p.Lon == 0) || p.Lat < -90 || p.Lat > 90 || p.Lon < -180 || p.Lon > 180 {
			continue
		}
		o := MapPhoto{ID: p.ID, Lat: p.Lat, Lon: p.Lon}
		if p.City != nil {
			o.City = *p.City
		}
		if p.Country != nil {
			o.Country = *p.Country
		}
		out = append(out, o)
	}
	return out, nil
}
