# Changelog

## 0.14.2 – 2027-01-01

### Deutsch
- **Weltkugel lädt viel schneller:** Sie wird schon im Hintergrund vorbereitet, sobald du aspectra Photos öffnest. Feinere Satellitenbilder aus dem Internet lädt sie erst, wenn du hineinzoomst.
- Die Erde erscheint sofort, auch wenn Immich für die Liste der Fotos länger braucht. Die Fotos kommen dann nach.

### English
- **The globe loads much faster:** it is prepared in the background as soon as you open aspectra Photos. Finer satellite pictures from the internet are only loaded once you zoom in.
- The Earth appears at once, even if Immich takes longer to list the photos. The photos follow.

## 0.14.1 – 2027-01-01

### Deutsch
- **Weltkugel neu gestaltet:** natürliche Farben, tiefblaue Meere, ziehende Wolken, Sonnenlicht und eine Nachtseite mit Stadtlichtern. Um die Erde liegt ein feiner blauer Schein. Das alles funktioniert auch ohne Internet.
- Fotos auf der Weltkugel sind kleiner und verblassen zum Rand hin. Die Erde passt jetzt auf jedem Bildschirm ganz ins Bild.

### English
- **Redesigned globe:** natural colours, deep blue seas, drifting clouds, sunlight and a night side with city lights. A fine blue glow surrounds the Earth. All of this works without the internet too.
- Photos on the globe are smaller and fade towards the edge. The whole Earth now fits on every screen.

## 0.14.0 – 2026-12-30

### Deutsch
- **Debian deiner Docker-Hosts aktualisieren:** *Updates → Docker-Hosts* zeigt offene Systempakete und Sicherheitsupdates (Debian, Ubuntu, Raspberry Pi OS) und installiert sie über den aspectra-agent. Das Update läuft weiter, auch wenn Docker dabei neu startet. Ist ein Neustart nötig, geht er von dort.
  - Braucht den Agent ab 0.14.0 und deine einmalige Erlaubnis auf dem Host. Den Befehl dafür zeigt der Knopf *Erlauben*.
- **Docker mit Live-Terminal:** Apps, Stacks und Container stehen links, rechts siehst du live, was alle Container eines Stacks ausgeben. Den ganzen Stack oder einzelne Container startest, stoppst oder startest du von dort neu, auch auf Docker-Hosts.
- **Weltkugel in aspectra Photos:** Eine drehbare Erde zeigt, wo deine Fotos entstanden sind. Beim Hineinzoomen wird sie zur Karte mit Straßen und Häusern. Der Immich-Schlüssel braucht dafür die Berechtigung „map.read“.
  - Kartendetails lädt der Server aus dem Internet (OpenFreeMap, NASA). Das lässt sich unter *aspectra Photos → Verbindung* ausschalten.
- Der aspectra-agent lässt sich nicht mehr versehentlich aus aspectraOS heraus stoppen.

### English
- **Update Debian on your Docker hosts:** *Updates → Docker hosts* shows open system packages and security updates (Debian, Ubuntu, Raspberry Pi OS) and installs them through the aspectra-agent. The update continues even if Docker restarts meanwhile. If a restart is needed, you start it from there.
  - Needs agent 0.14.0 or later and your one-time permission on the host. The *Allow* button shows the command.
- **Docker with a live terminal:** apps, stacks and containers are on the left; on the right you see live what all containers of a stack print. Start, stop or restart the whole stack or single containers from there, on Docker hosts too.
- **Globe in aspectra Photos:** an Earth you can turn shows where your photos were taken. Zooming in turns it into a map with streets and houses. The Immich key needs the permission "map.read" for this.
  - The server loads map details from the internet (OpenFreeMap, NASA). You can switch this off under *aspectra Photos → Connection*.
- The aspectra-agent can no longer be stopped from aspectraOS by accident.

## 0.13.1 – 2026-12-25

### Deutsch
- **Wartungsplan für den P2S:** *aspectra Printing → Wartung* sagt dir, wann du was reinigen, ölen oder fetten musst, nach Druckstunden oder Tagen. Wird etwas fällig, kommt eine Meldung.
- Wartung: „Zuletzt erledigt“ lässt sich nachtragen, wenn du schon vorher gewartet hast.
- Behoben: Der Wartungsplan des A1 wurde auch für andere Modelle angeboten. Beim Übernehmen des P2S-Plans verschwinden A1-Aufgaben, die noch nie erledigt wurden.
- **Kamera von P2S, X1 und H2:** Ist der Drucker nicht erreichbar, steht dort jetzt ein verständlicher Hinweis statt einer technischen Meldung.
- Behoben: Bekam der Drucker eine neue Adresse, während die Kamera offen war, versuchte aspectraOS es weiter mit der alten.

### English
- **Maintenance plan for the P2S:** *aspectra Printing → Maintenance* tells you when to clean, oil or grease what, by print hours or days. You get a message when something is due.
- Maintenance: "Last done" can be entered afterwards if you serviced the printer before.
- Fixed: the A1 maintenance plan was offered for other models too. Adopting the P2S plan removes A1 tasks that were never done.
- **Camera of P2S, X1 and H2:** if the printer cannot be reached, you now see a clear hint instead of a technical message.
- Fixed: if the printer got a new address while the camera was open, aspectraOS kept trying the old one.

## 0.13.0 – 2026-12-24

### Deutsch
- **Sicherungen neu gebaut:** *Einstellungen → Sicherungen* führt durch Wohin, Was und Wann.
  - Ziel direkt in der Oberfläche einrichten: NAS über SMB oder NFS, mit Freigaben-Suche und Verbindungstest. USB-Platte, Nextcloud, S3 und restic-Server gehen weiter.
  - Neu dabei: beliebige Ordner und **Container auf Docker-Hosts mit dem aspectra-agent** (Einrichtung, Volumes und Ordner). Das braucht den Agent ab 0.13.0.
  - Verpasste Sicherungen werden nachgeholt, wenn der Server zur eingestellten Zeit aus war.
- **Einfach zurück:** Jede Sicherung ist ein Tag in der Liste. Von dort stellst du Apps, VMs, Ordner, Container oder aspectraOS wieder her. Der jetzige Stand wird vorher gesichert.
- **Schneller Rollback:** aspectraOS merkt sich seine Einstellungen täglich und vor jedem Update und kehrt in Sekunden dorthin zurück.
- **Umzug auf einen neuen Server:** vorhandene Sicherung mit dem Schlüssel verbinden und alles auf einmal wiederherstellen.
- **Zweites Ziel:** Sicherungen zusätzlich an einen zweiten Ort kopieren, etwa vom NAS in die Cloud. Wiederherstellen geht von beiden.
- **Einzelne Dateien** aus einer Sicherung ansehen und herunterladen, ohne etwas zurückzusetzen.
- **Eigene Container auf diesem Server** (nicht aus dem App Store) lassen sich mitsichern und wiederherstellen.
- **Speicherverbund (RAID):** *Einstellungen → Speicher* verbindet mehrere Laufwerke, sodass eines oder zwei ausfallen dürfen. Mit Meldung bei einem Ausfall und geführtem Ersetzen.
- **Vier neue Apps im Store:** Paperless-ngx, Vaultwarden, Audiobookshelf und Mealie. Vaultwarden nutzt automatisch das Zertifikat dieses Servers.
- **Rechte pro App:** *Einstellungen → Apps & Freigaben* legt für jede App aus dem Store fest, wer sie sieht.
- **VMs stabiler:**
  - Beim Herunterfahren des Servers fahren die VMs vorher sauber herunter.
  - Abgestürzte VMs starten von selbst neu, mit Meldung.
  - Ist die Festplatte des Servers voll, wird die VM angehalten und lässt sich danach fortsetzen.
  - Vor dem Start prüft aspectraOS, ob genug Arbeitsspeicher frei ist.
- **VMs können mehr:** Snapshots im laufenden Betrieb, Klonen, Windows 11 mit TPM und Secure Boot, schnelle virtio-Treiber für Windows, USB-Geräte durchreichen, Auslastung und Protokoll je VM, ISO auswerfen.
- **VMs umziehen:** eine VM mit einem Code auf einen anderen aspectraOS-Server übertragen, verschlüsselt und mit allen Snapshots.
- **Grafikkarte an eine VM weitergeben** (braucht VT-d bzw. IOMMU). Noch nicht mit echter Hardware getestet.
- Behoben: Ist aspectraOS über HTTPS geöffnet, führen die Links zu Apps und Containern nicht mehr ins Leere.
- Behoben: Ein schon eingebundenes Laufwerk ließ sich manchmal nicht neu formatieren, weil andere Dienste es festhielten.
- Behoben: Wurde die Sicherung einer laufenden VM unterbrochen, konnten beim nächsten Versuch neu geschriebene Daten dieser VM verloren gehen.

### English
- **Backups rebuilt:** *Settings → Backups* walks you through where, what and when.
  - Set up the target right in the interface: NAS over SMB or NFS, with share search and connection test. USB disk, Nextcloud, S3 and restic servers still work.
  - New: any folders and **containers on Docker hosts with the aspectra-agent** (setup, volumes and folders). This needs agent 0.13.0 or later.
  - Missed backups are caught up on if the server was off at the set time.
- **Easy way back:** every backup is a day in the list. From there you restore apps, VMs, folders, containers or aspectraOS. The current state is backed up first.
- **Quick rollback:** aspectraOS saves its settings every day and before every update and returns to them in seconds.
- **Moving to a new server:** connect an existing backup with its key and restore everything at once.
- **Second target:** also copy backups to a second place, from the NAS to the cloud for example. You can restore from both.
- View and download **single files** from a backup without rolling anything back.
- **Your own containers on this server** (not from the App Store) can be backed up and restored too.
- **Disk array (RAID):** *Settings → Storage* joins several disks so that one or two may fail. With a message when one fails and guided replacement.
- **Four new apps in the store:** Paperless-ngx, Vaultwarden, Audiobookshelf and Mealie. Vaultwarden uses the certificate of this server automatically.
- **Rights per app:** *Settings → Apps & sharing* sets who sees each app from the store.
- **More robust VMs:**
  - When the server shuts down, the VMs shut down cleanly first.
  - Crashed VMs restart by themselves, with a message.
  - If the server's disk is full, the VM is paused and can be resumed afterwards.
  - Before starting, aspectraOS checks that enough memory is free.
- **VMs can do more:** snapshots while running, cloning, Windows 11 with TPM and Secure Boot, fast virtio drivers for Windows, passing on USB devices, usage and log per VM, ejecting the ISO.
- **Moving VMs:** transfer a VM to another aspectraOS server with a code, encrypted and with all snapshots.
- **Pass a graphics card to a VM** (needs VT-d or IOMMU). Not yet tested with real hardware.
- Fixed: when aspectraOS is open over HTTPS, links to apps and containers no longer lead nowhere.
- Fixed: a disk already in use by aspectraOS could sometimes not be formatted again because other services held on to it.
- Fixed: if the backup of a running VM was interrupted, data newly written by that VM could be lost at the next attempt.

## 0.12.5 – 2026-12-20

### Deutsch
- **Echter Fortschritt bei Updates:** Der Balken blieb bei Container-Updates bisher bei 20 % stehen, bis alles fertig war. Jetzt zeigt er jeden Schritt:
  - Image laden, gemessen an den heruntergeladenen und entpackten Schichten
  - Container anhalten, neu anlegen und warten, bis er läuft
  - alten Container entfernen

  Das gilt für Container auf diesem Server und auf eingebundenen Docker-Hosts. Für Docker-Hosts braucht es den aspectra-agent ab 0.12.5; ältere Agents funktionieren weiter, nur ohne Zwischenschritte.
- System- und Docker-Updates über apt zeigen jetzt ebenfalls den Fortschritt beim Herunterladen und Installieren der Pakete.
- **Container nachts automatisch aktualisieren:**
  - Automationen haben zwei neue Aktionen: „Nach Updates suchen“ und „Container aktualisieren“.
  - Bei „Container aktualisieren“ wählst du Container von diesem Server und von eingebundenen Docker-Hosts per Häkchen, oder „Alle Container mit Update“.
  - Zur gewählten Zeit prüft aspectraOS und aktualisiert nur die Container mit neuem Image, einen nach dem anderen. Geht etwas schief, läuft der alte Container wieder.
  - Dafür gibt es die Vorlage „Container nachts aktualisieren (3 Uhr)“.
- Die Update-Prüfung schaut jetzt auch nach neuen Images für Container auf diesem Server, die nicht aus dem App Store stammen. Sie stehen unter *Server → Updates* in „Container auf diesem Server“.
- Homescreen: Beim Scrollen verschwindet der Inhalt oben weich und leicht unscharf unter der Kopfleiste, statt hart abgeschnitten zu werden.

### English
- **Real progress for updates:** container updates used to sit at 20 % until everything was done. The bar now follows every step:
  - pulling the image, measured by downloaded and unpacked layers
  - stopping, re-creating and waiting until the container runs
  - removing the old container

  This works for containers on this server and on connected Docker hosts. Docker hosts need aspectra-agent 0.12.5 or later; older agents keep working, just without the steps in between.
- System and Docker updates through apt now also show progress while downloading and installing packages.
- **Update containers automatically at night:**
  - Automations have two new actions: "Check for updates" and "Update containers".
  - For "Update containers" you tick containers on this server and on connected Docker hosts, or choose "All containers with an update".
  - At the chosen time aspectraOS checks and updates only the containers with a new image, one after the other. If something goes wrong, the old container runs again.
  - The template "Update containers at night (3 am)" sets this up.
- The update check now also looks for new images of containers on this server that are not from the App Store. They are listed under *Server → Updates* in "Containers on this server".
- Home screen: when scrolling, content now fades out softly with a light blur under the header instead of being cut off.

## 0.12.4 – 2026-12-20

### Deutsch
- **Gastzugang enger:** Gäste bekommen nur noch die Daten der Widgets auf ihrer Ansicht. Listen nur die dort gewählten (auch beim Abhaken und Leeren), Termine nur mit Kalender- oder Nova-Widget, sonst höchstens die Müllabfuhr. Putzplan, Essensplan, Strompreis, Abfahrten und Wetter nur mit ihrem Widget. Pakete und Grundriss sind für Gäste ganz gesperrt. Gäste für einzelne Geräte bekommen keine Haushaltsdaten.
- **„Nur Heimnetz und VPN“ hinter Proxy und Tunnel:** Kommt eine Anfrage über einen Reverse Proxy oder Cloudflare Tunnel, muss auch jede Besucheradresse erlaubt sein, die er nennt. Vorher galt jeder Besucher als Heimnetz, weil der Proxy selbst im Heimnetz steht. *Fernzugriff* weist auf eine Verbindung über einen Proxy hin.

### English
- **Tighter guest access:** guests only get the data of the widgets on their board. Lists only the ones chosen there (also for ticking off and clearing), appointments only with a calendar or Nova widget, otherwise at most the waste collection. Chores, meals, power price, departures and weather only with their widget. Parcels and the floor plan are closed to guests. Guests for chosen devices get no household data.
- **"Home network and VPN only" behind a proxy or tunnel:** a request through a reverse proxy or Cloudflare Tunnel is allowed only if every visitor address it names is allowed too. Before, every visitor counted as home network, because the proxy itself sits there. *Remote access* points out a connection through a proxy.

## 0.12.3 – 2026-12-19

### Deutsch
- **Aufgeräumtes Dock:**
  - Fotos, Dateien, Printing und aspectra Home erscheinen erst im Dock, wenn sie eingerichtet sind. Das heißt: Immich verbunden, eigene Nextcloud oder WebDAV verbunden, ein Drucker eingetragen bzw. Home Assistant verbunden.
  - Bis dahin stehen sie im App Store unter „In aspectraOS enthalten“ mit „Einrichten“. Die Suche findet sie ebenfalls.
- **Neue App „Server“:** Docker, VMs und Updates sind jetzt eine App mit drei Reitern statt drei Symbole im Dock. Die bisherigen Adressen (`/docker`, `/vms`, `/updates`) funktionieren weiter. Die Suche findet Docker, VMs und Updates auch einzeln.
- **Einstellungen in fünf Gruppen:** Ich, Haushalt, Zuhause, Server und System. Oben steht ein Suchfeld, das auch Stichwörter wie „WireGuard“, „SMB“ oder „Passkey“ kennt. Mit Enter öffnet sich der erste Treffer.
- Unter *Einstellungen → Personalisierung → Apps in der Taskleiste* steht bei noch nicht eingerichteten Apps ein Link „Einrichten“.

### English
- **Tidier dock:**
  - Photos, Files, Printing and aspectra Home only appear in the dock once they are set up: Immich connected, your own Nextcloud or WebDAV connected, a printer added or Home Assistant connected.
  - Until then they are listed in the App Store under "Included in aspectraOS" with "Set up", and search finds them too.
- **New "Server" app:** Docker, VMs and Updates are now one app with three tabs instead of three icons in the dock. The old addresses (`/docker`, `/vms`, `/updates`) keep working, and search still finds Docker, VMs and Updates on their own.
- **Settings in five groups:** Me, Household, Home, Server and System. A search field at the top also knows keywords like "WireGuard", "SMB" or "passkey". Enter opens the first match.
- Under *Settings → Personalisation → Apps in the task bar*, apps that are not set up yet get a "Set up" link.

## 0.12.2 – 2026-12-12

### Deutsch
- **Ruhigerer Homescreen:**
  - Das Dock zeigt die App-Symbole in Textfarbe. Nur die offene App ist hell und hat ihren Orbit-Bogen. Die bunten Dock-Stile gibt es weiter unter *Einstellungen → Personalisierung*.
  - Fortschrittsbalken und die CPU-Kurve sind einfarbig im Akzentblau statt mit Verlauf, ebenso „OS“ im Schriftzug.
  - Die Werkzeuge oben rechts (Suche, Hilfe, Bearbeiten, Aufgaben, Benachrichtigungen, Hell/Dunkel) sitzen auf einer gemeinsamen Leiste.
  - Profilbilder ohne Foto zeigen die Initialen auf einer ruhigen Fläche statt auf einem blauen Verlauf.
- Server-Karten und angepinnte Geräte füllen die volle Breite, so enden alle Abschnitte auf derselben Linie. Eine Server-Karte ohne CPU-Verlauf zeigt eine Grundlinie statt einer Lücke.
- Abschnittsüberschriften ohne Deko-Punkt. Karten auf dunklem Hintergrund mit feiner Kante und weicherem Schatten.
- Neue Homescreens starten ohne Begrüßung unter der Uhr. Sie lässt sich in den Einstellungen des Uhr-Widgets wieder einschalten.

### English
- **Calmer home screen:**
  - The dock shows app icons in the text colour. Only the open app is bright and keeps its orbit arc. The colourful dock styles are still available under *Settings → Personalisation*.
  - Progress bars and the CPU line are solid accent blue instead of a gradient, and so is "OS" in the wordmark.
  - The tools at the top right (search, help, edit, tasks, notifications, light/dark) sit on one shared bar.
  - Profile pictures without a photo show the initials on a quiet disc instead of a blue gradient.
- Server cards and pinned devices fill the full width, so all sections end on the same line. A server card without CPU history shows a baseline instead of a gap.
- Section headings without the decorative dot. Cards on dark backgrounds get a fine edge and a softer shadow.
- New home screens start without the greeting under the clock. It can be turned back on in the clock widget's settings.

## 0.12.1 – 2026-12-10

### Deutsch
- **VMs als eigene App:** Virtuelle Maschinen haben jetzt ein eigenes Symbol im Dock (für Administratoren), wie Docker und Printing – statt eines Reiters in Docker. Wer es nicht braucht, blendet es unter *Einstellungen → Personalisierung* aus.
- Die VM-Karten passen auf dem Handy jetzt in die Breite.

### English
- **VMs as an app of their own:** virtual machines now have their own icon in the dock (for administrators), like Docker and Printing – instead of a tab in Docker. If you don't need it, hide it under *Settings → Personalisation*.
- The VM cards now fit the width of a phone.

## 0.12.0 – 2026-12-10

### Deutsch
- **Sicherung für virtuelle Maschinen:** *Einstellungen → Sicherungen* sichert jetzt auch VMs – Festplatte, Einstellungen und UEFI-Variablen, alle oder ausgewählte. Laufende VMs laufen dabei weiter: QEMU schreibt kurz in eine Zwischendatei, danach wird sie zurückgeführt. Mit dem QEMU-Gast-Agent in der VM (bei Home Assistant OS schon dabei) ist der Stand so sauber wie nach dem Herunterfahren.
- **VM wiederherstellen:** aus jedem Snapshot der Sicherung; eine ausgeschaltete VM wird ersetzt, eine gelöschte kommt zurück – auch auf einem neu installierten aspectraOS.
- **VM-Snapshots** (Uhr-Symbol an der VM): den Stand der Festplatte festhalten, etwa vor einem Update im Gast-System, und in Sekunden dorthin zurückkehren. Geht bei ausgeschalteter VM.

### English
- **Backups of virtual machines:** *Settings → Backups* now also backs up VMs – disk, settings and UEFI variables, all or selected ones. Running VMs keep running: QEMU briefly writes into a temporary file, which is merged back afterwards. With the QEMU guest agent in the VM (included in Home Assistant OS) the state is as clean as after a shutdown.
- **Restore a VM:** from any snapshot of the backup; a VM that is off is replaced, a deleted one comes back – also on a freshly installed aspectraOS.
- **VM snapshots** (clock icon on the VM): keep the state of the disk, for example before an update in the guest system, and go back to it in seconds. Works while the VM is off.

## 0.11.1 – 2026-12-10

### Deutsch
- **Netzwerkfreigaben bleiben an:** Wurde die USV-Software (NUT) nachinstalliert, schaltete aspectraOS dabei auch laufende SMB- und NFS-Freigaben ab – sie fehlten dann auch nach jedem Neustart. Umgekehrt stoppte das Nachinstallieren der Freigaben eine eingerichtete USV. Jetzt richtet aspectraOS nach einer Installation nur den jeweiligen Bereich wieder so ein, wie er eingestellt ist.
- **Schnellerer Start:** Die Oberfläche lädt beim Start 2 statt rund 30 Skriptdateien, die Symbole kommen gebündelt nach. Die Hilfe wird erst beim ersten Öffnen geladen.
- **Design-Vorschau vollständig:** Speicher, USV, Verlauf und die Zuhause-Einstellungen zeigen in der Vorschau jetzt Beispieldaten statt „nicht verfügbar“.
- **Mehr automatische Tests:** Der ISO-Test in QEMU prüft jetzt auch Freigaben, USV, das Nachinstallieren von Paketen, virtuelle Maschinen (anlegen, starten, Konsole, Neustart, löschen, Autostart nach einem Neustart), Push-Anmeldung, Pakete, Grundriss und Timer – und dass alles einen Neustart übersteht.

### English
- **Network shares stay on:** installing the UPS software (NUT) afterwards also switched off running SMB and NFS shares – they were then missing after every restart as well. The other way round, installing the shares stopped a configured UPS. Now aspectraOS sets up only the area that was installed again, the way it is configured.
- **Faster start:** the interface loads 2 instead of about 30 script files at start, icons follow in one bundle. The help is loaded only when it is opened for the first time.
- **Design preview complete:** storage, UPS, history and the home settings now show sample data in the preview instead of "not available".
- **More automated tests:** the ISO test in QEMU now also checks shares, UPS, installing packages afterwards, virtual machines (create, start, console, reset, delete, autostart after a restart), push sign-up, parcels, floor plan and timers – and that all of it survives a restart.

## 0.11.0 – 2026-12-07

### Deutsch
- **3D-Grundriss in aspectra Home:** Räume zeichnen, Möbel aus einer Bibliothek mit über 30 Stücken hineinstellen (ziehen, drehen, Maße und Farbe), Lampen, Steckdosen und Sensoren dort platzieren, wo sie wirklich sind. Eingeschaltete Lampen leuchten in ihrer Farbe, ein Gerät antippen öffnet die Steuerung. Mehrere Stockwerke, Ansicht von oben, niedrige Wände zum Hineinsehen, Beispielwohnung zum Start – mit Finger und Maus. Auch als Wandtablet-Widget „Grundriss 3D“.
- **Timer & Wecker:** Küchentimer und Wecker gehören dem ganzen Haushalt – am Tablet gestellt, am Handy sichtbar. Läuft etwas ab, klingeln alle Wandtablets mit Vollbild-Hinweis (Stopp, +1 Minute, Schlummern). Widget „Timer & Wecker“ und aspectra Home → Timer & Wecker.
- **Paketverfolgung:** Sendungsnummer oder gleich die ganze Versandmail einfügen – aspectraOS erkennt Nummer und Versanddienst (DHL, Deutsche Post, Hermes, DPD, GLS, UPS, Amazon, FedEx). Live-Status mit eigenem kostenlosem Schlüssel für die offizielle DHL-API und/oder 17TRACK (*Einstellungen → Zuhause*), sonst Link zur Sendungsverfolgung. Widget „Pakete“ und aspectra Home → Pakete; „wird heute zugestellt“ und „zugestellt“ als Benachrichtigung.
- **Push direkt aufs Handy:** Benachrichtigungen ohne zusätzliche App über Web Push (Ende-zu-Ende verschlüsselt, VAPID). Jeder im Haushalt schaltet Push für sein Gerät ein (Klingel, Timer, Pakete, Drucke), Administratoren wahlweise auch für Systemmeldungen. Braucht HTTPS; am iPhone aspectraOS zum Home-Bildschirm hinzufügen.
- **Virtuelle Maschinen** (*Docker → VMs*): QEMU/KVM mit einem Klick installieren, Home Assistant OS automatisch in der neuesten Version anlegen, andere Systeme von hochgeladenen oder per Link geladenen ISO-Dateien. Konsole im Browser (noVNC), sauberes Herunterfahren, Autostart, eigene IP über eine Netzwerkbrücke oder NAT mit Portweiterleitungen.
- **Hilfe in der Oberfläche:** Fragezeichen oben rechts und neben vielen Einstellungen öffnet durchsuchbare Anleitungen zu allen Bereichen (Deutsch und Englisch); die Suche (Strg/⌘+K) findet sie ebenfalls.
- **Englische Oberfläche:** *Einstellungen → Personalisierung → Sprache* schaltet pro Gerät auf Englisch um; Datums- und Zahlenformate folgen.
- **Speicher:** Festplatten-Gesundheit (SMART) mit Warnung, Netzwerkfreigaben per SMB (auch als Time-Machine-Ziel) und NFS mit den aspectraOS-Konten, USV über NUT (lokal per USB oder ein NUT-Server im Netz) mit sauberem Herunterfahren – auf Wunsch auch der Docker-Hosts (Agent mit `AGENT_ALLOW_POWEROFF=1`). Docker aufräumen mit Vorschau und wöchentlichem Zeitplan.
- **Verlauf:** CPU, RAM, Temperatur, Netzwerk und Speicher über 1 Stunde bis 30 Tage, dazu die Container mit der höchsten Last.
- **Zuhause am Wandtablet:** Türklingel-Pop-up mit Kamerabild und Gong auf allen Bildschirmen, „Wer ist zu Hause“, Putzplan mit Punkten, Essensplan, Abfahrten von Bus und Bahn, dynamischer Strompreis (aWATTar, Tibber), Termine direkt eintragen und Fotos als Bildschirmschoner. Neue Ereignisse für Benachrichtigungen und Automationen (Klingel, Anwesenheit, günstigster Strom, Timer, Pakete).

### English
- **3D floor plan in aspectra Home:** draw rooms, place furniture from a library of more than 30 pieces (drag, rotate, size and colour), put lamps, plugs and sensors where they really are. Lamps that are on glow in their colour, tapping a device opens its controls. Several floors, view from above, low walls to look inside, a sample flat to start with – by finger and mouse. Also as the wall tablet widget "3D floor plan".
- **Timers & alarms:** kitchen timers and alarms belong to the whole household – set on the tablet, visible on the phone. When one runs out, every wall tablet rings with a full-screen notice (stop, +1 minute, snooze). Widget "Timer & alarm" and aspectra Home → Timers & alarms.
- **Parcel tracking:** paste a tracking number or simply the whole shipping email – aspectraOS finds the number and the carrier (DHL, Deutsche Post, Hermes, DPD, GLS, UPS, Amazon, FedEx). Live status with your own free key for the official DHL API and/or 17TRACK (*Settings → Home*), otherwise a link to the tracking page. Widget "Parcels" and aspectra Home → Parcels; "out for delivery today" and "delivered" as notifications.
- **Push straight to your phone:** notifications without an extra app via Web Push (end-to-end encrypted, VAPID). Everyone in the household switches on push for their device (doorbell, timers, parcels, prints), administrators optionally also for system messages. Needs HTTPS; on the iPhone add aspectraOS to the home screen.
- **Virtual machines** (*Docker → VMs*): install QEMU/KVM in one click, create Home Assistant OS automatically in its latest version, other systems from uploaded ISO files or ISOs loaded from a link. Console in the browser (noVNC), clean shutdown, autostart, own IP through a network bridge or NAT with port forwarding.
- **Help in the interface:** the question mark at the top right and next to many settings opens searchable guides to every area (German and English); search (Ctrl/⌘+K) finds them too.
- **English interface:** *Settings → Personalisation → Language* switches a device to English; date and number formats follow.
- **Storage:** disk health (SMART) with warnings, network shares via SMB (also as a Time Machine target) and NFS with the aspectraOS accounts, UPS through NUT (local via USB or a NUT server on the network) with clean shutdown – optionally also of the Docker hosts (agent with `AGENT_ALLOW_POWEROFF=1`). Docker clean-up with preview and weekly schedule.
- **History:** CPU, RAM, temperature, network and storage over 1 hour to 30 days, plus the busiest containers.
- **Home on the wall tablet:** doorbell pop-up with camera picture and chime on every screen, "Who is home", chore chart with points, meal plan, bus and train departures, dynamic electricity price (aWATTar, Tibber), adding appointments directly and photos as a screen saver. New events for notifications and automations (doorbell, presence, cheapest power, timers, parcels).

## 0.10.4 – 2026-12-03

### Deutsch
- **aspectra Printing, Kamera von A1/A1 mini/P1:**
  - Die Verbindung zur Kamera (Port 6000) erlaubt jetzt auch TLS mit RSA-Schlüsselaustausch. Diesen bietet Go nicht mehr von selbst an, eingebettete Kamera-Server können aber unter Umständen nur ihn.
  - Statt eines schwarzen Bildes zeigt die Oberfläche, warum keine Bilder kommen: Port geschlossen („LAN Only Liveview“ einschalten), Drucker antwortet nicht, Anmeldung abgelehnt (Zugangscode) oder verbunden, aber keine Bilder. Dazu gibt es „Erneut versuchen“.

### English
- **aspectra Printing, camera of the A1/A1 mini/P1:**
  - The camera connection (port 6000) now also allows TLS with RSA key exchange. Go no longer offers it by default, but embedded camera servers may only speak it.
  - Instead of a black picture the UI shows why no frames arrive: port closed (switch on "LAN Only Liveview"), printer not answering, login rejected (access code), or connected but no frames. "Try again" restarts it.

## 0.10.3 – 2026-12-03

### Deutsch
- **aspectra-agent startet nach einem Neustart des Hosts zuverlässig:** Der Agent prüft beim Start seine eigene Neustart-Regel und setzt sie auf `unless-stopped`, falls der Container ohne `--restart` angelegt wurde.
- **„Agent aktualisieren“ direkt in aspectraOS** (*Updates → Docker-Hosts*): Der Agent lädt sein neuestes Image und lässt sich von einem kurzlebigen Hilfscontainer austauschen – mit denselben Einstellungen, demselben Schlüssel und Rückkehr zum alten Container, falls der neue nicht startet. Einmalig muss ein älterer Agent noch von Hand aktualisiert werden.
- Ist ein Docker-Host nicht erreichbar, zeigt die Updates-Seite die Befehle zum Starten des Agents (`docker start aspectra-agent`) und zum Einschalten von Docker beim Booten.

### English
- **aspectra-agent comes back reliably after a host reboot:** on start the agent checks its own restart policy and sets it to `unless-stopped` when the container was created without `--restart`.
- **"Update agent" right in aspectraOS** (*Updates → Docker hosts*): the agent pulls its newest image and has a short-lived helper container replace it – same settings, same key, and back to the old container if the new one does not start. An older agent needs one manual update first.
- When a Docker host cannot be reached, the Updates page shows the commands to start the agent (`docker start aspectra-agent`) and to enable Docker at boot.

## 0.10.2 – 2026-12-03

### Deutsch
- **aspectra Printing: Kamera von A1, A1 mini und P1 wird wieder angezeigt.** Diese Drucker melden im Statusbericht `rtsp_url: "disable"`, weil sie kein RTSP haben – aspectraOS hat das als „Kamera am Drucker ausgeschaltet“ gedeutet und nie verbunden. Für diese Modelle wird jetzt immer der Kamera-Stream auf Port 6000 genutzt. Ist er trotzdem nicht erreichbar, nennt die Oberfläche die Einstellung am Drucker („LAN Only Liveview“).

### English
- **aspectra Printing: the camera of the A1, A1 mini and P1 shows again.** These printers report `rtsp_url: "disable"` because they have no RTSP – aspectraOS took that as "camera switched off on the printer" and never connected. For these models the camera stream on port 6000 is now always used. If it still cannot be reached, the UI names the printer setting ("LAN Only Liveview").

## 0.10.1 – 2026-12-01

### Deutsch
- **Systemupdates über die Oberfläche funktionieren wieder:** apt lief bisher innerhalb der abgesicherten Umgebung von aspectrad, die keine setuid-Dateien und keine Kernel-Module erlaubt – dpkg brach daher mit einem Berechtigungsfehler ab. Systemupdate, Docker-Update und Paket-Installationen (ffmpeg, restic) laufen jetzt in einer eigenen systemd-Einheit.
- **Festplatten formatieren:** Unter *Einstellungen → Speicher* lässt sich jede zusätzliche Festplatte komplett für aspectraOS formatieren (ext4) und dauerhaft unter `/mnt/aspectra/<Name>` einhängen, z. B. als Sicherungsziel. Das Systemlaufwerk und anderweitig eingehängte Laufwerke werden nie angeboten; zur Bestätigung muss der Laufwerksname eingetippt werden.
- **aspectra Printing nutzt die Home-Assistant-Verbindung von aspectra Home:** kein zweiter Token mehr nötig, und die Drucker-Steckdose wird aus den Geräten von aspectra Home ausgewählt (Energiezähler und Schalter werden ausgefüllt). Eine eigene Verbindung bleibt möglich.
- **Taskleiste links oder rechts:** Im aspectra-Stil sitzt der Orbit-Bogen der geöffneten App wieder unter dem Symbol statt seitlich hineinzuschneiden.
- **Schnellsuche (⌘/Strg + K):** der abgeschnittene blaue Rahmen um das Suchfeld ist weg.
- Leere virtuelle Laufwerke (nbd, ram) werden in der Laufwerksliste nicht mehr angezeigt.

### English
- **System updates from the UI work again:** apt ran inside aspectrad's hardened sandbox, which forbids setuid files and kernel modules, so dpkg failed with a permission error. System update, Docker update and package installs (ffmpeg, restic) now run in a systemd unit of their own.
- **Format disks:** under *Settings → Storage* any additional disk can be formatted completely for aspectraOS (ext4) and mounted for good under `/mnt/aspectra/<name>`, e.g. as a backup target. The system disk and disks mounted elsewhere are never offered; the disk's name must be typed to confirm.
- **aspectra Printing uses aspectra Home's Home Assistant connection:** no second token, and the printer's plug is picked from aspectra Home's devices (energy meter and switch are filled in). An own connection is still possible.
- **Task bar on the left or right:** in the aspectra style the orbit arc of the open app sits under the icon again instead of cutting into it from the side.
- **Quick search (⌘/Ctrl + K):** the clipped blue frame around the search field is gone.
- Empty virtual block devices (nbd, ram) no longer appear in the disk list.

## 0.10.0 – 2026-12-01

### Deutsch
- **Benachrichtigungen aufs Handy:** ntfy, Gotify, E-Mail oder Webhook (signiert). Meldet fehlgeschlagene Updates, abgestürzte Container, vollen Speicher (über 90 %), fertige Drucke, nicht erreichbare Docker-Hosts und Dienste, Backups – und Bewegung an gewählten Meldern mit Kamerabild. Ruhezeit, in der nur Fehler durchkommen; gleiche Meldungen höchstens alle 10 Minuten.
- **Automationen „Wenn … dann …“:** Auslöser Uhrzeit, Ereignis oder Gerätezustand; Bedingungen; Aktionen Gerät schalten, Benachrichtigung, Container starten/stoppen, Wandtablets abdunkeln/wecken, warten. Vorlagen, z. B. „Drucker ausschalten, wenn der Druck fertig und abgekühlt ist“. Läuft auf dem Server, jede Ausführung im Audit-Log.
- **Sicherungen mit einem Klick (restic):** Datenbank, Einstellungen und App-Daten verschlüsselt und dedupliziert auf USB-Platte/NAS, WebDAV/Nextcloud, S3 oder einen restic-REST-Server. Zeitplan, Aufbewahrung, wöchentlicher Wiederherstellungstest, einzelne App aus einem Snapshot zurückholen.
- **Wandtablet:** neue Widgets
  - **Kalender** (iCal von Nextcloud, Google und anderen, mit Wiederholungen),
  - **Müllabfuhr** („Morgen: Bio“ mit Tonnenfarbe),
  - **Einkaufsliste und Notizen**, geteilt und live auf allen Geräten,
  - **Energie** pro Tag und Monat mit Kosten,
  - **Erreichbarkeit** deiner Dienste mit 24-Stunden-Verlauf,
  - **Nova** mit Begrüßung, Müll- und Terminhinweis; Nova auch in leeren Ansichten.
  - Automationen können alle Wandtablets abdunkeln und wecken.
- **Dateien-App mit Nextcloud:** jeder Benutzer verbindet seine eigene Nextcloud (Anmeldung über Nextcloud, ohne Passwort abzutippen) oder einen WebDAV-Speicher. Durchsuchen, Vorschau, Hoch- und Herunterladen, Ordner, Umbenennen, Löschen in den Papierkorb, Links teilen.
- **Sicherheit und Zugang:**
  - **Bestätigung in zwei Schritten** mit Authenticator-App und Wiederherstellungscodes; Admins können sie für andere zurücksetzen.
  - **Passkeys:** Anmeldung mit Face ID, Fingerabdruck oder Sicherheitsschlüssel (über HTTPS).
  - **Gastzugang:** Link mit QR-Code für Babysitter und Besuch, nur Wandtablet-Ansicht oder ausgewählte Geräte, mit Ablaufzeit, jederzeit beendbar.
  - **Let's Encrypt über DNS-01** (Cloudflare, Hetzner, deSEC, DuckDNS): gültige Zertifikate ohne Portfreigabe, auch Wildcard.
- restic und rclone sind im System enthalten; ältere Installationen bekommen sie mit einem Klick unter *Sicherungen*.

### English
- **Notifications to your phone:** ntfy, Gotify, e-mail or a (signed) webhook. Reports failed updates, crashed containers, a full disk (over 90 %), finished prints, unreachable Docker hosts and services, backups – and motion at chosen sensors with the camera picture. Quiet hours let only errors through; the same message at most every 10 minutes.
- **"If … then …" automations:** triggers time, event or device state; conditions; actions switch a device, notify, start/stop containers, dim/wake wall tablets, wait. Templates such as "switch the printer off when the print is done and cooled down". Runs on the server, every run in the audit log.
- **One-click backups (restic):** database, settings and app data encrypted and deduplicated to a USB disk/NAS, WebDAV/Nextcloud, S3 or a restic REST server. Schedule, retention, weekly restore test, restore a single app from a snapshot.
- **Wall tablet:** new widgets
  - **calendar** (iCal from Nextcloud, Google and others, with recurrences),
  - **waste collection** ("Tomorrow: organic" with the bin colour),
  - **shopping list and notes**, shared and live on every device,
  - **energy** per day and month with cost,
  - **uptime** of your services with a 24-hour history,
  - **Nova** with a greeting and bin and appointment hints; Nova also in empty views.
  - Automations can dim and wake all wall tablets.
- **Files app with Nextcloud:** every user connects their own Nextcloud (sign-in through Nextcloud, no password to type) or a WebDAV storage. Browse, preview, upload and download, folders, rename, delete to the trash bin, share links.
- **Security and access:**
  - **Two-step verification** with an authenticator app and recovery codes; admins can reset it for others.
  - **Passkeys:** sign in with Face ID, fingerprint or a security key (over HTTPS).
  - **Guest access:** a link with QR code for babysitters and visitors, only a wall tablet view or chosen devices, with expiry, can be ended any time.
  - **Let's Encrypt over DNS-01** (Cloudflare, Hetzner, deSEC, DuckDNS): valid certificates without port forwarding, also wildcard.
- restic and rclone are part of the system; older installations get them with one click under *Backups*.

## 0.9.0 – 2026-11-30

### Deutsch
- **Wandtablet-Editor überarbeitet:**
  - Ein Klick wählt ein Widget aus. Rechts erscheinen Größen-Vorlagen (1×1 bis 4×3), alle Einstellungen, Duplizieren und Entfernen.
  - Ohne Auswahl stehen dort die Elemente zum Hinzufügen und die Einstellungen der Ansicht.
  - Größe direkt am Eck-Griff ziehen, Widgets per Ziehen verschieben.
  - Rückgängig und Wiederholen; Tastenkürzel Entf, Strg/⌘+D, Strg/⌘+Z und ←/→.
  - **Eigener Zoom** für die Arbeitsfläche, ohne den Browser zu zoomen: −/+, „Einpassen“, „100 %“, Strg/⌘ + Mausrad oder Zwei-Finger-Geste. Gilt auch ohne gewähltes Gerät (dann für dieses Fenster).
- **Neues 3D-Drucker-Widget:** Fortschrittsring mit Restzeit und Fertigzeit, Datei und Schicht, Düse/Bett/Kammer mit Zieltemperatur, AMS-Farben, optional Kamerabild und die Statistik der letzten 30 Tage (Drucke, Erfolg, Druckzeit, Filament). Druckerwahl bei mehreren Druckern, live über den Hub.
- **Wetter-Widget** mit Open-Meteo, ohne Konto und Schlüssel:
  - Jetzt mit gefühlter Temperatur, Feuchte und Wind; dazu die nächsten Stunden mit Regenwahrscheinlichkeit und fünf Tage.
  - Den Ort suchst du über den Namen.
  - aspectraOS fragt die Daten ab, mit auf etwa 1 km gerundeten Koordinaten und 10 Minuten Zwischenspeicher.
- **Musik-Widget:**
  - **Navidrome** (oder ein anderer Subsonic-Server) spielt direkt auf dem Wandtablet: Zufallswiedergabe oder Playlist, Cover, Springen im Titel, Lautstärke.
  - **Spotify** steuert, was auf deinen Spotify-Geräten läuft: Titel und Cover, Abspielen/Pause/Weiter, Lautstärke, Zufall, Gerät wählen. Anmeldung über deine eigene Spotify-App mit PKCE; Spotify erlaubt die Steuerung nur mit Premium.
  - Konten gelten pro Benutzer. Passwort und Tokens bleiben auf dem Server; Stream und Cover laufen über aspectraOS.
- **Docker-Übersicht nach Zusammengehörigkeit gruppiert:**
  - App-Store-Apps, Compose-Projekte und Container mit gleichem Namensanfang (z. B. `nextcloud_app`, `nextcloud_db`, `nextcloud_redis`) stehen unter einer Überschrift.
  - Jede Gruppe zeigt den Status, lässt sich auf- und zuklappen und als Ganzes aktualisieren.

### English
- **Wall tablet editor reworked:**
  - A click selects a widget. On the right you get size presets (1×1 to 4×3), all settings, duplicate and remove.
  - Without a selection, that area shows the elements to add and the view settings.
  - Pull the corner handle to resize, drag widgets to move them.
  - Undo and redo; shortcuts Delete, Ctrl/⌘+D, Ctrl/⌘+Z and ←/→.
  - **Its own zoom** for the work area, without zooming the browser: −/+, "Fit", "100 %", Ctrl/⌘ + wheel or pinch. Also without a chosen device (then for this window).
- **New 3D printer widget:** progress ring with remaining and finish time, file and layer, nozzle/bed/chamber with target, AMS colours, optionally the camera picture and the statistics of the last 30 days (prints, success, print time, filament). Choose the printer when there are several; live through the hub.
- **Weather widget** with Open-Meteo, no account or key:
  - Now with feels-like temperature, humidity and wind; plus the next hours with rain probability and five days.
  - You find the place by name.
  - aspectraOS fetches the data, with coordinates rounded to about 1 km and a 10-minute cache.
- **Music widget:**
  - **Navidrome** (or another Subsonic server) plays right on the wall tablet: random or playlist, cover, seeking, volume.
  - **Spotify** controls what plays on your Spotify devices: title and cover, play/pause/next, volume, shuffle, device choice. Sign-in through your own Spotify app with PKCE; Spotify allows control only with Premium.
  - Accounts are per user. Password and tokens stay on the server; streams and covers go through aspectraOS.
- **Docker overview grouped by what belongs together:**
  - App Store apps, Compose projects and containers with the same name start (e.g. `nextcloud_app`, `nextcloud_db`, `nextcloud_redis`) sit under one heading.
  - Each group shows its state, can be expanded and collapsed, and updated as a whole.

## 0.8.0 – 2026-11-30

### Deutsch
- **Neues Aussehen: Mischung aus neuem und altem aspectraOS.** Der Aufbau bleibt der neue (Apps als Ansicht, keine Fenster), die Optik kommt aus dem aspectra-Designsystem:
  - Schriften Space Grotesk, Manrope und JetBrains Mono, lokal mitgeliefert.
  - Blue-Bell als Akzent; Wisteria, Türkis und Sand sind neu in der Farbauswahl.
  - Deckende Panels mit Lichtkante statt Glas. Beim Hover leuchtet nur die Kante, nichts hebt sich.
  - Kleine Mono-Kennungen mit Akzentpunkt über den Bereichen.
  - Saturn-Logo und Wortmarke „aspectra**OS**“ oben links.
  - Ruhige Abdunklung hinter Dialogen statt Weichzeichner.
  - Neue Standard-Taskleiste „aspectra“: farbiges Symbol auf dunkler Kachel, kein Vergrößern beim Hover, ein Orbit-Bogen unter der geöffneten App. 3D, Glas und Schlicht bleiben wählbar.
  - Sternenhimmel als Standard-Hintergrund.
- **Homescreen aus Widgets:** Der Homescreen ist ein Raster aus Widgets, wie beim Wandtablet.
  - Im Bearbeiten-Modus fügst du Widgets hinzu, verschiebst sie per Ziehen oder Pfeil, machst sie breiter oder schmaler und richtest sie ein.
  - Widgets: Uhr (optional mit Begrüßung), Server-Übersicht, Zuhause, Container, Apps, Gerät, Raum, Szenen-Knopf, Kamera, einzelner Server, 3D-Drucker, Text.
  - Jedes Widget mit oder ohne Panel-Hintergrund.
  - Beim ersten Start entsteht der Homescreen aus den bisherigen Bereichen.
- **Wandtablet-Editor mit Geräteformaten:** Du wählst iPad Air 11″/13″, iPad Pro 11″/13″, iPad 10,9″, iPad mini, Galaxy Tab S9/S10, Fire HD 10, ein 10″-Android-Tablet, einen Full-HD-Monitor, ein Handy oder eine eigene Größe, jeweils quer oder hoch. Der Editor zeigt die Ansicht in genau dieser Größe, verkleinert auf den Bildschirm. Das Format wird pro Ansicht gespeichert.
- **Container aktualisieren mit einem Klick** (wie bei Dockge): Knopf „Aktualisieren“ in der Container-Ansicht und auf den Container-Kacheln.
  - aspectraOS lädt das Image neu und erstellt den Container mit denselben Einstellungen neu, wenn es neuer ist: Ports, Volumes, Netzwerke, Umgebung, Neustart-Richtlinie.
  - Danach wartet es, bis der Container läuft oder „healthy“ ist. Klappt das nicht, läuft automatisch der alte Container weiter.
  - Das gilt auf diesem Server und auf Docker-Hosts mit aspectra-agent, mit Fortschritt und Log unter „Aufgaben“.
  - Container von App-Store-Apps werden weiter unter Updates → Apps aktualisiert.

### English
- **New look: a mix of the new and the earlier aspectraOS.** The structure stays the new one (apps as views, no windows); the look comes from the aspectra design system:
  - Space Grotesk, Manrope and JetBrains Mono fonts, shipped locally.
  - Blue-Bell as accent; Wisteria, teal and sand are new in the colour choice.
  - Opaque panels with a light edge instead of glass. On hover only the edge lights up, nothing lifts.
  - Small mono labels with an accent dot above sections.
  - Saturn logo and "aspectra**OS**" word mark at the top left.
  - A calm dim behind dialogs instead of blur.
  - New default task bar "aspectra": coloured glyph on a dark tile, no growing on hover, an orbit arc under the open app. 3D, glass and plain stay available.
  - Starry sky as default wallpaper.
- **Home screen made of widgets:** the home screen is a grid of widgets, like the wall tablet.
  - In edit mode you add widgets, move them by dragging or arrows, make them wider or narrower and set them up.
  - Widgets: clock (optionally with greeting), server overview, home, containers, apps, device, room, scene button, camera, single server, 3D printer, text.
  - Each widget with or without a panel background.
  - On first start the home screen is built from the previous sections.
- **Wall tablet editor with device formats:** choose iPad Air 11″/13″, iPad Pro 11″/13″, iPad 10.9″, iPad mini, Galaxy Tab S9/S10, Fire HD 10, a 10″ Android tablet, a Full HD monitor, a phone or your own size, landscape or portrait. The editor shows the view at exactly that size, scaled to your screen. The format is saved per view.
- **Update containers with one click** (like Dockge): an "Update" button in the container view and on the container tiles.
  - aspectraOS pulls the image again and, if it is newer, re-creates the container with the same settings: ports, volumes, networks, environment, restart policy.
  - Then it waits until the container runs or is healthy. If that fails, the old container keeps running automatically.
  - This works on this server and on Docker hosts with the aspectra-agent, with progress and log under "Tasks".
  - Containers of App Store apps are still updated under Updates → Apps.

## 0.7.0 – 2026-11-30

### Deutsch
- **Wandtablet-Modus:** Nach der Anmeldung lässt sich ein Gerät als Wandtablet nutzen (Benutzermenü → Wandtablet-Modus).
  - Das Dashboard gestaltest du in einem WYSIWYG-Editor, der genau das spätere Bild zeigt. Verschieben per Ziehen oder Pfeilen, Größe in Spalten und Zeilen, Einstellungen pro Element.
  - Elemente: Uhr, Begrüßung, Gerät, Raum, Szenen-Knopf, Kamera-Livebild, Server, Container, Apps, 3D-Drucker, Text.
  - Mehrere Ansichten; dieses Gerät startet nach der Anmeldung direkt damit.
  - Der Bildschirm bleibt wach. Nach einer wählbaren Zeit erscheint eine dezente Uhr auf Schwarz, die nicht einbrennt.
  - Vollbild per Knopf; Beenden erst nach 1,5 Sekunden Drücken.
  - Der normale Homescreen bleibt unverändert.
- **Homescreen bearbeiten:** Die Knöpfe zum Anpassen („Server wählen“, „Alle Geräte“, „Hinzufügen“ …) sind ausgeblendet und erscheinen erst über den Stift oben rechts. Dort lassen sich die Bereiche (Server, Zuhause, Container, Apps) verschieben und ausblenden und die Uhr ein- und ausschalten. Der Modus beendet sich nach zwei Minuten ohne Eingabe selbst.
- **Große Uhr** mit Datum über der Begrüßung.
- **Vollbild pro App:** Jede App lässt sich per Knopf als Vollbild statt als Fenster öffnen. aspectraOS merkt sich das pro App.
- **Schnellsuche** mit Strg/⌘+K oder „/“: Apps, installierte Apps, Geräte aus aspectra Home, Container, Einstellungen und Aktionen (Hell/Dunkel, Wandtablet, Homescreen bearbeiten …), mit Pfeiltasten und Enter.
- **aspectra Home:**
  - „Nur Wert anzeigen“ pro Gerät: Eine Steckdose, die nur misst, zeigt groß die Leistung und darunter die Energie, ohne Schalter. Auch der Server lehnt dann Schaltbefehle ab.
  - „Ausschalten bestätigen“ pro Gerät: Vor dem Ausschalten kommt eine Rückfrage, damit nichts versehentlich ausgeht.
- **HTTPS mit einem Klick** (Einstellungen → System), damit der Browser nicht mehr „Nicht sicher“ meldet:
  - Eigenes Zertifikat fürs Heimnetz: Die CA wird einmal pro Gerät installiert, mit Anleitung für iPhone, Android, Windows, macOS und Firefox. Bei neuer IP stellt aspectraOS das Zertifikat selbst neu aus.
  - Let's Encrypt für eine eigene Domain, mit automatischer Verlängerung.
  - Eigenes Zertifikat hochladen.
  - Auf Wunsch leitet aspectraOS http:// auf https:// um. Wechsel greifen ohne Neustart.
- **aspectra-agent aktualisieren:** Unter Updates → Docker-Hosts steht bei Hosts mit älterem Agent der fertige Befehl zum Kopieren. Er lädt das neue Image und erstellt den Container in einem Schritt neu, auch als Variante mit Host-Netz für Netzwerkwerte. Die Server-Kachel verlinkt darauf, wenn der Agent zu alt ist.

- **Apps & Freigaben** (Einstellungen, nur Admins): Pro App (Photos, Printing, aspectra Home) legst du fest, wer sie sieht: alle Benutzer, ausgewählte Benutzer oder nur Administratoren. Der Server prüft das bei jedem Aufruf und filtert auch die Live-Daten. Nicht freigegebene Apps verschwinden aus Taskleiste und Suche.
- **aspectra Photos für die Familie:** Mit „Jeder sein eigenes Immich“ verbindet jedes Familienmitglied sein eigenes Immich-Konto und sieht nur seine eigenen Fotos. Die Adresse der Immich-App ist vorausgefüllt, und deine bisherige Verbindung bleibt deine. Wird ein Benutzer gelöscht, wird auch sein Schlüssel gelöscht.

- **Fernzugriff über das WireGuard-VPN des Routers** (Einstellungen → Fernzugriff):
  - Alle Adressen, unter denen aspectraOS erreichbar ist, zum Öffnen, Kopieren oder als QR-Code fürs Handy. Dazu die Anzeige, ob du gerade aus Heimnetz/VPN oder dem Internet kommst.
  - Schalter „Nur aus Heimnetz und VPN erreichbar“: Anfragen aus dem Internet werden abgewiesen, private Netze und eigene Zusatznetze bleiben erlaubt. aspectraOS verhindert, dass du dich dabei selbst aussperrst.
  - Anleitung für FRITZ!Box und andere WireGuard-Router.
  - Unter HTTPS lassen sich weitere Namen ins eigene Zertifikat aufnehmen (z. B. `aspectra.fritz.box`).

### English
- **Wall tablet mode:** after signing in, a device can be used as a wall tablet (user menu → Wall tablet mode).
  - You design the dashboard in a WYSIWYG editor that shows exactly what the tablet will show. Move by dragging or arrows, size in columns and rows, settings per element.
  - Elements: clock, greeting, device, room, scene button, live camera, server, containers, apps, 3D printer, text.
  - Several views; this device starts straight into its view after signing in.
  - The screen stays awake. After a chosen time a subtle burn-in-safe clock on black appears.
  - Full screen via a button; leaving needs a 1.5-second press.
  - The normal home screen stays as it is.
- **Edit the home screen:** the buttons for arranging things ("Choose servers", "All devices", "Add" …) are hidden and only appear via the pencil at the top right. There the sections (servers, home, containers, apps) can be moved and switched off and the clock turned on or off. The mode ends itself after two idle minutes.
- **Large clock** with date above the greeting.
- **Full screen per app:** every app can be opened full screen instead of in a window, via a button. aspectraOS remembers this per app.
- **Quick search** with Ctrl/⌘+K or "/": apps, installed apps, aspectra Home devices, containers, settings and actions (light/dark, wall tablet, edit home screen …), with arrow keys and Enter.
- **aspectra Home:**
  - "Show value only" per device: a plug that only meters shows its power large and the energy below it, without a switch. The server then refuses switching commands too.
  - "Confirm switching off" per device: switching off asks first, so nothing goes off by accident.
- **HTTPS with one click** (Settings → System), so the browser no longer says "Not secure":
  - Own certificate for the home network: the CA is installed once per device, with instructions for iPhone, Android, Windows, macOS and Firefox. On a new IP aspectraOS re-issues the certificate itself.
  - Let's Encrypt for your own domain, renewed automatically.
  - Upload your own certificate.
  - Optionally aspectraOS redirects http:// to https://. Changes apply without a restart.
- **Updating the aspectra-agent:** under Updates → Docker hosts, hosts with an older agent show the ready-to-copy command. It pulls the new image and re-creates the container in one step, also as a variant with host networking for network values. The server card links to it when the agent is too old.
- **Apps & sharing** (Settings, admins only): for each app (Photos, Printing, aspectra Home) you decide who sees it: all users, chosen users or administrators only. The server checks this on every request and filters the live data too. Apps that are not shared disappear from the task bar and search.
- **aspectra Photos for the family:** with "Everyone their own Immich", every family member connects their own Immich account and sees only their own photos. The address of the Immich app is filled in, and your existing connection stays yours. Deleting a user also deletes their key.
- **Remote access through the router's WireGuard VPN** (Settings → Remote access):
  - Every address aspectraOS is reachable under, to open, copy or scan as a QR code on a phone. It also shows whether you are connected from the home network/VPN or the internet.
  - Switch "Only reachable from home network and VPN": requests from the internet are refused, private networks and your own extra networks stay allowed. aspectraOS prevents you from locking yourself out.
  - Instructions for FRITZ!Box and other WireGuard routers.
  - Under HTTPS, extra names can be added to the own certificate (e.g. `aspectra.fritz.box`).

## 0.6.0 – 2026-11-30

### Deutsch
- **Server auf dem Homescreen:** Unter „Server wählen“ stellen Administratoren zusammen, welche Server mit CPU (mit Verlauf), Arbeitsspeicher, Speicher, Temperatur und Laufzeit erscheinen. Das geht für diesen Server und für eingebundene Docker-Hosts. Die Werte der Hosts liefert der aspectra-agent über einen eigenen, nur lesenden Endpunkt. Netzwerkwerte gibt es, wenn der Agent im Host-Netz läuft. Dafür ist der aspectra-agent ab 0.6.0 nötig.
- **Taskleiste neu gestaltet:**
  - 3D-Knöpfe mit eigener Farbe je App, Glanzkante und Eindrück-Effekt; alternativ Glas oder Schlicht.
  - Position unten, links oder rechts (auf dem Handy immer unten), drei Größen, automatisch ausblenden, Namen unter den Symbolen.
  - Apps lassen sich aus- und einblenden, z. B. aspectra Home ohne Home Assistant. Home und Einstellungen bleiben immer da.
  - Ein Rechtsklick auf die Leiste öffnet die Einstellungen. Auf dem Handy passen sich die Knöpfe an, sodass alle Apps in eine Zeile passen.
- **Container-Kacheln nur als Knöpfe:** Auf Wunsch ohne CPU und RAM, als kompakte Knöpfe zum Öffnen, Starten und Stoppen. Umschalten direkt auf dem Homescreen oder in der Personalisierung.
- Der Homescreen blendet Inhalte sanft aus, bevor sie unter der Taskleiste verschwinden; nichts überlappt mehr mit der Leiste.
- **Ruhigere Hintergründe:** weniger und schwächere Sterne, seltenere Sternschnuppen, zurückhaltendere Sternbilder.
- Escape schließt jetzt auch eine geöffnete App (ein offener Dialog darin zuerst).

### English
- **Servers on the home screen:** with "Choose servers", administrators pick which servers show CPU (with history), memory, disk, temperature and uptime. This works for this server and for connected Docker hosts. The hosts' values come from the aspectra-agent through a new read-only endpoint; network rates are shown when the agent runs in the host network. Requires aspectra-agent 0.6.0.
- **Redesigned task bar:**
  - 3D buttons with a colour per app, a glossy edge and a press effect; or glass or plain.
  - Position bottom, left or right (always bottom on phones), three sizes, auto-hide, names under the icons.
  - Apps can be hidden and shown again, e.g. aspectra Home without Home Assistant. Home and Settings always stay.
  - Right-clicking the bar opens its settings. On phones the buttons shrink so all apps fit on one row.
- **Container tiles as buttons only:** optionally without CPU and RAM, as compact buttons to open, start and stop. Switch directly on the home screen or in Personalization.
- The home screen fades content out before it reaches the task bar; nothing overlaps the bar any more.
- **Calmer wallpapers:** fewer and fainter stars, rarer shooting stars, subtler constellations.
- Escape now also closes an open app (an open dialog inside it first).

## 0.5.0 – 2026-11-30

### Deutsch
- **Neue App aspectra Home** für Home Assistant (im Dock, Seitenleiste mit Räume, Gefunden und Verbindung):
  - Verbinden mit Adresse und Long-Lived Access Token. aspectraOS liest Geräte, Entitäten und Räume über die REST- und WebSocket-API von Home Assistant.
  - **Gefunden:** Vorschläge mit Raum und Hersteller, pro Gerät ein Klick zum Hinzufügen oder Ignorieren, dazu „Alle hinzufügen“. Später angelernte Geräte erscheinen automatisch wieder als Vorschlag; ignorierte lassen sich zurückholen.
  - Kacheln nach Räumen (Home-Assistant-Bereiche), auf dem Handy zweispaltig. Ein Tipp aufs Symbol schaltet, ein Tipp auf die Kachel öffnet die Details.
  - **Steckdosen und Schalter** mit aktueller Leistung (W) und Energie (kWh), soweit das Gerät einen passenden Sensor hat.
  - **Lampen** mit Helligkeit, Farbe und Farbtemperatur, je nachdem, was die Lampe kann.
  - **Kameras** mit Vorschaubild und Livebild, durchgereicht von aspectraOS.
  - Außerdem Temperatur- und Feuchtesensoren, Tür- und Bewegungsmelder, Rollläden, Thermostate, Ventilatoren, Szenen und Skripte.
  - Live-Aktualisierung: Änderungen aus Home Assistant erscheinen sofort. Nach einem Neustart von Home Assistant verbindet sich aspectraOS selbst wieder.
  - Wichtige Geräte lassen sich als Kachel auf den Homescreen legen („Zuhause“), pro Benutzer.
  - Alle Benutzer sehen die hinzugefügten Geräte. Steuern, Auswählen und Verbinden dürfen nur Administratoren; jeder Steuerbefehl steht im Audit-Log.
  - Der Token bleibt auf dem Server, auch Kamerabilder laufen über aspectraOS. Es werden nur feste Befehle mit geprüften Werten weitergegeben.
- Ein simulierter Home Assistant (`backend/cmd/hasim`) zum Ausprobieren ohne eigenes Home Assistant.

### English
- **New app aspectra Home** for Home Assistant (in the dock, sidebar with Rooms, Found and Connection):
  - Connect with the address and a long-lived access token. aspectraOS reads devices, entities and areas through Home Assistant's REST and WebSocket APIs.
  - **Found:** suggestions with room and manufacturer, one click per device to add or ignore it, plus "Add all". Devices paired later show up as suggestions automatically; ignored ones can be brought back.
  - Tiles grouped by room (Home Assistant areas), two columns on phones. Tapping the icon switches the device, tapping the tile opens its details.
  - **Plugs and switches** with current power (W) and energy (kWh) when the device has a matching sensor.
  - **Lights** with brightness, colour and colour temperature, depending on what the light supports.
  - **Cameras** with a preview picture and a live view, passed through by aspectraOS.
  - Also temperature and humidity sensors, door and motion sensors, covers, thermostats, fans, scenes and scripts.
  - Live updates: changes in Home Assistant show up at once. After a Home Assistant restart aspectraOS reconnects by itself.
  - Important devices can be pinned to the home screen ("Zuhause"), per user.
  - Every user sees the added devices. Controlling, choosing devices and connecting are for administrators only; every command is written to the audit log.
  - The token stays on the server, camera pictures go through aspectraOS too. Only a fixed set of commands with checked values is forwarded.
- A simulated Home Assistant (`backend/cmd/hasim`) for trying the app without your own Home Assistant.

## 0.4.0 – 2026-11-29

### Deutsch
- **Neue App aspectra Printing** für Bambu-Lab-3D-Drucker, mit allen Funktionen des Druck-Moduls aus aspectra.home:
  - Live-Kamera, Status, Fortschritt, Steuerung (Pause, Abbrechen, Licht, Geschwindigkeit), AMS, Fehlermeldungen mit Bambu-Texten, Temperaturverlauf.
  - Dateien hochladen, drucken und einreihen.
  - Automatisches Archiv mit 3MF, Vorschaubild, Kamerabild, Zeitraffer, Kosten und Strom.
  - Statistik mit Kalender, Wartungsplan.
  - Home-Assistant-Steckdose mit Auto-Aus, Bambu-Konto, CSV-Export.
- Filament wird direkt in Printing verwaltet: Spulen mit Rest, Preis und AMS-Platz, automatisch abgezogen nach jedem Druck, Warnung, wenn es für die Warteschlange nicht reicht.
- **Bambu Lab P2S:** neues Druckauftrags-Format, AMS HT, Kammertemperatur und Kamera über RTSPS (1080p, mit ffmpeg). Wird an der Seriennummer erkannt; am Drucker LAN-Modus, Entwicklermodus und „LAN Only Liveview“ einschalten. Lehnt der Drucker einen Befehl ab, erklärt die App, woran es liegt.
- **Bambu-Konto wie in aspectra.home:** Status, AMS, Temperaturen und Meldungen kommen über das Konto – der Drucker bleibt in der Cloud, ohne LAN-only- oder Entwicklermodus. Kamera und Dateien laufen direkt im Heimnetz; die Adresse findet aspectraOS selbst, weil sich der Drucker im Netz meldet, und zieht sie bei neuer IP nach. Dateien lassen sich auf den Drucker kopieren und dort starten.
- ffmpeg ist jetzt im System enthalten. Bestehende Installationen bekommen es über den Knopf „ffmpeg installieren“ in der Kamera-Ansicht.
- **Personalisierung** (Einstellungen → Personalisierung): 16 Hintergründe – Verläufe, die Weltraum-Szenen aus dem früheren aspectraOS (Saturnaufgang, Umlaufbahnen, Ringe, Horizont, Cassini, Sternkarte hell/dunkel) und vier animierte (Sternenhimmel mit Sternschnuppen, Polarlicht, Wellen, Sternbilder). Animationen laufen sparsam, pausieren in Hintergrund-Tabs und stehen still bei „Bewegung reduzieren“ oder per Schalter.
- **Eigener Hintergrund** per Upload (JPEG, PNG, WebP, GIF). Dazu Unschärfe und Abdunklung des Hintergrunds, Akzentfarbe (10 Vorgaben oder frei wählbar), Dock-Größe und Hell/Dunkel. Die Einstellungen gehören zum Konto und gelten auf allen Geräten.
- **Profilbilder:** Jeder Benutzer kann unter Einstellungen → Konto ein Profilbild hochladen, zuschneiden, zoomen und wieder entfernen. Der Server prüft das Bild, kodiert es neu (256 × 256 JPEG) und begrenzt die Größe. Es erscheint in der Menüleiste, im Benutzermenü und in der Benutzerliste.
- **Eigene App-Store-Quellen:** Administratoren fügen im App Store unter „Quellen“ einen https-Link hinzu – ein ZIP-/tar.gz-Archiv oder ein GitHub-Repository. Unterstützt werden das aspectraOS-Katalogformat und CasaOS-App-Stores (docker-compose mit `x-casaos`), die beim Import umgewandelt werden. Quellen lassen sich aktualisieren und entfernen. Apps daraus tragen das Kennzeichen „Nicht geprüft“, lassen sich nach Quelle filtern und brauchen vor der Installation eine Bestätigung. Compose-Dateien mit Docker-Socket, privileged-Modus, Host-Namespaces, gefährlichen Capabilities oder Host-Pfaden außerhalb des App-Datenordners werden abgelehnt; Download und Entpacken sind in Größe und Zeit begrenzt.

### English
- **New app aspectra Printing** for Bambu Lab 3D printers, with all features of the aspectra.home printing module:
  - Live camera, status, progress, control (pause, stop, light, speed), AMS, error messages with Bambu's texts, temperature history.
  - Upload, print and queue files.
  - Automatic archive with 3MF, thumbnail, camera picture, time-lapse, costs and energy.
  - Statistics with calendar, maintenance plan.
  - Home Assistant plug with auto-off, Bambu account, CSV export.
- Filament is managed in Printing itself: spools with remaining amount, price and AMS slot, counted down after each print, with a warning when the queue needs more than is left.
- **Bambu Lab P2S:** new print job format, AMS HT, chamber temperature and camera via RTSPS (1080p, through ffmpeg). Detected from the serial number; turn on LAN mode, Developer mode and "LAN Only Liveview" on the printer. When the printer rejects a command, the app explains why.
- **Bambu account like in aspectra.home:** status, AMS, temperatures and messages come through the account – the printer stays in the cloud, no LAN-only or developer mode. Camera and files go directly over the home network; aspectraOS finds the printer's address from its own network announcements and follows IP changes. Files can be copied onto the printer and started there.
- ffmpeg is now part of the system. Existing installations get it with the "Install ffmpeg" button in the camera view.
- **Personalization** (Settings → Personalization): 16 wallpapers – gradients, the space scenes from the earlier aspectraOS (Saturn rise, orbits, rings, horizon, Cassini, star chart light/dark) and four animated ones (starry sky with shooting stars, polar light, waves, constellations). Animations are lightweight, pause in background tabs and stand still with "reduce motion" or a switch.
- **Own wallpaper** by upload (JPEG, PNG, WebP, GIF), plus wallpaper blur and dimming, accent colour (10 presets or any colour), dock size and light/dark. The settings belong to the account and follow it to every device.
- **Profile pictures:** every user can upload, crop, zoom and remove a profile picture under Settings → Account. The server validates and re-encodes it (256 × 256 JPEG) and limits its size. It is shown in the menu bar, the user menu and the user list.
- **Own app store sources:** administrators add an https link under "Sources" in the App Store – a ZIP/tar.gz archive or a GitHub repository. The aspectraOS catalog format and CasaOS app stores (docker-compose with `x-casaos`, converted on import) are supported. Sources can be refreshed and removed. Their apps carry a "Not verified" badge, can be filtered by source and need a confirmation before installing. Compose files with the Docker socket, privileged mode, host namespaces, dangerous capabilities or host paths outside the app data folder are rejected; download and extraction are limited in size and time.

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
