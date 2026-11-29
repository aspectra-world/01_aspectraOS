# Changelog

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
