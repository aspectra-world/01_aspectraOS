// Package cleanup frees disk space Docker keeps: unused or untagged images,
// volumes no container uses (not even a stopped one) and the build cache.
// A preview shows what would go; a schedule can run it weekly.
package cleanup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/store"
)

type Config struct {
	Images     string `json:"images"` // unused | dangling | off
	Volumes    bool   `json:"volumes"`
	BuildCache bool   `json:"buildCache"`
	Schedule   struct {
		Enabled bool   `json:"enabled"`
		Day     int    `json:"day"` // 0 = Sunday
		At      string `json:"at"`
	} `json:"schedule"`
	LastRun   int64 `json:"lastRun"`
	LastFreed int64 `json:"lastFreed"`
}

type Item struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type Preview struct {
	Images     []Item `json:"images"`
	Dangling   []Item `json:"dangling"` // untagged only (subset of images)
	Volumes    []Item `json:"volumes"`
	BuildCache int64  `json:"buildCache"`
}

type Service struct {
	St   *store.Store
	DC   *docker.Client
	Jobs *jobs.Manager
	Bus  *events.Bus
	Log  *slog.Logger
	Now  func() time.Time
}

func (s *Service) Config() Config {
	c := Config{Images: "unused", BuildCache: true}
	c.Schedule.At = "04:00"
	json.Unmarshal([]byte(s.St.Setting("docker.cleanup", "")), &c)
	return c
}

var hhmm = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func (s *Service) Save(in Config) (Config, error) {
	old := s.Config()
	if !slices.Contains([]string{"unused", "dangling", "off"}, in.Images) || !hhmm.MatchString(in.Schedule.At) || in.Schedule.Day < 0 || in.Schedule.Day > 6 {
		return old, errors.New("Ungültige Einstellung")
	}
	in.LastRun, in.LastFreed = old.LastRun, old.LastFreed
	b, _ := json.Marshal(in)
	return in, s.St.SetSetting("docker.cleanup", string(b))
}

type df struct {
	Images []struct {
		ID         string   `json:"Id"`
		RepoTags   []string `json:"RepoTags"`
		Size       int64    `json:"Size"`
		SharedSize int64    `json:"SharedSize"`
		Containers int      `json:"Containers"`
	} `json:"Images"`
	Volumes []struct {
		Name      string `json:"Name"`
		UsageData struct {
			Size     int64 `json:"Size"`
			RefCount int   `json:"RefCount"`
		} `json:"UsageData"`
	} `json:"Volumes"`
	BuildCache []struct {
		Size  int64 `json:"Size"`
		InUse bool  `json:"InUse"`
	} `json:"BuildCache"`
}

func untagged(tags []string) bool {
	return len(tags) == 0 || (len(tags) == 1 && tags[0] == "<none>:<none>")
}

// Look shows what a clean-up would remove.
func (s *Service) Look(ctx context.Context) (Preview, error) {
	var d df
	p := Preview{Images: []Item{}, Dangling: []Item{}, Volumes: []Item{}}
	if err := s.DC.Raw(ctx, "GET", docker.V+"/system/df", nil, nil, &d); err != nil {
		return p, err
	}
	for _, im := range d.Images {
		if im.Containers > 0 {
			continue
		}
		name := strings.Join(im.RepoTags, ", ")
		if untagged(im.RepoTags) {
			name = "(ohne Namen) " + strings.TrimPrefix(im.ID, "sha256:")[:12]
		}
		it := Item{Name: name, Size: im.Size - im.SharedSize}
		if it.Size <= 0 {
			it.Size = im.Size
		}
		p.Images = append(p.Images, it)
		if untagged(im.RepoTags) {
			p.Dangling = append(p.Dangling, it)
		}
	}
	for _, v := range d.Volumes {
		if v.UsageData.RefCount == 0 {
			p.Volumes = append(p.Volumes, Item{Name: v.Name, Size: max(v.UsageData.Size, 0)})
		}
	}
	for _, b := range d.BuildCache {
		if !b.InUse {
			p.BuildCache += b.Size
		}
	}
	return p, nil
}

func filters(m map[string][]string) url.Values {
	b, _ := json.Marshal(m)
	return url.Values{"filters": {string(b)}}
}

// Run starts the clean-up job with the given choice.
func (s *Service) Run(c Config, trigger, user string) (jobs.Info, error) {
	return s.Jobs.Start("docker-cleanup", "docker-cleanup", trigger, user, func(j *jobs.Job) error {
		ctx := context.Background()
		var freed int64
		var out struct {
			SpaceReclaimed int64 `json:"SpaceReclaimed"`
		}
		if c.Images != "off" {
			j.Step("Images aufräumen", 20)
			f := map[string][]string{"dangling": {"true"}}
			if c.Images == "unused" {
				f["dangling"] = []string{"false"}
			}
			if err := s.DC.Raw(ctx, "POST", docker.V+"/images/prune", filters(f), nil, &out); err != nil {
				return fmt.Errorf("Images: %w", err)
			}
			j.Logf("  Images: %s frei", human(out.SpaceReclaimed))
			freed += out.SpaceReclaimed
		}
		if c.Volumes {
			j.Step("Unbenutzte Volumes löschen", 55)
			out.SpaceReclaimed = 0
			if err := s.DC.Raw(ctx, "POST", docker.V+"/volumes/prune", filters(map[string][]string{"all": {"true"}}), nil, &out); err != nil {
				return fmt.Errorf("Volumes: %w", err)
			}
			j.Logf("  Volumes: %s frei", human(out.SpaceReclaimed))
			freed += out.SpaceReclaimed
		}
		if c.BuildCache {
			j.Step("Build-Cache leeren", 80)
			out.SpaceReclaimed = 0
			if err := s.DC.Raw(ctx, "POST", docker.V+"/build/prune", nil, nil, &out); err != nil {
				j.Logf("  Build-Cache: %v", err)
			} else {
				j.Logf("  Build-Cache: %s frei", human(out.SpaceReclaimed))
				freed += out.SpaceReclaimed
			}
		}
		cur := s.Config()
		cur.LastRun, cur.LastFreed = s.now().Unix(), freed
		b, _ := json.Marshal(cur)
		s.St.SetSetting("docker.cleanup", string(b))
		j.Step(human(freed)+" freigegeben", 100)
		if s.Bus != nil {
			s.Bus.Publish(events.Event{Kind: events.CleanupDone, Level: "success", Title: "Docker aufgeräumt", Body: human(freed) + " freigegeben", Key: "docker"})
		}
		return nil
	})
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Start runs the weekly clean-up.
func (s *Service) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		last := ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			c, now := s.Config(), s.now()
			key := now.Format("2006-01-02 15:04")
			if !c.Schedule.Enabled || int(now.Weekday()) != c.Schedule.Day || now.Format("15:04") != c.Schedule.At || key == last {
				continue
			}
			last = key
			if _, err := s.Run(c, "schedule", "system"); err != nil && s.Log != nil {
				s.Log.Warn("docker cleanup", "err", err)
			}
		}
	}()
}

func human(b int64) string {
	const u = 1024
	if b < u {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(u), 0
	for n := b / u; n >= u; n /= u {
		div *= u
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}
