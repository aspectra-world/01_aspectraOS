# aspectraOS -- Master Development Prompt

## Projektziel

Du bist Senior Linux-Systemarchitekt, Full-Stack-Entwickler,
UI/UX-Designer und DevOps-Engineer. Entwickle ein vollständiges,
produktionsreifes und installierbares Linux-basiertes
Home-Server-Betriebssystem namens **aspectraOS**.

aspectraOS ist **keine Desktop-Anwendung, kein Browser und keine
Browser-Erweiterung**. Es ist ein eigenständiges Server-Betriebssystem,
das auf echter Hardware oder in einer VM installiert wird. Nach dem
Start wird es über einen separaten Rechner im Webbrowser unter seiner
IP-Adresse oder einem lokalen Hostnamen bedient.

Das Endprodukt muss eine tatsächlich bootfähige und installierbare
x86_64-ISO sein.

## 1. Design und UX

Orientiere dich konzeptionell und visuell stark an UmbrelOS
(https://umbrel.com/), ohne geschützte Markenbestandteile, Logos oder
proprietären Code zu kopieren. Entwickle ein eigenständiges
aspectraOS-Branding.

Designziele: - Premium-, Apple-inspiriertes, minimalistisches Design. -
Dark Mode als Standard, optional Light Mode. - Hochwertige Typografie,
großzügige Abstände und abgerundete Elemente. - Flüssige, zurückhaltende
Animationen und klare Mikrointeraktionen. - Konsistente Icons, Farben
und Komponenten. - Responsive Oberfläche für Desktop, Tablet und
Smartphone. - Keine generischen Admin-Dashboard-Vorlagen. - Alle
sichtbaren Bedienelemente müssen funktionieren; keine Fake-Buttons oder
bloßen Mockups.

## 2. Betriebssystem und Installation

Wähle eine stabile Debian- oder Ubuntu-Server-Basis und begründe die
Wahl knapp in der Dokumentation.

Anforderungen: - Bootfähige x86_64-ISO. - UEFI-Unterstützung;
BIOS/Legacy, sofern praktikabel. - Grafischer, verständlicher
Installationsprozess. - Installation auf echter Hardware und in
Proxmox/QEMU/VMware. - Netzwerk über DHCP, mit später konfigurierbarer
statischer IP. - Automatischer Start aller Systemdienste. - Persistente
Konfiguration und Daten. - Hostname-Konfiguration, z. B.
`aspectra.local` (mDNS nur, wenn zuverlässig unterstützt). - Updates,
Neustart und Herunterfahren über die Weboberfläche. - Kein lokaler
Desktop und kein Browser auf dem Server erforderlich.

Nach der Installation startet aspectraOS automatisch. Der Nutzer öffnet
die Server-IP im Browser eines anderen Geräts und erreicht das
Webinterface.

## 3. Webinterface und Dashboard

Erstelle ein vollständiges Webinterface mit: - aspectraOS-Branding und
intuitiver Navigation. - Dashboard mit installierten Apps und
Schnellzugriffen. - CPU-, RAM-, Speicher- und Netzwerkauslastung. -
Systemlaufzeit, IP-Adresse und Systeminformationen. - App-Übersicht und
Statusanzeigen. - Benachrichtigungen und Aufgaben-/Update-Fortschritt. -
Einstellungen und Benutzerverwaltung.

Live-Daten sollen über WebSockets oder eine geeignete effiziente Lösung
aktualisiert werden.

## 4. App Store

Implementiere einen eigenen App Store, der sich am Bedienkonzept von
Umbrel orientiert.

Funktionen: - App-Kacheln mit Icon, Name und Kurzbeschreibung. -
Kategorien, Suche und Empfehlungen. - Detailansicht mit Beschreibung,
Screenshots, Version und Changelog, sofern verfügbar. - Installieren,
Deinstallieren, Starten und Stoppen. - Installations- und
Update-Fortschritt. - Anzeige installierter Apps und verfügbarer
Updates.

Apps werden über Docker Compose verwaltet. Entwickle ein versioniertes
App-Manifest mit mindestens: - App-ID, Name, Beschreibung, Version und
Icon. - Kategorie und Metadaten. - Compose-Konfiguration bzw.
referenzierte Compose-Datei. - Umgebungsvariablen und sichere
Konfigurationsfelder. - Volumes, Netzwerke und Port-Konfiguration. -
Healthchecks und Abhängigkeiten.

Erstelle eine erweiterbare App-Katalogstruktur. Integriere als mögliche
Apps unter anderem Immich, Jellyfin, Nextcloud, Home Assistant, Pi-hole,
AdGuard Home und Syncthing. Prüfe Image-Verfügbarkeit,
Architekturkompatibilität, Wartungszustand und Lizenzen. Zeige keine App
als installierbar an, wenn ihre Voraussetzungen nicht erfüllt sind.

## 5. Docker-Verwaltung

Docker ist eine Kernfunktion. Implementiere eine eigene, sichere und
optisch integrierte Verwaltungsoberfläche.

Funktionen: - Container auflisten und nach Status filtern. - Container
starten, stoppen, neu starten und kontrolliert entfernen. - Status,
Image, Ports, Laufzeit und Healthstatus anzeigen. - CPU-, RAM-,
Netzwerk- und möglichst I/O-Verbrauch anzeigen. - Live-Logs und
bisherige Logs ansehen. - Container-Details und Umgebungsvariablen mit
angemessener Geheimnisbehandlung anzeigen. - Images auflisten,
herunterladen und kontrolliert löschen. - Volumes und Netzwerke
verwalten. - Compose-Projekte erkennen und verwalten. - App-Container
und manuell erstellte Container unterscheiden.

Docker-Zugriff darf niemals ungeschützt über das Netzwerk exponiert
werden. Der Docker-Socket ist hochprivilegiert: kapsle die nötigen
Operationen in einen eng begrenzten Backend-Dienst mit
Authentifizierung, Autorisierung, Validierung und Audit-Logging. Biete
keinen beliebigen, ungeprüften Shell- oder Docker-Socket-Zugriff über
das Frontend an.

## 6. aspectra Photos

Entwickle eine eigenständige, hochwertige Fotos-App als Teil der
aspectraOS-Oberfläche. Verwende Immich als Backend über dessen
offizielle API. Bette nicht einfach die Immich-Weboberfläche per iframe
ein.

Funktionen, soweit von der Immich-API unterstützt: - Fotos und Videos
anzeigen. - Grid-, Timeline- und Albumansicht. - Foto-/Video-Vorschau
und Vollbildmodus. - Suche und Filter. - Personen und Orte, sofern API
und Immich-Konfiguration dies bereitstellen. - Responsive Galerie und
hochwertige, dezente Animationen. - Konfigurierbare Immich-Serveradresse
und sichere API-Authentifizierung. - Verständlicher Einrichtungszustand,
wenn Immich noch nicht installiert oder erreichbar ist.

API-Schlüssel dürfen nicht im Browser-Frontend offengelegt werden. Die
Anbindung erfolgt über das Backend bzw. einen sicheren serverseitigen
Proxy. Beachte Immich-API-Versionierung und Kompatibilität.

## 7. Systemeinstellungen

Implementiere: - Netzwerk und Hostname. - Benutzer, Anmeldung und
Passwortänderung. - Speichergeräte und Speicherbelegung. - Docker- und
App-Einstellungen. - System- und Sicherheitsupdates. -
Backup-Konfiguration und Backup-Status. - Systeminformationen und
Logs. - Neustart und Herunterfahren.

Gefährliche Aktionen müssen eine klare Bestätigung verlangen.

## 8. Technische Architektur

Wähle eine moderne, wartbare und möglichst schlanke Architektur.
Bevorzugte Technologien: - Frontend: React, TypeScript, Tailwind CSS,
Framer Motion und Lucide Icons. - Backend: Go oder Node.js/TypeScript. -
REST API und WebSockets für Live-Status. - Docker Engine und Docker
Compose. - systemd für native Systemdienste.

Du darfst begründet abweichen, wenn dadurch Installation, Sicherheit
oder Wartbarkeit deutlich besser werden. Trenne Frontend, Backend,
Systemintegration und App-Katalog sauber. Implementiere
Authentifizierung, Rollen/Berechtigungen, sichere Sitzungen, CSRF-Schutz
soweit relevant, Eingabevalidierung, Logging und robuste
Fehlerbehandlung.

## 9. Entwicklung vollständig containerisiert

Ich entwickle auf einem MacBook. Verändere mein macOS-System nicht und
installiere dort keine Projektabhängigkeiten.

Verbindliche Regeln: - Alle Linux-Build-Tools, Compiler und
Projektabhängigkeiten laufen in Docker-Containern. - Der ISO-Build läuft
in einem isolierten Linux-Build-Container. - Keine globalen
macOS-Paketinstallationen oder Systemänderungen. - Projektdateien
bleiben im Projektverzeichnis. - Temporäre Build-Daten und Caches werden
in klar benannten Docker-Volumes oder Projekt-Unterordnern
gespeichert. - Dokumentiere, wie Build-Container und Volumes
kontrolliert entfernt werden können. - Wenn Docker Desktop nicht
verfügbar ist, melde das klar und führe keine eigenständige
macOS-Installation durch.

Beachte: Der Docker-Daemon und Docker-Desktop benötigen selbst
Speicherplatz. Halte Build-Artefakte und Caches begrenzt und biete einen
nachvollziehbaren Cleanup-Befehl.

## 10. ISO-Build und Tests

Erstelle einen reproduzierbaren, automatisierten Build-Prozess. Die
fertige ISO muss: - Tatsächlich bootfähig sein. - Den Installer
enthalten. - Auf eine Festplatte installierbar sein. - Nach Installation
und Neustart persistent funktionieren. - Netzwerk und Webinterface
automatisch bereitstellen. - Docker und erforderliche Dienste
automatisch starten.

Teste, soweit technisch möglich: - ISO-Boot in QEMU. - Installation und
ersten Start. - DHCP und Webzugriff. - Anmeldung und
Sitzungsverwaltung. - Docker-Status und Containeraktionen. -
App-Installation und -Deinstallation. - Updates und Datenpersistenz. -
Immich-Anbindung mit Testinstanz oder klar dokumentiertem
Integrationstest. - Neustart und Wiederherstellung der Dienste.

Verwende automatisierte Tests und dokumentiere nicht getestete Bereiche
ehrlich. Behaupte niemals, ein Test sei erfolgreich gewesen, wenn er
nicht tatsächlich ausgeführt wurde.

## 11. Arbeitsweise

Arbeite selbstständig und iterativ: 1. Prüfe zuerst die vorhandene
Projektumgebung und erstelle einen knappen Umsetzungsplan. 2. Lege
Architektur, Build-Pipeline und Projektstruktur fest. 3. Implementiere
zuerst ein bootfähiges Grundsystem mit Installer, Netzwerk, Anmeldung
und Webinterface. 4. Implementiere anschließend Docker-Verwaltung und
App Store. 5. Ergänze aspectra Photos und weitere Systemfunktionen. 6.
Baue und teste die ISO wiederholt. 7. Behebe Fehler, bevor du das
Projekt als fertig bezeichnest.

Priorisiere ein tatsächlich installierbares, sicheres Grundsystem
gegenüber einer großen Zahl unfertiger Funktionen. Keine reine Demo,
kein reines Frontend-Mockup und keine Platzhalter für Kernfunktionen.
Triff sinnvolle technische Entscheidungen ohne unnötige Rückfragen.
Halte Statusberichte kurz.

## 12. Abschluss und Ausgabe

Das Projekt ist erst abgeschlossen, wenn eine ISO gebaut und die
wesentlichen Installations- und Funktionstests dokumentiert wurden.

Lege die fertige Datei hier ab:

`./release/aspectraOS.iso`

Zusätzlich: - `README.md` mit Installations- und Erststartanleitung. -
Kurze Liste bekannter Einschränkungen. - Prüfsumme der ISO (SHA-256). -
Ein reproduzierbarer Build-Befehl.

Gib am Ende den Pfad zur ISO, die Prüfsumme, die Testergebnisse und die
ersten Zugangsschritte aus. Gib keine unfertige oder nicht getestete
Datei als fertiges Produkt aus.

**Ziel:** aspectraOS soll sich wie ein eigenständiges, hochwertiges
Home-Server-Betriebssystem anfühlen: installieren, starten, IP-Adresse
im Browser öffnen und über eine elegante Oberfläche Apps, Docker, Fotos
und das System verwalten.
