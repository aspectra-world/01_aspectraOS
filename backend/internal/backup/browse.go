package backup

// Looking into a backup: list folders and fetch single files.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type Entry struct {
	Name string    `json:"name"`
	Path string    `json:"path"`
	Dir  bool      `json:"dir"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
}

// Root is a place in a snapshot one can look into.
type Root struct {
	Path string `json:"path"`
	App  string `json:"app,omitempty"` // or a folder
}

func (s *Service) roots(x Snapshot) []Root {
	out := []Root{}
	for _, p := range x.Paths {
		if i := slices.IndexFunc(x.Apps, func(a string) bool { return filepath.Base(p) == a && strings.HasSuffix(filepath.Dir(p), "/apps") }); i >= 0 {
			out = append(out, Root{Path: p, App: x.Apps[i]})
		} else if slices.Contains(x.Folders, p) {
			out = append(out, Root{Path: p})
		}
	}
	return out
}

// inside opens the target and makes sure p is part of an app or folder of the
// snapshot – not aspectraOS' own secrets or the disk of a machine.
func (s *Service) inside(ctx context.Context, id, p string) (Config, string, string, func(), error) {
	c, snap := s.pick(id)
	fail := func(err error) (Config, string, string, func(), error) { return c, "", "", nil, err }
	if !snapID.MatchString(snap) {
		return fail(errors.New("Ungültiger Snapshot"))
	}
	done, err := s.open(ctx, c.Target)
	if err != nil {
		return fail(err)
	}
	x, err := s.find(ctx, c, snap)
	if err != nil {
		done()
		return fail(err)
	}
	p = path.Clean("/" + p)
	if x.Container != "" && x.Host != nil {
		return c, x.ID, tarPath(x.Host.ID, x.Container), done, nil
	}
	if !slices.ContainsFunc(s.roots(x), func(r Root) bool { return p == r.Path || strings.HasPrefix(p, r.Path+"/") }) {
		done()
		return fail(errors.New("Dieser Ordner gehört nicht zur Sicherung"))
	}
	return c, x.ID, p, done, nil
}

const maxEntries = 5000

// Browse lists a folder of a snapshot; p = "" gives the places to start from.
func (s *Service) Browse(ctx context.Context, id, p string) (roots []Root, list []Entry, err error) {
	if p == "" {
		c, snap := s.pick(id)
		if !snapID.MatchString(snap) {
			return nil, nil, errors.New("Ungültiger Snapshot")
		}
		done, err := s.open(ctx, c.Target)
		if err != nil {
			return nil, nil, err
		}
		defer done()
		x, err := s.find(ctx, c, snap)
		if err != nil {
			return nil, nil, err
		}
		return s.roots(x), nil, nil
	}
	c, snap, p, done, err := s.inside(ctx, id, p)
	if err != nil {
		return nil, nil, err
	}
	defer done()
	list = []Entry{}
	env, err := s.env(c)
	if err != nil {
		return nil, nil, err
	}
	var other strings.Builder
	err = s.d.Run(ctx, env, []string{"ls", "--json", "--no-lock", snap, p}, func(l string) {
		var n struct {
			Struct string    `json:"struct_type"`
			Name   string    `json:"name"`
			Type   string    `json:"type"`
			Path   string    `json:"path"`
			Size   int64     `json:"size"`
			MTime  time.Time `json:"mtime"`
		}
		if json.Unmarshal([]byte(l), &n) != nil || n.Struct != "node" {
			if other.Len() < 1<<16 {
				other.WriteString(l + "\n")
			}
			return
		}
		if path.Dir(n.Path) == p && (n.Type == "dir" || n.Type == "file") && len(list) < maxEntries {
			list = append(list, Entry{Name: n.Name, Path: n.Path, Dir: n.Type == "dir", Size: n.Size, Time: n.MTime})
		}
	})
	if err != nil {
		return nil, nil, errors.New(lastLine(other.String(), err))
	}
	slices.SortFunc(list, func(a, b Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return nil, list, nil
}

// Download writes a file, or a folder as ZIP, or a container's data as TAR.
// start is called with the file name before the first byte.
func (s *Service) Download(ctx context.Context, id, p string, dir bool, w io.Writer, start func(name string)) error {
	c, snap, p, done, err := s.inside(ctx, id, p)
	if err != nil {
		return err
	}
	defer done()
	args := []string{"dump", "--no-lock"}
	name := path.Base(p)
	if dir {
		args = append(args, "--archive", "zip")
		name += ".zip"
	}
	lw := &lazyWriter{w: w, start: func() { start(name) }}
	out, err := s.pipe(ctx, c, nil, lw, nil, append(args, snap, p)...)
	if err != nil {
		return errors.New(lastLine(out, err))
	}
	lw.begin() // an empty file
	return nil
}

type lazyWriter struct {
	w     io.Writer
	start func()
	on    bool
}

func (l *lazyWriter) begin() {
	if !l.on {
		l.on = true
		l.start()
	}
}

func (l *lazyWriter) Write(p []byte) (int, error) { l.begin(); return l.w.Write(p) }
