package history

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/store"
	"aspectra.local/aspectrad/internal/system"
)

func TestRecorder(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.DB.Close()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	r := &Recorder{DB: st.DB, Now: func() time.Time { return now },
		Containers: func(context.Context) []ContainerSample {
			return []ContainerSample{{Name: "immich", CPU: 40, Mem: 2e9}, {Name: "nextcloud", CPU: 5, Mem: 5e8}}
		}}
	// two hours, a sample every 30 s; CPU 10 % in the first hour, 30 % in the second
	for i := 0; i < 240; i++ {
		cpu := 10.0
		if i >= 120 {
			cpu = 30
		}
		r.Add(system.Stats{CPU: cpu, MemUsed: 4e9, MemTotal: 16e9, DiskUsed: 1e11, TempC: 45, NetRx: 1000})
		if i%2 == 0 {
			r.SampleContainers(context.Background())
		}
		now = now.Add(30 * time.Second)
	}
	r.Add(system.Stats{}) // closes the last minute
	pts, err := r.Host("24h")
	if err != nil || len(pts) != 24 {
		t.Fatalf("24h: %v %d points", err, len(pts))
	}
	if pts[0].CPU != 10 || pts[23].CPU != 30 || pts[0].MemTotal != 16e9 || pts[0].Temp != 45 {
		t.Errorf("points %+v … %+v", pts[0], pts[23])
	}
	if p, _ := r.Host("1h"); len(p) != 60 {
		t.Errorf("1h: %d", len(p))
	}
	if _, err := r.Host("1y"); err == nil {
		t.Error("unknown range")
	}
	cs, err := r.ContainerSeries("24h", 1)
	if err != nil || len(cs) != 1 || cs[0].Name != "immich" || cs[0].AvgCPU != 40 {
		t.Errorf("containers %v %+v", err, cs)
	}
	// old rows go
	now = now.Add(40 * 24 * time.Hour)
	r.prune()
	var n int
	st.DB.QueryRow(`SELECT COUNT(*) FROM metrics`).Scan(&n)
	if n != 0 {
		t.Errorf("%d old rows", n)
	}
}
