# Tests

Alle Tests laufen in Docker-Containern. Ergebnisse unten sind echte Läufe; nicht ausgeführte
Bereiche sind ausdrücklich markiert.

| Suite | Befehl | Inhalt |
|---|---|---|
| Unit | `make test` | Secret-Scrubbing, Versionsvergleich, `.env`-Erhalt/Injection-Schutz, Netzwerkvalidierung, Update-Zeitfenster, Katalog-Validierung, TypeScript |
| API/Sicherheit | `BASE=… python3 tests/api/smoke.py` | 41 Prüfungen: Ersteinrichtung, Rollen, CSRF, Rate-Limit, Eingabevalidierung, Passwortwechsel/Sitzungen, Audit ohne Klartext-Passwörter |
| E2E Apps/Updates | `python3 tests/e2e/run.py` | 45 Prüfungen gegen lokale OCI-Registry: Installation, Image-Update-Erkennung, Einzel-/Sammelupdate, Daten- und Konfigerhalt, fehlgeschlagenes Update + Rollback, Verlauf/Logs, Automatik-Einstellungen, Absturz während Update, Deinstallation |
| Selbst-Update/Agent (Unit) | `make test` | Signaturprüfung (fremder Schlüssel, ohne Domain-Präfix), Paket-Entpacken (Pfad-Traversal, absolute Pfade, Symlinks), Release-Auswahl (Draft/Beta/unsigniert), Tausch + Rollback; Agent-Positivliste, Token, Sperre nach Fehlversuchen, Token nicht an Docker, Schlüssel-Format |
| Profilbilder, Hintergründe, App-Quellen (Unit/API) | `make test` | `internal/imaging`: Zuschnitt/Skalierung, Neukodierung als JPEG, Größenlimit, SVG/HTML/Müll abgelehnt, Dekompressionsbombe (60000×60000-PNG-Header); `internal/api/profile_test.go`: Upload über die echte API inkl. CSRF, abgelehnte Uploads lassen das Bild unverändert, Löschen, Einstellungen-Validierung (Unschärfe, Abdunklung, Dock, Farbe, unbekannte Felder), eigener Hintergrund; `internal/apps/sources_test.go`: https-Pflicht, Zugangsdaten im Link, GitHub-Links, Pfad-Traversal (ZIP und tar.gz), Symlinks werden nicht angelegt, Größen- und Zeitlimit, Weiterleitung auf http, Import aspectraOS- und CasaOS-Format über einen TLS-Testserver, Compose-Prüfung (Docker-Socket, privileged, Host-Pfade …), ID-Kollision mit eingebautem Katalog, Neustart, fehlgeschlagene Aktualisierung behält alten Stand, Entfernen bei installierter App verweigert |
| aspectra Home | `make test`; optional gegen echtes Home Assistant: `ASPECTRA_HA_URL=… ASPECTRA_HA_TOKEN=… go test -run Real ./internal/home/` | `internal/home` gegen den simulierten Home Assistant `internal/home/hafake` (httptest + WebSocket): Adress-/Token-Prüfung, Gruppierung nach Device-Registry und Räumen, Filter (Diagnose, Signalstärke, `sun.sun`), Leistung/Energie-Sensoren, Hinzufügen/Ignorieren/Zurücksetzen, später angelerntes Gerät erscheint als Vorschlag, Live-Zustände nur für hinzugefügte Geräte, Wiederverbinden nach Abbruch, Befehle mit Wertebereichen und Positivliste (kein fremdes `entity_id`, keine Sensoren), Kamera-Snapshot und MJPEG-Stream, kein Token in Übersicht/Hub; `internal/api/home_test.go`: Rollen (Benutzer sieht nur Hinzugefügtes, darf nicht steuern/verbinden), Audit-Eintrag je Befehl, kein Token in Antworten oder Audit |
| ISO in QEMU | `make iso-test` | BIOS- und UEFI-Boot der ISO, unbeaufsichtigte Installation, Erststart, Weboberfläche, API-Tests auf installiertem System, Docker im System, **Systemupdate über die Oberfläche (apt per systemd-run außerhalb der Sandbox)**, **zweite Festplatte formatieren und einhängen (auch nach Neustart)**, Neustart + Persistenz, **aspectraOS-Selbst-Update über ein simuliertes GitHub (Erfolg, Rollback eines defekten Releases, Ablehnung falscher Signatur)**, BIOS-Boot von Platte |
| aspectra Printing | `make test`, `tests/printing/run.sh`, `tests/printing/run-p2s.sh` | Unit-Tests (Bericht/AMS/HMS, 3MF, AMS-Zuordnung, Archiv mit Kosten/Strom/Spulen, abgebrochener Druck, Fehlerverlauf, Druckstart, Warteschlange und Filamentprüfung, Wartung, Auto-Aus, Kamera-Protokoll, Rollen und Validierung) und der echte Protokoll-Code gegen den Simulator `backend/tools/printersim` (A1 und P2S mit RTSPS-Kamera) |
| Container-Updates auf Hosts E2E | `python3 tests/agent/updates.py` | 23 Prüfungen mit lokaler Registry: Erkennung neuer Images, Update über den Agent (Name, Port, Volume + Daten, Umgebung, Label, Netzwerk + Alias, Neustart-Richtlinie bleiben), alter Container entfernt, Homescreen-Kachel folgt, defektes Image → automatische Rückkehr zum alten Container ohne Reste, Agent aktualisiert sich nicht selbst, Audit |
| 0.10 Ereignisse, Sicherungen, Haushalt, Dateien, Sicherheit | `make test` | `internal/notify`: ntfy/Gotify/Webhook (HMAC), Geheimnisse maskiert und beim Speichern erhalten, Drosselung, Bewegung nur gewählter Melder mit Kamerabild, Ruhezeit, Validierung; `internal/automation`: Druck abgekühlt → Steckdose aus (gegen hafake) + Meldung, Druckerfilter, Uhrzeit mit Wochentag nur einmal pro Minute, Zustandsauslöser mit Bedingung und Warten, Validierung; `internal/backup` mit simuliertem restic: Repo-Anlage, Apps anhalten/starten, Tags, Aufbewahrung, Staging aufgeräumt, Wiederherstellungstest öffnet die zurückgeholte SQLite-Datenbank, App-Wiederherstellung mit Sicherungskopie, Fehler-Ereignis, Umgebungen für lokal/S3/REST/WebDAV, Validierung; `internal/calendar`: ICS mit Zeilenumbruch, TZID, ganztägig, VALARM, RRULE (wöchentlich mit Intervall/Anzahl/Tagen/Ende, monatlich n-ter Wochentag, jährlich), EXDATE, RECURRENCE-ID, abgesagt, Müllarten, Basic-Auth, Cache, Geheimnisse in Adresse/Passwort maskiert, webcal; `internal/lists`; `internal/uptime`: HTTP/HTTPS/selbstsigniert/TCP, Ausfall erst nach 2 Fehlern, Ereignisse, Balken; `internal/home/energy_test.go` (Verlauf aus hafake, nur Energiezähler hinzugefügter Geräte); `internal/files` gegen `x/net/webdav` + simulierte Nextcloud: Login-Flow v2, Hochladen ohne/mit Ersetzen, Liste, Range-Download, Inline nur mit Sandbox, Verschieben (nicht in sich selbst), Teilen, Vorschau, Löschen, Pfad-Traversal, falsches Passwort wird nicht gespeichert, Trennen; `internal/tlsmgr/dns01_test.go`: Cloudflare/Hetzner/deSEC/DuckDNS-Aufrufe, Token maskiert und erhalten; `internal/auth/security_test.go`: TOTP-Testvektoren RFC 6238, Replay, Zeitdrift, Anmeldung mit Code/Wiederherstellungscode (einmalig), 5-Versuche-Grenze, Gastlinks (eigene Cookies, Ablauf, Widerruf), Passkey nur über HTTPS mit Namen; `internal/api/security_test.go`: 2FA-Anmeldung über die API, Gast sieht und schaltet nur seine Geräte, gesperrte Endpunkte, CSRF, Widerruf beendet offene Gastsitzung |
| aspectra-agent E2E | `python3 tests/agent/run.py` | 26 Prüfungen: Agent-Image gegen echte Docker-Engine, Einbinden mit Schlüssel, falscher Zertifikats-Pin/Token abgelehnt, Container/Details/Logs/Ressourcen/Images/Volumes/Netzwerke, Start/Stopp wirkt auf dem Host, Löschen/Pull verweigert, TLS 1.3 erzwungen, exec/create/archive direkt am Agent verboten, Token-Rotation, Entfernen, Audit |

## Abnahmekriterien Updates (02_aspectraOS_docker_updates.md §8) – alle durch `tests/e2e/run.py` belegt

1. Image-Update erkannt ✔  2. Einzelne App aktualisiert ✔  3. Mehrere Apps nacheinander ✔
4. Konfiguration/Volumes erhalten ✔  5. Fehlgeschlagenes Update erkannt und angezeigt ✔
6. Rollback nur best effort und dokumentiert ✔  7. Docker-/Compose-Version korrekt ✔
8. Verlauf und Logs ✔  9. Automatik konfigurierbar/abschaltbar ✔  10. Absturz → Status „unterbrochen“ ✔

## Benachrichtigungen, Sicherungen, Haushalt, Dateien, Sicherheit (2026-12-01, Version 0.10.0, Entwicklungsumgebung)

- **System echt (`tests/system/run.py`):** aspectrad unter systemd in einem Container. `backup`: Samba- und NFS-Server, restic, echter aspectra-agent: Einrichten, Sichern, Container zurückspielen und neu anlegen, Rollback, NAS aus, Umzug auf einen neuen Server. `vm`: QEMU (emuliert) mit Mini-Gastsystem: Live-Snapshot, Absturz, sauberes Herunterfahren, TPM, Klon, Sicherung im Betrieb. `move`: zwei Server, eine laufende VM zieht um und läuft drüben weiter. `host`: älteres Debian mit eigenem Docker und aspectra-agent: Systemupdate, während Docker neu startet, Host-Neustart, Live-Terminal über mehrere Container, Stack-Steuerung.
- **Speicherverbund echt (`tests/system/raid`):** Debian in QEMU mit vier Platten, drei Starts: Spiegel anlegen; ohne eine Platte starten, Daten lesen, neue Platte füllen; laufende Platte tauschen, auflösen, RAID 5 anlegen. Aufruf steht in `run.sh`.
- **Neue Store-Apps:** Paperless-ngx, Vaultwarden, Audiobookshelf und Mealie mit ihren echten Compose-Dateien gestartet (arm64), Vaultwarden mit einem Zertifikat aus aspectraOS.
- **Nicht getestet:** Grafikkarten-Durchreichen, echte Festplatten im Verbund.
- **restic echt:** `docker run … aspectra-dev-backend go test -run TestRealRestic ./internal/backup` – Sicherung, Wiederherstellungstest (Datenbank zurückgeholt, `integrity_check`), Snapshot-Liste und App-Wiederherstellung mit restic 0.18 ✔. In `make test` übersprungen (kein restic im Go-Image).
- **Dev-Umgebung im Browser** (Desktop und 375 × 812): Benachrichtigungen, Automation aus Vorlage angelegt und ausgeführt (Steckdose im Simulator aus, fehlender Kanal sauber gemeldet), Sicherung über die Oberfläche (Warnung bei unlesbaren Dateien), Kalender und Müll aus einem lokalen ICS-Server mit Wiederholungen, Energie aus dem Simulator-Verlauf, Erreichbarkeit, Einkaufsliste, Nova, Gastlink (Token verschwindet aus der Adresse, Widgets gefiltert, fremdes Gerät 403, Docker 401), Dateien gegen `rclone serve webdav` (Hochladen mit Umlaut, Ordner, Liste), 2FA-Einrichtungsdialog mit QR.
- Hinweis: Auf Docker Desktop für macOS kann restic Dateien im Bind-Mount `.dev-data` nicht lesen (Ein-/Ausgabefehler); die Sicherung meldet das als unvollständig. Auf einem installierten System (ext4) tritt das nicht auf.

## aspectra-agent: Neustart-Regel und Selbst-Update (2026-12-03, 0.10.3)

Von Hand mit echtem Docker und einer lokalen Registry: Agent ohne `--restart` gestartet → setzt sich beim Start selbst auf `unless-stopped` ✔. Neues Image unter demselben Tag → `POST /aspectra/v1/self-update` → Hilfscontainer tauscht den Agent aus (0.10.3-a → 0.10.3-b), Port, Volume, Neustart-Regel und Verbindungsschlüssel bleiben, Hilfs- und Altcontainer entfernt ✔.

## Nicht automatisiert getestet
- 0.10: Sicherungen gegen ein echtes restic-Binary und echte Ziele (S3, Nextcloud); Let's Encrypt über DNS-01 gegen den echten Let's-Encrypt-Server (nur die DNS-Anbieter-Aufrufe sind gegen Nachbauten getestet); Passkeys mit echten Authentifikatoren (nur Server-Regeln getestet); Dateien-App gegen eine echte Nextcloud; E-Mail-Versand über einen echten SMTP-Server.
- Installation auf echter Hardware, Proxmox und VMware (nur QEMU/KVM-kompatible virtuelle Hardware).
- Vollinstallation jeder Katalog-App (Immich, Nextcloud, …) auf dem installierten System; geprüft wurden Manifeste, Image-Tags und Architekturen sowie der generische Installations-/Update-Pfad.
- aspectra Photos gegen eine echte Immich-Instanz (Proxy, Validierung und Einrichtungszustand sind getestet).
- Docker-Engine-Update und Debian-Systemupdate als tatsächlicher Paketwechsel (Erkennung ist getestet).
- Statische IP-Umstellung auf dem installierten System.
- Release-Workflow auf GitHub Actions (`.github/workflows/release.yml`) – läuft erst beim ersten Tag-Push; lokal sind `make release` und die Paketprüfung getestet.
- Selbst-Update gegen das echte api.github.com (im Test ersetzt durch einen lokalen Server mit identischem Antwortformat).
- aspectra-agent auf einem zweiten physischen Rechner; getestet gegen die lokale Docker-Engine über das Netzwerk.

## Widgets, Musik, Wetter, Editor (2026-11-30, Version 0.9.0, Entwicklungsumgebung)
- `make test` grün. Neu: `internal/music` gegen simulierten Subsonic-Server (Token-Anmeldung ohne Passwort im Klartext, falsches Passwort, Playlists, ungültige IDs verworfen, Stream mit Range, Passwort behalten, getrennt pro Benutzer, Löschen) und simuliertes Spotify (PKCE-Prüfung, unbekannter/doppelt genutzter `state`, Status ohne Tokens, Premium-Fehler, Steuerung mit Wertebereichen, Token-Erneuerung, Cover nur von i.scdn.co); `internal/weather` (Rundung auf ~1 km, Zwischenspeicher, Grenzen, Ortssuche).
- Echt: Navidrome 0.65 im Container mit zwei erzeugten Testtiteln und Playlist – verbunden, Wiedergabe im Browser (Position läuft), „Weiter“, Springen per Range, Playlists. Wetter live von Open-Meteo (Köln). Docker-Gruppen (Compose-Projekt, Namensanfang). Editor: Auswahl, Größen-Vorlage, Eck-Griff, Rückgängig, Zoom 100 % mit Scrollen.
- Nicht geprüft: Spotify mit einem echten Konto (nur gegen den Simulator), Drucker-Widget mit echtem Drucker (Offline-Zustand im Dev-System, laufender Druck in der Design-Vorschau).

## Widget-Homescreen, Design, Container-Updates (2026-11-30, Version 0.8.0, Entwicklungsumgebung)
- `make test` grün. Neu: `TestHomeBoard` (Homescreen-Widgets speichern, ungültige Typen abgelehnt), Wandtablet-Format in `TestWallBoards`, neue Standardwerte der Personalisierung.
- Container-Update echt geprüft mit lokaler Registry: Container mit v1 (Umgebung, Volume, Neustart-Richtlinie) → v2 per Knopf über den Agent und v3 direkt auf diesem Server; jeweils neues Image, Einstellungen und Volume erhalten, alter Container entfernt.
- Im Browser (Desktop und 375 × 812): neues Design, Widget-Homescreen (Uhr verkleinert, Raum-Widget hinzugefügt und nach vorn geschoben), Wandtablet-Editor mit iPad Air 11″ quer und hoch. Heller Modus geprüft: Text direkt auf dem Hintergrund folgt dem Hintergrundbild (auf dem Sternenhimmel hell), Panels folgen dem Modus. Nicht geprüft: Ziehen mit der Maus (Verschieben per Pfeilen geprüft).

## Wandtablet, HTTPS, Bearbeiten-Modus (2026-11-30, Version 0.7.0, Entwicklungsumgebung)
- `make test` grün. Neu: `internal/tlsmgr` (echter TLS-Handshake gegen die eigene CA über Name und IP, ohne CA abgelehnt, CA bleibt nach Neustart gleich, neue IP → neues Zertifikat, Schlüsseldateien 0600, Weiterleitung auf https mit Ausnahme des CA-Downloads, Upload-Prüfung: Müll, falscher Schlüssel, Let's-Encrypt-Domainprüfung), `TestWallBoards` (Typen, Größen, IDs, Einstellungen), `TestReadOnlyAndConfirmOptions` (Server lehnt Schalten bei „Nur Wert“ ab), Prefs-Validierung (Bereiche, Vollbild).
- `TestAppAccessAndPersonalImmich` (über die echte API mit simuliertem Immich): gemeinsame Verbindung nur durch Admins; im Modus „pro Benutzer“ verbindet jeder sein Konto, der Admin behält seine bisherige Verbindung, Trennen trifft nur das eigene; Freigaben „Ausgewählte“/„Nur Admins“ sperren Photos- und Home-Endpunkte für andere (403), Admins nie; ungültige Regeln und Änderungen durch Benutzer abgelehnt. Im Browser: Einstellungsseite, Umstellen auf eigenes Immich mit erhaltener Admin-Galerie. Nicht im Browser als zweiter Benutzer angemeldet (Dev-Sitzung des Admins sollte bestehen bleiben).
- `TestLocalOnlyAccess` / `TestLocalOnlyRefusesToLockOutTheAdmin`: mit „Nur Heimnetz und VPN“ werden Internet-Adressen (IPv4/IPv6) abgewiesen, Heimnetz, WireGuard-Netz, CGNAT/Tailscale, ULA und Zusatznetze zugelassen; `X-Forwarded-For` ändert nichts; ACME-Pfad bleibt offen; ungültige und zu große Netze abgelehnt; Einschalten von außen verweigert (Selbstaussperrung); QR-Code als PNG, kein QR für Nicht-URLs. Zusätzliche Zertifikatsnamen in `tlsmgr`. Im Browser: Adressliste, QR-Code, Schalter ein und aus. Nicht geprüft: echter Zugriff über ein WireGuard-VPN eines Routers.
- Dev-Backend: HTTPS mit eigener CA auf Port 8443 – `curl --cacert` über `127.0.0.1` und `localhost` erfolgreich, ohne CA abgelehnt; CA ohne Anmeldung herunterladbar.
- Im Browser: Homescreen ohne Knöpfe, Bearbeiten-Modus (Bereiche verschieben/ausblenden, „Server wählen“), Uhr, Schnellsuche (Strg+K → Gerät → aspectra Home), Vollbild für aspectra Home ohne Taskleiste, „Ausschalten bestätigen“ mit Rückfrage, „Nur Wert anzeigen“ (Leistung groß), Wandtablet-Editor (Raum und Kamera gewählt, speichern), Wandtablet-Ansicht mit Live-Kamera, Start direkt im Wandtablet nach dem Neuladen, Beenden erst nach 1,5 s Drücken. Nicht im Browser: Bildschirmschoner nach Ablauf der Zeit, Wake Lock (braucht HTTPS mit installierter CA), Ziehen mit der Maus im Editor (Verschieben per Pfeilknöpfen geprüft im Code).

## Homescreen, Taskleiste, Server-Ressourcen (2026-11-30, Version 0.6.0, Entwicklungsumgebung)
- `make test` grün. Neu: `TestStatsEndpoint` (Agent: nur mit Token, geht nicht an Docker, Feature `stats` in `/info`), Prefs-Validierung für Taskleiste, Server und Container-Kacheln (`profile_test.go`: ungültige Position/Stil, Einstellungen ausblenden, fremde Pfade, Server-IDs).
- Echter Agent (`make agent`, Container mit Docker-Socket auf 127.0.0.1) im Dev-Backend eingebunden: Ressourcen-Karte zeigt CPU, Kerne, RAM, Speicher und Laufzeit über den Agent.
- Im Browser (Desktop und 375 × 812): 3D-Taskleiste, Position links mit verschobenem App-Fenster, aspectra Home ausgeblendet, Server-Auswahl mit zwei Karten, Container „Nur Knöpfe“, Ausblenden des Inhalts vor der Leiste, Handy-Leiste mit allen Apps in einer Zeile. Rechtsklick-Menü der Leiste und Escape zum Schließen im Browser geprüft; „Automatisch ausblenden“ nur im Code, nicht per Maus.

## aspectra Home (2026-11-30, Version 0.5.0, Entwicklungsumgebung)
- `make test` grün, die neuen Tests zusätzlich mit `-race`.
- Gegen das echte Home Assistant 2026.11.3 (Container `ghcr.io/home-assistant/home-assistant:stable`, `demo:`-Integration, Token per Onboarding-API): 32 Geräte erkannt (Lampen, Schalter, Kameras, Klima, Rollläden, Ventilatoren, Sensoren), Lampe geschaltet und Live-Zustand empfangen, Kamera-Snapshot (`TestRealHomeAssistant`).
- Im Browser gegen `cmd/hasim` (Desktop und 375 × 812 Handy-Ansicht): Verbinden, Gefunden (ignorieren, alle hinzufügen), Räume mit Filter, Steckdose und Lampe per Symbol geschaltet mit Live-Rückmeldung, Lampen-Details (Helligkeit, Farbe, Farbtemperatur), Farbe gesetzt, Kamera mit laufendem MJPEG-Livebild, Kachel auf dem Homescreen.

## Personalisierung, Profilbilder, App-Quellen (2026-11-29, Version 0.4.0, Entwicklungsumgebung)
- `make test` grün (inkl. neuer Tests in `internal/imaging`, `internal/api/profile_test.go`, `internal/apps/sources_test.go`).
- Gegen das Entwicklungs-Backend: Import des echten CasaOS-Stores `IceWhaleTech/_appstore` – 128 Apps, 34 abgelehnt
  (Docker-Socket, privileged, Host-Pfade, SYS_ADMIN …), 124 Icons geladen; volles `CasaOS-AppStore`-Repository (251 MB)
  korrekt mit Größenfehler abgelehnt. SVG als Profilbild abgelehnt.
- Im Browser (Desktop und 375 × 812 Handy-Ansicht): Hintergründe (Verlauf, Szene, Polarlicht, eigenes Bild mit
  Unschärfe/Abdunklung), Akzentfarbe, große Dock-Größe passt aufs Handy, Profilbild zuschneiden/zoomen/speichern und
  Anzeige in Menüleiste und Konto, Store mit Quellenfilter und „Nicht geprüft“, Installationsdialog erst nach
  Bestätigung aktiv, Quellen-Dialog mit Gründen für übersprungene Apps. Eine Fremd-App wurde nicht tatsächlich installiert.

## Ergebnisse des letzten Laufs (2026-11-29, Version 0.3.0, Entwicklungsumgebung)

- Unit-Tests (Go, inkl. Agent-Update-Konfiguration) und TypeScript-Prüfung: bestanden
- E2E Apps/Updates: 45/45 (`tests/e2e/last-run.txt`)
- aspectra-agent E2E: 26/26 (`tests/agent/last-run.txt`)
- Container-Updates auf Hosts E2E: 23/23 (`tests/agent/last-run-updates.txt`)
- aspectra Photos manuell im Browser gegen Immich 3.4.2 (Fotos, HEIC, Video, Album, Favoriten, Orte mit GPS, Kamera-Infos, Suche, Handy-Ansicht). Personen nur leer getestet (keine Testfotos mit Gesichtern)
- QEMU für 0.3.0 nicht erneut ausgeführt (Selbst-Update-Pfad unverändert seit 0.2.0, dort 29/29)

## Vorheriger Lauf (2026-11-29, Version 0.2.0, ISO SHA-256 `ee8858e0…3ab8`)

- Unit-Tests (Go, inkl. selfupdate und agent): alle bestanden; TypeScript-Prüfung: fehlerfrei
- E2E Apps/Updates: 45/45 (`tests/e2e/last-run.txt`)
- aspectra-agent E2E: 26/26 (`tests/agent/last-run.txt`)
- QEMU (x86_64 per TCG-Emulation auf Apple Silicon): 29/29 (`tests/qemu/last-run.txt`), darin API/Sicherheit auf dem installierten System 40/40 und Selbst-Update 0.2.0 → 0.2.1, Rollback von 0.2.2, Ablehnung von 0.2.3

## Vorheriger Lauf (2026-11-27, Version 0.1.0, ISO `27f6b099…610c`)

- Unit-Tests (Go): alle bestanden; TypeScript-Prüfung: fehlerfrei
- API/Sicherheit (Dev-Umgebung): 41/41
- E2E Apps/Updates: 45/45 (`tests/e2e/last-run.txt`)
- QEMU (x86_64 per TCG-Emulation auf Apple Silicon): 24/24 (`tests/qemu/out/report.txt`), darin API/Sicherheit auf dem installierten System 40/40 (Rate-Limit-Check dort übersprungen, weil alle Anfragen über dieselbe NAT-Adresse kommen)
