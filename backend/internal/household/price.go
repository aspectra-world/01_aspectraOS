package household

// Dynamic electricity prices: aWATTar (Germany/Austria, exchange price plus
// your surcharges and VAT) or Tibber (your total price, needs a token).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/store"
)

var (
	awattarAPI = map[string]string{"awattar-de": "https://api.awattar.de/v1/marketdata", "awattar-at": "https://api.awattar.at/v1/marketdata"}
	tibberAPI  = "https://api.tibber.com/v1-beta/gql"
)

type PriceConfig struct {
	Provider  string  `json:"provider"` // off | awattar-de | awattar-at | tibber
	Token     string  `json:"token,omitempty"`
	Surcharge float64 `json:"surcharge"` // aWATTar: ct/kWh net added (grid fees, taxes, margin)
	VAT       float64 `json:"vat"`       // aWATTar: percent
}

// Slot: price in ct/kWh (gross) from Start to End.
type Slot struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Ct    float64   `json:"ct"`
}

type Price struct {
	St    *store.Store
	Bus   *events.Bus
	HTTP  *http.Client
	Now   func() time.Time
	mu    sync.Mutex
	slots []Slot
	at    time.Time
	err   string
	fired string // day the cheapest-hour event was sent
}

const mask = "••••"

func (p *Price) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Price) Config() PriceConfig {
	c := PriceConfig{Provider: "off", VAT: 19}
	json.Unmarshal([]byte(p.St.Setting("power.price", "")), &c)
	return c
}

func (p *Price) Public() PriceConfig {
	c := p.Config()
	if c.Token != "" {
		c.Token = mask
	}
	return c
}

func (p *Price) Save(in PriceConfig) (PriceConfig, error) {
	old := p.Config()
	if in.Token == mask {
		in.Token = old.Token
	}
	in.Token = strings.TrimSpace(in.Token)
	switch in.Provider {
	case "off", "awattar-de", "awattar-at":
	case "tibber":
		if in.Token == "" {
			return in, errors.New("Tibber: Zugangstoken fehlt (developer.tibber.com)")
		}
	default:
		return in, errors.New("Unbekannter Anbieter")
	}
	if in.Surcharge < 0 || in.Surcharge > 100 || in.VAT < 0 || in.VAT > 30 {
		return in, errors.New("Aufschlag oder Steuer ungültig")
	}
	b, _ := json.Marshal(in)
	if err := p.St.SetSetting("power.price", string(b)); err != nil {
		return in, err
	}
	p.mu.Lock()
	p.slots, p.at = nil, time.Time{}
	p.mu.Unlock()
	return p.Public(), nil
}

func (p *Price) client() *http.Client {
	if p.HTTP != nil {
		return p.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (p *Price) fetch(ctx context.Context, c PriceConfig) ([]Slot, error) {
	now := p.now()
	start := dayStart(now)
	switch {
	case strings.HasPrefix(c.Provider, "awattar"):
		u := fmt.Sprintf("%s?start=%d&end=%d", awattarAPI[c.Provider], start.UnixMilli(), start.AddDate(0, 0, 2).UnixMilli())
		req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
		resp, err := p.client().Do(req)
		if err != nil {
			return nil, errors.New("aWATTar nicht erreichbar")
		}
		defer resp.Body.Close()
		var out struct {
			Data []struct {
				Start int64   `json:"start_timestamp"`
				End   int64   `json:"end_timestamp"`
				Price float64 `json:"marketprice"` // EUR/MWh
			} `json:"data"`
		}
		if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out) != nil {
			return nil, fmt.Errorf("aWATTar: Antwort %d", resp.StatusCode)
		}
		var sl []Slot
		for _, d := range out.Data {
			ct := (d.Price/10 + c.Surcharge) * (1 + c.VAT/100)
			sl = append(sl, Slot{Start: time.UnixMilli(d.Start), End: time.UnixMilli(d.End), Ct: math.Round(ct*100) / 100})
		}
		return sl, nil
	case c.Provider == "tibber":
		q := `{"query":"{viewer{homes{currentSubscription{priceInfo{today{total startsAt} tomorrow{total startsAt}}}}}}"}`
		req, _ := http.NewRequestWithContext(ctx, "POST", tibberAPI, bytes.NewBufferString(q))
		req.Header.Set("Authorization", "Bearer "+c.Token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := p.client().Do(req)
		if err != nil {
			return nil, errors.New("Tibber nicht erreichbar")
		}
		defer resp.Body.Close()
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return nil, errors.New("Tibber: Token abgelehnt")
		}
		var out struct {
			Data struct {
				Viewer struct {
					Homes []struct {
						Sub struct {
							PriceInfo struct {
								Today, Tomorrow []struct {
									Total    float64   `json:"total"` // EUR/kWh
									StartsAt time.Time `json:"startsAt"`
								}
							} `json:"priceInfo"`
						} `json:"currentSubscription"`
					} `json:"homes"`
				} `json:"viewer"`
			} `json:"data"`
		}
		if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out) != nil || len(out.Data.Viewer.Homes) == 0 {
			return nil, fmt.Errorf("Tibber: Antwort %d", resp.StatusCode)
		}
		pi := out.Data.Viewer.Homes[0].Sub.PriceInfo
		all := append(pi.Today, pi.Tomorrow...)
		var sl []Slot
		for i, x := range all {
			end := x.StartsAt.Add(time.Hour)
			if i+1 < len(all) {
				end = all[i+1].StartsAt
			}
			sl = append(sl, Slot{Start: x.StartsAt, End: end, Ct: math.Round(x.Total*10000) / 100})
		}
		return sl, nil
	}
	return nil, nil
}

// Refresh fetches the prices when they are older than 30 minutes.
func (p *Price) Refresh(ctx context.Context, force bool) {
	c := p.Config()
	if c.Provider == "off" {
		return
	}
	p.mu.Lock()
	fresh := !p.at.IsZero() && p.now().Sub(p.at) < 30*time.Minute
	p.mu.Unlock()
	if fresh && !force {
		return
	}
	sl, err := p.fetch(ctx, c)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.at = p.now()
	if err != nil {
		p.err = err.Error()
		return
	}
	p.slots, p.err = sl, ""
}

type PriceView struct {
	Provider string  `json:"provider"`
	Now      *Slot   `json:"now"`
	Slots    []Slot  `json:"slots"`    // today and (from about 13:00) tomorrow
	Cheapest *Slot   `json:"cheapest"` // cheapest hour still ahead today/tomorrow
	Average  float64 `json:"average"`  // today
	Error    string  `json:"error,omitempty"`
}

// hours merges slots into whole hours (15-minute prices are averaged).
func hours(sl []Slot) []Slot {
	var out []Slot
	for _, s := range sl {
		h := s.Start.Truncate(time.Hour)
		if n := len(out); n > 0 && out[n-1].Start.Equal(h) {
			continue
		}
		var sum float64
		var k int
		for _, x := range sl {
			if x.Start.Truncate(time.Hour).Equal(h) {
				sum += x.Ct
				k++
			}
		}
		out = append(out, Slot{Start: h, End: h.Add(time.Hour), Ct: math.Round(sum/float64(k)*100) / 100})
	}
	return out
}

func (p *Price) View() PriceView {
	p.mu.Lock()
	sl, perr := append([]Slot{}, p.slots...), p.err
	p.mu.Unlock()
	now := p.now()
	v := PriceView{Provider: p.Config().Provider, Slots: hours(sl), Error: perr}
	today := dayStart(now)
	var sum float64
	var n int
	for i := range sl {
		if !now.Before(sl[i].Start) && now.Before(sl[i].End) {
			s := sl[i]
			v.Now = &s
		}
	}
	for i, s := range v.Slots {
		if dayStart(s.Start.In(now.Location())).Equal(today) {
			sum += s.Ct
			n++
		}
		if !s.End.After(now) {
			continue
		}
		if v.Cheapest == nil || s.Ct < v.Cheapest.Ct {
			x := v.Slots[i]
			v.Cheapest = &x
		}
	}
	if n > 0 {
		v.Average = math.Round(sum/float64(n)*100) / 100
	}
	if v.Slots == nil {
		v.Slots = []Slot{}
	}
	return v
}

// CurrentCt: the price now (for automation conditions).
func (p *Price) CurrentCt() (float64, bool) {
	v := p.View()
	if v.Now == nil {
		return 0, false
	}
	return v.Now.Ct, true
}

// tick sends price.cheapest when today's cheapest hour starts.
func (p *Price) tick() {
	now := p.now()
	day := now.Format("2006-01-02")
	var best *Slot
	for _, s := range hours(p.View().Slots) {
		if dayStart(s.Start.In(now.Location())).Equal(dayStart(now)) && (best == nil || s.Ct < best.Ct) {
			x := s
			best = &x
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if best == nil || p.fired == day || now.Before(best.Start) || !now.Before(best.Start.Add(5*time.Minute)) {
		return
	}
	p.fired = day
	if p.Bus != nil {
		p.Bus.Publish(events.Event{Kind: events.PriceCheapest, Level: "info", Title: "Günstigster Strom des Tages",
			Body: fmt.Sprintf("Bis %s: %.1f ct/kWh", best.End.In(now.Location()).Format("15:04"), best.Ct), Key: "price"})
	}
}

func (p *Price) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			p.Refresh(cctx, false)
			cancel()
			p.tick()
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
