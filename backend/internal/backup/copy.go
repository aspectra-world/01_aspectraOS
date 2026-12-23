package backup

// The second target: a copy of the backups in another place (3-2-1). restic
// copies the finished snapshots, nothing is read or stopped a second time.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/jobs"
)

// CopyTo is the second target.
type CopyTo struct {
	Enabled bool   `json:"enabled"`
	Target  Target `json:"target"`
	Weekly  bool   `json:"weekly"` // once a week instead of after every backup
	Keep    Keep   `json:"keep"`
}

const secondID = "2:"

func (c Config) second() Config {
	c.Target = c.Copy.Target
	c.Target.slot = slotCopy
	return c
}

// pick finds the target a snapshot ID belongs to.
func (s *Service) pick(id string) (Config, string) {
	c := s.Config()
	if rest, ok := strings.CutPrefix(id, secondID); ok {
		return c.second(), rest
	}
	return c, id
}

func (k *Keep) check() error {
	for _, n := range []int{k.Daily, k.Weekly, k.Monthly} {
		if n < 0 || n > 1000 {
			return errors.New("Ungültige Aufbewahrung")
		}
	}
	if k.Daily+k.Weekly+k.Monthly == 0 {
		k.Daily = 1
	}
	return nil
}

func same(a, b Target) bool {
	return a.Type == b.Type && a.Host == b.Host && a.Share == b.Share && a.Path == b.Path && a.URL == b.URL && a.Bucket == b.Bucket
}

// unmask puts back the stored password of a target the browser only sees masked.
func (s *Service) unmask(c Config, t Target) Target {
	if t.Secret == mask {
		o := c.Copy.Target
		if t.Type == c.Target.Type && t.Host == c.Target.Host && t.URL == c.Target.URL && t.User == c.Target.User {
			o = c.Target
		}
		t.Secret = ""
		// only to the place it was entered for
		if t.Type == o.Type && t.Host == o.Host && t.URL == o.URL && t.User == o.User {
			t.Secret = o.Secret
		}
	}
	return t
}

func checkCopy(in *Config, old Config) error {
	t := &in.Copy.Target
	if t.Secret == mask {
		t.Secret = old.Copy.Target.Secret
	}
	if err := in.Copy.Keep.check(); err != nil {
		return err
	}
	if !in.Copy.Enabled {
		if checkTarget(t) != nil { // half filled in and switched off
			*t = old.Copy.Target
		}
		return nil
	}
	if t.Type == "" {
		return errors.New("Bitte das zweite Backup-Ziel auswählen")
	}
	if err := checkTarget(t); err != nil {
		return fmt.Errorf("Zweites Ziel: %w", err)
	}
	main := in.Target
	if checkTarget(&main) == nil && same(main, *t) {
		return errors.New("Das zweite Ziel muss ein anderer Ort sein als das erste")
	}
	return nil
}

func (s *Service) copyDue(c Config) bool {
	// a little less than a week: the backup does not start to the second
	return c.Copy.Enabled && (!c.Copy.Weekly || s.State().CopyError != "" || s.Now().Unix()-s.State().CopyOK > 6*86400+43200)
}

// copyRun copies the snapshots of one backup run. A problem here never makes
// the backup itself fail; it is shown and reported on its own.
func (s *Service) copyRun(ctx context.Context, c Config, j *jobs.Job, run string, pct int) error {
	err := s.copyTo(ctx, c, j, run, pct)
	s.setState(func(st *State) {
		if st.CopyError = ""; err != nil {
			st.CopyError = err.Error()
		} else {
			st.CopyOK = s.Now().Unix()
		}
	})
	if err != nil {
		j.Logf("  Zweites Ziel: %v", err)
		if s.d.Bus != nil {
			s.d.Bus.Publish(events.Event{Kind: events.BackupFailed, Level: "warning", Title: "Kopie auf das zweite Ziel fehlgeschlagen", Body: err.Error(), Key: "backup-copy"})
		}
	}
	return err
}

func (s *Service) copyTo(ctx context.Context, c Config, j *jobs.Job, run string, pct int) error {
	j.Step("Zweites Ziel verbinden", pct)
	src := c
	if src.Target.Type == "rest" { // its login belongs into the address, or restic would send it to both servers
		src.Target.slot = slotCopy
	}
	from, err := s.env(src)
	if err != nil {
		return err
	}
	c2 := c.second()
	env, err := s.env(c2)
	if err != nil {
		return err
	}
	done, err := s.open(ctx, c.Target)
	if err != nil {
		return err
	}
	defer done()
	done2, err := s.open(ctx, c2.Target)
	if err != nil {
		return err
	}
	defer done2()
	for _, v := range from {
		k, val, _ := strings.Cut(v, "=")
		switch k {
		case "RESTIC_REPOSITORY", "RESTIC_PASSWORD":
			env = append(env, "RESTIC_FROM_"+strings.TrimPrefix(k, "RESTIC_")+"="+val)
		default:
			env = append(env, v)
		}
	}
	runWith := func(args ...string) (string, error) {
		var out strings.Builder
		err := s.d.Run(ctx, env, args, func(l string) {
			if out.Len() < 1<<20 {
				out.WriteString(l + "\n")
			}
			var m struct {
				Type    string  `json:"message_type"`
				Percent float64 `json:"percent_done"`
			}
			if json.Unmarshal([]byte(l), &m) == nil && m.Type == "status" {
				j.Step(fmt.Sprintf("Auf das zweite Ziel kopieren … %d %%", int(m.Percent*100)), pct+1)
			}
		})
		return out.String(), err
	}
	if out, err := s.restic(ctx, c2, nil, "cat", "config"); err != nil {
		if wrongKey(out, err) {
			return errors.New("Dort liegt schon eine Sicherung mit einem anderen Schlüssel – bitte einen anderen Ordner wählen")
		}
		// the same chunking as the first repository, so nothing is stored twice
		if out, err := runWith("init", "--copy-chunker-params"); err != nil {
			return fmt.Errorf("Zweites Ziel nicht erreichbar oder nicht beschreibbar: %s", lastLine(out, err))
		}
	} else {
		s.restic(ctx, c2, nil, "unlock")
	}
	j.Step("Auf das zweite Ziel kopieren", pct+1)
	if out, err := runWith("copy", "--retry-lock", "10m", "--tag", run); err != nil {
		return fmt.Errorf("restic copy: %s", lastLine(out, err))
	}
	j.Step("Zweites Ziel aufräumen", 97)
	s.tidy(ctx, c2, c.Copy.Keep, j)
	return nil
}

// Copy copies the newest backup to the second target now, e.g. after plugging
// in the USB disk.
func (s *Service) Copy(user string) (jobs.Info, error) {
	c := s.Config()
	if !c.Copy.Enabled {
		return jobs.Info{}, errors.New("Noch kein zweites Backup-Ziel eingerichtet")
	}
	return s.d.Jobs.Start("backup-copy", "backup", "manual", user, func(j *jobs.Job) error {
		ctx := context.Background()
		j.Step("Backup-Ziel verbinden", 5)
		done, err := s.open(ctx, c.Target)
		if err != nil {
			return err
		}
		defer done()
		list, err := s.snapshots(ctx, c)
		if err != nil {
			return err
		}
		for _, x := range list {
			if x.Run != "" && !x.Safety {
				if err := s.copyRun(ctx, c, j, "run:"+x.Run, 15); err != nil {
					return err
				}
				j.Step("Fertig", 100)
				return nil
			}
		}
		return errors.New("Es gibt noch keine Sicherung, die kopiert werden kann")
	})
}
