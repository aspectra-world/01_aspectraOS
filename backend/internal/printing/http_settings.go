package printing

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func decodeJSON(b []byte, v any) error { return json.Unmarshal(b, v) }

type pendingSignIn struct {
	account string
	tfaKey  string
	at      time.Time
}

var (
	emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	digits  = regexp.MustCompile(`^\d{4,8}$`)
)

func (s *Service) settingsRoutes(h route, ok okFn) {
	// print options and slicer link
	h("GET /settings/print-options", false, func(w http.ResponseWriter, r *http.Request) error { return ok(w, s.printOptions()) })
	h("PUT /settings/print-options", true, func(w http.ResponseWriter, r *http.Request) error {
		var o PrintOptions
		if err := decodeBody(r, &o); err != nil {
			return err
		}
		setSetting(s.db, "print.options", o)
		return ok(w, s.printOptions())
	})
	h("GET /settings/slicer", false, func(w http.ResponseWriter, r *http.Request) error {
		var u string
		getSetting(s.db, "slicer.url", &u)
		return ok(w, map[string]string{"url": u})
	})
	h("PUT /settings/slicer", true, func(w http.ResponseWriter, r *http.Request) error {
		var in struct{ URL string }
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		in.URL = strings.TrimSpace(in.URL)
		if in.URL != "" {
			u, err := url.Parse(in.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(in.URL) > 300 {
				return fail(400, "Adresse mit http:// oder https://")
			}
			setSetting(s.db, "slicer.url", in.URL)
		} else {
			setSetting(s.db, "slicer.url", nil)
		}
		return ok(w, map[string]string{"url": in.URL})
	})

	// Home Assistant connection (token is never sent back)
	haView := func() map[string]any {
		c := s.ha.config()
		if c == nil {
			return map[string]any{"connected": false, "url": nil, "source": ""}
		}
		return map[string]any{"connected": true, "url": c.URL, "source": s.ha.source()}
	}
	h("GET /settings/homeassistant", false, func(w http.ResponseWriter, r *http.Request) error { return ok(w, haView()) })
	h("PUT /settings/homeassistant", true, func(w http.ResponseWriter, r *http.Request) error {
		var in HAConfig
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		in.URL = strings.TrimRight(strings.TrimSpace(in.URL), "/")
		u, err := url.Parse(in.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fail(400, "Adresse wie http://homeassistant.local:8123")
		}
		if in.Token == "" { // keep the stored token when only the address changes
			if c := s.ha.own(); c != nil {
				in.Token = c.Token
			}
		}
		if in.Token == "" || len(in.Token) > 1000 || strings.ContainsAny(in.Token, " \r\n") {
			return fail(400, "Langlebiges Zugriffstoken fehlt (Home Assistant → Profil → Sicherheit)")
		}
		if err := s.ha.test(in); err != nil {
			return fail(400, haMessage(err))
		}
		setSetting(s.db, "ha", in)
		return ok(w, haView())
	})
	h("DELETE /settings/homeassistant", true, func(w http.ResponseWriter, r *http.Request) error {
		setSetting(s.db, "ha", nil)
		return ok(w, haView())
	})

	// energy meter and switch of the printer's plug
	h("GET /settings/energy", false, func(w http.ResponseWriter, r *http.Request) error {
		e := s.energySettings()
		out := map[string]any{"homeAssistant": nil, "entity": nil, "centsPerKWh": nil, "powerSwitch": nil}
		if c := s.ha.config(); c != nil {
			out["homeAssistant"] = c.URL
		}
		if e != nil {
			out["entity"], out["centsPerKWh"], out["powerSwitch"] = e.Entity, e.CentsPerKWh, e.PowerSwitch
		}
		return ok(w, out)
	})
	// reads the meter (and the switch) once before saving, so a wrong entity shows at once
	h("PUT /settings/energy", true, func(w http.ResponseWriter, r *http.Request) error {
		var in EnergySettings
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		in.Entity = strings.TrimSpace(in.Entity)
		if !sensorRe.MatchString(in.Entity) {
			return fail(400, "Energiezähler als sensor.…")
		}
		if in.CentsPerKWh != nil && (*in.CentsPerKWh < 0 || *in.CentsPerKWh > 500) {
			return fail(400, "Strompreis in Cent pro kWh (0–500)")
		}
		if in.PowerSwitch != nil {
			v := strings.TrimSpace(*in.PowerSwitch)
			if v == "" {
				in.PowerSwitch = nil
			} else if !switchRe.MatchString(v) {
				return fail(400, "Schalter als switch.…")
			} else {
				in.PowerSwitch = &v
			}
		}
		if s.ha.config() == nil {
			return fail(409, "Zuerst Home Assistant verbinden")
		}
		meter, err := s.ha.readMeter(in.Entity)
		if err != nil {
			return fail(400, haMessage(err))
		}
		if in.PowerSwitch != nil {
			if _, err := s.ha.readSwitch(*in.PowerSwitch); err != nil {
				var he *HAError
				if errors.As(err, &he) && he.Problem == "not-found" {
					return fail(400, "Schalter nicht gefunden")
				}
				return fail(400, haMessage(err))
			}
		}
		setSetting(s.db, "energy", in)
		return ok(w, map[string]any{"meter": meter})
	})
	h("DELETE /settings/energy", true, func(w http.ResponseWriter, r *http.Request) error {
		setSetting(s.db, "energy", nil)
		return ok(w, map[string]bool{"ok": true})
	})
	h("GET /power", false, func(w http.ResponseWriter, r *http.Request) error {
		cfg := s.energyConfig()
		if cfg == nil || cfg.PowerSwitch == nil {
			return ok(w, map[string]any{"available": false, "on": nil, "error": nil, "autoOff": nil})
		}
		on, err := s.ha.readSwitch(*cfg.PowerSwitch)
		var e any
		if err != nil {
			e = haMessage(err)
		}
		return ok(w, map[string]any{"available": true, "on": on, "error": e, "autoOff": s.autoOff.view()})
	})
	h("PUT /power/auto-off", true, func(w http.ResponseWriter, r *http.Request) error {
		var in struct{ Enabled bool }
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		if cfg := s.energyConfig(); cfg == nil || cfg.PowerSwitch == nil {
			return fail(409, "Kein Schalter für den Drucker eingerichtet")
		}
		s.autoOff.setEnabled(in.Enabled)
		return ok(w, s.autoOff.view())
	})
	// switching off is refused while a print runs or the nozzle is still hot
	h("POST /power", true, func(w http.ResponseWriter, r *http.Request) error {
		var in struct{ On bool }
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		cfg := s.energyConfig()
		if cfg == nil || cfg.PowerSwitch == nil {
			return fail(409, "Kein Schalter für den Drucker eingerichtet")
		}
		if !in.On {
			switch s.powerOffBlocked() {
			case "printing":
				return fail(409, "Der Drucker druckt gerade")
			case "hot":
				return fail(409, "Die Düse ist noch heiß (über 50 °C)")
			}
		}
		if err := s.ha.setSwitch(*cfg.PowerSwitch, in.On); err != nil {
			return fail(502, haMessage(err))
		}
		return ok(w, map[string]bool{"on": in.On})
	})

	// Bambu Lab account
	state := func() map[string]any {
		if a := s.cloudAccount(); a != nil {
			return map[string]any{"signedIn": true, "account": a.Account, "expiresAt": a.ExpiresAt, "signedInAt": a.SignedInAt, "expired": a.ExpiresAt <= time.Now().UnixMilli()}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		var pend any
		if s.pending != nil {
			pend = map[string]string{"account": s.pending.account}
		}
		return map[string]any{"signedIn": false, "pending": pend}
	}
	cloudFail := func(err error) error {
		var ce *CloudError
		if !errors.As(err, &ce) {
			return err
		}
		switch ce.Problem {
		case "rejected":
			return fail(400, "cloud-rejected")
		case "expired":
			return fail(409, "cloud-expired")
		}
		return fail(502, "cloud-unreachable")
	}
	answer := func(w http.ResponseWriter, account string, res SignIn) error {
		if res.Step == "done" {
			uid, err := s.cloud.uid(res.Token)
			if err != nil {
				return cloudFail(err)
			}
			now := time.Now().UnixMilli()
			setSetting(s.db, "cloud", CloudAccount{Token: res.Token, UID: uid, Account: account, ExpiresAt: now + res.ExpiresIn*1000, SignedInAt: now})
			s.mu.Lock()
			s.pending = nil
			s.mu.Unlock()
			s.Printers.ReconnectCloud()
		} else {
			s.mu.Lock()
			s.pending = &pendingSignIn{account: account, tfaKey: res.TFAKey, at: time.Now()}
			s.mu.Unlock()
		}
		out := state()
		out["step"] = res.Step
		return ok(w, out)
	}
	h("GET /settings/cloud", true, func(w http.ResponseWriter, r *http.Request) error { return ok(w, state()) })
	h("POST /settings/cloud/login", true, func(w http.ResponseWriter, r *http.Request) error {
		var in struct{ Account, Password string }
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		in.Account = strings.TrimSpace(in.Account)
		if !emailRe.MatchString(in.Account) || len(in.Account) > 200 || len(in.Password) > 200 {
			return fail(400, "E-Mail-Adresse des Bambu-Kontos angeben")
		}
		res, err := s.cloud.signIn(in.Account, in.Password)
		if err != nil {
			return cloudFail(err)
		}
		return answer(w, in.Account, res)
	})
	h("POST /settings/cloud/code", true, func(w http.ResponseWriter, r *http.Request) error {
		var in struct{ Code string }
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		if !digits.MatchString(strings.TrimSpace(in.Code)) {
			return fail(400, "Code aus Ziffern")
		}
		s.mu.Lock()
		p := s.pending
		s.mu.Unlock()
		if p == nil || time.Since(p.at) > 15*time.Minute {
			return fail(409, "cloud-no-sign-in")
		}
		var res SignIn
		var err error
		if p.tfaKey != "" {
			res, err = s.cloud.withTFA(p.tfaKey, strings.TrimSpace(in.Code))
		} else {
			res, err = s.cloud.withCode(p.account, strings.TrimSpace(in.Code))
		}
		if err != nil {
			return cloudFail(err)
		}
		return answer(w, p.account, res)
	})
	h("POST /settings/cloud/send-code", true, func(w http.ResponseWriter, r *http.Request) error {
		s.mu.Lock()
		p := s.pending
		s.mu.Unlock()
		if p == nil {
			return fail(409, "cloud-no-sign-in")
		}
		if err := s.cloud.sendCode(p.account); err != nil {
			return cloudFail(err)
		}
		s.mu.Lock()
		s.pending = &pendingSignIn{account: p.account, at: time.Now()}
		s.mu.Unlock()
		return ok(w, state())
	})
	h("DELETE /settings/cloud", true, func(w http.ResponseWriter, r *http.Request) error {
		s.mu.Lock()
		s.pending = nil
		s.mu.Unlock()
		setSetting(s.db, "cloud", nil)
		s.Printers.ReconnectCloud()
		return ok(w, state())
	})
	h("GET /settings/cloud/devices", true, func(w http.ResponseWriter, r *http.Request) error {
		a := s.cloudAccount()
		if a == nil {
			return fail(409, "cloud-signed-out")
		}
		devs, err := s.cloud.devices(a.Token)
		if err != nil {
			return cloudFail(err)
		}
		out := []map[string]any{}
		for _, d := range devs {
			var pid any
			for _, p := range s.Printers.List() {
				if p.Serial == d.Serial {
					pid = p.ID
				}
			}
			host := ""
			if f := s.found.Get(d.Serial); f != nil {
				host = f.Host
			}
			out = append(out, map[string]any{"serial": d.Serial, "name": d.Name, "model": d.Model, "online": d.Online, "printerId": pid, "host": host})
		}
		return ok(w, out)
	})
	// takes a printer of the account over (new, or an existing one switched to the account)
	h("POST /settings/cloud/devices/{serial}", true, func(w http.ResponseWriter, r *http.Request) error {
		serial := r.PathValue("serial")
		a := s.cloudAccount()
		if a == nil {
			return fail(409, "cloud-signed-out")
		}
		devs, err := s.cloud.devices(a.Token)
		if err != nil {
			return cloudFail(err)
		}
		var dev *CloudDevice
		for i := range devs {
			if devs[i].Serial == serial {
				dev = &devs[i]
			}
		}
		if dev == nil {
			return fail(404, "nicht gefunden")
		}
		in := PrinterInput{Name: dev.Name, Serial: serial, Source: "cloud", AccessCode: dev.AccessCode}
		if len([]rune(in.Name)) > 40 {
			in.Name = string([]rune(in.Name)[:40])
		}
		var existing int64
		for _, p := range s.Printers.List() {
			if p.Serial == serial {
				existing, in.Name, in.Host = p.ID, p.Name, p.Host
			}
		}
		// the address for camera and files: given, kept, or as the printer announced itself
		var body struct{ Host string }
		decodeBody(r, &body)
		if h := strings.TrimSpace(body.Host); h != "" {
			if !hostRe.MatchString(h) {
				return fail(400, "Ungültige Adresse")
			}
			in.Host = h
		} else if f := s.found.Get(serial); f != nil && in.Host == "" {
			in.Host = f.Host
		}
		id, err := s.Printers.Save(in, existing)
		if err != nil {
			return err
		}
		writeJSON(w, map[bool]int{true: 200, false: 201}[existing != 0], map[string]int64{"id": id})
		return nil
	})
}

func haMessage(err error) string {
	var he *HAError
	if !errors.As(err, &he) {
		return "Home Assistant: Fehler"
	}
	return map[string]string{
		"unreachable":   "Home Assistant nicht erreichbar",
		"auth":          "Home Assistant lehnt das Token ab",
		"not-found":     "Entität in Home Assistant nicht gefunden",
		"not-energy":    "Das ist kein Energiezähler (Einheit Wh/kWh)",
		"not-switch":    "Das ist kein Schalter",
		"not-connected": "Home Assistant ist nicht verbunden",
	}[he.Problem]
}
