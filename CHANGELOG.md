# Changelog

## 0.3.0 – 2026-11-29

### Deutsch
- **aspectra Photos neu gestaltet:** Seitenleiste mit Mediathek, Favoriten, Fotos, Videos, Alben, Personen und Orten (auf dem Handy als Leiste zum Wischen). Die Mediathek zeigt Fotos im echten Seitenverhältnis nach Monaten, mit Sprungleiste für Jahre und Monate, drei Zoomstufen und farbigen Platzhaltern, bis ein Bild geladen ist.
- Vollbildansicht mit Filmstreifen, Informationsbereich (Kamera, Objektiv, Belichtung, Ort, erkannte Personen), Zoom per Doppelklick in voller Auflösung, Wischen, Tastenkürzeln, Live Photos und Favoriten.
- **HEIC:** Herunterladen wahlweise „Als JPEG“ (überall lesbar) oder im Original. Live Photos erscheinen nicht mehr doppelt als kurzes Video. Fotos, deren Vorschau Immich noch erstellt, zeigen einen Platzhalter statt eines kaputten Bildes.
- Personen mit großen Porträts, Seite pro Person mit Anzahl. Orte nach Ländern gruppiert. Alben mit Zeitraum.
- **Container auf dem Homescreen:** Container von diesem Server und von eingebundenen Docker-Hosts lassen sich als Kacheln auf den Homescreen legen. Die Kacheln zeigen Status, CPU und RAM, bieten Start, Stopp, Neustart und öffnen die Weboberfläche. Unter „Anpassen“ lässt sich die Reihenfolge ändern.
- **Updates für Container auf Docker-Hosts:** Die Update-Prüfung schaut auch auf allen eingebundenen Hosts nach neuen Images. Ein Klick aktualisiert den Container: Der aspectra-agent lädt das Image, erstellt den Container mit denselben Ports, Volumes, Netzwerken und Einstellungen neu und prüft, ob er läuft. Bei Fehlern läuft automatisch der alte Container wieder. Dafür ist der aspectra-agent ab 0.3.0 nötig.
- Interne Stilklassen (`bg-chip`, `text-muted` …) lassen sich jetzt durch Hover- und Breakpoint-Varianten überschreiben; dadurch stimmen einige Hover- und Mobil-Darstellungen.

### English
- **aspectra Photos redesigned:** sidebar with Library, Favorites, Photos, Videos, Albums, People and Places (a swipeable bar on phones). The library shows photos in their real aspect ratio by month, with a year/month jump rail, three zoom levels and coloured placeholders while images load.
- Fullscreen viewer with filmstrip, info panel (camera, lens, exposure, location, recognised people), double-click zoom at full resolution, swipe, keyboard shortcuts, Live Photos and favourites.
- **HEIC:** download "as JPEG" (readable everywhere) or the original; Live Photos no longer appear twice as a short video; photos whose preview Immich is still generating show a placeholder instead of a broken image.
- People with large portraits and a page per person; places grouped by country; albums with date range.
- **Containers on the home screen:** containers of this server and of connected Docker hosts can be pinned as tiles showing state, CPU and RAM, with start/stop/restart and a link to their web UI; "Customize" changes the order.
- **Updates for containers on Docker hosts:** the update check also looks for new images on every connected host. One click updates a container: the aspectra-agent pulls the image, re-creates the container with the same ports, volumes, networks and settings and checks that it runs – on failure the old container is restored automatically. Requires aspectra-agent 0.3.0 or later.
- Internal style classes (`bg-chip`, `text-muted`, …) can now be overridden by hover and breakpoint variants, fixing several hover and mobile styles.

## 0.2.1 – 2026-11-29

### Deutsch
- **aspectra Photos mit Immich 3:** Das Öffnen der Fotos führte zu einem schwarzen Bildschirm, sobald ein Video in der Bibliothek war (Immich 3 liefert die Videolänge in einem neuen Format). Behoben, beide Formate werden unterstützt.
- Alben zeigen ihre Fotos wieder (Immich 3 liefert sie nicht mehr mit dem Album aus).
- Die Vollbildansicht von Fotos und Videos liegt jetzt immer über der gesamten Oberfläche und lässt sich zuverlässig schließen, auch per Tipp neben das Bild.
- „Orte“ zeigt den Hinweis „Keine Orte“, wenn keine Fotos mit Ortsangabe vorhanden sind, statt einer leeren Seite.
- **Fehlerschutz:** Tritt in einem Bereich ein unerwarteter Fehler auf, erscheint dort eine Meldung mit „Erneut versuchen“ und „Schließen“. Der Rest von aspectraOS bleibt bedienbar.
- **Immich (Katalog 3.4.2-1):** Das maschinelle Lernen ist jetzt korrekt angebunden, sodass intelligente Suche sowie Gesichts- und Personenerkennung funktionieren. Bestehende Installationen bekommen das als App-Update.
- Der Kopier-Button für den aspectra-agent-Befehl funktioniert jetzt auch über `http://` im Heimnetz.
- Das aspectra-agent-Image gibt es jetzt auch für ARM (Raspberry Pi, ARM-NAS).

### English
- **aspectra Photos with Immich 3:** opening Photos showed a black screen as soon as the library contained a video (Immich 3 reports video durations in a new format). Fixed; both formats are supported.
- Albums show their photos again (Immich 3 no longer embeds them in the album response).
- The fullscreen photo/video view now always covers the whole interface and can be closed reliably, also by tapping next to the image.
- "Places" shows "No places" instead of an empty page when no photos carry a location.
- **Error safety net:** an unexpected error in one section now shows a message with "Try again" and "Close"; the rest of aspectraOS stays usable.
- **Immich (catalog 3.4.2-1):** machine learning is now wired up correctly, so smart search and face/person recognition work. Existing installations receive this as an app update.
- The copy button for the aspectra-agent command now also works over `http://` on the local network.
- The aspectra-agent image is now also available for ARM (Raspberry Pi, ARM NAS).

## 0.2.0 – 2026-11-29

### Deutsch
- **aspectraOS aktualisiert sich selbst:** Unter *Updates* zeigt aspectraOS neue Versionen aus den GitHub-Releases von `aspectra-world/01_aspectraOS` an und installiert sie mit einem Klick. Jedes Paket ist mit einem eigenen Schlüssel signiert und wird vor der Installation geprüft. Startet die neue Version nicht sauber, wird die bisherige automatisch wiederhergestellt. Quelle, Beta-Kanal und Token für private Repositorys lassen sich unter *Updates → Automatisch* einstellen.
- **Andere Docker-Hosts einbinden:** Mit dem neuen `aspectra-agent` (kleiner Container) lassen sich Container weiterer Server im Docker-Bereich ansehen, ihre Logs lesen und sie starten, stoppen und neu starten. Die Verbindung läuft über HTTPS mit festgepinntem Zertifikat und Token. Der Agent lässt nur diese Aktionen zu, keine Befehlsausführung und kein Löschen.
- Design-Vorschau: `make preview` erzeugt `preview/aspectraOS-preview.html`, eine einzelne HTML-Datei mit Beispieldaten, die ohne Server und ohne ISO-Build im Browser läuft.
- Dialoge liegen jetzt immer über dem Dock (vorher verdeckte das Dock bei kleinen Fenstern die Buttons).
- CPU-Temperatur wird gerundet angezeigt; Videolängen in aspectra Photos werden auch über einer Stunde korrekt dargestellt.

### English
- **aspectraOS updates itself:** *Updates* shows new versions from the GitHub releases of `aspectra-world/01_aspectraOS` and installs them with one click. Every package is signed with a dedicated key and verified before installation; if the new version does not start cleanly, the previous one is restored automatically. Source, beta channel and a token for private repositories are set under *Updates → Automatic*.
- **Connect other Docker hosts:** the new `aspectra-agent` (a small container) lets the Docker section show containers of other servers, read their logs and start, stop and restart them. The connection uses HTTPS with a pinned certificate and a token; the agent allows only these actions – no command execution, no deletion.
- Design preview: `make preview` builds `preview/aspectraOS-preview.html`, a single HTML file with sample data that runs in the browser without a server or an ISO build.
- Dialogs now always sit above the dock (on small windows the dock used to cover their buttons).
- CPU temperature is shown rounded; video durations in aspectra Photos display correctly beyond one hour.

## 0.1.0 – 2026-11-27

### Deutsch
- Erste installierbare Version: bootfähige x86_64-ISO (UEFI + Legacy-BIOS) mit geführtem Installer, Debian 13 als Basis.
- Weboberfläche mit Desktop, Live-Systemdaten (CPU, RAM, Speicher, Netzwerk via WebSocket), Aufgaben und Benachrichtigungen, Dark/Light Mode.
- Einrichtung des ersten Administrators im Browser, Benutzerverwaltung mit Rollen, sichere Sitzungen, CSRF-Schutz, Login-Rate-Limit, Audit-Log.
- App Store mit versioniertem Manifest (Immich, Jellyfin, Nextcloud, Home Assistant, Pi-hole, AdGuard Home, Syncthing, Uptime Kuma): Installieren, Starten, Stoppen, Deinstallieren mit Voraussetzungsprüfung.
- Docker-Verwaltung: Container (Status, Health, Ports, Ressourcen, Live-Logs, Umgebung mit Geheimnismaskierung), Images, Volumes, Netzwerke, Compose-Projekte.
- Updates: Erkennung neuer Image-Digests und Katalogversionen, Einzel- und Sammelupdates mit Sicherung, Healthcheck und Best-Effort-Rollback, Docker-Engine- und Systemupdates über apt, Verlauf mit Digests und Logs, konservative Automatik.
- aspectra Photos: Galerie für Immich (Zeitleiste, Alben, Personen, Orte, Suche, Vollbild/Video) über serverseitigen Proxy.
- Einstellungen: Konto, Benutzer, Netzwerk (DHCP/statisch), Hostname, Speicher, Sicherungen, Systeminfo, Logs, Neustart/Herunterfahren.

### English
- First installable release: bootable x86_64 ISO (UEFI + legacy BIOS) with a guided installer, based on Debian 13.
- Web UI with desktop, live system metrics over WebSocket, tasks and notifications, dark/light mode.
- First-admin setup in the browser, user management with roles, secure sessions, CSRF protection, login rate limiting, audit log.
- App Store with a versioned manifest (Immich, Jellyfin, Nextcloud, Home Assistant, Pi-hole, AdGuard Home, Syncthing, Uptime Kuma): install, start, stop, uninstall with requirement checks.
- Docker management: containers (status, health, ports, resources, live logs, environment with secret masking), images, volumes, networks, compose projects.
- Updates: detection of new image digests and catalog versions, single and bulk updates with backup, health check and best-effort rollback, Docker Engine and system updates via apt, history with digests and logs, conservative automation.
- aspectra Photos: gallery for Immich (timeline, albums, people, places, search, fullscreen/video) through a server-side proxy.
- Settings: account, users, network (DHCP/static), hostname, storage, backups, system info, logs, reboot/shutdown.
