package agent

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/docker"
)

// Version of the agent protocol features; aspectraOS reads it from /aspectra/v1/info.
var Features = []string{"update", "stats", "self-update"}

// UpdateResult is what the agent reports for one container update.
type UpdateResult struct {
	Updated    bool   `json:"updated"`    // a new image was installed
	RolledBack bool   `json:"rolledBack"` // the new container failed, the old one runs again
	Image      string `json:"image"`
	FromID     string `json:"fromImageId"`
	ToID       string `json:"toImageId"`
	Error      string `json:"error,omitempty"`
	Log        string `json:"log"`
}

type logger struct{ b strings.Builder }

func (l *logger) f(format string, a ...any) {
	fmt.Fprintf(&l.b, time.Now().Format("15:04:05 ")+format+"\n", a...)
}

type obj = map[string]any

func m(v any) obj {
	if o, ok := v.(obj); ok {
		return o
	}
	return obj{}
}

// CreateBody builds the /containers/create request for a container that should
// keep its configuration but run a newer image. Settings that the old
// container only inherited from its old image (env defaults, command,
// entrypoint, labels …) are dropped, so the new image's defaults apply –
// otherwise an update would silently keep the previous version's defaults.
func CreateBody(container, oldImage obj, ref string) obj {
	cfg := obj{}
	for k, v := range m(container["Config"]) {
		cfg[k] = v
	}
	img := m(oldImage["Config"])
	id, _ := container["Id"].(string)
	cfg["Image"] = ref
	if h, _ := cfg["Hostname"].(string); id != "" && strings.HasPrefix(id, h) {
		delete(cfg, "Hostname") // was the auto-generated id prefix
	}
	// env: drop entries identical to the old image's
	if env, ok := cfg["Env"].([]any); ok {
		base := map[string]bool{}
		for _, e := range asList(img["Env"]) {
			base[fmt.Sprint(e)] = true
		}
		keep := []any{}
		for _, e := range env {
			if !base[fmt.Sprint(e)] {
				keep = append(keep, e)
			}
		}
		cfg["Env"] = keep
	}
	for _, k := range []string{"Cmd", "Entrypoint", "WorkingDir", "User", "Healthcheck", "StopSignal", "Shell", "OnBuild"} {
		if v, ok := cfg[k]; ok && reflect.DeepEqual(v, img[k]) {
			delete(cfg, k)
		}
	}
	if labels, ok := cfg["Labels"].(obj); ok {
		imgL := m(img["Labels"])
		keep := obj{}
		for k, v := range labels {
			if iv, ok := imgL[k]; !ok || !reflect.DeepEqual(iv, v) {
				keep[k] = v
			}
		}
		cfg["Labels"] = keep
	}

	body := obj{}
	for k, v := range cfg {
		body[k] = v
	}
	body["HostConfig"] = m(container["HostConfig"])

	mode, _ := m(container["HostConfig"])["NetworkMode"].(string)
	if mode != "host" && mode != "none" && !strings.HasPrefix(mode, "container:") {
		eps := obj{}
		short := id
		if len(short) > 12 {
			short = short[:12]
		}
		for name, raw := range m(m(container["NetworkSettings"])["Networks"]) {
			ep := m(raw)
			n := obj{}
			if al := asList(ep["Aliases"]); len(al) > 0 {
				keep := []any{}
				for _, a := range al {
					if a != short && a != id {
						keep = append(keep, a)
					}
				}
				n["Aliases"] = keep
			}
			for _, k := range []string{"IPAMConfig", "Links", "DriverOpts", "MacAddress"} {
				if v, ok := ep[k]; ok && v != nil && v != "" {
					n[k] = v
				}
			}
			eps[name] = n
		}
		if len(eps) > 0 {
			body["NetworkingConfig"] = obj{"EndpointsConfig": eps}
		}
	}
	return body
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// Update pulls the container's image and, if it changed, re-creates the
// container with the same configuration. On any failure after the old
// container was stopped, the old container is restored.
func Update(ctx context.Context, dc *docker.Client, id, selfHost string) UpdateResult {
	return UpdateProgress(ctx, dc, id, selfHost, nil)
}

// UpdateStep is one progress line of a streamed update.
type UpdateStep struct {
	Step string `json:"step"`
	Pct  int    `json:"pct"`
}

// Progress reports a step of an update and where the bar stands (0..100).
type Progress func(step string, pct int)

// UpdateProgress is Update with a report of each step: loading the image is the
// long part (5–70 %, measured by its layers), then stopping, re-creating,
// waiting until it runs (80–95 %) and removing the old container.
func UpdateProgress(ctx context.Context, dc *docker.Client, id, selfHost string, report Progress) UpdateResult {
	if report == nil {
		report = func(string, int) {}
	}
	var lg logger
	res := func(r UpdateResult) UpdateResult { r.Log = lg.b.String(); return r }

	var c obj
	if err := dc.Raw(ctx, "GET", docker.V+"/containers/"+url.PathEscape(id)+"/json", nil, nil, &c); err != nil {
		return res(UpdateResult{Error: "Container nicht gefunden: " + err.Error()})
	}
	fullID, _ := c["Id"].(string)
	name := strings.TrimPrefix(fmt.Sprint(c["Name"]), "/")
	ref, _ := m(c["Config"])["Image"].(string)
	oldImageID, _ := c["Image"].(string)
	r := UpdateResult{Image: ref, FromID: oldImageID}
	switch {
	case selfHost != "" && strings.HasPrefix(fullID, selfHost):
		r.Error = "Der aspectra-agent aktualisiert sich nicht selbst – bitte auf dem Host neu starten: docker pull … && docker run …"
		return res(r)
	case ref == "" || strings.HasPrefix(ref, "sha256:"):
		r.Error = "Container wurde mit einer Image-ID statt eines Namens gestartet – kein Update möglich"
		return res(r)
	case strings.Contains(ref, "@sha256:"):
		r.Error = "Image ist auf einen festen Digest gepinnt – Update über die Konfiguration des Containers"
		return res(r)
	case strings.HasPrefix(fmt.Sprint(m(c["HostConfig"])["NetworkMode"]), "container:"):
		r.Error = "Container nutzt das Netzwerk eines anderen Containers – bitte über dessen Compose-Projekt aktualisieren"
		return res(r)
	}

	lg.f("Image laden: %s", ref)
	report("Image laden", 5)
	if err := dc.PullProgress(ctx, ref, nil, func(f float64) { report("Image laden", 5+int(65*f)) }); err != nil {
		r.Error = "Image konnte nicht geladen werden: " + err.Error()
		return res(r)
	}
	var img obj
	if err := dc.Raw(ctx, "GET", docker.V+"/images/"+ref+"/json", nil, nil, &img); err != nil {
		r.Error = "Neues Image nicht gefunden: " + err.Error()
		return res(r)
	}
	r.ToID, _ = img["Id"].(string)
	if r.ToID == oldImageID {
		lg.f("Bereits aktuell")
		return res(r)
	}
	var oldImg obj
	_ = dc.Raw(ctx, "GET", docker.V+"/images/"+oldImageID+"/json", nil, nil, &oldImg) // may be gone; then nothing is stripped

	body := CreateBody(c, oldImg, ref)
	wasRunning, _ := m(c["State"])["Running"].(bool)
	backup := fmt.Sprintf("%s-aspectra-old-%d", name, time.Now().Unix())

	lg.f("Container %s anhalten", name)
	report("Container anhalten", 72)
	if wasRunning {
		if err := dc.Raw(ctx, "POST", docker.V+"/containers/"+fullID+"/stop", url.Values{"t": {"30"}}, nil, nil); err != nil {
			r.Error = "Container ließ sich nicht stoppen: " + err.Error()
			return res(r)
		}
	}
	if err := dc.Raw(ctx, "POST", docker.V+"/containers/"+fullID+"/rename", url.Values{"name": {backup}}, nil, nil); err != nil {
		if wasRunning {
			dc.Raw(ctx, "POST", docker.V+"/containers/"+fullID+"/start", nil, nil, nil)
		}
		r.Error = "Container ließ sich nicht umbenennen: " + err.Error()
		return res(r)
	}

	restore := func(newID string, cause error) UpdateResult {
		lg.f("✗ %v – stelle den alten Container wieder her", cause)
		bg := context.Background()
		if newID != "" {
			dc.Raw(bg, "POST", docker.V+"/containers/"+newID+"/stop", url.Values{"t": {"10"}}, nil, nil)
			dc.Raw(bg, "DELETE", docker.V+"/containers/"+newID, url.Values{"force": {"1"}}, nil, nil)
		}
		dc.Raw(bg, "POST", docker.V+"/containers/"+fullID+"/rename", url.Values{"name": {name}}, nil, nil)
		if wasRunning {
			if err := dc.Raw(bg, "POST", docker.V+"/containers/"+fullID+"/start", nil, nil, nil); err != nil {
				r.Error = cause.Error() + "; alter Container startet nicht: " + err.Error()
				return res(r)
			}
		}
		r.RolledBack, r.Error = true, cause.Error()
		lg.f("↺ alter Container läuft wieder")
		return res(r)
	}

	lg.f("Neuen Container anlegen")
	report("Neuen Container anlegen", 76)
	var created struct{ Id string }
	if err := dc.Raw(ctx, "POST", docker.V+"/containers/create", url.Values{"name": {name}}, body, &created); err != nil {
		return restore("", fmt.Errorf("neuer Container konnte nicht angelegt werden: %w", err))
	}
	if wasRunning {
		if err := dc.Raw(ctx, "POST", docker.V+"/containers/"+created.Id+"/start", nil, nil, nil); err != nil {
			return restore(created.Id, fmt.Errorf("neuer Container startet nicht: %w", err))
		}
		report("Warten, bis der Container läuft", 80)
		if err := waitHealthy(ctx, dc, created.Id, &lg, func(f float64) { report("Warten, bis der Container läuft", 80+int(15*f)) }); err != nil {
			return restore(created.Id, err)
		}
	}
	lg.f("Alten Container entfernen (Volumes bleiben erhalten)")
	report("Alten Container entfernen", 97)
	if err := dc.Raw(ctx, "DELETE", docker.V+"/containers/"+fullID, nil, nil, nil); err != nil {
		lg.f("Hinweis: alter Container %s blieb erhalten: %v", backup, err)
	}
	r.Updated = true
	lg.f("✓ %s läuft mit dem neuen Image", name)
	return res(r)
}

// waitHealthy waits until the container is running (and healthy, if it has a
// health check) and stays up for a moment.
func waitHealthy(ctx context.Context, dc *docker.Client, id string, lg *logger, step func(float64)) error {
	deadline := time.Now().Add(120 * time.Second)
	stable := 0
	for time.Now().Before(deadline) {
		var c struct {
			State struct {
				Running    bool
				Restarting bool
				ExitCode   int
				Health     *struct{ Status string }
			}
		}
		if err := dc.Raw(ctx, "GET", docker.V+"/containers/"+id+"/json", nil, nil, &c); err != nil {
			return err
		}
		st := c.State
		switch {
		case !st.Running && !st.Restarting:
			return fmt.Errorf("neuer Container hat sich beendet (Exit-Code %d)", st.ExitCode)
		case st.Health != nil && st.Health.Status == "unhealthy":
			return errors.New("neuer Container meldet „unhealthy“")
		case st.Health != nil && st.Health.Status == "healthy":
			lg.f("Healthcheck ok")
			return nil
		case st.Health == nil && st.Running && !st.Restarting:
			stable++
			step(float64(stable) / 5)
			if stable >= 5 { // running without restarts for ~5 s
				lg.f("Container läuft stabil")
				return nil
			}
		default:
			stable = 0
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return errors.New("neuer Container wurde nicht rechtzeitig bereit")
}
