package home

import (
	"math"
	"path/filepath"
	"testing"

	"aspectra.local/aspectrad/internal/store"
)

func TestFloorplan(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	fp := LoadFloorplan(st)
	if len(fp.Levels) != 1 || fp.WallHeight != 2.5 {
		t.Fatalf("%+v", fp)
	}
	fp.Rooms = []FPRoom{{ID: "r1", Name: "Wohnzimmer", X: 0, Z: 0, W: 5, D: 4, Floor: "lava"}}
	fp.Items = []FPItem{{ID: "i1", Kind: "sofa", X: 1, Z: 1, W: 2.2, D: 0.9, H: 0.8, Rot: 450}}
	fp.Devices = []FPDevice{{Entity: "light.wohnzimmer", X: 2, Y: 2.4, Z: 2}}
	out, err := SaveFloorplan(st, fp, 100)
	if err != nil {
		t.Fatal(err)
	}
	if out.Rooms[0].Floor != "wood" || out.Items[0].Rot != 90 || out.Items[0].Color == "" {
		t.Fatalf("%+v", out)
	}
	if got := LoadFloorplan(st); len(got.Items) != 1 || got.Devices[0].Entity != "light.wohnzimmer" {
		t.Fatalf("%+v", got)
	}
	bad := []func(f *Floorplan){
		func(f *Floorplan) { f.Items[0].Kind = "spaceship" },
		func(f *Floorplan) { f.Items[0].X = math.NaN() },
		func(f *Floorplan) { f.Rooms[0].W = 0.1 },
		func(f *Floorplan) { f.Items[0].ID = "r1" },
		func(f *Floorplan) { f.Devices[0].Entity = "light.x; drop" },
		func(f *Floorplan) { f.Devices[0].Level = 3 },
		func(f *Floorplan) { f.Levels = nil },
	}
	for i, mod := range bad {
		f := LoadFloorplan(st)
		mod(&f)
		if _, err := SaveFloorplan(st, f, 100); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	if _, err := SaveFloorplan(st, LoadFloorplan(st), FloorplanMax+1); err == nil {
		t.Error("too large accepted")
	}
}
