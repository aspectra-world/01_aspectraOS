// Package system reads host metrics from /proc and /sys and performs a small,
// allow-listed set of privileged system operations.
package system

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Stats struct {
	TS        int64      `json:"ts"`
	CPU       float64    `json:"cpu"` // percent, all cores
	Load      [3]float64 `json:"load"`
	MemTotal  uint64     `json:"memTotal"`
	MemUsed   uint64     `json:"memUsed"`
	DiskTotal uint64     `json:"diskTotal"`
	DiskUsed  uint64     `json:"diskUsed"`
	NetRx     uint64     `json:"netRx"` // bytes/s
	NetTx     uint64     `json:"netTx"`
	TempC     float64    `json:"tempC"`  // 0 if unknown
	Uptime    int64      `json:"uptime"` // seconds
}

type Sampler struct {
	dataDir             string
	mu                  sync.RWMutex
	last                Stats
	prevIdle, prevTotal uint64
	prevRx, prevTx      uint64
	prevAt              time.Time
}

func NewSampler(dataDir string) *Sampler {
	s := &Sampler{dataDir: dataDir}
	s.sample()
	return s
}

func (s *Sampler) Run(interval time.Duration, onSample func(Stats)) {
	t := time.NewTicker(interval)
	for range t.C {
		onSample(s.sample())
	}
}

func (s *Sampler) Last() Stats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.last
}

func (s *Sampler) sample() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	st := Stats{TS: now.Unix()}

	if idle, total, ok := readCPU(); ok {
		if s.prevTotal > 0 && total > s.prevTotal {
			dt, di := float64(total-s.prevTotal), float64(idle-s.prevIdle)
			st.CPU = round1(100 * (dt - di) / dt)
		}
		s.prevIdle, s.prevTotal = idle, total
	}
	st.Load = readLoad()
	st.MemTotal, st.MemUsed = readMem()
	var fs syscall.Statfs_t
	if syscall.Statfs(s.dataDir, &fs) == nil {
		st.DiskTotal = fs.Blocks * uint64(fs.Bsize)
		st.DiskUsed = (fs.Blocks - fs.Bfree) * uint64(fs.Bsize)
	}
	rx, tx := readNet()
	if !s.prevAt.IsZero() && rx >= s.prevRx && tx >= s.prevTx {
		sec := now.Sub(s.prevAt).Seconds()
		if sec > 0 {
			st.NetRx = uint64(float64(rx-s.prevRx) / sec)
			st.NetTx = uint64(float64(tx-s.prevTx) / sec)
		}
	}
	s.prevRx, s.prevTx, s.prevAt = rx, tx, now
	st.TempC = readTemp()
	st.Uptime = readUptime()
	s.last = st
	return st
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }

func readCPU() (idle, total uint64, ok bool) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return
	}
	for i, v := range fields[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		if i >= 8 { // guest/guest_nice are already counted in user/nice
			break
		}
		total += n
		if i == 3 || i == 4 { // idle + iowait
			idle += n
		}
	}
	return idle, total, true
}

func readLoad() (l [3]float64) {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return
	}
	f := strings.Fields(string(b))
	for i := 0; i < 3 && i < len(f); i++ {
		l[i], _ = strconv.ParseFloat(f[i], 64)
	}
	return
}

func readMem() (total, used uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return
	}
	defer f.Close()
	var avail uint64
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fs := strings.Fields(sc.Text())
		if len(fs) < 2 {
			continue
		}
		v, _ := strconv.ParseUint(fs[1], 10, 64)
		switch fs[0] {
		case "MemTotal:":
			total = v * 1024
		case "MemAvailable:":
			avail = v * 1024
		}
	}
	if total > avail {
		used = total - avail
	}
	return
}

// HostNetwork: whether this process sees the host's network interfaces (and
// not only a container's eth0) – Docker's bridges exist only on the host.
func HostNetwork() bool {
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		name, _, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if ok && (strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "br-") || strings.HasPrefix(name, "veth")) {
			return true
		}
	}
	return false
}

func physicalIface(name string) bool {
	for _, p := range []string{"lo", "docker", "veth", "br-", "virbr", "tun", "tap", "wg"} {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	return true
}

func readNet() (rx, tx uint64) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		i := strings.Index(line, ":")
		if i < 0 {
			continue
		}
		name := strings.TrimSpace(line[:i])
		if !physicalIface(name) {
			continue
		}
		fs := strings.Fields(line[i+1:])
		if len(fs) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(fs[0], 10, 64)
		t, _ := strconv.ParseUint(fs[8], 10, 64)
		rx += r
		tx += t
	}
	return
}

func readTemp() float64 {
	zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*/temp")
	var max float64
	for _, z := range zones {
		b, err := os.ReadFile(z)
		if err != nil {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
		if err == nil && v/1000 > max {
			max = v / 1000
		}
	}
	return round1(max)
}

func readUptime() int64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return int64(v)
}
