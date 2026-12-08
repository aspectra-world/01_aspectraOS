package calendar

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

const ics = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" +
	"BEGIN:VEVENT\r\nUID:a\r\nDTSTART;TZID=Europe/Berlin:20261201T180000\r\nDTEND;TZID=Europe/Berlin:20261201T190000\r\nSUMMARY:Elternabend\\, Schule\r\nLOCATION:Aula\r\n" +
	"BEGIN:VALARM\r\nTRIGGER:-PT15M\r\nSUMMARY:alarm\r\nEND:VALARM\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:b\r\nDTSTART;VALUE=DATE:20261203\r\nSUMMARY:Biotonne\r\nRRULE:FREQ=WEEKLY;INTERVAL=2;COUNT=4\r\nEXDATE;VALUE=DATE:20261217\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:c\r\nDTSTART:20261207T080000Z\r\nDURATION:PT30M\r\nSUMMARY:Standup mit einem sehr langen Titel der\r\n  umgebrochen ist\r\nRRULE:FREQ=WEEKLY;BYDAY=MO,WE,FR;UNTIL=20261211T235959Z\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:c\r\nRECURRENCE-ID:20261209T080000Z\r\nDTSTART:20261209T100000Z\r\nDTEND:20261209T103000Z\r\nSUMMARY:Standup (verschoben)\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:d\r\nDTSTART;VALUE=DATE:20261208\r\nSUMMARY:Papier\r\nRRULE:FREQ=MONTHLY;BYDAY=2TU\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:e\r\nDTSTART;VALUE=DATE:20260110\r\nSUMMARY:Geburtstag Oma\r\nRRULE:FREQ=YEARLY\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:f\r\nDTSTART:20261202T120000Z\r\nSUMMARY:Abgesagt\r\nSTATUS:CANCELLED\r\nEND:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

func titles(evs []Event) string {
	var s []string
	for _, e := range evs {
		s = append(s, e.Start.In(berlin).Format("01-02 15:04")+" "+e.Title)
	}
	return strings.Join(s, "|")
}

func TestExpand(t *testing.T) {
	evs := parseICS(strings.NewReader(ics), berlin)
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, berlin)
	got := titles(expand(evs, from, from.AddDate(0, 2, 0)))
	want := "12-01 18:00 Elternabend, Schule|12-03 00:00 Biotonne|12-07 09:00 Standup mit einem sehr langen Titel der umgebrochen ist|" +
		"12-08 00:00 Papier|12-09 11:00 Standup (verschoben)|12-11 09:00 Standup mit einem sehr langen Titel der umgebrochen ist|" +
		"12-31 00:00 Biotonne|01-10 00:00 Geburtstag Oma|01-12 00:00 Papier|01-14 00:00 Biotonne"
	// expand is not sorted; Events sorts – compare as sets
	gs, ws := strings.Split(got, "|"), strings.Split(want, "|")
	if len(gs) != len(ws) {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(gs, "\n"), strings.Join(ws, "\n"))
	}
	for _, w := range ws {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in\n%s", w, strings.Join(gs, "\n"))
		}
	}
}

func TestNthWeekday(t *testing.T) {
	if d := nthWeekday(2026, 12, time.Friday, -1, berlin); d != 25 {
		t.Errorf("last Friday of Dec 2026: %d", d)
	}
	if d := nthWeekday(2026, 12, time.Tuesday, 2, berlin); d != 8 {
		t.Errorf("2nd Tuesday: %d", d)
	}
	if d := nthWeekday(2026, 2, time.Monday, 5, berlin); d != 0 {
		t.Errorf("5th Monday Feb: %d", d)
	}
}

func TestWasteKind(t *testing.T) {
	for title, want := range map[string]string{"Biotonne": "bio", "Restmüll 14-tägig": "rest", "Gelber Sack": "gelb", "Altpapier": "papier", "Sperrmüll auf Abruf": "sperr", "Altglas": "glas", "Feiertag": ""} {
		if got := WasteKind(title); got != want {
			t.Errorf("%s: %q", title, got)
		}
	}
}

func TestServiceFetchAuthCacheAndSecrets(t *testing.T) {
	hits := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if u, p, _ := r.BasicAuth(); u != "robin" || p != "app-pass" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(ics))
	}))
	defer ts.Close()
	st, _ := store.Open(filepath.Join(t.TempDir(), "db"))
	defer st.DB.Close()
	s := New(st)
	s.Local = berlin
	pub, err := s.Save([]Source{{ID: "muell1", Name: "Müll", Kind: "waste", URL: ts.URL + "/secret-token.ics", User: "robin", Password: "app-pass"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pub[0].URL, "secret-token") || pub[0].Password != mask {
		t.Errorf("secrets visible: %+v", pub[0])
	}
	if _, err := s.Save(pub); err != nil || s.Sources()[0].URL != ts.URL+"/secret-token.ics" || s.Sources()[0].Password != "app-pass" {
		t.Errorf("secret lost: %v %+v", err, s.Sources())
	}
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, berlin)
	evs, probs := s.Events(context.Background(), "waste", from, from.AddDate(0, 0, 14))
	if len(probs) != 0 || len(evs) == 0 || evs[0].Title != "Elternabend, Schule" || evs[1].Waste != "bio" || evs[0].Source != "Müll" {
		t.Fatalf("%v %+v", probs, evs)
	}
	s.Events(context.Background(), "", from, from.AddDate(0, 0, 14))
	if hits != 1 {
		t.Errorf("not cached: %d", hits)
	}
	if evs, _ := s.Events(context.Background(), "calendar", from, from.AddDate(0, 0, 14)); len(evs) != 0 {
		t.Error("kind filter")
	}
	s.Save([]Source{{ID: "muell1", Name: "Müll", Kind: "waste", URL: ts.URL + "/x.ics", User: "robin", Password: "falsch"}})
	if _, probs := s.Events(context.Background(), "", from, from.AddDate(0, 0, 1)); len(probs) != 1 || probs[0].Error != "Zugang abgelehnt" {
		t.Errorf("auth problem: %+v", probs)
	}
	for name, src := range map[string]Source{
		"scheme": {ID: "aaaa", Name: "x", Kind: "calendar", URL: "file:///etc/passwd"},
		"kind":   {ID: "aaaa", Name: "x", Kind: "todo", URL: "https://x"},
		"id":     {ID: "../x", Name: "x", Kind: "calendar", URL: "https://x"},
		"creds":  {ID: "aaaa", Name: "x", Kind: "calendar", URL: "https://u:p@x"},
	} {
		if _, err := s.Save([]Source{src}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := s.Save([]Source{{ID: "aaaa", Name: "Google", Kind: "calendar", URL: "webcal://calendar.example.com/x.ics"}}); err != nil || s.Sources()[0].URL != "https://calendar.example.com/x.ics" {
		t.Errorf("webcal: %v", err)
	}
}

func TestAddToNextcloud(t *testing.T) {
	var got string
	var path string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "robin" || p != "pw" {
			w.WriteHeader(401)
			return
		}
		if r.Method == "PUT" {
			b, _ := io.ReadAll(r.Body)
			got, path = string(b), r.URL.Path
			w.WriteHeader(201)
			return
		}
		w.Write([]byte(ics))
	}))
	defer ts.Close()
	st, _ := store.Open(filepath.Join(t.TempDir(), "db"))
	defer st.DB.Close()
	s := New(st)
	s.Local = berlin
	s.Save([]Source{{ID: "fam1", Name: "Familie", Kind: "calendar", URL: ts.URL + "/remote.php/dav/calendars/robin/familie?export", User: "robin", Password: "pw"},
		{ID: "goog", Name: "Google", Kind: "calendar", URL: ts.URL + "/basic.ics"}})
	if w := s.Writable(); len(w) != 1 || w[0] != "fam1" {
		t.Fatalf("writable %v", w)
	}
	start := time.Date(2026, 12, 24, 18, 0, 0, 0, berlin)
	if err := s.Add(context.Background(), NewEvent{Source: "fam1", Title: "Bescherung, mit Oma", Start: start}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(path, "/remote.php/dav/calendars/robin/familie/") || !strings.HasSuffix(path, "@aspectraos.ics") ||
		!strings.Contains(got, "DTSTART:20261224T170000Z") || !strings.Contains(got, "DTEND:20261224T180000Z") || !strings.Contains(got, `SUMMARY:Bescherung\, mit Oma`) {
		t.Errorf("%s\n%s", path, got)
	}
	s.Add(context.Background(), NewEvent{Source: "fam1", Title: "Urlaub", Start: start, AllDay: true})
	if !strings.Contains(got, "DTSTART;VALUE=DATE:20261224") || !strings.Contains(got, "DTEND;VALUE=DATE:20261225") {
		t.Errorf("all day %s", got)
	}
	if err := s.Add(context.Background(), NewEvent{Source: "goog", Title: "x", Start: start}); err == nil {
		t.Error("read-only source written")
	}
}
