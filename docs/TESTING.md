# Tests

Alle Tests laufen in Docker-Containern. Ergebnisse unten sind echte Läufe; nicht ausgeführte
Bereiche sind ausdrücklich markiert.

| Suite | Befehl | Inhalt |
|---|---|---|
| Unit | `make test` | Secret-Scrubbing, Versionsvergleich, `.env`-Erhalt/Injection-Schutz, Netzwerkvalidierung, Update-Zeitfenster, Katalog-Validierung, TypeScript |
| API/Sicherheit | `BASE=… python3 tests/api/smoke.py` | 41 Prüfungen: Ersteinrichtung, Rollen, CSRF, Rate-Limit, Eingabevalidierung, Passwortwechsel/Sitzungen, Audit ohne Klartext-Passwörter |
| E2E Apps/Updates | `python3 tests/e2e/run.py` | 45 Prüfungen gegen lokale OCI-Registry: Installation, Image-Update-Erkennung, Einzel-/Sammelupdate, Daten- und Konfigerhalt, fehlgeschlagenes Update + Rollback, Verlauf/Logs, Automatik-Einstellungen, Absturz während Update, Deinstallation |
| Selbst-Update/Agent (Unit) | `make test` | Signaturprüfung (fremder Schlüssel, ohne Domain-Präfix), Paket-Entpacken (Pfad-Traversal, absolute Pfade, Symlinks), Release-Auswahl (Draft/Beta/unsigniert), Tausch + Rollback; Agent-Positivliste, Token, Sperre nach Fehlversuchen, Token nicht an Docker, Schlüssel-Format |
| ISO in QEMU | `make iso-test` | BIOS- und UEFI-Boot der ISO, unbeaufsichtigte Installation, Erststart, Weboberfläche, API-Tests auf installiertem System, Docker im System, Neustart + Persistenz, **aspectraOS-Selbst-Update über ein simuliertes GitHub (Erfolg, Rollback eines defekten Releases, Ablehnung falscher Signatur)**, BIOS-Boot von Platte |
| Container-Updates auf Hosts E2E | `python3 tests/agent/updates.py` | 23 Prüfungen mit lokaler Registry: Erkennung neuer Images, Update über den Agent (Name, Port, Volume + Daten, Umgebung, Label, Netzwerk + Alias, Neustart-Richtlinie bleiben), alter Container entfernt, Homescreen-Kachel folgt, defektes Image → automatische Rückkehr zum alten Container ohne Reste, Agent aktualisiert sich nicht selbst, Audit |
| aspectra-agent E2E | `python3 tests/agent/run.py` | 26 Prüfungen: Agent-Image gegen echte Docker-Engine, Einbinden mit Schlüssel, falscher Zertifikats-Pin/Token abgelehnt, Container/Details/Logs/Ressourcen/Images/Volumes/Netzwerke, Start/Stopp wirkt auf dem Host, Löschen/Pull verweigert, TLS 1.3 erzwungen, exec/create/archive direkt am Agent verboten, Token-Rotation, Entfernen, Audit |

## Abnahmekriterien Updates (02_aspectraOS_docker_updates.md §8) – alle durch `tests/e2e/run.py` belegt

1. Image-Update erkannt ✔  2. Einzelne App aktualisiert ✔  3. Mehrere Apps nacheinander ✔
4. Konfiguration/Volumes erhalten ✔  5. Fehlgeschlagenes Update erkannt und angezeigt ✔
6. Rollback nur best effort und dokumentiert ✔  7. Docker-/Compose-Version korrekt ✔
8. Verlauf und Logs ✔  9. Automatik konfigurierbar/abschaltbar ✔  10. Absturz → Status „unterbrochen“ ✔

## Nicht automatisiert getestet
- Installation auf echter Hardware, Proxmox und VMware (nur QEMU/KVM-kompatible virtuelle Hardware).
- Vollinstallation jeder Katalog-App (Immich, Nextcloud, …) auf dem installierten System; geprüft wurden Manifeste, Image-Tags und Architekturen sowie der generische Installations-/Update-Pfad.
- aspectra Photos gegen eine echte Immich-Instanz (Proxy, Validierung und Einrichtungszustand sind getestet).
- Docker-Engine-Update und Debian-Systemupdate als tatsächlicher Paketwechsel (Erkennung ist getestet).
- Statische IP-Umstellung auf dem installierten System.
- Release-Workflow auf GitHub Actions (`.github/workflows/release.yml`) – läuft erst beim ersten Tag-Push; lokal sind `make release` und die Paketprüfung getestet.
- Selbst-Update gegen das echte api.github.com (im Test ersetzt durch einen lokalen Server mit identischem Antwortformat).
- aspectra-agent auf einem zweiten physischen Rechner; getestet gegen die lokale Docker-Engine über das Netzwerk.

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
