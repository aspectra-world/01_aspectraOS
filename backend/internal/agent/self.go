package agent

// The agent looks after its own container: it makes sure Docker starts it
// again after a reboot, and it can replace itself with a newer image. A
// running container cannot swap itself, so a short-lived helper container
// from the new image does it (aspectra-agent replace <id>), with the same
// rollback as every other container update.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/docker"
)

var keepRunning = map[string]bool{"always": true, "unless-stopped": true}

// EnsureRestart gives the agent's own container the restart policy
// "unless-stopped" when it has none, so it comes back after a reboot.
// self is the container's hostname (its short ID); outside Docker it does nothing.
func EnsureRestart(ctx context.Context, dc *docker.Client, self string, log *slog.Logger) {
	var c obj
	if self == "" || dc.Raw(ctx, "GET", docker.V+"/containers/"+url.PathEscape(self)+"/json", nil, nil, &c) != nil {
		return // not running in a container (or no socket)
	}
	pol := fmt.Sprint(m(m(c["HostConfig"])["RestartPolicy"])["Name"])
	if keepRunning[pol] {
		return
	}
	id, _ := c["Id"].(string)
	err := dc.Raw(ctx, "POST", docker.V+"/containers/"+id+"/update", nil, obj{"RestartPolicy": obj{"Name": "unless-stopped", "MaximumRetryCount": 0}}, nil)
	if err != nil {
		log.Warn("could not set the restart policy of the agent container", "err", err)
		return
	}
	log.Info("restart policy of the agent container set to unless-stopped (was " + pol + ")")
}

// SelfUpdateResult: what aspectraOS shows after "update agent".
type SelfUpdateResult struct {
	Started bool   `json:"started"` // a helper is replacing the agent; it reconnects in a moment
	Current bool   `json:"current"` // already the newest image
	Image   string `json:"image"`
	Error   string `json:"error,omitempty"`
}

// SelfUpdate pulls the agent's image and, if it is newer, starts the helper
// container that replaces this agent.
func SelfUpdate(ctx context.Context, dc *docker.Client, self string) SelfUpdateResult {
	var c obj
	if self == "" || dc.Raw(ctx, "GET", docker.V+"/containers/"+url.PathEscape(self)+"/json", nil, nil, &c) != nil {
		return SelfUpdateResult{Error: "Der Agent läuft nicht als Docker-Container"}
	}
	id, _ := c["Id"].(string)
	ref, _ := m(c["Config"])["Image"].(string)
	oldImage, _ := c["Image"].(string)
	r := SelfUpdateResult{Image: ref}
	if ref == "" || strings.HasPrefix(ref, "sha256:") || strings.Contains(ref, "@sha256:") {
		r.Error = "Der Agent wurde mit einer festen Image-ID gestartet – bitte von Hand neu starten"
		return r
	}
	sock := ""
	for _, mt := range asList(c["Mounts"]) {
		if mm := m(mt); mm["Destination"] == "/var/run/docker.sock" {
			sock, _ = mm["Source"].(string)
		}
	}
	if sock == "" {
		r.Error = "Docker-Socket des Agents nicht gefunden"
		return r
	}
	if err := dc.Pull(ctx, ref, nil); err != nil {
		r.Error = "Image konnte nicht geladen werden: " + err.Error()
		return r
	}
	var img obj
	if err := dc.Raw(ctx, "GET", docker.V+"/images/"+ref+"/json", nil, nil, &img); err != nil {
		r.Error = "Neues Image nicht gefunden: " + err.Error()
		return r
	}
	if newID, _ := img["Id"].(string); newID == oldImage {
		r.Current = true
		return r
	}
	helper := obj{
		"Image": ref, "Cmd": []string{"replace", id},
		"Labels": obj{"world.aspectra.agent-helper": "1"},
		"HostConfig": obj{
			"Binds":         []string{sock + ":/var/run/docker.sock"},
			"AutoRemove":    true,
			"RestartPolicy": obj{"Name": "no"},
			"NetworkMode":   "none",
		},
	}
	var created struct{ Id string }
	if err := dc.Raw(ctx, "POST", docker.V+"/containers/create", url.Values{"name": {"aspectra-agent-update"}}, helper, &created); err != nil {
		r.Error = "Helfer-Container ließ sich nicht anlegen: " + err.Error()
		return r
	}
	if err := dc.Raw(ctx, "POST", docker.V+"/containers/"+created.Id+"/start", nil, nil, nil); err != nil {
		dc.Raw(ctx, "DELETE", docker.V+"/containers/"+created.Id, url.Values{"force": {"1"}}, nil, nil)
		r.Error = "Helfer-Container ließ sich nicht starten: " + err.Error()
		return r
	}
	r.Started = true
	return r
}

// Replace runs in the helper container: it re-creates the agent container
// with the new image (same name, ports, volume, network) and rolls back on failure.
func Replace(ctx context.Context, dc *docker.Client, id string, log *slog.Logger) error {
	time.Sleep(3 * time.Second) // let the old agent answer aspectraOS first
	res := Update(ctx, dc, id, "")
	for _, l := range strings.Split(strings.TrimSpace(res.Log), "\n") {
		log.Info(l)
	}
	if res.Error != "" {
		return errors.New(res.Error)
	}
	if !res.Updated {
		return errors.New("nichts zu tun – das Image ist unverändert")
	}
	return nil
}
