package api

// A stack is what belongs together on a Docker engine (an app, a Compose
// project, a single container). The Docker page shows its containers' output
// as one terminal and starts, stops and restarts it as a whole.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/docker"
)

const maxStack = 40

const agentStop = "Der aspectra-agent hält die Verbindung zu diesem Host – gestoppt käme er von hier aus nicht wieder"

func stackIDs(ids []string) ([]string, error) {
	if len(ids) == 0 || len(ids) > maxStack {
		return nil, bad(fmt.Sprintf("1–%d Container", maxStack))
	}
	for _, id := range ids {
		if !docker.ValidID(id) {
			return nil, bad("ungültige Container-ID")
		}
	}
	return ids, nil
}

// logEvent is one line of the terminal. Kind "state" is about the container
// itself (started, stopped); everything else is its output.
type logEvent struct {
	ID     string `json:"id"`
	Stream string `json:"stream"` // stdout | stderr | state | error
	Line   string `json:"line"`
}

// stackLogs streams the output of several containers as Server-Sent Events.
// It stays on when a container stops and picks it up again when it starts, so
// a restart can be watched from the last word to the first.
func (s *Server) stackLogs(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	dc, _, err := s.dockerFor(r)
	if err != nil {
		return err
	}
	ids, err := stackIDs(strings.Split(r.URL.Query().Get("ids"), ","))
	if err != nil {
		return err
	}
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	if tail <= 0 || tail > 1000 {
		tail = 200
	}
	fl, okf := w.(http.Flusher)
	if !okf {
		return errors.New("streaming nicht unterstützt")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fl.Flush()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	ch := make(chan logEvent, 256)
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func() { defer wg.Done(); followContainer(ctx, dc, id, tail, 1500*time.Millisecond, ch) }()
	}
	go func() { wg.Wait(); close(ch) }()
	beat := time.NewTicker(20 * time.Second)
	defer beat.Stop()
	for {
		select {
		case e, more := <-ch:
			if !more {
				return nil
			}
			b, _ := json.Marshal(e)
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				return nil
			}
			if len(ch) == 0 { // a burst goes out in one piece
				fl.Flush()
			}
		case <-beat.C:
			if _, err := fmt.Fprint(w, ": \n\n"); err != nil {
				return nil
			}
			fl.Flush()
		case <-ctx.Done():
			return nil
		}
	}
}

// followContainer sends a container's output to ch until ctx ends or the
// container is gone.
func followContainer(ctx context.Context, dc *docker.Client, id string, tail int, poll time.Duration, ch chan<- logEvent) {
	send := func(stream, line string) error {
		select {
		case ch <- logEvent{id, stream, line}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	wait := func() bool {
		select {
		case <-time.After(poll):
			return true
		case <-ctx.Done():
			return false
		}
	}
	var last string // time stamp of the last line shown
	first, down, started := true, "", ""
	for ctx.Err() == nil {
		c, err := dc.Inspect(ctx, id)
		if docker.IsNotFound(err) {
			send("state", "Container entfernt")
			return
		}
		if err != nil {
			if ctx.Err() == nil && down != "x" {
				down = "x"
				send("error", err.Error())
			}
			if !wait() {
				return
			}
			continue
		}
		if !first && !c.State.Running {
			if down != "stopped" {
				down = "stopped"
				send("state", fmt.Sprintf("Container gestoppt (Exit-Code %d)", c.State.ExitCode))
			}
			if !wait() {
				return
			}
			continue
		}
		if !first && c.State.StartedAt != started { // otherwise only the connection had dropped
			send("state", "Container gestartet")
		}
		down, started = "", c.State.StartedAt
		since := ""
		if last != "" {
			since = last
		} else if !first {
			since = c.State.StartedAt
		}
		err = dc.LogsSince(ctx, id, tail, unixTime(since), c.State.Running, func(stream, line string) error {
			ts, _, _ := strings.Cut(line, " ")
			if len(ts) >= 20 && ts[4] == '-' {
				if ts <= last { // the last line again: since includes it
					return nil
				}
				last = ts
			}
			return send(stream, line)
		})
		if err != nil && ctx.Err() == nil {
			send("error", err.Error())
		}
		if first && !c.State.Running {
			down = "stopped"
			send("state", fmt.Sprintf("Container gestoppt (Exit-Code %d)", c.State.ExitCode))
		}
		first = false
		if !wait() {
			return
		}
	}
}

// unixTime turns Docker's time stamp into what its since parameter wants.
func unixTime(ts string) string {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d.%09d", t.Unix(), t.Nanosecond())
}

// stackAction starts, stops or restarts the containers of a stack, those that
// others depend on first (Compose notes the order in a label), when stopping last.
func (s *Server) stackAction(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	dc, remote, err := s.dockerFor(r)
	if err != nil {
		return err
	}
	a := r.PathValue("action")
	if a != "start" && a != "stop" && a != "restart" {
		return bad("unbekannte Aktion")
	}
	var in struct {
		IDs []string `json:"ids"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	ids, err := stackIDs(in.IDs)
	if err != nil {
		return err
	}
	// not tied to the request: closing the page must not leave half a stack down
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
	defer cancel()
	all, err := dc.Containers(ctx)
	if err != nil {
		return err
	}
	list := []docker.ContainerSummary{}
	for _, c := range all {
		if slices.Contains(ids, c.ID) {
			if remote && a == "stop" && isAgent(c) {
				return bad(agentStop)
			}
			list = append(list, c)
		}
	}
	list = startOrder(list)
	if a == "stop" {
		slices.Reverse(list)
	}
	failed := []string{}
	for _, c := range list {
		if (a == "start") == (c.State == "running") && a != "restart" {
			continue
		}
		if err := dc.ContainerAction(ctx, c.ID, a); err != nil {
			failed = append(failed, toView(c).Name+": "+err.Error())
		}
	}
	err = nil
	if len(failed) > 0 {
		err = errors.New(strings.Join(failed, "\n"))
	}
	s.Audit.Record(user(sess), "stack."+a, strings.Join(ids, ","), err, "host="+r.URL.Query().Get("host"))
	if err != nil {
		return conflict(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func isAgent(c docker.ContainerSummary) bool {
	return strings.Contains(c.Image, "aspectra-agent") || strings.Contains(c.Labels["org.opencontainers.image.description"], "aspectra-agent")
}

// startOrder sorts containers so that each comes after those it depends on
// (label com.docker.compose.depends_on: "db:service_healthy:false,cache:…").
func startOrder(cs []docker.ContainerSummary) []docker.ContainerSummary {
	out := make([]docker.ContainerSummary, 0, len(cs))
	seen := map[string]bool{}
	var add func(c docker.ContainerSummary)
	add = func(c docker.ContainerSummary) {
		if seen[c.ID] {
			return
		}
		seen[c.ID] = true
		for _, d := range strings.Split(c.Labels["com.docker.compose.depends_on"], ",") {
			name, _, _ := strings.Cut(d, ":")
			for _, o := range cs {
				if name != "" && o.Labels["com.docker.compose.service"] == name && o.Labels["com.docker.compose.project"] == c.Labels["com.docker.compose.project"] {
					add(o)
				}
			}
		}
		out = append(out, c)
	}
	for _, c := range cs {
		add(c)
	}
	return out
}
