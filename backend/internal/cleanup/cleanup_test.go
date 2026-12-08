package cleanup

import (
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/hub"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/store"
)

func TestPreviewAndRun(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var calls []string
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path+" "+r.URL.Query().Get("filters"))
		mu.Unlock()
		switch r.URL.Path {
		case docker.V + "/system/df":
			w.Write([]byte(`{"Images":[{"Id":"sha256:aaaaaaaaaaaaaaaa","RepoTags":["nginx:1.25"],"Size":200,"SharedSize":50,"Containers":0},
			{"Id":"sha256:bbbbbbbbbbbbbbbb","RepoTags":["<none>:<none>"],"Size":80,"SharedSize":0,"Containers":0},
			{"Id":"sha256:cccccccccccccccc","RepoTags":["immich:v1"],"Size":900,"Containers":2}],
			"Volumes":[{"Name":"alt","UsageData":{"Size":1000,"RefCount":0}},{"Name":"db","UsageData":{"Size":5000,"RefCount":1}}],
			"BuildCache":[{"Size":300,"InUse":false},{"Size":10,"InUse":true}]}`))
		default:
			w.Write([]byte(`{"SpaceReclaimed":100}`))
		}
	})}
	go srv.Serve(ln)
	defer srv.Close()
	st, _ := store.Open(filepath.Join(dir, "db"))
	defer st.DB.Close()
	jm := jobs.New(st.DB, hub.New())
	s := &Service{St: st, DC: docker.New(sock), Jobs: jm}
	p, err := s.Look(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Images) != 2 || p.Images[0].Size != 150 || len(p.Dangling) != 1 || !strings.HasPrefix(p.Dangling[0].Name, "(ohne Namen)") || len(p.Volumes) != 1 || p.Volumes[0].Name != "alt" || p.BuildCache != 300 {
		t.Fatalf("%+v", p)
	}
	if _, err := s.Save(Config{Images: "everything"}); err == nil {
		t.Error("bad choice accepted")
	}
	c := s.Config()
	if c.Volumes {
		t.Error("volumes on by default")
	}
	c.Volumes = true
	info, err := s.Run(c, "manual", "t")
	if err != nil {
		t.Fatal(err)
	}
	jm.Wait()
	got, _, _ := jm.Get(info.ID)
	if got.Status != "succeeded" || s.Config().LastFreed != 300 {
		t.Errorf("%+v freed %d", got, s.Config().LastFreed)
	}
	all := strings.Join(calls, "\n")
	for _, want := range []string{`POST /v1.44/images/prune {"dangling":["false"]}`, `POST /v1.44/volumes/prune {"all":["true"]}`, "POST /v1.44/build/prune"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %s in\n%s", want, all)
		}
	}
}
