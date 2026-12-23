package apps

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// writeCert puts the server's certificate next to an app that serves HTTPS
// itself (browsers refuse e.g. password managers without it).
func (m *Manager) writeCert(man *Manifest) (changed bool, err error) {
	if !man.HTTPS {
		return false, nil
	}
	if m.Cert == nil {
		return false, errors.New("Kein Zertifikat verfügbar")
	}
	cert, key, err := m.Cert()
	if err != nil {
		return false, err
	}
	dir := filepath.Join(m.appDir(man.ID), "tls")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	for name, b := range map[string][]byte{"cert.pem": cert, "key.pem": key} {
		p := filepath.Join(dir, name)
		if old, _ := os.ReadFile(p); bytes.Equal(old, b) {
			continue
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

// RefreshCerts renews the certificate of running apps after it changed.
func (m *Manager) RefreshCerts(ctx context.Context) {
	st := m.Statuses(ctx)
	for id := range m.InstalledApps() {
		man, ok := m.Cat().Apps[id]
		if !ok || !man.HTTPS {
			continue
		}
		if changed, err := m.writeCert(man); err == nil && changed && st[id].State != "" && st[id].State != "stopped" {
			m.Action(id, "restart", "system")
		}
	}
}

// KeepCerts checks twice a day.
func (m *Manager) KeepCerts(ctx context.Context) {
	t := time.NewTicker(12 * time.Hour)
	defer t.Stop()
	for {
		m.RefreshCerts(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
