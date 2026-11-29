package printing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// HTTP API under /api/printing. Login and CSRF are checked by aspectrad before;
// isAdmin tells whether the user may change things (control, settings).

type Auth struct {
	IsAdmin func(r *http.Request) bool
	User    func(r *http.Request) string
	Audit   func(user, action, target string, err error)
}

type apiErr struct {
	code int
	msg  string
}

func (e *apiErr) Error() string { return e.msg }

func fail(code int, msg string) error { return &apiErr{code, msg} }

type hf func(w http.ResponseWriter, r *http.Request) error

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func decodeBody(r *http.Request, v any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v); err != nil {
		return fail(400, "ungültige Anfrage")
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, fail(400, "ungültige ID")
	}
	return id, nil
}

const prefix = "/api/printing"

// Handler serves the whole printing API.
func (s *Service) Handler(a Auth) http.Handler {
	mux := http.NewServeMux()
	h := func(pattern string, admin bool, fn hf) {
		method, path, _ := strings.Cut(pattern, " ")
		mux.HandleFunc(method+" "+prefix+path, func(w http.ResponseWriter, r *http.Request) {
			if admin && !a.IsAdmin(r) {
				writeJSON(w, 403, map[string]string{"error": "Nur für Administratoren"})
				return
			}
			err := fn(w, r)
			if admin && r.Method != http.MethodGet && a.Audit != nil {
				a.Audit(a.User(r), "printing."+strings.ToLower(r.Method)+" "+strings.TrimPrefix(r.URL.Path, prefix), "", err)
			}
			if err == nil {
				return
			}
			var ae *apiErr
			if errors.As(err, &ae) {
				writeJSON(w, ae.code, map[string]string{"error": ae.msg})
				return
			}
			s.log.Error("printing request failed", "path", r.URL.Path, "err", err)
			writeJSON(w, 500, map[string]string{"error": "interner Fehler"})
		})
	}
	ok := func(w http.ResponseWriter, v any) error { writeJSON(w, 200, v); return nil }

	h("GET /home", false, func(w http.ResponseWriter, r *http.Request) error { return ok(w, s.Card()) })

	// ---------- printers ----------
	withState := func(p Printer) map[string]any {
		live := s.Printers.Snapshot(p.ID)
		msgs := []ErrorText{}
		if live != nil && live.Status != nil {
			for _, c := range live.Status.Errors {
				msgs = append(msgs, describeError(c))
			}
		}
		return map[string]any{"id": p.ID, "name": p.Name, "host": p.Host, "serial": p.Serial, "source": p.Source, "live": live, "messages": msgs}
	}
	h("GET /printers", false, func(w http.ResponseWriter, r *http.Request) error {
		out := []map[string]any{}
		for _, p := range s.Printers.List() {
			out = append(out, withState(p))
		}
		return ok(w, out)
	})
	printer := func(r *http.Request) (*Printer, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		p := s.Printers.Get(id)
		if p == nil {
			return nil, fail(404, "Drucker nicht gefunden")
		}
		return p, nil
	}
	h("GET /printers/{id}", false, func(w http.ResponseWriter, r *http.Request) error {
		p, err := printer(r)
		if err != nil {
			return err
		}
		return ok(w, withState(*p))
	})
	savePrinter := func(w http.ResponseWriter, r *http.Request, id int64) error {
		var in PrinterInput
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		if err := validatePrinter(&in); err != nil {
			return err
		}
		if id == 0 {
			if in.AccessCode == "" && in.Source == "lan" {
				return fail(400, "Zugangscode fehlt (am Drucker unter Einstellungen → WLAN)")
			}
			for _, p := range s.Printers.List() {
				if p.Serial == in.Serial {
					return fail(409, "Dieser Drucker ist schon eingetragen")
				}
			}
		}
		nid, err := s.Printers.Save(in, id)
		if err != nil {
			return err
		}
		writeJSON(w, map[bool]int{true: 201, false: 200}[id == 0], withState(*s.Printers.Get(nid)))
		return nil
	}
	h("POST /printers", true, func(w http.ResponseWriter, r *http.Request) error { return savePrinter(w, r, 0) })
	h("PUT /printers/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		p, err := printer(r)
		if err != nil {
			return err
		}
		return savePrinter(w, r, p.ID)
	})
	h("DELETE /printers/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if !s.Printers.Remove(id) {
			return fail(404, "Drucker nicht gefunden")
		}
		return ok(w, map[string]bool{"ok": true})
	})
	h("GET /printers/{id}/temperatures", false, func(w http.ResponseWriter, r *http.Request) error {
		p, err := printer(r)
		if err != nil {
			return err
		}
		hours := r.URL.Query().Get("hours")
		if hours == "" {
			hours = "6"
		}
		if !slices.Contains([]string{"6", "24", "168"}, hours) {
			return fail(400, "ungültiger Zeitraum")
		}
		n, _ := strconv.Atoi(hours)
		return ok(w, s.temperatureHistory(p.ID, n))
	})
	h("GET /printers/{id}/errors", false, func(w http.ResponseWriter, r *http.Request) error {
		p, err := printer(r)
		if err != nil {
			return err
		}
		return ok(w, s.listErrors(p.ID))
	})
	h("POST /printers/{id}/command", true, func(w http.ResponseWriter, r *http.Request) error {
		p, err := printer(r)
		if err != nil {
			return err
		}
		var in struct {
			Action string `json:"action"`
			On     bool   `json:"on"`
			Level  int    `json:"level"`
		}
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		conn, live := s.Printers.Conn(p.ID), s.Printers.Snapshot(p.ID)
		if conn == nil || live == nil || live.Connection != "online" {
			return fail(409, "printer-offline")
		}
		// over the Bambu account Bambu lets other programs switch the light, nothing else
		if in.Action != "light" && p.Source == "cloud" {
			return fail(409, "cloud-readonly")
		}
		var cmd obj
		switch in.Action {
		case "pause", "resume", "stop":
			cmd = printCommand(in.Action, "")
		case "light":
			cmd = lightCommand(in.On)
		case "speed":
			if in.Level < 1 || in.Level > 4 {
				return fail(400, "Stufe 1–4")
			}
			cmd = printCommand("print_speed", strconv.Itoa(in.Level))
		default:
			return fail(400, "unbekannte Aktion")
		}
		if err := conn.Send(cmd); err != nil {
			return fail(409, "printer-offline")
		}
		writeJSON(w, 202, map[string]bool{"ok": true})
		return nil
	})

	// ---------- camera ----------
	h("GET /printers/{id}/camera", false, func(w http.ResponseWriter, r *http.Request) error {
		p, err := printer(r)
		if err != nil {
			return err
		}
		return ok(w, s.CameraStatus(p.ID))
	})
	h("GET /printers/{id}/camera.jpg", false, func(w http.ResponseWriter, r *http.Request) error {
		p, err := printer(r)
		if err != nil {
			return err
		}
		if s.Printers.Access(p.ID) == nil {
			return fail(409, "Keine Adresse im Heimnetz für die Kamera")
		}
		jpeg := s.cameras.Snapshot(p.ID, 10*time.Second)
		if jpeg == nil {
			return fail(504, "Kamera antwortet nicht")
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(jpeg)
		return nil
	})
	h("GET /printers/{id}/camera.mjpeg", false, func(w http.ResponseWriter, r *http.Request) error {
		p, err := printer(r)
		if err != nil {
			return err
		}
		fl, okf := w.(http.Flusher)
		if !okf || s.Printers.Access(p.ID) == nil {
			return fail(409, "Kamera nicht verfügbar")
		}
		const boundary = "aspectra-frame"
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary="+boundary)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(200)
		fmt.Fprintf(w, "--%s\r\n", boundary)
		fl.Flush()
		frames := make(chan []byte, 2)
		stop := s.cameras.Watch(p.ID, func(j []byte) {
			select {
			case frames <- j:
			default: // a slow viewer misses frames instead of piling them up
			}
		})
		if stop == nil {
			return nil
		}
		defer stop()
		for {
			select {
			case <-r.Context().Done():
				return nil
			case j := <-frames:
				// the boundary right after each picture: browsers show a part once the next boundary is there
				if _, err := fmt.Fprintf(w, "Content-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(j)); err != nil {
					return nil
				}
				w.Write(j)
				fmt.Fprintf(w, "\r\n--%s\r\n", boundary)
				fl.Flush()
			}
		}
	})

	// ---------- timelapses ----------
	videosOf := func(id int64, fresh bool) ([]RemoteVideo, error) {
		s.mu.Lock()
		c, has := s.tlCache[id]
		s.mu.Unlock()
		if has && !fresh && time.Since(c.at) < 5*time.Minute {
			return c.videos, nil
		}
		acc := s.Printers.Access(id)
		if acc == nil {
			return []RemoteVideo{}, nil
		}
		ctx, cancel := context.WithTimeout(r0(), 60*time.Second)
		defer cancel()
		v, err := s.ftp.Timelapses(ctx, *acc)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.tlCache[id] = tlCache{time.Now(), v}
		s.mu.Unlock()
		return v, nil
	}
	h("GET /printers/{id}/timelapses", false, func(w http.ResponseWriter, r *http.Request) error {
		p, err := printer(r)
		if err != nil {
			return err
		}
		v, err := videosOf(p.ID, r.URL.Query().Has("fresh"))
		if err != nil {
			return fail(502, "printer-offline")
		}
		slices.SortFunc(v, func(a, b RemoteVideo) int { return int(deref(b.ModifiedAt) - deref(a.ModifiedAt)) })
		return ok(w, v)
	})
	videoName := regexp.MustCompile(`^[\w .-]+\.(mp4|avi)$`)
	h("GET /printers/{id}/timelapses/{name}", false, func(w http.ResponseWriter, r *http.Request) error {
		p, err := printer(r)
		if err != nil {
			return err
		}
		name := r.PathValue("name")
		acc := s.Printers.Access(p.ID)
		if acc == nil || !videoName.MatchString(name) {
			return fail(404, "nicht gefunden")
		}
		vs, _ := videosOf(p.ID, false)
		var known *RemoteVideo
		for i := range vs {
			if vs[i].Name == name {
				known = &vs[i]
			}
		}
		if known == nil {
			return fail(404, "nicht gefunden")
		}
		ctype := "video/mp4"
		if strings.HasSuffix(strings.ToLower(name), ".avi") {
			ctype = "video/x-msvideo"
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Content-Length", strconv.FormatInt(known.Size, 10))
		w.Header().Set("Content-Disposition", `inline; filename="`+name+`"`)
		if err := s.ftp.Stream(r.Context(), *acc, name, w); err != nil {
			s.log.Warn("streaming the timelapse failed", "err", err)
		}
		return nil
	})
	h("GET /prints/{id}/timelapse", false, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		p := s.getPrint(id)
		if p == nil {
			return fail(404, "nicht gefunden")
		}
		if p.PrinterID == nil || p.EndedAt == nil {
			return ok(w, map[string]any{"video": nil})
		}
		vs, err := videosOf(*p.PrinterID, false)
		if err != nil {
			return ok(w, map[string]any{"video": nil, "unreachable": true})
		}
		// written between the start and shortly after the end of the print
		for _, v := range vs {
			if v.ModifiedAt != nil && *v.ModifiedAt >= p.StartedAt && *v.ModifiedAt <= *p.EndedAt+15*60_000 {
				return ok(w, map[string]any{"video": map[string]any{"name": v.Name, "size": v.Size, "modifiedAt": v.ModifiedAt, "printerId": *p.PrinterID}})
			}
		}
		return ok(w, map[string]any{"video": nil})
	})

	s.archiveRoutes(h, ok)
	s.libraryRoutes(h, ok)
	s.settingsRoutes(h, ok)
	return mux
}

func r0() context.Context { return context.Background() }

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

var (
	hostRe   = regexp.MustCompile(`^[A-Za-z0-9.-]{0,120}$`)
	serialRe = regexp.MustCompile(`^[A-Z0-9]{8,20}$`)
	codeRe   = regexp.MustCompile(`^[A-Za-z0-9]{0,16}$`)
)

func validatePrinter(in *PrinterInput) error {
	in.Name, in.Host, in.Serial, in.AccessCode = strings.TrimSpace(in.Name), strings.TrimSpace(in.Host), strings.ToUpper(strings.TrimSpace(in.Serial)), strings.TrimSpace(in.AccessCode)
	if in.Source == "" {
		in.Source = "lan"
	}
	switch {
	case in.Name == "" || len([]rune(in.Name)) > 40:
		return fail(400, "Name: 1–40 Zeichen")
	case in.Source != "lan" && in.Source != "cloud":
		return fail(400, "ungültige Quelle")
	case !hostRe.MatchString(in.Host) || (in.Source == "lan" && in.Host == ""):
		return fail(400, "IP-Adresse oder Hostname angeben")
	case !serialRe.MatchString(in.Serial):
		return fail(400, "Seriennummer wie auf dem Drucker (Großbuchstaben und Ziffern)")
	case !codeRe.MatchString(in.AccessCode):
		return fail(400, "Zugangscode: bis zu 16 Buchstaben und Ziffern")
	}
	return nil
}

func serveFile(w http.ResponseWriter, path, ctype, disposition string) error {
	f, err := os.Open(path)
	if err != nil {
		return fail(404, "nicht gefunden")
	}
	defer f.Close()
	w.Header().Set("Content-Type", ctype)
	if disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	} else {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	}
	io.Copy(w, f)
	return nil
}
