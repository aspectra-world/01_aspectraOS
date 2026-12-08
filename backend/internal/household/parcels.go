package household

// Parcel tracking for the household: paste a tracking number (or a whole
// shipping e-mail), aspectraOS recognises the carrier and shows the parcel on
// the wall tablet. Live status comes from official APIs with the household's
// own free key: the DHL Shipment Tracking API (DHL, Deutsche Post) and/or
// 17TRACK (almost every carrier). Without a key the parcel is listed with a
// link to the carrier's tracking page. Keys stay on the server.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/store"
)

type ParcelEvent struct {
	At       int64  `json:"at"`
	Text     string `json:"text"`
	Location string `json:"location,omitempty"`
}

type Parcel struct {
	ID        string        `json:"id"`
	Code      string        `json:"code"`
	Carrier   string        `json:"carrier"` // dhl dpd hermes gls ups amazon fedex other
	Name      string        `json:"name"`
	Added     int64         `json:"added"`
	By        string        `json:"by"`
	Status    string        `json:"status"` // unknown pending transit out pickup delivered problem
	Text      string        `json:"text"`
	Location  string        `json:"location,omitempty"`
	Expected  string        `json:"expected,omitempty"` // RFC 3339 or date
	Updated   int64         `json:"updated"`
	Delivered int64         `json:"delivered,omitempty"`
	Events    []ParcelEvent `json:"events"`
	Error     string        `json:"error,omitempty"`
	Source    string        `json:"source,omitempty"` // dhl | 17track | "" (link only)
	URL       string        `json:"url"`              // carrier's tracking page
}

type ParcelConfig struct {
	DHLKey     string `json:"dhlKey"`
	Track17Key string `json:"track17Key"`
}

type Parcels struct {
	St       *store.Store
	Hub      Publisher
	Bus      *events.Bus
	HTTP     *http.Client
	Now      func() time.Time
	DHLBase  string // default https://api-eu.dhl.com
	T17Base  string // default https://api.17track.net
	mu       sync.Mutex
	refresh  sync.Mutex
	register map[string]bool // 17TRACK numbers registered in this run
	NoFetch  bool            // tests: Add does not fetch in the background
}

func (p *Parcels) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Parcels) client() *http.Client {
	if p.HTTP != nil {
		return p.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// ---- carriers ----

var Carriers = map[string]string{"dhl": "DHL", "dpd": "DPD", "hermes": "Hermes", "gls": "GLS", "ups": "UPS", "amazon": "Amazon", "fedex": "FedEx", "other": "Andere"}

var carrierRules = []struct {
	re      *regexp.Regexp
	carrier string
}{
	{regexp.MustCompile(`^1Z[0-9A-Z]{16}$`), "ups"},
	{regexp.MustCompile(`^TBA\d{12}$`), "amazon"},
	{regexp.MustCompile(`^(JJD|JVGL)[0-9A-Z]{10,30}$`), "dhl"},
	{regexp.MustCompile(`^[A-Z]{2}\d{9}[A-Z]{2}$`), "dhl"}, // international letter/parcel post
	{regexp.MustCompile(`^\d{20}$`), "dhl"},
	{regexp.MustCompile(`^00\d{18}$`), "dhl"},
	{regexp.MustCompile(`^\d{12}$`), "dhl"},
	{regexp.MustCompile(`^\d{16}$`), "hermes"},
	{regexp.MustCompile(`^H\d{19}$`), "hermes"},
	{regexp.MustCompile(`^0\d{13}$`), "dpd"},
	{regexp.MustCompile(`^\d{14}$`), "dpd"},
	{regexp.MustCompile(`^\d{11}$`), "gls"},
	{regexp.MustCompile(`^[0-9A-Z]{8}$`), "gls"},
	{regexp.MustCompile(`^\d{15}$`), "fedex"},
}

// GuessCarrier recognises the carrier from the number ("other" if unclear).
func GuessCarrier(code string) string {
	for _, r := range carrierRules {
		if r.re.MatchString(code) {
			return r.carrier
		}
	}
	return "other"
}

var (
	codeTokenRe = regexp.MustCompile(`[0-9A-Za-z]{8,35}`)
	cleanCodeRe = regexp.MustCompile(`[\s-]`)
	validCodeRe = regexp.MustCompile(`^[0-9A-Z]{8,35}$`)
)

// FindCodes pulls tracking numbers out of pasted text (a number or a whole e-mail).
func FindCodes(text string) []string {
	text = strings.ToUpper(text)
	// a lone number with spaces or dashes ("0034 0434 …")
	if c := cleanCodeRe.ReplaceAllString(strings.TrimSpace(text), ""); validCodeRe.MatchString(c) && strings.ContainsAny(c, "0123456789") {
		return []string{c}
	}
	var out []string
	for _, t := range codeTokenRe.FindAllString(text, 50) {
		digits := 0
		for _, r := range t {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		// mostly digits, or a known format with letters
		if (digits >= 10 && digits*10 >= len(t)*6) || (GuessCarrier(t) != "other" && digits >= 8) {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	// best guesses first
	slices.SortStableFunc(out, func(a, b string) int {
		ra, rb := GuessCarrier(a) != "other", GuessCarrier(b) != "other"
		switch {
		case ra && !rb:
			return -1
		case rb && !ra:
			return 1
		}
		return 0
	})
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// TrackingURL is the carrier's public tracking page.
func TrackingURL(carrier, code string) string {
	q := url.QueryEscape(code)
	switch carrier {
	case "dhl":
		return "https://www.dhl.de/de/privatkunden/pakete-empfangen/verfolgen.html?piececode=" + q
	case "dpd":
		return "https://tracking.dpd.de/status/de_DE/parcel/" + q
	case "hermes":
		return "https://www.myhermes.de/empfangen/sendungsverfolgung/sendungsinformation#" + q
	case "gls":
		return "https://gls-group.com/DE/de/paketverfolgung?match=" + q
	case "ups":
		return "https://www.ups.com/track?loc=de_DE&tracknum=" + q
	case "amazon":
		return "https://www.amazon.de/gp/your-account/order-history"
	case "fedex":
		return "https://www.fedex.com/fedextrack/?trknbr=" + q
	}
	return "https://t.17track.net/de#nums=" + q
}

// ---- storage ----

func (p *Parcels) load() []Parcel {
	var l []Parcel
	json.Unmarshal([]byte(p.St.Setting("parcels", "[]")), &l)
	if l == nil {
		l = []Parcel{}
	}
	return l
}

func (p *Parcels) save(l []Parcel) error {
	b, _ := json.Marshal(l)
	if err := p.St.SetSetting("parcels", string(b)); err != nil {
		return err
	}
	if p.Hub != nil {
		p.Hub.Publish("parcels", map[string]int{"count": len(l)})
	}
	return nil
}

func (p *Parcels) List() []Parcel {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.load()
	// delivered ones go away after three days
	cut := p.now().Add(-72 * time.Hour).Unix()
	n := len(l)
	l = slices.DeleteFunc(l, func(x Parcel) bool { return x.Delivered > 0 && x.Delivered < cut })
	if len(l) != n {
		p.save(l)
	}
	order := map[string]int{"out": 0, "pickup": 1, "problem": 2, "transit": 3, "pending": 4, "unknown": 5, "delivered": 6}
	slices.SortStableFunc(l, func(a, b Parcel) int {
		if d := order[a.Status] - order[b.Status]; d != 0 {
			return d
		}
		return int(b.Added - a.Added)
	})
	return l
}

func (p *Parcels) Config() ParcelConfig {
	var c ParcelConfig
	json.Unmarshal([]byte(p.St.Setting("parcels.config", "{}")), &c)
	return c
}

// PublicConfig: keys only as "set".
func (p *Parcels) PublicConfig() map[string]bool {
	c := p.Config()
	return map[string]bool{"dhl": c.DHLKey != "", "track17": c.Track17Key != ""}
}

var keyRe = regexp.MustCompile(`^[A-Za-z0-9_\-]{8,128}$`)

// SaveConfig: "" keeps a stored key, "-" removes it.
func (p *Parcels) SaveConfig(in ParcelConfig) error {
	c := p.Config()
	for _, k := range []struct {
		in  string
		dst *string
	}{{in.DHLKey, &c.DHLKey}, {in.Track17Key, &c.Track17Key}} {
		switch v := strings.TrimSpace(k.in); {
		case v == "":
		case v == "-":
			*k.dst = ""
		case keyRe.MatchString(v):
			*k.dst = v
		default:
			return errors.New("Ungültiger API-Schlüssel")
		}
	}
	b, _ := json.Marshal(c)
	return p.St.SetSetting("parcels.config", string(b))
}

// Add stores a new parcel and fetches its status in the background.
func (p *Parcels) Add(code, name, carrier, by string) (Parcel, error) {
	code = cleanCodeRe.ReplaceAllString(strings.ToUpper(strings.TrimSpace(code)), "")
	if !validCodeRe.MatchString(code) {
		return Parcel{}, errors.New("Das sieht nicht wie eine Sendungsnummer aus (8–35 Buchstaben und Ziffern)")
	}
	if carrier == "" {
		carrier = GuessCarrier(code)
	}
	if _, ok := Carriers[carrier]; !ok {
		return Parcel{}, errors.New("Unbekannter Paketdienst")
	}
	name = cleanLabel(name)
	p.mu.Lock()
	l := p.load()
	if slices.ContainsFunc(l, func(x Parcel) bool { return x.Code == code }) {
		p.mu.Unlock()
		return Parcel{}, errors.New("Dieses Paket wird schon verfolgt")
	}
	if len(l) >= 40 {
		p.mu.Unlock()
		return Parcel{}, errors.New("Höchstens 40 Pakete")
	}
	x := Parcel{ID: newID(), Code: code, Carrier: carrier, Name: name, Added: p.now().Unix(), By: by, Status: "unknown",
		Events: []ParcelEvent{}, URL: TrackingURL(carrier, code)}
	l = append(l, x)
	err := p.save(l)
	p.mu.Unlock()
	if err == nil && !p.NoFetch {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			p.RefreshOne(ctx, x.ID)
		}()
	}
	return x, err
}

// Update renames a parcel or changes its carrier.
func (p *Parcels) Update(id, name, carrier string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.load()
	i := slices.IndexFunc(l, func(x Parcel) bool { return x.ID == id })
	if i < 0 {
		return errors.New("Paket nicht gefunden")
	}
	if _, ok := Carriers[carrier]; carrier != "" && !ok {
		return errors.New("Unbekannter Paketdienst")
	}
	l[i].Name = cleanLabel(name)
	if carrier != "" && carrier != l[i].Carrier {
		l[i].Carrier, l[i].URL = carrier, TrackingURL(carrier, l[i].Code)
	}
	return p.save(l)
}

func (p *Parcels) Remove(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.load()
	n := len(l)
	l = slices.DeleteFunc(l, func(x Parcel) bool { return x.ID == id })
	if len(l) == n {
		return errors.New("Paket nicht gefunden")
	}
	return p.save(l)
}

// ---- status ----

type trackResult struct {
	Status, Text, Location, Expected string
	Events                           []ParcelEvent
	Source                           string
}

var errNoKey = errors.New("no key")

func (p *Parcels) track(ctx context.Context, x Parcel) (trackResult, error) {
	c := p.Config()
	var last error = errNoKey
	if c.DHLKey != "" && x.Carrier == "dhl" {
		r, err := p.dhl(ctx, c.DHLKey, x.Code)
		if err == nil {
			return r, nil
		}
		last = err
	}
	if c.Track17Key != "" {
		r, err := p.track17(ctx, c.Track17Key, x.Code)
		if err == nil {
			return r, nil
		}
		last = err
	}
	return trackResult{}, last
}

func (p *Parcels) RefreshOne(ctx context.Context, id string) {
	p.mu.Lock()
	l := p.load()
	i := slices.IndexFunc(l, func(x Parcel) bool { return x.ID == id })
	if i < 0 {
		p.mu.Unlock()
		return
	}
	x := l[i]
	p.mu.Unlock()
	r, err := p.track(ctx, x)
	p.apply(x.ID, r, err)
}

// Refresh fetches the status of all parcels that are not delivered yet.
func (p *Parcels) Refresh(ctx context.Context) {
	if !p.refresh.TryLock() {
		return
	}
	defer p.refresh.Unlock()
	for _, x := range p.List() {
		if x.Status == "delivered" {
			continue
		}
		r, err := p.track(ctx, x)
		p.apply(x.ID, r, err)
		if ctx.Err() != nil {
			return
		}
	}
}

func (p *Parcels) apply(id string, r trackResult, err error) {
	p.mu.Lock()
	l := p.load()
	i := slices.IndexFunc(l, func(x Parcel) bool { return x.ID == id })
	if i < 0 {
		p.mu.Unlock()
		return
	}
	x := &l[i]
	prev := x.Status
	x.Updated = p.now().Unix()
	switch {
	case errors.Is(err, errNoKey):
		x.Error, x.Source = "", ""
	case err != nil:
		x.Error = err.Error()
	default:
		x.Error, x.Source = "", r.Source
		x.Status, x.Text, x.Location, x.Expected = r.Status, r.Text, r.Location, r.Expected
		if len(r.Events) > 20 {
			r.Events = r.Events[:20]
		}
		if r.Events != nil {
			x.Events = r.Events
		}
		if x.Status == "delivered" && x.Delivered == 0 {
			x.Delivered = p.now().Unix()
		}
	}
	cp := *x
	p.save(l)
	p.mu.Unlock()
	if p.Bus == nil || cp.Status == prev {
		return
	}
	name := cp.Name
	if name == "" {
		name = Carriers[cp.Carrier] + "-Paket"
	}
	switch cp.Status {
	case "out":
		p.Bus.Publish(events.Event{Kind: events.ParcelOut, Level: "info", Title: name + " kommt heute", Body: "Das Paket ist in der Zustellung.", Key: cp.Code})
	case "delivered":
		p.Bus.Publish(events.Event{Kind: events.ParcelDelivered, Level: "success", Title: name + " wurde zugestellt", Body: strings.TrimSpace(cp.Text), Key: cp.Code})
	}
}

func (p *Parcels) getJSON(ctx context.Context, req *http.Request, v any) error {
	resp, err := p.client().Do(req.WithContext(ctx))
	if err != nil {
		return errors.New("Paketdienst nicht erreichbar")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return errors.New("API-Schlüssel abgelehnt")
	case resp.StatusCode == 404:
		return errors.New("Noch keine Daten zu dieser Sendung")
	case resp.StatusCode == 429:
		return errors.New("Zu viele Abfragen – später erneut")
	case resp.StatusCode >= 300:
		return fmt.Errorf("Paketdienst antwortet mit %d", resp.StatusCode)
	}
	return json.Unmarshal(b, v)
}

func unixOf(s string) int64 {
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.Unix()
		}
	}
	return 0
}

// dhl: DHL Shipment Tracking – Unified API (developer.dhl.com).
func (p *Parcels) dhl(ctx context.Context, key, code string) (trackResult, error) {
	base := p.DHLBase
	if base == "" {
		base = "https://api-eu.dhl.com"
	}
	req, _ := http.NewRequest("GET", base+"/track/shipments?language=de&trackingNumber="+url.QueryEscape(code), nil)
	req.Header.Set("DHL-API-Key", key)
	req.Header.Set("Accept", "application/json")
	var out struct {
		Shipments []struct {
			Status struct {
				Timestamp   string `json:"timestamp"`
				StatusCode  string `json:"statusCode"`
				Status      string `json:"status"`
				Description string `json:"description"`
				Location    struct {
					Address struct {
						Locality string `json:"addressLocality"`
					} `json:"address"`
				} `json:"location"`
			} `json:"status"`
			Estimated string `json:"estimatedTimeOfDelivery"`
			Events    []struct {
				Timestamp   string `json:"timestamp"`
				Description string `json:"description"`
				Status      string `json:"status"`
				Location    struct {
					Address struct {
						Locality string `json:"addressLocality"`
					} `json:"address"`
				} `json:"location"`
			} `json:"events"`
		} `json:"shipments"`
	}
	if err := p.getJSON(ctx, req, &out); err != nil {
		return trackResult{}, err
	}
	if len(out.Shipments) == 0 {
		return trackResult{}, errors.New("Noch keine Daten zu dieser Sendung")
	}
	sh := out.Shipments[0]
	st := map[string]string{"pre-transit": "pending", "transit": "transit", "delivered": "delivered", "failure": "problem"}[sh.Status.StatusCode]
	text := firstNonEmpty(sh.Status.Description, sh.Status.Status)
	low := strings.ToLower(text)
	if st == "transit" && (strings.Contains(low, "zustellfahrzeug") || strings.Contains(low, "in zustellung") || strings.Contains(low, "out for delivery")) {
		st = "out"
	}
	if st == "transit" && (strings.Contains(low, "filiale") || strings.Contains(low, "packstation") || strings.Contains(low, "abholbereit")) {
		st = "pickup"
	}
	if st == "" {
		st = "unknown"
	}
	r := trackResult{Status: st, Text: text, Location: sh.Status.Location.Address.Locality, Expected: sh.Estimated, Source: "dhl", Events: []ParcelEvent{}}
	for _, e := range sh.Events {
		r.Events = append(r.Events, ParcelEvent{At: unixOf(e.Timestamp), Text: firstNonEmpty(e.Description, e.Status), Location: e.Location.Address.Locality})
	}
	return r, nil
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}

// track17: 17TRACK API v2.2 (17track.net → API). Numbers are registered once.
func (p *Parcels) track17(ctx context.Context, key, code string) (trackResult, error) {
	base := p.T17Base
	if base == "" {
		base = "https://api.17track.net"
	}
	post := func(path string, v any) error {
		b, _ := json.Marshal([]map[string]string{{"number": code}})
		req, _ := http.NewRequest("POST", base+"/track/v2.2/"+path, bytes.NewReader(b))
		req.Header.Set("17token", key)
		req.Header.Set("Content-Type", "application/json")
		return p.getJSON(ctx, req, v)
	}
	p.mu.Lock()
	if p.register == nil {
		p.register = map[string]bool{}
	}
	reg := p.register[code]
	p.register[code] = true // already registered numbers are rejected harmlessly
	p.mu.Unlock()
	if !reg {
		var r struct {
			Code int `json:"code"`
		}
		if err := post("register", &r); err != nil {
			p.mu.Lock()
			delete(p.register, code)
			p.mu.Unlock()
			return trackResult{}, err
		}
	}
	var out struct {
		Code int `json:"code"`
		Data struct {
			Accepted []struct {
				TrackInfo struct {
					Latest struct {
						Status string `json:"status"`
					} `json:"latest_status"`
					Event struct {
						Time        string `json:"time_iso"`
						Description string `json:"description"`
						Location    string `json:"location"`
					} `json:"latest_event"`
					Metrics struct {
						Estimated struct {
							From string `json:"from"`
						} `json:"estimated_delivery_date"`
					} `json:"time_metrics"`
					Tracking struct {
						Providers []struct {
							Events []struct {
								Time        string `json:"time_iso"`
								Description string `json:"description"`
								Location    string `json:"location"`
							} `json:"events"`
						} `json:"providers"`
					} `json:"tracking"`
				} `json:"track_info"`
			} `json:"accepted"`
			Rejected []struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"rejected"`
		} `json:"data"`
	}
	if err := post("gettrackinfo", &out); err != nil {
		return trackResult{}, err
	}
	if len(out.Data.Accepted) == 0 {
		return trackResult{}, errors.New("Noch keine Daten zu dieser Sendung")
	}
	ti := out.Data.Accepted[0].TrackInfo
	st := map[string]string{"NotFound": "unknown", "InfoReceived": "pending", "InTransit": "transit", "Expired": "problem", "AvailableForPickup": "pickup",
		"OutForDelivery": "out", "DeliveryFailure": "problem", "Delivered": "delivered", "Exception": "problem"}[ti.Latest.Status]
	if st == "" {
		st = "unknown"
	}
	r := trackResult{Status: st, Text: ti.Event.Description, Location: ti.Event.Location, Expected: ti.Metrics.Estimated.From, Source: "17track", Events: []ParcelEvent{}}
	for _, pr := range ti.Tracking.Providers {
		for _, e := range pr.Events {
			r.Events = append(r.Events, ParcelEvent{At: unixOf(e.Time), Text: e.Description, Location: e.Location})
		}
	}
	return r, nil
}

func (p *Parcels) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(20 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				// at night nothing moves; save the API quota
				if h := p.now().Hour(); h >= 6 && h < 22 {
					cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
					p.Refresh(cctx)
					cancel()
				}
			}
		}
	}()
}
