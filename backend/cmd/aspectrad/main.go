// aspectrad is the aspectraOS management daemon.
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"aspectra.local/aspectrad/internal/api"
	"aspectra.local/aspectrad/internal/apps"
	"aspectra.local/aspectrad/internal/audit"
	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/automation"
	"aspectra.local/aspectrad/internal/backup"
	"aspectra.local/aspectrad/internal/calendar"
	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/files"
	"aspectra.local/aspectrad/internal/home"
	"aspectra.local/aspectrad/internal/hub"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/lists"
	"aspectra.local/aspectrad/internal/music"
	"aspectra.local/aspectrad/internal/notify"
	"aspectra.local/aspectrad/internal/photos"
	"aspectra.local/aspectrad/internal/printing"
	"aspectra.local/aspectrad/internal/remotes"
	"aspectra.local/aspectrad/internal/selfupdate"
	"aspectra.local/aspectrad/internal/store"
	"aspectra.local/aspectrad/internal/system"
	"aspectra.local/aspectrad/internal/tlsmgr"
	"aspectra.local/aspectrad/internal/updates"
	"aspectra.local/aspectrad/internal/uptime"
	"aspectra.local/aspectrad/internal/watch"
	"aspectra.local/aspectrad/internal/weather"
	"aspectra.local/aspectrad/internal/web"
)

// Version is set at build time via -ldflags.
var Version = "0.1.0-dev"

func portOf(addr string, def int) int {
	if _, p, err := net.SplitHostPort(addr); err == nil {
		if n, err := strconv.Atoi(p); err == nil {
			return n
		}
	}
	return def
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(Version)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "selfupdate-apply" {
		os.Exit(selfupdate.HelperMain(os.Args[2:]))
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))

	dataDir := env("ASPECTRA_DATA", "/var/lib/aspectra")
	_, managedFile := os.Stat("/etc/aspectra-release")
	managed := env("ASPECTRA_MANAGED", map[bool]string{true: "1", false: "0"}[managedFile == nil]) == "1"

	st, err := store.Open(dataDir)
	if err != nil {
		slog.Error("database", "err", err)
		os.Exit(1)
	}
	h := hub.New()
	dc := docker.New(env("ASPECTRA_DOCKER_SOCKET", "/var/run/docker.sock"))
	host := &system.Host{Managed: managed, Version: Version}
	sampler := system.NewSampler(dataDir)
	jm := jobs.New(st.DB, h)

	catalog, err := apps.LoadCatalog(env("ASPECTRA_CATALOG", "/opt/aspectra/catalog"))
	if err != nil {
		slog.Error("catalog", "err", err)
		catalog = &apps.Catalog{Apps: map[string]*apps.Manifest{}, Errors: map[string]string{"catalog": err.Error()}}
	}
	for id, e := range catalog.Errors {
		slog.Warn("invalid app manifest", "app", id, "err", e)
	}
	probe := env("ASPECTRA_PROBE_HOST", "127.0.0.1")
	am := &apps.Manager{DataDir: env("ASPECTRA_APPS_DIR", filepath.Join(dataDir, "apps")), DB: st.DB,
		Docker: dc, Jobs: jm, Sampler: sampler, ProbeHost: probe}
	sources := &apps.Sources{Manager: am, Store: st, Dir: filepath.Join(dataDir, "store-sources")}
	sources.Init(catalog)
	addr := env("ASPECTRA_LISTEN", ":80")
	self := &selfupdate.Service{Store: st, Jobs: jm, Version: Version, Managed: managed, DataDir: dataDir,
		InstallRoot: env("ASPECTRA_INSTALL_ROOT", "/opt/aspectra"), Listen: addr,
		APIBase: env("ASPECTRA_GITHUB_API", "https://api.github.com"), HTTP: &http.Client{Timeout: 10 * time.Minute},
		Launch: selfupdate.SystemdLaunch}
	rem := &remotes.Registry{Store: st}
	bus := events.New()
	up := &updates.Service{Store: st, Apps: am, Docker: dc, Jobs: jm, Hub: h, Host: host, Self: self, Remotes: rem, Bus: bus}
	jm.OnFinish = up.JobFinished
	ph := photos.New(st, func() string {
		if _, ok := am.InstalledApps()["immich"]; ok {
			return fmt.Sprintf("http://%s:2283", probe)
		}
		return ""
	})

	pr, err := printing.New(printing.Options{DataDir: dataDir, Log: slog.Default(), Hub: h})
	if err != nil {
		slog.Error("printing", "err", err)
		os.Exit(1)
	}
	hm := home.New(home.Options{Store: st, Hub: h, Log: slog.Default()})
	pr.SharedHA = hm.Credentials // the printer's plug works with aspectra Home's connection too
	nt := notify.New(st, slog.Default())
	nt.Snapshot = hm.SnapshotFor
	bus.Subscribe(nt.Handle)
	// smart home changes: every one for automations, motion of added devices as its own event
	hm.OnState = func(entity, from, to string, attrs map[string]any, added bool) {
		bus.Publish(events.Event{Kind: events.HomeState, Key: entity, Data: map[string]string{"from": from, "to": to}})
		dc, _ := attrs["device_class"].(string)
		if added && to == "on" && strings.HasPrefix(entity, "binary_sensor.") && (dc == "motion" || dc == "occupancy" || dc == "presence") {
			name := hm.DeviceName(entity)
			bus.Publish(events.Event{Kind: events.Motion, Level: "warning", Key: entity, Title: "Bewegung: " + name, Body: name + " hat eine Bewegung erkannt."})
		}
	}
	au := audit.New(st.DB)
	auto := automation.New(st, slog.Default(), automation.Deps{
		Home:   hm,
		Notify: nt.Send,
		Container: func(ctx context.Context, name, op string) error {
			return dc.ContainerAction(ctx, name, op)
		},
		Wall: func(action string) { h.Publish("wall", map[string]string{"action": action}) },
		Audit: func(action, target string, err error, detail string) {
			au.Record("automation", action, target, err, detail)
		},
	})
	bus.Subscribe(auto.Handle)
	pr.OnEvent = func(kind, level, title, body, key string) {
		bus.Publish(events.Event{Kind: kind, Level: level, Title: title, Body: body, Key: key})
	}
	bk := backup.New(st, slog.Default(), backup.Deps{DB: st.DB, Jobs: jm, Bus: bus, DataDir: dataDir,
		Apps: func() []string {
			ids := make([]string, 0)
			for id := range am.InstalledApps() {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			return ids
		},
		AppDir: am.AppDir, Compose: am.Compose})
	cal := calendar.New(st)
	ls := lists.New(st)
	ls.OnChange = func(l lists.List, deleted bool) { h.Publish("lists", map[string]any{"list": l, "deleted": deleted}) }
	ut := uptime.New(st, bus)
	tlsAddr := env("ASPECTRA_TLS_LISTEN", ":443")
	tm := &tlsmgr.Manager{Store: st, Dir: filepath.Join(dataDir, "tls"), HTTPSPort: portOf(tlsAddr, 443), Hosts: tlsmgr.DefaultHosts, Log: slog.Default()}
	tm.Init()
	srv := &api.Server{Printing: pr, Home: hm, TLS: tm, Weather: weather.New(), Music: music.New(st), HTTPPort: portOf(addr, 80), Store: st, Auth: auth.New(st.DB, env("ASPECTRA_SECURE_COOKIES", "0") == "1"), Audit: au,
		Hub: h, Docker: dc, Host: host, Sampler: sampler, Apps: am, Jobs: jm, Updates: up, Self: self, Remotes: rem, Photos: ph, Static: web.FS(),
		Sources: sources, DataDir: dataDir, Notify: nt, Automation: auto, Backup: bk, Calendar: cal, Lists: ls, Uptime: ut, Files: files.New(st)}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	disk := &watch.Disk{Bus: bus}
	go sampler.Run(2*time.Second, func(s system.Stats) { h.Publish("stats", s); disk.Sample(s) })
	go watch.Containers(ctx, dc, bus)
	auto.Start(ctx)
	bk.Start(ctx)
	ut.Start(ctx)
	go watch.Hosts(ctx, rem, bus)
	go up.RunScheduler(ctx)
	go self.Resume(ctx)
	pr.Start(ctx)
	defer pr.Stop()
	hm.Start()
	defer hm.Stop()

	handler := srv.Handler()
	hs := &http.Server{Addr: addr, Handler: tm.HTTPHandler(handler), ReadHeaderTimeout: 10 * time.Second}
	// HTTPS: always listening; it answers once a certificate is set up (Settings → System → HTTPS)
	tlsSrv := &http.Server{Addr: tlsAddr, Handler: handler, ReadHeaderTimeout: 10 * time.Second, TLSConfig: tm.TLSConfig(),
		ErrorLog: log.New(io.Discard, "", 0)} // handshakes without a certificate are expected while HTTPS is off
	go func() {
		ln, err := net.Listen("tcp", tlsAddr)
		if err != nil {
			slog.Warn("https listener", "addr", tlsAddr, "err", err)
			return
		}
		tm.SetListening(true)
		if err := tlsSrv.ServeTLS(ln, "", ""); err != nil && err != http.ErrServerClosed {
			slog.Warn("https", "err", err)
		}
	}()
	go func() {
		slog.Info("aspectrad listening", "addr", addr, "version", Version, "managed", managed, "apps", len(am.Cat().Apps))
		if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("listen", "err", err)
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	slog.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	hs.Shutdown(sctx)
	tlsSrv.Shutdown(sctx)
}
