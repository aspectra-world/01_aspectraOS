// aspectrad is the aspectraOS management daemon.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"aspectra.local/aspectrad/internal/api"
	"aspectra.local/aspectrad/internal/apps"
	"aspectra.local/aspectrad/internal/audit"
	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/home"
	"aspectra.local/aspectrad/internal/hub"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/photos"
	"aspectra.local/aspectrad/internal/printing"
	"aspectra.local/aspectrad/internal/remotes"
	"aspectra.local/aspectrad/internal/selfupdate"
	"aspectra.local/aspectrad/internal/store"
	"aspectra.local/aspectrad/internal/system"
	"aspectra.local/aspectrad/internal/updates"
	"aspectra.local/aspectrad/internal/web"
)

// Version is set at build time via -ldflags.
var Version = "0.1.0-dev"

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
	up := &updates.Service{Store: st, Apps: am, Docker: dc, Jobs: jm, Hub: h, Host: host, Self: self, Remotes: rem}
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
	srv := &api.Server{Printing: pr, Home: hm, Store: st, Auth: auth.New(st.DB, env("ASPECTRA_SECURE_COOKIES", "0") == "1"), Audit: audit.New(st.DB),
		Hub: h, Docker: dc, Host: host, Sampler: sampler, Apps: am, Jobs: jm, Updates: up, Self: self, Remotes: rem, Photos: ph, Static: web.FS(),
		Sources: sources, DataDir: dataDir}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go sampler.Run(2*time.Second, func(s system.Stats) { h.Publish("stats", s) })
	go up.RunScheduler(ctx)
	go self.Resume(ctx)
	pr.Start(ctx)
	defer pr.Stop()
	hm.Start()
	defer hm.Stop()

	hs := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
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
}
