# aspectraOS

Ein installierbares Home-Server-Betriebssystem auf Basis von Debian 13. Nach der
Installation wird es ausschließlich über den Browser eines anderen Geräts bedient:
Apps aus dem App Store installieren, Docker verwalten, Fotos ansehen (über Immich),
Updates einspielen und das System konfigurieren.

## Installation

1. **ISO auf USB-Stick schreiben** (z. B. mit balenaEtcher oder `dd`) oder in
   Proxmox/QEMU/VMware als CD-Laufwerk einbinden.
   Datei: `release/aspectraOS.iso`, Prüfsumme: `release/aspectraOS.iso.sha256`.
2. **Booten.** UEFI und Legacy-BIOS werden unterstützt. *Secure Boot muss deaktiviert sein.*
3. Im Menü **„aspectraOS installieren“** wählen. Der Installer fragt nach
   - dem Ziellaufwerk (wird vollständig gelöscht, ≥ 16 GB empfohlen),
   - dem Hostnamen (Standard `aspectra`),
   - optional einem Notfall-Passwort für die lokale Konsole (Benutzer `aspectra`).
4. Nach „Installation abgeschlossen“ das Installationsmedium entfernen und neu starten.

**VM-Empfehlung:** 2+ vCPU, 4 GB RAM (Immich: 6 GB+), 32 GB Disk, Netzwerk im Bridge-Modus,
Firmware UEFI (OVMF) oder SeaBIOS. In Proxmox: Maschinentyp q35, Disk VirtIO-SCSI oder VirtIO-Block.

## Erster Start

1. Nach dem Booten zeigt die lokale Konsole die Adresse an, z. B.
   `Weboberfläche: http://192.168.1.50/` bzw. `http://aspectra.local/`.
2. Diese Adresse im Browser eines anderen Geräts öffnen.
3. **Einrichtung starten** → Administratorkonto anlegen (Passwort ≥ 10 Zeichen).
4. Fertig: Im App Store Apps installieren, unter *Einstellungen → Netzwerk* bei Bedarf
   eine statische IP setzen.

Für **aspectra Photos** zuerst Immich installieren, in Immich ein Konto anlegen,
unter *Kontoeinstellungen → API-Schlüssel* einen Schlüssel erzeugen und in aspectra Photos
eintragen. Der Schlüssel bleibt auf dem Server.

## Updates von aspectraOS

Installierte Systeme holen neue Versionen aus den GitHub-Releases von
[aspectra-world/01_aspectraOS](https://github.com/aspectra-world/01_aspectraOS):
*Updates → aspectraOS → Aktualisieren*. Pakete sind signiert, ein fehlgeschlagenes Update wird
automatisch zurückgerollt. Veröffentlichen: siehe [docs/RELEASING.md](docs/RELEASING.md).

## aspectra Printing

Bambu-Lab-3D-Drucker im LAN-Modus: Live-Kamera, Steuerung, Dateien und Warteschlange, Archiv,
Statistik, Filament und Wartung. Einrichtung und Funktionen: [docs/PRINTING.md](docs/PRINTING.md).

## aspectra Home

Home Assistant verbinden (Adresse und Token), gefundene Geräte mit einem Klick übernehmen und
Lampen, Steckdosen mit Verbrauch, Kameras, Sensoren, Rollläden, Klima und Szenen nach Räumen
steuern, live aktualisiert. Details: [docs/HOME.md](docs/HOME.md).

## Benachrichtigungen, Automationen, Sicherungen, Dateien, Sicherheit

- **Benachrichtigungen** per ntfy, Gotify, E-Mail oder Webhook; **Automationen** „Wenn … dann …“
  (z. B. Drucker nach dem Druck ausschalten).
- **Sicherungen** mit restic auf USB/NAS, Nextcloud/WebDAV, S3 oder REST-Server, mit Zeitplan und
  Wiederherstellungstest.
- **Wandtablet-Widgets** für Kalender, Müllabfuhr, Einkaufsliste/Notizen, Energie, Erreichbarkeit und Nova.
- **Dateien-App**: die eigene Nextcloud jedes Benutzers.
- **Zwei-Schritt-Anmeldung**, **Passkeys**, **Gastzugang** mit Ablauf und **Let's Encrypt über DNS-01**
  (auch Wildcard).

## Homescreen aus Widgets, Container-Updates

- Widgets für **Wetter** (Open-Meteo), **Musik** (Navidrome abspielen, Spotify steuern) und den
  **3D-Drucker** (Fortschritt, Temperaturen, AMS, Statistik); Editor mit Seitenleiste, Eck-Griff,
  Rückgängig und eigenem Zoom – [docs/WIDGETS.md](docs/WIDGETS.md).
- **Docker-Übersicht** nach App, Compose-Projekt oder Namensanfang gruppiert.

- Der **Homescreen** ist ein Raster aus Widgets (Uhr, Server, Zuhause, Container, Apps, Geräte, Räume,
  Kameras …), im Bearbeiten-Modus frei anzuordnen – im aspectra-Design mit Panels, Space Grotesk/Manrope
  und Saturn-Logo.
- **Container aktualisieren** mit einem Knopf: Image laden, Container mit denselben Einstellungen neu
  erstellen, prüfen, bei Fehler automatisch zurück – auf diesem Server und auf Docker-Hosts.

## Wandtablet, Schnellsuche, HTTPS

- **Wandtablet-Modus** (Benutzermenü): ein eigenes Vollbild-Dashboard, im WYSIWYG-Editor gestaltet –
  Uhr, Begrüßung, Geräte, Räume, Szenen-Knöpfe, Kameras, Server, Container, Apps, 3D-Drucker, Text.
  Mehrere Ansichten mit Geräteformat (iPad, Galaxy Tab, Fire HD …), Bildschirmschoner-Uhr, bleibt wach, Beenden per langem Druck. Der normale
  Homescreen bleibt davon unberührt.
- **Homescreen bearbeiten** (Stift oben rechts): Bereiche verschieben und ausblenden, Uhr; die
  Knöpfe zum Anpassen erscheinen nur in diesem Modus. **Vollbild** pro App.
- **Schnellsuche** mit Strg/⌘+K oder `/`: Apps, Geräte, Container, Einstellungen, Aktionen.
- **Apps & Freigaben**: pro App festlegen, wer sie sieht; aspectra Photos auf Wunsch mit eigenem
  Immich-Konto je Familienmitglied.
- **Fernzugriff** über das WireGuard-VPN deines Routers: Adressen mit QR-Code, „Nur aus Heimnetz
  und VPN erreichbar“ – [docs/REMOTE.md](docs/REMOTE.md).
- **HTTPS** mit einem Klick: eigene Zertifizierungsstelle, Let's Encrypt oder eigenes Zertifikat –
  [docs/HTTPS.md](docs/HTTPS.md).

## Personalisierung, Profilbilder, eigene App-Quellen

- *Einstellungen → Personalisierung*: 16 Hintergründe (Verläufe, Weltraum-Szenen, vier animierte),
  eigenes Hintergrundbild, Unschärfe/Abdunklung, Akzentfarbe, Hell/Dunkel – pro Konto gespeichert.
- *Taskleiste*: Stil (3D, Glas, Schlicht), Position (unten, links, rechts), Größe, automatisch
  ausblenden, Namen anzeigen und welche Apps darin stehen (Rechtsklick auf die Leiste öffnet die Einstellungen).
- *Homescreen*: Ressourcen mehrerer Server (Docker-Hosts über den aspectra-agent), Container-Kacheln
  mit Werten oder nur als Knöpfe.
- *Einstellungen → Konto*: Profilbild hochladen, zuschneiden, entfernen (serverseitig neu kodiert, 256 × 256).
- *App Store → Quellen* (Admins): weitere App-Kataloge per https-Link, auch CasaOS-AppStores.
  Formate und Sicherheitsregeln: [docs/APP_SOURCES.md](docs/APP_SOURCES.md).

## Weitere Docker-Hosts

Mit dem `aspectra-agent` erscheinen Container anderer Rechner im Docker-Bereich
(ansehen, Logs, starten/stoppen). Einrichtung: [docs/AGENT.md](docs/AGENT.md).

## Bauen (reproduzierbar, nur Docker nötig)

```bash
make iso VERSION=0.2.0
```

Erzeugt `release/aspectraOS.iso` und `release/aspectraOS.iso.sha256`. Alle Werkzeuge
(Node, Go, Debian-Rootfs, grub, xorriso) laufen in Containern; auf dem Host wird nichts
installiert. Auf Apple-Silicon-Macs wird das amd64-Rootfs per Emulation gebaut.

| Befehl | Zweck |
|---|---|
| `make preview` | Design-Vorschau als eine HTML-Datei mit Beispieldaten: `preview/aspectraOS-preview.html` (kein Server, keine ISO) |
| `make release VERSION=x.y.z` | Signiertes Update-Paket für GitHub-Releases (`release/aspectraos-update-amd64.tar.gz`) |
| `make agent` | aspectra-agent-Image bauen |
| `python3 tests/agent/run.py` | Agent-Ende-zu-Ende-Test gegen die lokale Docker-Engine (`make dev` + `make agent`) |
| `make dev` | Entwicklungsumgebung: Backend :8080, Vite :5180 (Daten in `.dev-data/`) |
| `make test` | Go vet/Tests + TypeScript-Prüfung |
| `python3 tests/e2e/run.py` | App-Lebenszyklus & Update-Abnahmetests (lokale Registry) |
| `make iso-test` | ISO in QEMU booten, installieren und testen (`tests/qemu/out/report.txt`) |
| `make clean` | Build-Zwischenstände, Builder-Images und ISO-Cache entfernen |
| `make clean-all` | zusätzlich Go/Node-Caches (Docker-Volumes) und Dev-Daten löschen |

Verwendete Docker-Volumes: `aspectra-gocache`, `aspectra-node-modules`, `aspectra-iso-cache`.
Images: `aspectra-rootfs:<version>`, `aspectra-iso-builder`, `aspectra-dev-backend`,
`aspectra-qemu-test`. Alles davon entfernt `make clean-all` bzw.
`docker image rm aspectra-rootfs:0.1.0 aspectra-qemu-test`.

### Design ändern ohne ISO

Für Änderungen an der Oberfläche muss keine ISO gebaut werden:

- `make preview` → `preview/aspectraOS-preview.html` per Doppelklick öffnen. Läuft komplett im
  Browser mit Beispieldaten (installierte Apps, Updates, Fotos, Docker-Container); Klicks wie
  „Installieren“ oder „Aktualisieren“ werden simuliert. Die Demo-Daten stehen in
  `frontend/src/demo/` und sind im echten Build nicht enthalten.
- `make dev` → http://localhost:5180 mit Live-Reload gegen das Entwicklungs-Backend.
- Erst wenn das Design passt: `make iso`.

## Dokumentation

- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) – Aufbau, Sicherheit, Update-Strategie
- [docs/TESTING.md](docs/TESTING.md) – was getestet wurde und wie
- [docs/KNOWN_LIMITATIONS.md](docs/KNOWN_LIMITATIONS.md) – bekannte Einschränkungen
- [docs/RELEASING.md](docs/RELEASING.md) – Releases, Signaturschlüssel, Selbst-Update
- [docs/PRINTING.md](docs/PRINTING.md) – aspectra Printing (3D-Druck)
- [docs/HOME.md](docs/HOME.md) – aspectra Home (Home Assistant)
- [docs/HTTPS.md](docs/HTTPS.md) – HTTPS-Zertifikate
- [docs/REMOTE.md](docs/REMOTE.md) – Fernzugriff über WireGuard
- [docs/WIDGETS.md](docs/WIDGETS.md) – Widgets, Wandtablet-Editor, Musik, Wetter, Kalender, Listen, Energie
- [docs/NOTIFY.md](docs/NOTIFY.md) – Benachrichtigungen und Automationen
- [docs/BACKUP.md](docs/BACKUP.md) – Sicherungen mit restic
- [docs/FILES.md](docs/FILES.md) – Dateien-App (Nextcloud/WebDAV)
- [docs/SECURITY.md](docs/SECURITY.md) – Zwei-Schritt-Anmeldung, Passkeys, Gastzugang
- [docs/AGENT.md](docs/AGENT.md) – aspectra-agent für weitere Docker-Hosts
- [docs/APP_SOURCES.md](docs/APP_SOURCES.md) – eigene App-Store-Quellen (aspectraOS- und CasaOS-Format)
- [CHANGELOG.md](CHANGELOG.md)

## Lizenz

aspectraOS ist freie Software unter der **GNU Affero General Public License v3.0**
([LICENSE](LICENSE)). Du darfst den Code nutzen, verändern und weitergeben. Wer eine veränderte
Fassung weitergibt oder anderen übers Netz zur Nutzung anbietet, muss deren Quellcode unter derselben
Lizenz offenlegen. Mitgelieferte Schriften stehen unter ihren eigenen Lizenzen (`frontend/public/fonts/LICENSE-*`).

## Lizenz der Apps

Der App-Katalog verweist nur auf die offiziellen Images der jeweiligen Projekte; deren
Lizenzen stehen in der App-Detailansicht. aspectraOS enthält keinen Code von umbrelOS.
