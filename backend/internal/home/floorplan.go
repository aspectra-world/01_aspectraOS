package home

// The 3D floor plan of aspectra Home: rooms, furniture and where the devices
// are. Sizes in meters; the browser draws it with three.js.

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

const FloorplanMax = 512 << 10

type FPRoom struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Level int     `json:"level"`
	X     float64 `json:"x"`
	Z     float64 `json:"z"`
	W     float64 `json:"w"`
	D     float64 `json:"d"`
	Floor string  `json:"floor"` // wood | tiles | carpet | concrete | stone
	Color string  `json:"color"` // wall colour
	Area  string  `json:"area"`  // Home Assistant area (devices of the room)
}

type FPItem struct {
	ID    string  `json:"id"`
	Kind  string  `json:"kind"`
	Level int     `json:"level"`
	X     float64 `json:"x"`
	Z     float64 `json:"z"`
	Rot   float64 `json:"rot"` // degrees
	W     float64 `json:"w"`
	D     float64 `json:"d"`
	H     float64 `json:"h"`
	Color string  `json:"color"`
}

type FPDevice struct {
	Entity string  `json:"entity"`
	Level  int     `json:"level"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"` // height
	Z      float64 `json:"z"`
}

type Floorplan struct {
	Levels     []string   `json:"levels"` // e.g. Erdgeschoss, Obergeschoss
	WallHeight float64    `json:"wallHeight"`
	Rooms      []FPRoom   `json:"rooms"`
	Items      []FPItem   `json:"items"`
	Devices    []FPDevice `json:"devices"`
	Updated    int64      `json:"updated"`
}

// FurnitureKinds the editor offers.
var FurnitureKinds = []string{"sofa", "armchair", "bed", "bed-single", "table", "dining", "chair", "desk", "office-chair", "wardrobe", "shelf",
	"sideboard", "tv", "tv-board", "kitchen", "fridge", "stove", "sink", "bath", "shower", "toilet", "washer", "plant", "lamp-floor",
	"rug", "door", "window", "stairs", "piano", "fireplace", "car", "bike", "box", "cylinder"}

var (
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	fpIDRe  = regexp.MustCompile(`^[a-z0-9]{1,16}$`)
	entRe   = regexp.MustCompile(`^[a-z_]+\.[a-z0-9_]{1,200}$`)
)

func LoadFloorplan(st *store.Store) Floorplan {
	fp := Floorplan{}
	json.Unmarshal([]byte(st.Setting("home.floorplan", "{}")), &fp)
	if len(fp.Levels) == 0 {
		fp.Levels = []string{"Erdgeschoss"}
	}
	if fp.WallHeight == 0 {
		fp.WallHeight = 2.5
	}
	if fp.Rooms == nil {
		fp.Rooms = []FPRoom{}
	}
	if fp.Items == nil {
		fp.Items = []FPItem{}
	}
	if fp.Devices == nil {
		fp.Devices = []FPDevice{}
	}
	return fp
}

func finite(v ...float64) bool {
	for _, x := range v {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
	}
	return true
}

func round(x float64) float64 { return math.Round(x*1000) / 1000 }

func SaveFloorplan(st *store.Store, fp Floorplan, size int) (Floorplan, error) {
	if size > FloorplanMax {
		return fp, errors.New("Der Grundriss ist zu groß")
	}
	if len(fp.Levels) == 0 || len(fp.Levels) > 6 {
		return fp, errors.New("1–6 Stockwerke")
	}
	for i, l := range fp.Levels {
		l = strings.TrimSpace(l)
		if l == "" || len([]rune(l)) > 30 {
			return fp, errors.New("Name eines Stockwerks: 1–30 Zeichen")
		}
		fp.Levels[i] = l
	}
	if fp.WallHeight < 2 || fp.WallHeight > 5 || !finite(fp.WallHeight) {
		fp.WallHeight = 2.5
	}
	if len(fp.Rooms) > 80 || len(fp.Items) > 600 || len(fp.Devices) > 300 {
		return fp, errors.New("Zu viele Räume, Möbel oder Geräte")
	}
	levelOK := func(l int) bool { return l >= 0 && l < len(fp.Levels) }
	pos := func(v ...float64) bool {
		for _, x := range v {
			if !finite(x) || x < -200 || x > 200 {
				return false
			}
		}
		return true
	}
	ids := map[string]bool{}
	for i := range fp.Rooms {
		r := &fp.Rooms[i]
		r.Name = strings.TrimSpace(r.Name)
		if !fpIDRe.MatchString(r.ID) || ids[r.ID] || len([]rune(r.Name)) > 40 || !levelOK(r.Level) || !pos(r.X, r.Z) || !finite(r.W, r.D) || r.W < 0.5 || r.D < 0.5 || r.W > 60 || r.D > 60 {
			return fp, errors.New("Ungültiger Raum " + r.Name)
		}
		ids[r.ID] = true
		if !slices.Contains([]string{"wood", "tiles", "carpet", "concrete", "stone"}, r.Floor) {
			r.Floor = "wood"
		}
		if !colorRe.MatchString(r.Color) {
			r.Color = "#e8e4dc"
		}
		if r.Area != "" && len(r.Area) > 64 {
			r.Area = ""
		}
		r.X, r.Z, r.W, r.D = round(r.X), round(r.Z), round(r.W), round(r.D)
	}
	for i := range fp.Items {
		it := &fp.Items[i]
		if !fpIDRe.MatchString(it.ID) || ids[it.ID] || !slices.Contains(FurnitureKinds, it.Kind) || !levelOK(it.Level) || !pos(it.X, it.Z) ||
			!finite(it.W, it.D, it.H, it.Rot) || it.W < 0.05 || it.D < 0.02 || it.H < 0.01 || it.W > 20 || it.D > 20 || it.H > 6 {
			return fp, errors.New("Ungültiges Möbelstück")
		}
		ids[it.ID] = true
		if !colorRe.MatchString(it.Color) {
			it.Color = "#8a8f98"
		}
		it.Rot = math.Mod(it.Rot, 360)
		it.X, it.Z, it.W, it.D, it.H = round(it.X), round(it.Z), round(it.W), round(it.D), round(it.H)
	}
	seen := map[string]bool{}
	for _, d := range fp.Devices {
		if !entRe.MatchString(d.Entity) || seen[d.Entity] || !levelOK(d.Level) || !pos(d.X, d.Z) || !finite(d.Y) || d.Y < 0 || d.Y > 6 {
			return fp, errors.New("Ungültiges Gerät im Grundriss")
		}
		seen[d.Entity] = true
	}
	fp.Updated = time.Now().Unix()
	b, _ := json.Marshal(fp)
	return fp, st.SetSetting("home.floorplan", string(b))
}
