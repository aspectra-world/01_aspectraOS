package backup

// Backup of other Docker hosts (aspectra-agent): one snapshot per container.
// The agent streams, restic on this server encrypts and stores.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/agent"
	"aspectra.local/aspectrad/internal/jobs"
)

// HostSel selects what of a Docker host is backed up.
type HostSel struct {
	ID         string   `json:"id"`
	Containers []string `json:"containers"` // empty = all
	Skip       []string `json:"skip"`       // "container:/path" left out (e.g. a film collection)
	Stop       bool     `json:"stop"`       // stop containers while they are read
}

// HostSource reaches the hosts (remotes.Registry).
type HostSource interface {
	Names() [][2]string
	BackupList(ctx context.Context, host string) ([]agent.BackupContainer, error)
	BackupStream(ctx context.Context, host, container string, stop bool, skip []string) (io.ReadCloser, error)
	RestoreStream(ctx context.Context, host, container string, body io.Reader) (agent.RestoreResult, error)
}

var (
	hostID = regexp.MustCompile(`^[a-z0-9]{1,32}$`)
	ctrID  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
)

func checkHosts(hs []HostSel) error {
	if len(hs) > 32 {
		return errors.New("Höchstens 32 Hosts")
	}
	for i := range hs {
		h := &hs[i]
		if !hostID.MatchString(h.ID) {
			return errors.New("Ungültiger Host")
		}
		if h.Containers == nil {
			h.Containers = []string{}
		}
		if h.Skip == nil {
			h.Skip = []string{}
		}
		for _, c := range h.Containers {
			if !ctrID.MatchString(c) {
				return errors.New("Ungültiger Container")
			}
		}
		for _, x := range h.Skip {
			if c, p, ok := strings.Cut(x, ":"); !ok || !ctrID.MatchString(c) || !strings.HasPrefix(p, "/") || len(p) > 500 {
				return errors.New("Ungültiger Ordner in der Auswahl")
			}
		}
	}
	return nil
}

func (s *Service) hostName(id string) string {
	if s.d.Hosts != nil {
		for _, h := range s.d.Hosts.Names() {
			if h[0] == id {
				return h[1]
			}
		}
	}
	return id
}

// tarPath names a container's file in its snapshot (restic wants no folders here).
func tarPath(host, container string) string { return "/" + host + "-" + container + ".tar" }

// killGrace: time for restic to be gone before its input ends. A stream that
// just ended would look complete to it.
var killGrace = 2 * time.Second

type abortReader struct {
	r     io.Reader
	abort func()
	err   error
}

func (a *abortReader) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if err != nil && err != io.EOF {
		a.err = err
		a.abort()
		time.Sleep(killGrace)
	}
	return n, err
}

// saveContainer makes one snapshot of one container.
func (s *Service) saveContainer(ctx context.Context, c Config, host, container string, stop bool, skip, tags []string, resticHost string, onBytes func(int64)) (added, total int64, err error) {
	body, err := s.d.Hosts.BackupStream(ctx, host, container, stop, skip)
	if err != nil {
		return 0, 0, err
	}
	defer body.Close()
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	in := &abortReader{r: body, abort: cancel}
	args := []string{"backup", "--json", "--retry-lock", "10m", "--host", resticHost, "--tag", "aspectra",
		"--tag", "host:" + host + ":" + url.QueryEscape(s.hostName(host)), "--tag", "ctr:" + container}
	for _, t := range tags {
		args = append(args, "--tag", t)
	}
	args = append(args, "--stdin", "--stdin-filename", tarPath(host, container))
	out, err := s.pipe(rctx, c, in, nil, func(l string) {
		var m struct {
			Type  string `json:"message_type"`
			Done  int64  `json:"bytes_done"`
			Added int64  `json:"data_added"`
			Total int64  `json:"total_bytes_processed"`
		}
		if json.Unmarshal([]byte(l), &m) != nil {
			return
		}
		switch m.Type {
		case "status":
			if onBytes != nil {
				onBytes(m.Done)
			}
		case "summary":
			added, total = m.Added, m.Total
		}
	}, args...)
	if in.err != nil {
		return 0, 0, in.err
	}
	if err != nil {
		return 0, 0, errors.New(lastLine(out, err))
	}
	return added, total, nil
}

// backupHosts saves the selected containers of all selected hosts. Problems of
// one container or host never stop the others; they come back as a list.
func (s *Service) backupHosts(ctx context.Context, c Config, j *jobs.Job, run string, from, to int) (added, total int64, problems []string) {
	if s.d.Hosts == nil {
		return
	}
	for hi, h := range c.Hosts {
		name := s.hostName(h.ID)
		if name == h.ID {
			continue // the host was removed from aspectraOS
		}
		at := from + (to-from)*hi/len(c.Hosts)
		j.Step("Docker-Host "+name, at)
		list, err := s.d.Hosts.BackupList(ctx, h.ID)
		if err != nil {
			j.Logf("  %s: %v", name, err)
			problems = append(problems, "Host "+name)
			continue
		}
		var todo []agent.BackupContainer
		for _, x := range list {
			if len(h.Containers) == 0 || slices.Contains(h.Containers, x.Name) {
				todo = append(todo, x)
			}
		}
		for _, want := range h.Containers {
			if !slices.ContainsFunc(list, func(x agent.BackupContainer) bool { return x.Name == want }) {
				j.Logf("  %s: Container %s gibt es nicht mehr", name, want)
			}
		}
		for ci, x := range todo {
			var skip []string
			for _, k := range h.Skip {
				if p, ok := strings.CutPrefix(k, x.Name+":"); ok {
					skip = append(skip, p)
				}
			}
			pct := at + (to-from)/len(c.Hosts)*ci/len(todo)
			j.Step(fmt.Sprintf("%s: %s (%d von %d)", name, x.Name, ci+1, len(todo)), pct)
			last := time.Now()
			a, t, err := s.saveContainer(ctx, c, h.ID, x.Name, h.Stop, skip, []string{run}, "host-"+h.ID, func(n int64) {
				if time.Since(last) > 3*time.Second {
					last = time.Now()
					j.Step(fmt.Sprintf("%s: %s (%d von %d, %s)", name, x.Name, ci+1, len(todo), human(n)), pct)
				}
			})
			if err != nil {
				j.Logf("  %s/%s nicht gesichert: %v", name, x.Name, err)
				problems = append(problems, name+"/"+x.Name)
				continue
			}
			j.Logf("  %s/%s: %s neu, %s insgesamt", name, x.Name, human(a), human(t))
			added, total = added+a, total+t
		}
	}
	return
}

// RestoreContainer puts a container of a Docker host back to a snapshot. Its
// present state is saved first, so this can be undone the same way.
func (s *Service) RestoreContainer(snapshot, host, container, user string) (jobs.Info, error) {
	c, snapshot := s.pick(snapshot)
	if s.d.Hosts == nil || !snapID.MatchString(snapshot) || !hostID.MatchString(host) || !ctrID.MatchString(container) {
		return jobs.Info{}, errors.New("Ungültiger Snapshot oder Container")
	}
	name := s.hostName(host)
	if name == host {
		return jobs.Info{}, errors.New("Dieser Docker-Host ist nicht mehr eingebunden – erst unter Docker → Hosts wieder hinzufügen")
	}
	return s.d.Jobs.Start("backup-restore", host+"/"+container, "manual", user, func(j *jobs.Job) error {
		ctx := context.Background()
		j.Step("Backup-Ziel verbinden", 5)
		done, err := s.open(ctx, c.Target)
		if err != nil {
			return err
		}
		defer done()
		if err := s.restoreContainer(ctx, c, j, snapshot, host, container, true); err != nil {
			return err
		}
		j.Step("Wiederhergestellt", 100)
		return nil
	})
}

func (s *Service) restoreContainer(ctx context.Context, c Config, j *jobs.Job, snapshot, host, container string, safety bool) error {
	name := s.hostName(host)
	list, err := s.d.Hosts.BackupList(ctx, host)
	if err != nil {
		return err
	}
	if safety && slices.ContainsFunc(list, func(x agent.BackupContainer) bool { return x.Name == container }) {
		j.Step("Jetzigen Stand vorher sichern", 10)
		if _, _, err := s.saveContainer(ctx, c, host, container, true, s.skipOf(c, host, container), []string{"safety"}, safetyHost, nil); err != nil {
			return fmt.Errorf("Jetziger Stand nicht gesichert, nichts verändert: %w", err)
		}
	}
	j.Step(container+" auf "+name+" zurückspielen", 45)
	pr, pw := io.Pipe()
	cnt := &countWriter{w: pw}
	dump := make(chan error, 1)
	go func() {
		out, err := s.pipe(ctx, c, nil, cnt, nil, "dump", "--retry-lock", "10m", snapshot, tarPath(host, container))
		if err != nil {
			err = fmt.Errorf("restic dump: %s", lastLine(out, err))
		}
		pw.CloseWithError(err)
		dump <- err
	}()
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(3 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				j.Step(fmt.Sprintf("%s auf %s zurückspielen (%s)", container, name, human(cnt.n.Load())), 60)
			}
		}
	}()
	res, err := s.d.Hosts.RestoreStream(ctx, host, container, pr)
	close(stop)
	pr.CloseWithError(io.ErrClosedPipe)
	dumpErr := <-dump
	for _, l := range strings.Split(strings.TrimSpace(res.Log), "\n") {
		j.Logf("  %s", l)
	}
	if res.Error != "" {
		return errors.New(res.Error)
	}
	if err != nil {
		if dumpErr != nil && !errors.Is(dumpErr, io.ErrClosedPipe) {
			return dumpErr
		}
		return err
	}
	return nil
}

func (s *Service) skipOf(c Config, host, container string) []string {
	var out []string
	for _, h := range c.Hosts {
		if h.ID == host {
			for _, k := range h.Skip {
				if p, ok := strings.CutPrefix(k, container+":"); ok {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

// Containers lists what can be saved of a host.
func (s *Service) Containers(ctx context.Context, host string) ([]agent.BackupContainer, error) {
	if s.d.Hosts == nil || !hostID.MatchString(host) {
		return nil, errors.New("Ungültiger Host")
	}
	return s.d.Hosts.BackupList(ctx, host)
}
