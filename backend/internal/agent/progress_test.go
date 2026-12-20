package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"aspectra.local/aspectrad/internal/docker"
)

// updateEngine plays a Docker engine for one container update: its pull sends
// layer progress, the new container runs right away.
func updateEngine(t *testing.T) string {
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	const cid = "abcdef123456"
	var mu sync.Mutex
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		p := strings.TrimPrefix(r.URL.Path, "/v1.44")
		switch {
		case r.Method == "GET" && p == "/containers/"+cid+"/json":
			fmt.Fprintf(w, `{"Id":"%s","Name":"/web","Image":"sha256:old","Config":{"Image":"nginx:1"},"HostConfig":{},"State":{"Running":true}}`, cid)
		case r.Method == "POST" && p == "/images/create":
			fl := w.(http.Flusher)
			for _, l := range []string{
				`{"status":"Pulling fs layer","id":"aaaaaaaaaaaa"}`, `{"status":"Pulling fs layer","id":"bbbbbbbbbbbb"}`,
				`{"status":"Downloading","id":"aaaaaaaaaaaa","progressDetail":{"current":50,"total":100}}`,
				`{"status":"Pull complete","id":"aaaaaaaaaaaa"}`,
				`{"status":"Downloading","id":"bbbbbbbbbbbb","progressDetail":{"current":80,"total":100}}`,
				`{"status":"Pull complete","id":"bbbbbbbbbbbb"}`,
			} {
				io.WriteString(w, l+"\n")
				fl.Flush()
			}
		case r.Method == "GET" && p == "/images/nginx:1/json":
			io.WriteString(w, `{"Id":"sha256:new","Config":{}}`)
		case r.Method == "GET" && p == "/images/sha256:old/json":
			io.WriteString(w, `{"Id":"sha256:old","Config":{}}`)
		case r.Method == "POST" && p == "/containers/create":
			io.WriteString(w, `{"Id":"newnew123456"}`)
		case r.Method == "GET" && p == "/containers/newnew123456/json":
			io.WriteString(w, `{"State":{"Running":true}}`)
		case r.Method == "POST" || r.Method == "DELETE":
			w.WriteHeader(204)
		default:
			http.Error(w, `{"message":"not found"}`, 404)
		}
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return sock
}

func TestUpdateStreamsProgress(t *testing.T) {
	if testing.Short() {
		t.Skip("waits ~5 s for the container to run stably")
	}
	s := &Server{Socket: updateEngine(t), Token: func() string { return "secret" }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	req, _ := http.NewRequest("POST", ts.URL+"/aspectra/v1/containers/abcdef123456/update?progress=1", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var steps []UpdateStep
	var res *UpdateResult
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		var line struct {
			Progress *UpdateStep   `json:"progress"`
			Result   *UpdateResult `json:"result"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		if line.Progress != nil {
			steps = append(steps, *line.Progress)
		}
		if line.Result != nil {
			res = line.Result
		}
	}
	if res == nil || !res.Updated || res.Error != "" {
		t.Fatalf("result %+v", res)
	}
	pulls, last := 0, 0
	for _, st := range steps {
		if st.Pct < last {
			t.Fatalf("progress went back: %+v", steps)
		}
		last = st.Pct
		if st.Step == "Image laden" && st.Pct > 5 && st.Pct < 70 {
			pulls++
		}
	}
	if pulls < 2 || last < 95 {
		t.Fatalf("too few steps while pulling / did not finish: %+v", steps)
	}
}

// the same over the client aspectraOS uses (path as given, as with Raw)
func TestUpdateOverClient(t *testing.T) {
	if testing.Short() {
		t.Skip("waits ~5 s")
	}
	s := &Server{Socket: updateEngine(t), Token: func() string { return "secret" }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	c := docker.NewHTTP(ts.URL, "secret")
	resp, err := c.Stream(context.Background(), "POST", "/aspectra/v1/containers/abcdef123456/update", url.Values{"progress": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), `"progress"`) || !strings.Contains(string(b), `"result"`) {
		t.Fatalf("answer %s", b)
	}
}
