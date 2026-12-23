package backup

// This server's own Docker containers – those that are not apps from the App
// Store – are saved the same way as containers on other hosts. The part of the
// agent runs inside aspectrad; only the helper that touches the volumes is a
// container, made from aspectrad's own program file (nothing to download).

import (
	"archive/tar"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"

	"aspectra.local/aspectrad/internal/agent"
	"aspectra.local/aspectrad/internal/docker"
)

// LocalID is the "host" these containers belong to.
const LocalID = "local"

const helperRepo = "aspectra-helper"

// Local adds this server to the Docker hosts of rest.
type Local struct {
	DC   *docker.Client
	Rest HostSource
	Name string
	Key  func() string // signs the containers' configuration; the same on a new server
	Log  *slog.Logger
	Exe  string // the program for the helper; "" = this one

	mu    sync.Mutex
	image string
}

func (l *Local) agent() *agent.Backup {
	h := hmac.New(sha256.New, []byte(l.Key()))
	h.Write([]byte("aspectra local containers"))
	return &agent.Backup{DC: l.DC, Secret: h.Sum(nil), Log: l.Log, Image: l.helper}
}

func (l *Local) Names() [][2]string {
	return append([][2]string{{LocalID, l.Name}}, l.Rest.Names()...)
}

func (l *Local) BackupList(ctx context.Context, host string) ([]agent.BackupContainer, error) {
	if host != LocalID {
		return l.Rest.BackupList(ctx, host)
	}
	list, err := l.agent().List(ctx)
	return slices.DeleteFunc(list, func(c agent.BackupContainer) bool { return strings.HasPrefix(c.Project, "aspectra-app-") }), err
}

// own refuses App Store apps: they are saved and restored as a whole.
func (l *Local) own(ctx context.Context, name string) error {
	c, err := l.DC.Inspect(ctx, name)
	if err == nil && strings.HasPrefix(c.Config.Labels["com.docker.compose.project"], "aspectra-app-") {
		return errors.New("Dieser Container gehört zu einer App aus dem App Store")
	}
	return nil
}

func (l *Local) BackupStream(ctx context.Context, host, container string, stop bool, skip []string) (io.ReadCloser, error) {
	if host != LocalID {
		return l.Rest.BackupStream(ctx, host, container, stop, skip)
	}
	if err := l.own(ctx, container); err != nil {
		return nil, err
	}
	pr, pw := io.Pipe()
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		defer cancel()
		pw.CloseWithError(l.agent().Stream(ctx, container, stop, skip, pw))
	}()
	return &localStream{pr, cancel}, nil
}

type localStream struct {
	*io.PipeReader
	cancel func()
}

func (s *localStream) Close() error { s.cancel(); return s.PipeReader.Close() }

func (l *Local) RestoreStream(ctx context.Context, host, container string, body io.Reader) (agent.RestoreResult, error) {
	if host != LocalID {
		return l.Rest.RestoreStream(ctx, host, container, body)
	}
	if err := l.own(ctx, container); err != nil {
		return agent.RestoreResult{}, err
	}
	return l.agent().Restore(ctx, container, body), nil
}

// helper makes sure the helper image exists and returns its name.
func (l *Local) helper(ctx context.Context) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	exe := l.Exe
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return "", err
		}
	}
	f, err := os.Open(exe)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if l.image == "" {
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return "", err
		}
		l.image = helperRepo + ":" + hex.EncodeToString(h.Sum(nil))[:12]
	}
	if _, _, err := l.DC.ImageDigests(ctx, l.image); err == nil {
		return l.image, nil
	}
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	f.Seek(0, io.SeekStart)
	pr, pw := io.Pipe()
	go func() {
		tw := tar.NewWriter(pw)
		err := tw.WriteHeader(&tar.Header{Name: "aspectrad", Mode: 0o755, Size: fi.Size()})
		if err == nil {
			_, err = io.Copy(tw, f)
		}
		if err == nil {
			err = tw.Close()
		}
		pw.CloseWithError(err)
	}()
	defer pr.Close()
	repo, tag, _ := strings.Cut(l.image, ":")
	resp, err := l.DC.Upload(ctx, "POST", docker.V+"/images/create", url.Values{"fromSrc": {"-"}, "repo": {repo}, "tag": {tag},
		"changes": {`ENTRYPOINT ["/aspectrad"]`, `LABEL world.aspectra.agent-helper=1`}}, pr)
	if err != nil {
		return "", fmt.Errorf("Helfer-Image: %w", err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if _, _, err := l.DC.ImageDigests(ctx, l.image); err != nil {
		return "", fmt.Errorf("Helfer-Image: %w", err)
	}
	if imgs, err := l.DC.Images(ctx); err == nil { // those of earlier versions
		for _, i := range imgs {
			for _, t := range i.RepoTags {
				if strings.HasPrefix(t, helperRepo+":") && t != l.image {
					l.DC.RemoveImage(ctx, t)
				}
			}
		}
	}
	return l.image, nil
}

// ownContainers are the containers of this server saved in the same run.
func (s *Service) ownContainers(ctx context.Context, c Config, snap Snapshot) []Snapshot {
	if s.d.Hosts == nil || snap.Run == "" {
		return nil
	}
	list, err := s.snapshots(ctx, c)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(list, func(x Snapshot) bool {
		return x.Run != snap.Run || x.Safety || x.Host == nil || x.Host.ID != LocalID
	})
}
