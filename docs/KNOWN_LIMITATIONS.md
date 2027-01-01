# Bekannte Einschränkungen (v0.4.0)

**Installation & Boot**
- **Secure Boot wird nicht unterstützt** (ISO und Installation nutzen unsignierte GRUB-Images). Im UEFI deaktivieren.
- Der Installer ist ein geführter Text-Assistent (whiptail) an der lokalen Konsole, kein grafischer Installer.
- Nur x86_64. Keine Raspberry-Pi-/ARM-Images.
- Installation immer auf ein ganzes Laufwerk (GPT: BIOS-Boot, EFI, ext4-Root). Kein RAID/LVM/ZFS, kein Dual-Boot.
- WLAN wird nicht eingerichtet (nur kabelgebundenes Ethernet). Firmware ist nur für gängige Realtek-/Broadcom-NICs enthalten.

**Netzwerk**
- `NAME.local` funktioniert nur, wenn das Client-Gerät mDNS unterstützt (macOS/iOS/Linux ja, Windows meist ja, Android teils nein). Die IP-Adresse funktioniert immer.
- Statische IP: Bei Fehlkonfiguration ist der Server nur noch an der Konsole erreichbar. Das vorige Profil liegt als `/etc/systemd/network/20-aspectra-wired.network.bak`.
- Kein HTTPS out of the box (Weboberfläche über HTTP im lokalen Netz). Für Fernzugriff einen Reverse-Proxy/VPN verwenden.

**Updates**
- aspectraOS-Updates (aus GitHub-Releases) tauschen **Daemon, Weboberfläche und App-Katalog**. Dateien des Grundsystems (systemd-Units, Kernel, Konfiguration unter `/etc`) ändern sie nicht; dafür sind apt-Updates oder eine Neuinstallation nötig.
- Systeme mit **0.1.0** haben noch keinen Updater und müssen einmal mit der ISO ab 0.2.0 neu installiert werden.
- Der Rollback eines aspectraOS-Updates stellt Daemon und Katalog wieder her; Datenbankänderungen einer neueren Version werden nicht zurückgedreht (bisherige Schemaänderungen sind nur additiv).
- Geht der private Signaturschlüssel verloren, können installierte Systeme keine Updates mehr annehmen (Neuinstallation mit neuem Schlüssel nötig). Siehe docs/RELEASING.md.
- Rollbacks nach fehlgeschlagenen App-Updates sind **best effort**: Konfiguration und vorherige Images werden wiederhergestellt, Datenbankmigrationen nicht. Für kritische Apps (Immich, Nextcloud) wird vor dem Update eine Kopie des Datenordners angeboten.
- Image-Updates werden für Tag-basierte Images per Registry-Digest erkannt. Katalog-Apps pinnen konkrete Versionen; neue Versionen kommen mit einer neuen aspectraOS-Version des Katalogs.
- Die Docker-Engine-Aktualisierung unterbricht laufende Container kurz.

**Apps**
- Pi-hole und AdGuard Home belegen beide Port 53 und schließen sich gegenseitig aus.
- AdGuard Home: Im Einrichtungsassistenten muss als Admin-Port 3000 gewählt werden.
- Home Assistant läuft im Host-Netzwerk (für Geräteerkennung).
- Apps werden direkt über ihre Ports geöffnet (z. B. `:2283`), nicht über einen gemeinsamen Proxy mit Single Sign-On.
- Katalog-Apps wurden auf Verfügbarkeit (Image/Tag, amd64+arm64) und Lizenz geprüft; **eine vollständige Installation jeder Katalog-App auf dem fertigen System wurde nicht durchgeführt** (siehe TESTING.md).

**App-Store-Quellen, Personalisierung**
- Fremdquellen werden nicht automatisch aktualisiert; „Aktualisieren“ in *App Store → Quellen* lädt sie neu.
- Die CasaOS-Umwandlung übernimmt Metadaten, Ports, Pfade und PUID/PGID; CasaOS-eigene Erweiterungen
  (z. B. `x-casaos.tips`, Mehrsprachigkeit über de/en hinaus, Konfigurationsdialoge pro Variable) nicht.
  Apps mit Docker-Socket, privileged oder Host-Pfaden werden bewusst abgelehnt (z. B. Portainer).
- Fremd-Apps und eingebaute Apps teilen sich die Port-Prüfung nur über den im Manifest angegebenen Port.
- Profilbilder und Hintergründe: HEIC/AVIF werden nicht angenommen (nur JPEG, PNG, GIF, WebP). Animierte GIFs
  werden als Standbild gespeichert. Vor dem Anmelden zeigt der Anmeldebildschirm statt eines eigenen
  Hintergrundbilds den Standardhintergrund.

**Eingebundene Docker-Hosts (aspectra-agent)**
- Systemupdates nur für Hosts mit `apt` und systemd, nur nach Erlaubnis auf dem Host (`AGENT_ALLOW_HOST_UPDATES=1`). Kein Wechsel auf die nächste Debian-Version, kein automatischer Zeitplan. Synology, QNAP und Unraid werden nicht unterstützt.
- Das Terminal zeigt die Ausgabe der Container; Befehle in Containern sind nicht möglich.
- Auf fremden Hosts: Ansehen, Logs, Ressourcen, Starten/Stoppen/Neustarten und Image-Updates bestehender Container. Kein freies Anlegen oder Löschen, keine Compose-Verwaltung, keine App-Installation.
- Container-Updates auf Hosts erstellen den Container neu (wie Watchtower). Bei Compose-Projekten mit mehreren abhängigen Diensten wird jeder Dienst einzeln aktualisiert, nicht das Projekt als Ganzes. Automatische Updates gibt es für Hosts nicht; jedes Update wird von Hand gestartet.
- Der Agent aktualisiert sich nicht selbst (Befehl in docs/AGENT.md).
- Das Agent-Image `ghcr.io/aspectra-world/aspectra-agent` existiert erst nach dem ersten Release über GitHub Actions; bis dahin lokal bauen (`make agent`).
- Der Host muss den Port 7443 für aspectraOS erreichbar machen; Docker Desktop/Windows-Hosts wurden nicht getestet.

**Widgets**
- Spotify: Steuerung nur mit Premium; nur Geräte, die bei Spotify angemeldet sind. Gegen ein echtes Spotify-Konto nicht getestet.
- Navidrome spielt nur, solange das Widget sichtbar ist (z. B. am Wandtablet); keine Wiedergabe im Hintergrund über Seitenwechsel.
- Wetter: nur Open-Meteo; keine Unwetterwarnungen.

**HTTPS**
- Let's Encrypt ist nur gegen die Konfiguration getestet, nicht mit einer echten Ausstellung (braucht eine öffentliche Domain und Portfreigabe). Nur HTTP-01 und TLS-ALPN, kein DNS-01 (keine Wildcards).
- Die eigene Zertifizierungsstelle muss auf jedem Gerät einmal installiert werden; ohne sie warnt der Browser weiter.

**Wandtablet-Modus**
- Ansichten gehören zum Benutzerkonto; welche ein Gerät zeigt, merkt sich der Browser. Für ein fest montiertes Tablet empfiehlt sich ein eigenes Benutzerkonto (Rolle „Benutzer“ – dann ohne Steuerung, siehe aspectra Home).
- Bildschirm wach halten braucht HTTPS und einen Browser mit Screen Wake Lock.

**aspectra Home**
- Eine Home-Assistant-Instanz, ein Token für alle Benutzer. Steuern nur als Administrator (keine Freigabe einzelner Geräte für Benutzer).
- Nicht unterstützt: Schlösser, Alarmanlagen, Mediaplayer, Staubsauger, Rasenmäher, Eingabe-Helfer außer `input_boolean`, Kamera-Streams nur als MJPEG bzw. Einzelbild (kein HLS/WebRTC). Ein Gerät mit mehreren Lampen oder Schaltern zeigt die erste als Hauptsteuerung, die übrigen als Schalter in den Details.
- Räume einzelner Entitäten, die von ihrem Gerät abweichen, werden nicht beachtet – es zählt der Raum des Geräts.
- Getestet gegen einen simulierten Home Assistant und gegen das echte Home Assistant 2026.11.3 im Container mit der Demo-Integration; nicht gegen echte Geräte (Zigbee, Shelly …).

**aspectra Printing**
- Getestet mit einem simulierten Bambu Lab A1 und P2S (Protokolle MQTT/FTPS/Kamera nachgebildet), **noch nicht mit einem echten Drucker** an aspectraOS. Das P2S-Befehlsformat folgt dem, was andere Projekte an einem echten P2S belegt haben.
- Über das Bambu-Konto: kein Druckstart, Pause oder Abbruch aus aspectraOS (Bambu erlaubt das nur der eigenen App); Dateien werden auf den Drucker kopiert und dort gestartet. Die automatische Adresssuche braucht aspectraOS im selben Netz (Broadcast); sonst die IP von Hand eintragen. Dass FTPS und Kamera am P2S im Cloud-Modus mit dem Zugangscode erreichbar sind, ist nur am Simulator geprüft.
- Im LAN-only-Modus brauchen P2S/H2 den Entwicklermodus am Drucker. Die Kamera von P2S/X1/H2 läuft über ffmpeg (RTSPS → MJPEG, 5 Bilder/s, max. 1280 px) und kostet etwas CPU, solange jemand zusieht. X1 und H2 sind nicht eigens getestet. Ohne Adresse im Heimnetz (nur Bambu-Konto) keine Kamera, keine Dateien, kein Druckstart.
- Gedruckt wird immer auf dem ersten eingetragenen Drucker; mehrere Drucker werden angezeigt, die Warteschlange gilt aber für einen.
- Keine Übernahme der alten Daten aus aspectra.home (bewusst neu begonnen).

**aspectra Photos**
- Im Modus „Gemeinsam“ nutzen alle Benutzer den API-Schlüssel eines Immich-Kontos; mit „Jeder sein eigenes Immich“ (Apps & Freigaben) hat jeder Benutzer seinen eigenen.
- Hochladen, Bearbeiten, Alben anlegen, Personen benennen und Teilen erfolgen in der Immich-App; aspectra Photos ist eine Galerie mit Favoriten-Markierung.
- Weltkugel: Satellitenbilder reichen bis Zoomstufe 8, danach folgt eine gezeichnete Straßenkarte (OpenFreeMap), kein Luftbild. Ohne Internet oder ausgeschaltet bleibt die Erde aus dem Weltall (Bilder eingebaut). Sonnenstand und Wolken sind Gestaltung, keine echte Tageszeit und kein Wetter. Der Browser spricht nur mit aspectraOS; der Kartendienst sieht die Adresse des Servers und die abgerufenen Kartenteile. Braucht WebGL und die Immich-Berechtigung `map.read`.
- Intelligente Suche, Personen und Orte hängen von der Immich-Konfiguration (Machine Learning, Reverse Geocoding) ab.
- Gegen eine echte Immich-Instanz wurde die Anbindung in dieser Version nicht automatisiert getestet.

**Sonstiges**
- Benutzerrollen: Administrator und Benutzer. Rechte pro App (*Apps & Freigaben*) blenden eine Store-App in aspectraOS aus. Der eigene Port der App bleibt im Heimnetz erreichbar, dort zählt nur ihre eigene Anmeldung.
- Vaultwarden braucht auf jedem Gerät das Zertifikat des Servers (oder ein eigenes bzw. Let's-Encrypt-Zertifikat), sonst warnen Browser und lehnen die Bitwarden-Apps die Verbindung ab.

**0.10: Benachrichtigungen, Sicherungen, Dateien, Sicherheit**
- Sicherungen: höchstens zwei Ziele. Das zweite bekommt Kopien des ersten; fällt das erste aus, entsteht auch auf dem zweiten nichts Neues. Aus VMs lassen sich keine einzelnen Dateien holen, aus Containern nur alle Daten als TAR. Debian-Pakete und das Betriebssystem gehören nicht zur Sicherung; ein Rollback setzt Einstellungen und Daten zurück, keine Paketversionen.
- Docker-Hosts: gesichert werden Einrichtung und beschreibbare Volumes/Ordner der Container, nicht das Host-System. Nur lesend eingebundene Ordner und Systempfade bleiben außen vor. Ein fehlendes Image wird beim Wiederherstellen aus der Registry geladen.
- Wiederherstellungstest prüft 5 % der Daten und die Datenbank, nicht jede App einzeln.
- Uptime-Verlauf liegt nur im Speicher (nach Neustart leer).
- Kalender: Wiederholungen mit BYSETPOS, BYWEEKNO, BYYEARDAY und stündliche Regeln werden nicht aufgelöst (nur der erste Termin). Kalender sind nicht pro Benutzer, sondern für alle.
- Energie-Widget: Daten aus dem Home-Assistant-Verlauf (Standard 10 Tage Aufbewahrung im Recorder) – ältere Tage zeigen 0.
- Gäste bekommen keine Live-Verbindung; Gerätezustände werden alle 5 Sekunden neu geladen.
- Passkeys brauchen HTTPS mit einem Namen; ein Wechsel des Namens (z. B. von `aspectra.local` auf die eigene Domain) erfordert neue Passkeys.
- DNS-01: nur Cloudflare, Hetzner DNS, deSEC und DuckDNS.
- Festplatten formatieren: immer das ganze Laufwerk mit einer ext4-Partition. Kein LVM, Btrfs/ZFS oder NTFS/exFAT. Aushängen oder Entfernen eines formatierten Laufwerks geht derzeit nur über die Konsole (`/etc/fstab`, Einträge unter `/mnt/aspectra`).

- Speicherverbund: mdadm mit ext4 (zwei Laufwerke gespiegelt, sonst RAID 5 oder 6). Nachträglich vergrößern oder die Art ändern geht nicht, das Systemlaufwerk gehört nie dazu. Schleichende Bitfehler erkennt er nicht (keine Prüfsummen wie bei ZFS). Fehlt eine Platte beim Start, wartet der Server bis zu 20 Sekunden auf sie. In einer VM getestet, nicht mit echten Platten.

**0.11: Grundriss, Timer, Pakete, Push, VMs, Sprache**
- Englische Oberfläche: Übersetzung zur Laufzeit; Beschreibungen im App-Katalog, Meldungen des Servers und Daten (Raumnamen, Paketstatus) bleiben deutsch.
- Push braucht HTTPS; am iPhone erst ab iOS 16.4 und nur aus der zum Home-Bildschirm hinzugefügten App.
- Paketstatus nur mit eigenem DHL- bzw. 17TRACK-Schlüssel (17TRACK kostenlos bis 100 Sendungen im Monat).
- Grundriss: Räume sind Rechtecke (L-Formen aus mehreren Räumen), Möbel sind vereinfachte Formen; keine Dachschrägen.
- Timer/Wecker klingeln nur auf geöffneten aspectraOS-Bildschirmen; Browser spielen Töne erst nach einer ersten Berührung.
- VMs: nur x86_64-Gäste; ohne KVM sehr langsam. Grafikkarten durchreichen (VFIO) ist gebaut, aber **nicht mit echter Hardware getestet**; andere PCI-Geräte gehen nicht, eingebaute Intel-/AMD-Grafik oft nicht. Beim Umzug auf einen anderen Server ist die VM aus, solange sie übertragen wird; der neue Server braucht dafür den Port 8377 im selben Netz. Snapshots im Betrieb halten die VM an, solange der Arbeitsspeicher geschrieben wird. Festplatten mit Snapshots lassen sich nicht vergrößern. Die Netzwerkbrücke gilt für die erste kabelgebundene Schnittstelle.
- USV-Abschaltung von Docker-Hosts nur auf Hosts mit systemd und `AGENT_ALLOW_POWEROFF=1`.
- Abfahrten: der öffentliche transport.rest-Dienst deckt nur Berlin/Brandenburg ab.

