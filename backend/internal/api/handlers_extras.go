package api

// Timers and alarms, parcels, push to the phone, virtual machines and the 3D floor plan.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/coder/websocket"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/home"
	"aspectra.local/aspectrad/internal/household"
	"aspectra.local/aspectrad/internal/system"
	"aspectra.local/aspectrad/internal/vm"
	"aspectra.local/aspectrad/internal/webpush"
)

// ---- timers & alarms ----

func (s *Server) getClock(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Clock.State())
}

func (s *Server) startTimer(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Label   string `json:"label"`
		Seconds int    `json:"seconds"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	t, err := s.Clock.StartTimer(in.Label, in.Seconds, user(sess))
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, t)
}

func (s *Server) timerAction(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	if err := s.Clock.TimerAction(r.PathValue("id"), r.PathValue("action")); err != nil {
		return bad(err.Error())
	}
	return ok(w, s.Clock.State())
}

func (s *Server) putAlarms(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in []household.Alarm
	if err := decode(r, &in); err != nil {
		return err
	}
	out, err := s.Clock.SaveAlarms(in)
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, out)
}

func (s *Server) alarmAction(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	if err := s.Clock.AlarmAction(r.PathValue("id"), r.PathValue("action")); err != nil {
		return bad(err.Error())
	}
	return ok(w, s.Clock.State())
}

// ---- parcels ----

func (s *Server) getParcels(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"parcels": s.Parcels.List(), "carriers": household.Carriers, "keys": s.Parcels.PublicConfig()})
}

// findParcels: which tracking numbers are in the pasted text.
func (s *Server) findParcels(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in struct {
		Text string `json:"text"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	type found struct {
		Code    string `json:"code"`
		Carrier string `json:"carrier"`
	}
	out := []found{}
	for _, c := range household.FindCodes(in.Text) {
		out = append(out, found{c, household.GuessCarrier(c)})
	}
	return ok(w, out)
}

func (s *Server) addParcel(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Code    string `json:"code"`
		Name    string `json:"name"`
		Carrier string `json:"carrier"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	p, err := s.Parcels.Add(in.Code, in.Name, in.Carrier, user(sess))
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, p)
}

func (s *Server) updateParcel(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in struct {
		Name    string `json:"name"`
		Carrier string `json:"carrier"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if err := s.Parcels.Update(r.PathValue("id"), in.Name, in.Carrier); err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) removeParcel(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	if err := s.Parcels.Remove(r.PathValue("id")); err != nil {
		return notFound(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) refreshParcels(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	s.Parcels.Refresh(ctx)
	return ok(w, map[string]any{"parcels": s.Parcels.List()})
}

func (s *Server) putParcelConfig(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in household.ParcelConfig
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.Parcels.SaveConfig(in)
	s.Audit.Record(user(sess), "parcels.configure", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, s.Parcels.PublicConfig())
}

// ---- push to the phone ----

func (s *Server) pushInfo(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	key, err := s.Push.PublicKey()
	if err != nil {
		return err
	}
	scope := sess.User.ID
	if sess.User.IsAdmin() && r.URL.Query().Get("all") == "1" {
		scope = 0
	}
	return ok(w, map[string]any{"key": key, "devices": s.Push.Devices(scope)})
}

func (s *Server) pushSubscribe(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if sess.Guest != nil {
		return &HTTPError{http.StatusForbidden, "Nur für Konten"}
	}
	if !sess.User.IsAdmin() {
		in.Scope = "home"
	}
	d, err := s.Push.Subscribe(webpush.Subscription{Endpoint: in.Endpoint, P256dh: in.Keys.P256dh, Auth: in.Keys.Auth, Name: in.Name, Scope: in.Scope,
		User: sess.User.ID, Username: sess.User.Username})
	s.Audit.Record(user(sess), "push.subscribe", in.Name, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, d)
}

func (s *Server) pushRemove(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	owner := sess.User.ID
	if sess.User.IsAdmin() {
		owner = 0
	}
	if err := s.Push.Remove(r.PathValue("id"), owner); err != nil {
		return notFound(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) pushTest(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	mine := false
	for _, d := range s.Push.Devices(sess.User.ID) {
		mine = mine || d.ID == r.PathValue("id")
	}
	if !mine && !sess.User.IsAdmin() {
		return notFound("Gerät nicht gefunden")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	err := s.Push.SendTo(ctx, r.PathValue("id"), webpush.Message{Title: "aspectraOS", Body: "Push funktioniert – so kommen Benachrichtigungen auf dieses Gerät.", Kind: "test", Tag: "test"})
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

// PushEvent sends a bus event to the subscribed devices (wired in main).
func (s *Server) PushEvent(e events.Event) int {
	if s.Push == nil {
		return 0
	}
	admins := map[int64]bool{}
	if us, err := s.Auth.ListUsers(); err == nil {
		for _, u := range us {
			admins[u.ID] = u.IsAdmin()
		}
	}
	url := "/"
	switch {
	case e.Kind == events.Doorbell || e.Kind == events.Motion:
		url = "/smarthome"
	case len(e.Kind) > 6 && e.Kind[:6] == "print.":
		url = "/printing"
	case len(e.Kind) > 7 && e.Kind[:7] == "parcel.":
		url = "/wall"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	n, _ := s.Push.Send(ctx, webpush.Message{Title: e.Title, Body: e.Body, Kind: e.Kind, Level: e.Level, URL: url, Tag: e.Kind + ":" + e.Key},
		func(id int64) bool { return admins[id] })
	return n
}

// ---- virtual machines ----

func (s *Server) vmInfo(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.VMs.Info(r.Context()))
}

func (s *Server) vmCreate(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in vm.VM
	if err := decode(r, &in); err != nil {
		return err
	}
	job, err := s.VMs.Create(in, user(sess))
	s.Audit.Record(user(sess), "vm.create", in.Name, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, job)
}

func (s *Server) vmUpdate(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in vm.VM
	if err := decode(r, &in); err != nil {
		return err
	}
	v, err := s.VMs.Update(r.Context(), r.PathValue("id"), in)
	s.Audit.Record(user(sess), "vm.update", r.PathValue("id"), err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, v)
}

func (s *Server) vmPower(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	id, action := r.PathValue("id"), r.PathValue("action")
	var err error
	if action == "start" {
		err = s.VMs.Start(r.Context(), id)
	} else {
		err = s.VMs.Power(r.Context(), id, action)
	}
	s.Audit.Record(user(sess), "vm."+action, id, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) vmSnapshot(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Action string `json:"action"` // create | apply | delete
		Name   string `json:"name"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.VMs.Snapshot(r.Context(), r.PathValue("id"), in.Action, in.Name)
	s.Audit.Record(user(sess), "vm.snapshot."+in.Action, r.PathValue("id"), err, in.Name)
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) vmClone(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	job, err := s.VMs.Clone(r.Context(), r.PathValue("id"), in.Name, user(sess))
	s.Audit.Record(user(sess), "vm.clone", r.PathValue("id"), err, in.Name)
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, job)
}

// vmMove sends a VM to the other server that showed the code.
func (s *Server) vmMove(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Code string `json:"code"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	job, err := s.VMs.Move(r.Context(), r.PathValue("id"), in.Code, user(sess))
	s.Audit.Record(user(sess), "vm.move", r.PathValue("id"), err, "") // never the code
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, job)
}

// vmReceive opens or closes the door for a VM from another server.
func (s *Server) vmReceive(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		On bool `json:"on"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if !in.On {
		s.VMs.StopReceiving()
		return ok(w, map[string]bool{"ok": true})
	}
	x, err := s.VMs.Receive(system.LocalIPs(), user(sess))
	s.Audit.Record(user(sess), "vm.receive", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, x)
}

// vmIOMMU prepares the server for passing graphics cards to VMs, from the next start on.
func (s *Server) vmIOMMU(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if !s.Host.Managed {
		return bad("Nur auf einem installierten aspectraOS möglich")
	}
	err := os.WriteFile("/etc/default/grub.d/aspectra-iommu.cfg", []byte(vm.IOMMUConfig), 0o644)
	if err == nil {
		_, err = system.RunHost(r.Context(), 2*time.Minute, "update-grub")
	}
	s.Audit.Record(user(sess), "vm.iommu", "", err, "")
	if err != nil {
		return bad("Startmenü nicht geändert: " + err.Error())
	}
	return ok(w, map[string]bool{"reboot": true})
}

func (s *Server) vmLog(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	text, err := s.VMs.LogText(r.Context(), r.PathValue("id"))
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]string{"log": text})
}

func (s *Server) vmDelete(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.VMs.Delete(r.Context(), r.PathValue("id"), in.Confirm)
	s.Audit.Record(user(sess), "vm.delete", r.PathValue("id"), err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) vmISOFromURL(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		URL string `json:"url"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	job, err := s.VMs.AddISOFromURL(in.URL, user(sess))
	s.Audit.Record(user(sess), "vm.iso.download", in.URL, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, job)
}

func (s *Server) vmISOUpload(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	err := s.VMs.SaveISO(r.PathValue("name"), r.Body)
	s.Audit.Record(user(sess), "vm.iso.upload", r.PathValue("name"), err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) vmISODelete(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	err := s.VMs.DeleteISO(r.PathValue("name"))
	s.Audit.Record(user(sess), "vm.iso.delete", r.PathValue("name"), err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) vmBridge(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		On bool `json:"on"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.Host.SetBridge(r.Context(), in.On)
	s.Audit.Record(user(sess), "network.bridge", map[bool]string{true: "on", false: "off"}[in.On], err, "")
	if errors.Is(err, system.ErrUnavailable) {
		return err
	}
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"bridge": in.On})
}

// vmConsole passes the VM's screen (VNC) to noVNC in the browser. Administrators only.
func (s *Server) vmConsole(w http.ResponseWriter, r *http.Request) {
	sess := s.Auth.Lookup(r)
	if sess == nil || !sess.User.IsAdmin() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	conn, err := s.VMs.VNC(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	defer conn.Close()
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
	if err != nil {
		return
	}
	defer c.CloseNow()
	s.Audit.Record(user(sess), "vm.console", r.PathValue("id"), nil, "")
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() { // VM → browser
		defer cancel()
		buf := make([]byte, 64<<10)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				if c.Write(ctx, websocket.MessageBinary, buf[:n]) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	for { // browser → VM
		_, b, err := c.Read(ctx)
		if err != nil {
			return
		}
		if _, err := conn.Write(b); err != nil {
			return
		}
	}
}

// ---- 3D floor plan ----

func (s *Server) getFloorplan(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, home.LoadFloorplan(s.Store))
}

func (s *Server) putFloorplan(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	b, err := io.ReadAll(io.LimitReader(r.Body, home.FloorplanMax+1))
	if err != nil {
		return err
	}
	var fp home.Floorplan
	if err := json.Unmarshal(b, &fp); err != nil {
		return bad("Ungültiger Grundriss")
	}
	out, err := home.SaveFloorplan(s.Store, fp, len(b))
	s.Audit.Record(user(sess), "home.floorplan", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	s.Hub.Publish("floorplan", map[string]bool{"changed": true})
	return ok(w, out)
}
