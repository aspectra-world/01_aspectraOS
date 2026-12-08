// Package history keeps the server's resource usage over time: one averaged
// row per minute for the host (30 days) and per running container (7 days),
// read back in buckets for the charts.
package history

import (
	"context"
	"database/sql"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/system"
)

const (
	hostKeep      = 31 * 24 * time.Hour
	containerKeep = 8 * 24 * time.Hour
)

// ContainerSample is one container's usage at one moment.
type ContainerSample struct {
	Name string
	CPU  float64 // percent of one core × cores, as docker stats
	Mem  float64 // bytes
}

type Recorder struct {
	DB         *sql.DB
	Containers func(ctx context.Context) []ContainerSample // nil: no container history
	Log        *slog.Logger
	Now        func() time.Time
	mu         sync.Mutex
	acc        acc
	minute     int64
}

type acc struct {
	n                                      int
	cpu, mem, memTotal, disk, temp, rx, tx float64
}

// Add takes one sample from the system sampler (every few seconds).
func (r *Recorder) Add(s system.Stats) {
	now := r.now()
	m := now.Unix() / 60
	r.mu.Lock()
	if r.minute != 0 && m != r.minute && r.acc.n > 0 {
		a, ts := r.acc, r.minute*60
		r.acc = acc{}
		r.mu.Unlock()
		r.flush(ts, a)
		r.mu.Lock()
	}
	r.minute = m
	a := &r.acc
	a.n++
	a.cpu += s.CPU
	a.mem += float64(s.MemUsed)
	a.memTotal = float64(s.MemTotal)
	a.disk = float64(s.DiskUsed)
	a.temp += s.TempC
	a.rx += float64(s.NetRx)
	a.tx += float64(s.NetTx)
	r.mu.Unlock()
}

func (r *Recorder) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Recorder) flush(ts int64, a acc) {
	n := float64(a.n)
	r.DB.Exec(`INSERT OR REPLACE INTO metrics(ts,cpu,mem,mem_total,disk,temp,rx,tx) VALUES(?,?,?,?,?,?,?,?)`,
		ts, a.cpu/n, a.mem/n, a.memTotal, a.disk, a.temp/n, a.rx/n, a.tx/n)
}

// SampleContainers stores one row per running container (called once a minute).
func (r *Recorder) SampleContainers(ctx context.Context) {
	if r.Containers == nil {
		return
	}
	ts := r.now().Unix() / 60 * 60
	for _, c := range r.Containers(ctx) {
		r.DB.Exec(`INSERT OR REPLACE INTO container_metrics(ts,name,cpu,mem) VALUES(?,?,?,?)`, ts, c.Name, c.CPU, c.Mem)
	}
}

func (r *Recorder) prune() {
	now := r.now()
	r.DB.Exec(`DELETE FROM metrics WHERE ts < ?`, now.Add(-hostKeep).Unix())
	r.DB.Exec(`DELETE FROM container_metrics WHERE ts < ?`, now.Add(-containerKeep).Unix())
}

// Start samples containers every minute and prunes old rows every hour.
func (r *Recorder) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		n := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				cctx, cancel := context.WithTimeout(ctx, 50*time.Second)
				r.SampleContainers(cctx)
				cancel()
				if n%60 == 0 {
					r.prune()
				}
				n++
			}
		}
	}()
}

// Range: how far back and how wide one bucket is.
func Range(name string) (time.Duration, int64, bool) {
	switch name {
	case "1h":
		return time.Hour, 60, true
	case "24h":
		return 24 * time.Hour, 5 * 60, true
	case "7d":
		return 7 * 24 * time.Hour, 30 * 60, true
	case "30d":
		return 30 * 24 * time.Hour, 2 * 3600, true
	}
	return 0, 0, false
}

type Point struct {
	TS       int64   `json:"ts"`
	CPU      float64 `json:"cpu"`
	Mem      float64 `json:"mem"`
	MemTotal float64 `json:"memTotal"`
	Disk     float64 `json:"disk"`
	Temp     float64 `json:"temp"`
	Rx       float64 `json:"rx"`
	Tx       float64 `json:"tx"`
}

// Host returns bucket averages (CPU, memory, temperature, network) and the
// last disk value of each bucket.
func (r *Recorder) Host(rng string) ([]Point, error) {
	span, step, ok := Range(rng)
	if !ok {
		return nil, sql.ErrNoRows
	}
	from := r.now().Add(-span).Unix()
	rows, err := r.DB.Query(`SELECT (ts/?)*?, AVG(cpu), AVG(mem), MAX(mem_total), MAX(disk), AVG(temp), AVG(rx), AVG(tx)
		FROM metrics WHERE ts >= ? GROUP BY ts/? ORDER BY 1`, step, step, from, step)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		rows.Scan(&p.TS, &p.CPU, &p.Mem, &p.MemTotal, &p.Disk, &p.Temp, &p.Rx, &p.Tx)
		out = append(out, p)
	}
	return out, nil
}

type Series struct {
	Name   string    `json:"name"`
	AvgCPU float64   `json:"avgCpu"`
	AvgMem float64   `json:"avgMem"`
	TS     []int64   `json:"ts"`
	CPU    []float64 `json:"cpu"`
	Mem    []float64 `json:"mem"`
}

// Containers returns the busiest containers (by average CPU) with their series.
func (r *Recorder) ContainerSeries(rng string, top int) ([]Series, error) {
	span, step, ok := Range(rng)
	if !ok || span > containerKeep {
		span, step = 7*24*time.Hour, 30*60
	}
	from := r.now().Add(-span).Unix()
	rows, err := r.DB.Query(`SELECT name, (ts/?)*?, AVG(cpu), AVG(mem) FROM container_metrics WHERE ts >= ? GROUP BY name, ts/? ORDER BY name, 2`, step, step, from, step)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	by := map[string]*Series{}
	for rows.Next() {
		var name string
		var ts int64
		var cpu, mem float64
		rows.Scan(&name, &ts, &cpu, &mem)
		s := by[name]
		if s == nil {
			s = &Series{Name: name}
			by[name] = s
		}
		s.TS, s.CPU, s.Mem = append(s.TS, ts), append(s.CPU, cpu), append(s.Mem, mem)
		s.AvgCPU += cpu
		s.AvgMem += mem
	}
	out := []Series{}
	for _, s := range by {
		n := float64(len(s.TS))
		s.AvgCPU, s.AvgMem = s.AvgCPU/n, s.AvgMem/n
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AvgCPU > out[j].AvgCPU })
	if len(out) > top {
		out = out[:top]
	}
	return out, nil
}

// DockerContainers samples the running containers of the local engine.
func DockerContainers(dc *docker.Client) func(ctx context.Context) []ContainerSample {
	return func(ctx context.Context) []ContainerSample {
		cs, err := dc.Containers(ctx)
		if err != nil {
			return nil
		}
		var out []ContainerSample
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 4)
		for _, c := range cs {
			if c.State != "running" || len(c.Names) == 0 {
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(c docker.ContainerSummary) {
				defer wg.Done()
				defer func() { <-sem }()
				st, err := dc.Stats(ctx, c.ID)
				if err != nil {
					return
				}
				mu.Lock()
				out = append(out, ContainerSample{Name: strings.TrimPrefix(c.Names[0], "/"), CPU: st.CPUPercent, Mem: float64(st.MemUsage)})
				mu.Unlock()
			}(c)
		}
		wg.Wait()
		return out
	}
}
