// aspectra-agent exposes a restricted, authenticated view of a host's Docker
// engine to aspectraOS. See docs/AGENT.md.
//
//	aspectra-agent          run the agent
//	aspectra-agent key      print the connection key
//	aspectra-agent rotate   issue a new token (old connections stop working)
//	aspectra-agent replace <container>   (helper) re-create the agent container with its new image
package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/agent"
	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/system"
)

var Version = "dev"

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	dir := env("AGENT_DATA", "/data")
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "rotate":
		if err := agent.RotateToken(dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fallthrough
	case "key":
		id, err := agent.LoadIdentity(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(agent.EncodeKey(id.Token, id.Fingerprint))
		return
	case "version":
		fmt.Println(Version)
		return
	case "poweroff-host": // helper: privileged, host PID namespace
		if err := agent.PoweroffInit(); err != nil {
			log.Error("poweroff", "err", err)
			os.Exit(1)
		}
		return
	case "host": // helper: privileged, host PID namespace; updates of the host's system (see agent/host.go)
		if err := agent.HostStep(os.Args[2:]); err != nil {
			log.Error("host", "err", err)
			os.Exit(1)
		}
		return
	case "restore-step": // helper: moves data aside before a restore (see agent/backup.go)
		if err := agent.RestoreStep("/"); err != nil {
			log.Error("restore", "err", err)
			os.Exit(1)
		}
		return
	case "replace":
		if len(os.Args) < 3 {
			os.Exit(2)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		if err := agent.Replace(ctx, docker.New(env("DOCKER_SOCKET", "/var/run/docker.sock")), os.Args[2], log); err != nil {
			log.Error("agent update failed", "err", err)
			os.Exit(1)
		}
		log.Info("agent updated")
		return
	case "":
	default:
		fmt.Fprintln(os.Stderr, "usage: aspectra-agent [key|rotate|version|replace <container>]")
		os.Exit(2)
	}

	id, err := agent.LoadIdentity(dir)
	if err != nil {
		log.Error("identity", "err", err)
		os.Exit(1)
	}
	tokenFile := filepath.Join(dir, "token")
	self, _ := os.Hostname()
	// come back after a reboot, also when the container was created without --restart
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		dc := docker.New(env("DOCKER_SOCKET", "/var/run/docker.sock"))
		agent.EnsureRestart(ctx, dc, self, log)
		agent.CleanHostHelpers(ctx, dc, log)
	}()
	srv := &agent.Server{Socket: env("DOCKER_SOCKET", "/var/run/docker.sock"), Log: log, Version: Version, Self: self, Secret: agent.BackupSecret(dir),
		Token: func() string {
			b, err := os.ReadFile(tokenFile)
			if err != nil {
				return id.Token
			}
			return strings.TrimSpace(string(b))
		}}
	// host resources for the aspectraOS home screen, sampled every 3 s
	sampler := system.NewSampler(dir)
	hostNet := system.HostNetwork()
	cores := runtime.NumCPU()
	go sampler.Run(3*time.Second, func(system.Stats) {})
	srv.Stats = func() agent.HostStats {
		st := sampler.Last()
		if !hostNet {
			st.NetRx, st.NetTx = 0, 0
		}
		return agent.HostStats{Stats: st, Network: hostNet, Cores: cores}
	}
	addr := env("AGENT_LISTEN", ":7443")
	hs := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{id.Cert}}}
	fmt.Fprintf(os.Stderr, "\naspectra-agent %s – Port %s\nVerbindungsschlüssel für aspectraOS (Docker → Hosts → Host hinzufügen):\n\n  %s\n\nErneut anzeigen: docker exec aspectra-agent aspectra-agent key\n\n",
		Version, addr, agent.EncodeKey(id.Token, id.Fingerprint))
	if err := hs.ListenAndServeTLS("", ""); err != nil {
		log.Error("listen", "err", err)
		os.Exit(1)
	}
}
