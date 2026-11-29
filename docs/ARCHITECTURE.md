# aspectraOS – Architektur

## Basis: Debian 13 „trixie“ (amd64)

- Aktuelles Debian Stable, lange Sicherheitsunterstützung, kein Snap/Canonical-Zwang.
- Docker Engine + Compose-Plugin aus dem offiziellen Docker-APT-Repository
  (`download.docker.com`) → Updates sauber über `apt` (Anforderung 02 §4).
- Eine einzige Root-Dateisystem-Definition (`os/rootfs.Dockerfile`) dient als
  Live-System **und** als installiertes System. `live-boot` greift nur mit dem
  Kernel-Parameter `boot=live`, auf der Platte ist es inaktiv.

## Komponenten

| Pfad | Inhalt |
|---|---|
| `backend/` | `aspectrad` – Go-Daemon (eine statische Binärdatei, Frontend eingebettet). REST + WebSocket, Auth, Docker-Verwaltung, App Store, Updates, Photos-Proxy, Systemfunktionen. |
| `frontend/` | React + TypeScript + Tailwind + Framer Motion + Lucide (Vite). |
| `catalog/` | Versionierter App-Katalog: `apps/<id>/app.yml` + `compose.yml` + Icon. |
| `os/` | Rootfs-Dockerfile, Overlay (systemd-Units, Konfig), Installer, ISO-Build. |
| `backend/cmd/aspectra-agent`, `agent/` | aspectra-agent für weitere Docker-Hosts (docs/AGENT.md). |
| `backend/cmd/aspectra-release`, `keys/` | Update-Pakete packen/signieren, öffentlicher Release-Schlüssel (docs/RELEASING.md). |
| `.github/workflows/` | CI-Tests und Release (Update-Paket, ISO, Agent-Image). |
| `dev/` | Entwicklungs-Compose (alles in Containern). |
| `tests/` | Automatisierte Tests (API, QEMU-Boot). |

## Laufzeit auf dem Server

```
Browser ──HTTP :80──▶ aspectrad (systemd, root, gehärtete Unit)
                        ├─ SQLite /var/lib/aspectra/aspectra.db (Nutzer, Sessions, Audit, Jobs, Update-Verlauf)
                        ├─ /var/run/docker.sock  (nur lokal, nie exponiert)
                        ├─ docker compose (feste Argumentlisten, keine Shell)
                        ├─ /var/lib/aspectra/apps/<id>/  (compose.yml, .env 0600, data/)
                        ├─ HTTPS → api.github.com (Releases, signierte Update-Pakete)
                        └─ HTTPS :7443 → aspectra-agent auf weiteren Docker-Hosts (Token + Zertifikats-Pin)
```

### Sicherheitsprinzipien
- Docker-Socket ausschließlich im Backend; das Frontend kennt nur fachliche
  Endpunkte (z. B. `POST /api/docker/containers/{id}/restart`). Keine Shell,
  kein generischer Docker-Proxy. Der aspectra-agent auf fremden Hosts ist ein Proxy mit fester
  Positivliste (nur Lesen + Start/Stopp/Neustart) hinter TLS 1.3 und Token.
- Alle externen Prozesse werden über `exec.Command` mit festen Argumenten gestartet;
  IDs/Namen werden per Regex validiert.
- Sessions: zufälliges 256-bit-Token, nur Hash in DB, Cookie `HttpOnly; SameSite=Strict`.
  CSRF: Double-Submit-Token (`X-CSRF-Token`) für alle schreibenden Requests.
- Rollen: `admin` (alles) und `user` (lesen, Apps öffnen, Fotos).
- Audit-Log für jede schreibende Aktion; Geheimnisse werden vor dem Loggen maskiert.
- Login-Rate-Limit pro IP.
- Hochgeladene Bilder (Profilbild, eigener Hintergrund) werden nie unverändert gespeichert:
  `internal/imaging` prüft Format (JPEG/PNG/GIF/WebP) und Bildmaße aus dem Header (gegen
  Dekompressionsbomben), skaliert und kodiert neu als JPEG. Ablage unter `<data>/profiles/<user-id>/`.
- App-Store-Quellen (`internal/apps/sources.go`): nur https, Größen- und Zeitlimits, kein Pfad-Traversal
  beim Entpacken, Compose-Prüfung für Fremd-Apps (kein Docker-Socket, kein privileged, keine Host-Pfade),
  Kennzeichnung „nicht geprüft“. Der Katalog wird als Ganzes ausgetauscht (atomarer Zeiger), nie verändert.
  Details: docs/APP_SOURCES.md.

### Updates (siehe 02_aspectraOS_docker_updates.md)
- Job-System in SQLite: jeder Update-Auftrag hat Status (`queued/running/succeeded/failed/rolled_back/interrupted`).
  Beim Start werden noch `running` Jobs als `interrupted` markiert → kein verlorener Status.
- Pro Compose-Projekt ein Lock → keine parallelen Updates.
- App-Update: Compose + `.env` sichern → Digests notieren → Speicher prüfen →
  `docker compose pull` → `up -d` → Healthcheck → bei Fehler best-effort Rollback auf
  gesicherte Compose-Datei + alte Digests. Niemals `down -v` oder `prune`.
- Docker Engine/Compose: `apt-get install --only-upgrade docker-ce docker-ce-cli containerd.io docker-compose-plugin`,
  nur manuell bzw. nach expliziter Aktivierung.
- System: `apt-get upgrade` (Debian-Sicherheitsupdates).
- aspectraOS selbst: GitHub-Release → Ed25519-signiertes Paket (Daemon + Katalog) → Prüfung →
  Helfer als eigene systemd-Unit tauscht Dateien, startet neu, prüft `/api/health`, rollt bei
  Fehler zurück. Details: docs/RELEASING.md.
