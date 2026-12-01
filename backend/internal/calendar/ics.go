// Package calendar reads iCal subscriptions (Nextcloud, Google, waste
// collection calendars) and expands them into events for the wall tablet.
package calendar

import (
	"bufio"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Event is one occurrence.
type Event struct {
	Source   string    `json:"source"`
	Title    string    `json:"title"`
	Location string    `json:"location,omitempty"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	AllDay   bool      `json:"allDay"`
	Color    string    `json:"color,omitempty"`
	Waste    string    `json:"waste,omitempty"` // bio | rest | papier | gelb | glas | sperr | schadstoff
}

type vevent struct {
	uid, summary, location string
	start, end             time.Time
	allDay                 bool
	rrule                  map[string]string
	exdates                []time.Time
	recurrenceID           time.Time
	cancelled              bool
}

type prop struct {
	name   string
	params map[string]string
	value  string
}

func parseLine(l string) (prop, bool) {
	// NAME;PARAM=VALUE;PARAM="x:y":VALUE – the first colon outside quotes ends the parameters
	inQ := false
	i := -1
	for k, c := range l {
		if c == '"' {
			inQ = !inQ
		} else if c == ':' && !inQ {
			i = k
			break
		}
	}
	if i < 0 {
		return prop{}, false
	}
	head, val := l[:i], l[i+1:]
	parts := strings.Split(head, ";")
	p := prop{name: strings.ToUpper(parts[0]), params: map[string]string{}, value: val}
	for _, x := range parts[1:] {
		k, v, _ := strings.Cut(x, "=")
		p.params[strings.ToUpper(k)] = strings.Trim(v, `"`)
	}
	return p, true
}

func unescape(s string) string {
	r := strings.NewReplacer(`\n`, "\n", `\N`, "\n", `\,`, ",", `\;`, ";", `\\`, `\`)
	return strings.TrimSpace(r.Replace(s))
}

// parseTime reads DATE and DATE-TIME values (UTC, floating or with TZID).
func parseTime(p prop, local *time.Location) (time.Time, bool, bool) {
	v := strings.TrimSpace(p.value)
	if p.params["VALUE"] == "DATE" || len(v) == 8 {
		t, err := time.ParseInLocation("20060102", v, local)
		return t, true, err == nil
	}
	loc := local
	if tz := p.params["TZID"]; tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	if strings.HasSuffix(v, "Z") {
		t, err := time.Parse("20060102T150405Z", v)
		return t, false, err == nil
	}
	t, err := time.ParseInLocation("20060102T150405", v, loc)
	return t, false, err == nil
}

func parseDuration(s string) time.Duration {
	// P1D, PT1H30M, P1W
	s = strings.TrimPrefix(strings.TrimPrefix(s, "+"), "P")
	var d time.Duration
	num := ""
	inT := false
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
			num += string(c)
		case c == 'T':
			inT = true
		default:
			n, _ := strconv.Atoi(num)
			num = ""
			switch {
			case c == 'W':
				d += time.Duration(n) * 7 * 24 * time.Hour
			case c == 'D':
				d += time.Duration(n) * 24 * time.Hour
			case c == 'H' && inT:
				d += time.Duration(n) * time.Hour
			case c == 'M' && inT:
				d += time.Duration(n) * time.Minute
			case c == 'S' && inT:
				d += time.Duration(n) * time.Second
			}
		}
	}
	return d
}

// parseICS reads the VEVENTs of a calendar file (lines unfolded).
func parseICS(r io.Reader, local *time.Location) []vevent {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	var lines []string
	for sc.Scan() {
		l := strings.TrimRight(sc.Text(), "\r")
		if (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) && len(lines) > 0 {
			lines[len(lines)-1] += l[1:]
			continue
		}
		lines = append(lines, l)
	}
	var out []vevent
	var cur *vevent
	var dur time.Duration
	depth := 0 // nested components inside VEVENT (VALARM)
	for _, l := range lines {
		p, ok := parseLine(l)
		if !ok {
			continue
		}
		switch {
		case p.name == "BEGIN" && strings.EqualFold(p.value, "VEVENT"):
			cur, dur, depth = &vevent{}, 0, 0
			continue
		case p.name == "BEGIN" && cur != nil:
			depth++
			continue
		case p.name == "END" && cur != nil && depth > 0:
			depth--
			continue
		case p.name == "END" && strings.EqualFold(p.value, "VEVENT") && cur != nil:
			if !cur.start.IsZero() {
				if cur.end.IsZero() || !cur.end.After(cur.start) {
					switch {
					case dur > 0:
						cur.end = cur.start.Add(dur)
					case cur.allDay:
						cur.end = cur.start.AddDate(0, 0, 1)
					default:
						cur.end = cur.start.Add(time.Hour)
					}
				}
				out = append(out, *cur)
			}
			cur = nil
			continue
		}
		if cur == nil || depth > 0 {
			continue
		}
		switch p.name {
		case "UID":
			cur.uid = p.value
		case "SUMMARY":
			cur.summary = unescape(p.value)
		case "LOCATION":
			cur.location = unescape(p.value)
		case "DTSTART":
			if t, ad, ok := parseTime(p, local); ok {
				cur.start, cur.allDay = t, ad
			}
		case "DTEND":
			if t, _, ok := parseTime(p, local); ok {
				cur.end = t
			}
		case "DURATION":
			dur = parseDuration(p.value)
		case "RRULE":
			cur.rrule = map[string]string{}
			for _, kv := range strings.Split(p.value, ";") {
				k, v, _ := strings.Cut(kv, "=")
				cur.rrule[strings.ToUpper(k)] = strings.ToUpper(v)
			}
		case "EXDATE":
			for _, v := range strings.Split(p.value, ",") {
				if t, _, ok := parseTime(prop{params: p.params, value: v}, local); ok {
					cur.exdates = append(cur.exdates, t)
				}
			}
		case "RECURRENCE-ID":
			if t, _, ok := parseTime(p, local); ok {
				cur.recurrenceID = t
			}
		case "STATUS":
			cur.cancelled = strings.EqualFold(p.value, "CANCELLED")
		}
	}
	return out
}

var weekdays = map[string]time.Weekday{"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday, "TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday}

// occurrences expands an event in [from, to). Supported: FREQ DAILY/WEEKLY/
// MONTHLY/YEARLY with INTERVAL, COUNT, UNTIL, BYDAY (weekly days; monthly
// "2TU"/"-1FR") and BYMONTHDAY.
func occurrences(e vevent, from, to time.Time) []time.Time {
	if e.rrule == nil {
		if e.end.After(from) && e.start.Before(to) {
			return []time.Time{e.start}
		}
		return nil
	}
	r := e.rrule
	interval, _ := strconv.Atoi(r["INTERVAL"])
	if interval < 1 {
		interval = 1
	}
	count, _ := strconv.Atoi(r["COUNT"])
	var until time.Time
	if u := r["UNTIL"]; u != "" {
		if t, _, ok := parseTime(prop{value: u, params: map[string]string{}}, e.start.Location()); ok {
			until = t
			if len(u) == 8 {
				until = until.AddDate(0, 0, 1).Add(-time.Second)
			}
		}
	}
	length := e.end.Sub(e.start)
	loc := e.start.Location()
	h, mi, se := e.start.Clock()
	at := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, h, mi, se, 0, loc) }
	var byday []string
	if r["BYDAY"] != "" {
		byday = strings.Split(r["BYDAY"], ",")
	}
	var bymonthday []int
	for _, x := range strings.Split(r["BYMONTHDAY"], ",") {
		if n, err := strconv.Atoi(x); err == nil && n != 0 {
			bymonthday = append(bymonthday, n)
		}
	}

	var out []time.Time
	n := 0
	// emit returns false when the series is over
	emit := func(t time.Time) bool {
		if t.Before(e.start) {
			return true
		}
		if !until.IsZero() && t.After(until) {
			return false
		}
		n++
		if count > 0 && n > count {
			return false
		}
		if t.Add(length).After(from) && t.Before(to) && !slices.ContainsFunc(e.exdates, func(x time.Time) bool { return x.Equal(t) }) {
			out = append(out, t)
		}
		return !t.After(to)
	}
	sy, sm, sd := e.start.Date()
	for i := 0; i < 5000; i++ {
		switch r["FREQ"] {
		case "DAILY":
			if !emit(at(sy, sm, sd+i*interval)) {
				return out
			}
		case "WEEKLY":
			// weeks start on Monday (WKST=MO); days of that week in BYDAY (or the start's weekday)
			ws := at(sy, sm, sd-(int(e.start.Weekday())+6)%7+i*7*interval)
			days := []time.Weekday{e.start.Weekday()}
			if len(byday) > 0 {
				days = days[:0]
				for _, b := range byday {
					if wd, ok := weekdays[b[len(b)-2:]]; ok {
						days = append(days, wd)
					}
				}
			}
			var week []time.Time
			for k := 0; k < 7; k++ {
				d := ws.AddDate(0, 0, k)
				if slices.Contains(days, d.Weekday()) {
					week = append(week, at(d.Date()))
				}
			}
			for _, d := range week {
				if !emit(d) {
					return out
				}
			}
		case "MONTHLY":
			first := time.Date(sy, sm+time.Month(i*interval), 1, 0, 0, 0, 0, loc)
			y, m, _ := first.Date()
			var cand []time.Time
			switch {
			case len(byday) > 0:
				for _, b := range byday {
					wd, ok := weekdays[b[len(b)-2:]]
					nth, _ := strconv.Atoi(b[:len(b)-2])
					if !ok || nth == 0 {
						continue
					}
					if d := nthWeekday(y, m, wd, nth, loc); d > 0 {
						cand = append(cand, at(y, m, d))
					}
				}
			case len(bymonthday) > 0:
				last := time.Date(y, m+1, 0, 0, 0, 0, 0, loc).Day()
				for _, d := range bymonthday {
					if d < 0 {
						d = last + 1 + d
					}
					if d >= 1 && d <= last {
						cand = append(cand, at(y, m, d))
					}
				}
			default:
				if sd <= time.Date(y, m+1, 0, 0, 0, 0, 0, loc).Day() {
					cand = append(cand, at(y, m, sd))
				}
			}
			slices.SortFunc(cand, func(a, b time.Time) int { return a.Compare(b) })
			for _, d := range cand {
				if !emit(d) {
					return out
				}
			}
			if first.After(to) {
				return out
			}
		case "YEARLY":
			d := at(sy+i*interval, sm, sd)
			if d.Day() != sd { // 29 February
				continue
			}
			if !emit(d) {
				return out
			}
		default:
			if e.end.After(from) && e.start.Before(to) {
				return []time.Time{e.start}
			}
			return nil
		}
	}
	return out
}

func nthWeekday(y int, m time.Month, wd time.Weekday, nth int, loc *time.Location) int {
	last := time.Date(y, m+1, 0, 0, 0, 0, 0, loc).Day()
	if nth > 0 {
		d := 1 + (int(wd)-int(time.Date(y, m, 1, 0, 0, 0, 0, loc).Weekday())+7)%7 + (nth-1)*7
		if d > last {
			return 0
		}
		return d
	}
	d := last - (int(time.Date(y, m, last, 0, 0, 0, 0, loc).Weekday())-int(wd)+7)%7 + (nth+1)*7
	if d < 1 {
		return 0
	}
	return d
}

// expand turns parsed events into occurrences in [from, to), applying
// modified single occurrences (RECURRENCE-ID) and cancellations.
func expand(evs []vevent, from, to time.Time) []Event {
	overridden := map[string][]time.Time{}
	for _, e := range evs {
		if !e.recurrenceID.IsZero() {
			overridden[e.uid] = append(overridden[e.uid], e.recurrenceID)
		}
	}
	var out []Event
	for _, e := range evs {
		if e.cancelled && e.recurrenceID.IsZero() {
			continue
		}
		if !e.recurrenceID.IsZero() {
			if !e.cancelled && e.end.After(from) && e.start.Before(to) {
				out = append(out, Event{Title: e.summary, Location: e.location, Start: e.start, End: e.end, AllDay: e.allDay})
			}
			continue
		}
		for _, t := range occurrences(e, from, to) {
			if slices.ContainsFunc(overridden[e.uid], func(x time.Time) bool { return x.Equal(t) }) {
				continue
			}
			out = append(out, Event{Title: e.summary, Location: e.location, Start: t, End: t.Add(e.end.Sub(e.start)), AllDay: e.allDay})
		}
	}
	return out
}

// WasteKind guesses the bin from an event title.
func WasteKind(title string) string {
	t := strings.ToLower(title)
	for _, k := range []struct {
		kind  string
		words []string
	}{
		{"schadstoff", []string{"schadstoff", "problemabfall"}},
		{"sperr", []string{"sperrmüll", "sperrmuell", "sperrgut"}},
		{"bio", []string{"bio", "grünschnitt", "gruenschnitt", "kompost", "grüngut"}},
		{"papier", []string{"papier", "pappe", "karton", "ppk", "blaue tonne"}},
		{"gelb", []string{"gelb", "wertstoff", "verpackung", "plastik", "lvp"}},
		{"glas", []string{"glas"}},
		{"rest", []string{"rest", "hausmüll", "hausmuell", "graue tonne", "schwarze tonne"}},
	} {
		for _, w := range k.words {
			if strings.Contains(t, w) {
				return k.kind
			}
		}
	}
	return ""
}
