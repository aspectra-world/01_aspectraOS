package files

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"aspectra.local/aspectrad/internal/store"
	"golang.org/x/net/webdav"
)

// fakeNextcloud serves WebDAV under /remote.php/dav/files/robin plus the
// login flow, previews and the share API.
func fakeNextcloud(t *testing.T) *httptest.Server {
	dav := &webdav.Handler{Prefix: "/remote.php/dav/files/robin", FileSystem: webdav.NewMemFS(), LockSystem: webdav.NewMemLS()}
	var ts *httptest.Server
	polls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/remote.php/dav/files/robin/", func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "robin" || p != "app-pass" {
			w.WriteHeader(401)
			return
		}
		dav.ServeHTTP(w, r)
	})
	mux.HandleFunc("POST /index.php/login/v2", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"poll": map[string]string{"token": "tok", "endpoint": ts.URL + "/login/v2/poll"}, "login": ts.URL + "/login/v2/flow/abc"})
	})
	mux.HandleFunc("POST /login/v2/poll", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if polls++; polls == 1 || r.Form.Get("token") != "tok" {
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"server": ts.URL, "loginName": "robin", "appPassword": "app-pass"})
	})
	mux.HandleFunc("GET /index.php/core/preview", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("png" + r.URL.Query().Get("fileId")))
	})
	mux.HandleFunc("POST /ocs/v2.php/apps/files_sharing/api/v1/shares", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Header.Get("OCS-APIRequest") != "true" || r.Form.Get("shareType") != "3" {
			w.WriteHeader(400)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"ocs": map[string]any{"data": map[string]string{"url": ts.URL + "/s/AbC" + r.Form.Get("path")}}})
	})
	ts = httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func TestNextcloudFiles(t *testing.T) {
	nc := fakeNextcloud(t)
	st, _ := store.Open(filepath.Join(t.TempDir(), "db"))
	defer st.DB.Close()
	s := New(st)
	ctx := context.Background()
	if _, err := s.List(ctx, 1, "/"); err != ErrNotConnected {
		t.Fatal(err)
	}
	// login flow
	login, err := s.LoginStart(ctx, 1, nc.URL)
	if err != nil || !strings.HasSuffix(login, "/login/v2/flow/abc") {
		t.Fatal(login, err)
	}
	if done, err := s.LoginPoll(ctx, 1); done || err != nil {
		t.Fatal("first poll should be pending", err)
	}
	if done, err := s.LoginPoll(ctx, 1); !done || err != nil {
		t.Fatal("login", err)
	}
	if c, ok := s.Status(1); !ok || c.User != "robin" || c.Password != "" {
		t.Errorf("status %+v", c)
	}
	if _, ok := s.Status(2); ok {
		t.Error("other user connected")
	}

	if err := s.Mkdir(ctx, 1, "/Fotos 2026"); err != nil {
		t.Fatal(err)
	}
	if err := s.Upload(ctx, 1, "/Fotos 2026/Strand & Meer.txt", strings.NewReader("hallo"), 5, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Upload(ctx, 1, "/Fotos 2026/Strand & Meer.txt", strings.NewReader("x"), 1, false); err != ErrExists {
		t.Errorf("overwrite without asking: %v", err)
	}
	if err := s.Upload(ctx, 1, "/Fotos 2026/Strand & Meer.txt", strings.NewReader("hallo!"), 6, true); err != nil {
		t.Error(err)
	}
	ls, err := s.List(ctx, 1, "/")
	if err != nil || len(ls) != 1 || !ls[0].Dir || ls[0].Name != "Fotos 2026" {
		t.Fatalf("%v %+v", err, ls)
	}
	ls, _ = s.List(ctx, 1, "/Fotos 2026")
	if len(ls) != 1 || ls[0].Name != "Strand & Meer.txt" || ls[0].Size != 6 || ls[0].Path != "/Fotos 2026/Strand & Meer.txt" || ls[0].Modified == 0 {
		t.Fatalf("%+v", ls)
	}

	// download (inline only for safe types)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/x", nil)
	if err := s.Download(rec, req, 1, "/Fotos 2026/Strand & Meer.txt", true); err != nil {
		t.Fatal(err)
	}
	if rec.Body.String() != "hallo!" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline") || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("download %q %v", rec.Body.String(), rec.Header())
	}
	rec = httptest.NewRecorder()
	req.Header.Set("Range", "bytes=0-1")
	s.Download(rec, req, 1, "/Fotos 2026/Strand & Meer.txt", false)
	if rec.Code != 206 || rec.Body.String() != "ha" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("range %d %q", rec.Code, rec.Body.String())
	}

	if err := s.Move(ctx, 1, "/Fotos 2026/Strand & Meer.txt", "/Strand.txt"); err != nil {
		t.Fatal(err)
	}
	if err := s.Move(ctx, 1, "/Fotos 2026", "/Fotos 2026/innen"); err != ErrBadPath {
		t.Errorf("move into itself: %v", err)
	}
	if u, err := s.Share(ctx, 1, "/Strand.txt", 7); err != nil || !strings.HasSuffix(u, "/s/AbC/Strand.txt") {
		t.Errorf("share %q %v", u, err)
	}
	rec = httptest.NewRecorder()
	if err := s.Preview(rec, httptest.NewRequest("GET", "/x", nil), 1, "42", 256); err != nil || rec.Body.String() != "png42" {
		t.Errorf("preview %v %q", err, rec.Body.String())
	}
	if err := s.Preview(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil), 1, "1&x=y", 256); err == nil {
		t.Error("bad file id accepted")
	}
	if err := s.Delete(ctx, 1, []string{"/Strand.txt", "/Fotos 2026"}); err != nil {
		t.Fatal(err)
	}
	if ls, _ := s.List(ctx, 1, "/"); len(ls) != 0 {
		t.Errorf("not deleted: %+v", ls)
	}
	for _, p := range []string{"/../etc", "/a/../../b", "/x\x00"} {
		if _, err := s.List(ctx, 1, p); err != ErrBadPath {
			t.Errorf("%q: %v", p, err)
		}
	}
	if err := s.Delete(ctx, 1, []string{"/"}); err != ErrBadPath {
		t.Error("root delete allowed")
	}

	// wrong password is reported, not saved
	if _, err := s.Save(ctx, 3, Config{Kind: "nextcloud", URL: nc.URL, User: "robin", Password: "falsch"}); err != ErrAuth {
		t.Errorf("wrong password: %v", err)
	}
	if _, ok := s.Status(3); ok {
		t.Error("bad credentials saved")
	}
	// generic WebDAV root
	if _, err := s.Save(ctx, 4, Config{Kind: "webdav", URL: nc.URL + "/remote.php/dav/files/robin", User: "robin", Password: "app-pass"}); err != nil {
		t.Errorf("webdav: %v", err)
	}
	s.Disconnect(ctx, 1)
	if _, ok := s.Status(1); ok {
		t.Error("still connected")
	}
	_ = io.Discard
}
