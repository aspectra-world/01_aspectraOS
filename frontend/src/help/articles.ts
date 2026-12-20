// Help articles shown in the help panel and found by Spotlight. Each one is
// written in German and English (the panel skips the runtime translation).
// Markup: blank line = new paragraph, "- " = bullet, "1. " = step, **bold**.

export type Article = { id: string; group: { de: string; en: string }; title: { de: string; en: string }; keywords: string; path?: string; admin?: boolean; de: string; en: string }

const G = {
  start: { de: 'Grundlagen', en: 'Basics' },
  home: { de: 'Zuhause', en: 'Home' },
  wall: { de: 'Wandtablet', en: 'Wall tablet' },
  server: { de: 'Server', en: 'Server' },
  apps: { de: 'Apps', en: 'Apps' },
}

export const ARTICLES: Article[] = [
  {
    id: 'start', group: G.start, title: { de: 'Erste Schritte', en: 'Getting started' }, keywords: 'homescreen dock taskleiste suche spotlight bearbeiten widgets start einstellungen server',
    de: `Der Homescreen zeigt deine Apps, Geräte und Widgets. Unten (am Handy) bzw. am Rand liegt das Dock mit den aspectraOS-Apps.

- **Suchen:** Strg/⌘+K oder „/“ öffnet die Suche – Apps, Einstellungen, Geräte, Container und diese Hilfe.
- **Homescreen bearbeiten:** Stift oben rechts. Widgets hinzufügen, verschieben, in der Größe ändern.
- **Hilfe:** das Fragezeichen oben rechts oder neben einer Einstellung.
- **Dock:** Fotos, Dateien, Printing und aspectra Home erscheinen dort, sobald sie eingerichtet sind. Bis dahin findest du sie im App Store unter „In aspectraOS enthalten“ und in der Suche. Docker, VMs und Updates liegen gemeinsam in der App **Server**.
- **Einstellungen:** in fünf Gruppen (Ich, Haushalt, Zuhause, Server, System), mit Suchfeld oben.

Alles läuft auf deinem eigenen Server – ohne Konto bei einem Anbieter.`,
    en: `The home screen shows your apps, devices and widgets. The dock with the aspectraOS apps sits at the bottom (on the phone) or at the side.

- **Search:** Ctrl/⌘+K or "/" opens search – apps, settings, devices, containers and this help.
- **Edit the home screen:** pencil at the top right. Add, move and resize widgets.
- **Help:** the question mark at the top right or next to a setting.
- **Dock:** Photos, Files, Printing and aspectra Home appear there once they are set up. Until then you find them in the App Store under "Included in aspectraOS" and in search. Docker, VMs and Updates share the **Server** app.
- **Settings:** in five groups (Me, Household, Home, Server, System), with a search field at the top.

Everything runs on your own server – no account with any provider.`,
  },
  {
    id: 'home', group: G.home, title: { de: 'aspectra Home verbinden', en: 'Connecting aspectra Home' }, keywords: 'home assistant smarthome token verbinden geräte räume lampen', path: '/smarthome',
    de: `aspectra Home zeigt die Geräte aus Home Assistant – nach Räumen sortiert, zum Schalten und Dimmen.

1. In Home Assistant: Profil → Sicherheit → **Langlebiges Zugangstoken** erstellen.
2. In aspectra Home → Verbindung: Adresse (z. B. http://homeassistant.local:8123) und Token eintragen.
3. Unter **Gefunden** die Geräte übernehmen, die du sehen willst.

Kein Home Assistant? In der App **VMs** legst du Home Assistant OS mit einem Klick an.`,
    en: `aspectra Home shows the devices from Home Assistant – sorted by room, ready to switch and dim.

1. In Home Assistant: Profile → Security → create a **long-lived access token**.
2. In aspectra Home → Connection: enter the address (e.g. http://homeassistant.local:8123) and the token.
3. Under **Found**, add the devices you want to see.

No Home Assistant yet? The **VMs** app sets up Home Assistant OS in one click.`,
  },
  {
    id: 'floorplan', group: G.home, title: { de: '3D-Grundriss', en: '3D floor plan' }, keywords: 'grundriss 3d möbel räume wohnung plan einrichten etage stockwerk', path: '/smarthome/plan',
    de: `Unter aspectra Home → **Grundriss** baust du deine Wohnung in 3D nach und siehst, wo welches Licht brennt.

1. **Bearbeiten** antippen.
2. **Raum hinzufügen** – Name, Breite, Tiefe, Boden und Wandfarbe rechts einstellen. Oder erst einmal die **Beispielwohnung** laden.
3. Möbel aus der Bibliothek antippen – sie erscheinen in der Mitte. Mit dem Finger oder der Maus ziehen, mit den Dreh-Knöpfen (oder R) drehen, Maße und Farbe anpassen.
4. Unter **Geräte platzieren** deine Lampen, Steckdosen und Sensoren in den Plan stellen und die Höhe wählen (Boden, Tisch, Decke).
5. **Speichern.**

- Einen Raum zum Verschieben erst antippen, dann ziehen – so dreht ein Finger auf dem Boden weiter die Ansicht.
- **Von oben** zeigt den Plan wie eine Zeichnung, **Wände niedrig** lässt in die Räume hineinsehen.
- Eingeschaltete Lampen leuchten in ihrer Farbe. Ein Gerät antippen öffnet die Steuerung.
- Mehrere Stockwerke: Plus neben dem Stockwerk.
- Auf dem Wandtablet gibt es das Widget **Grundriss 3D**.`,
    en: `In aspectra Home → **Floor plan** you rebuild your home in 3D and see which light is on where.

1. Tap **Edit**.
2. **Add room** – set the name, width, depth, floor and wall colour on the right. Or load the **sample flat** first.
3. Tap furniture in the library – it appears in the middle. Drag it with your finger or the mouse, turn it with the rotate buttons (or R), adjust size and colour.
4. Under **Place devices**, put your lamps, plugs and sensors into the plan and choose the height (floor, table, ceiling).
5. **Save.**

- To move a room, tap it first, then drag – so one finger on the floor still turns the view.
- **From above** shows the plan like a drawing, **Low walls** lets you look into the rooms.
- Lamps that are on glow in their colour. Tapping a device opens its controls.
- Several floors: the plus next to the floor name.
- The wall tablet has a **3D floor plan** widget.`,
  },
  {
    id: 'timer', group: G.wall, title: { de: 'Timer & Wecker', en: 'Timers & alarms' }, keywords: 'timer wecker küchentimer alarm klingeln schlummern eieruhr', path: '/smarthome/timer',
    de: `Timer und Wecker gehören dem ganzen Haushalt: am Wandtablet gestellt, am Handy sichtbar – und umgekehrt.

- **Timer:** im Widget **Timer & Wecker** oder in aspectra Home → Timer & Wecker eine Zeit antippen (1, 3, 5, 10 … Minuten) oder eine eigene Zeit mit Namen stellen („Nudeln“).
- **Wecker:** Uhrzeit, Wochentage, Name und Ton wählen. Ohne Wochentage klingelt er einmal.
- Läuft etwas ab, klingelt **jedes** offene Wandtablet mit Vollbild-Hinweis: **Stopp**, **+1 Minute** oder beim Wecker **Schlummern** (9 Minuten).
- Fertige Timer kommen als **Push aufs Handy**, wenn du Push eingeschaltet hast. Für Wecker schaltest du das unter Benachrichtigungen → Ereignisse ein.

Tipp: Damit das Tablet Töne abspielen darf, einmal auf den Bildschirm tippen, nachdem die Seite geladen ist.`,
    en: `Timers and alarms belong to the whole household: set on the wall tablet, visible on the phone – and the other way round.

- **Timer:** in the **Timer & alarm** widget or in aspectra Home → Timers & alarms, tap a time (1, 3, 5, 10 … minutes) or set your own time with a name ("pasta").
- **Alarm:** choose the time, weekdays, name and sound. Without weekdays it rings once.
- When something runs out, **every** open wall tablet rings with a full-screen notice: **Stop**, **+1 minute**, or **Snooze** (9 minutes) for alarms.
- Finished timers arrive as a **push on your phone** if you switched push on. For alarms, switch it on under Notifications → Events.

Tip: so the tablet may play sounds, tap the screen once after the page has loaded.`,
  },
  {
    id: 'parcels', group: G.home, title: { de: 'Pakete verfolgen', en: 'Tracking parcels' }, keywords: 'paket sendung sendungsverfolgung dhl hermes dpd gls ups amazon versand tracking', path: '/smarthome/parcels',
    de: `Pakete legst du an, indem du einfach **den Text der Versandmail** einfügst – aspectraOS findet die Sendungsnummer und den Versanddienst selbst.

1. Im Widget **Pakete** oder in aspectra Home → Pakete auf **Plus** tippen.
2. Mail-Text oder Nummer einfügen (Knopf **Aus Zwischenablage**), Paket auswählen, optional einen Namen geben („Neue Schuhe“).
3. Fertig – das Paket steht auf dem Wandtablet und am Handy.

- Ohne Schlüssel gibt es den Link zur Sendungsverfolgung des Versanddienstes.
- **Live-Status** (unterwegs, heute in Zustellung, zugestellt): unter Einstellungen → Zuhause einen kostenlosen Schlüssel von DHL (für DHL und Deutsche Post) und/oder 17TRACK (Hermes, DPD, GLS, UPS, Amazon …) eintragen.
- „Wird heute zugestellt“ und „Zugestellt“ kommen als Push aufs Handy. Zugestellte Pakete verschwinden nach drei Tagen.`,
    en: `You add a parcel by simply pasting **the text of the shipping email** – aspectraOS finds the tracking number and the carrier itself.

1. In the **Parcels** widget or in aspectra Home → Parcels, tap **plus**.
2. Paste the email text or the number (button **From clipboard**), pick the parcel, optionally name it ("new shoes").
3. Done – the parcel shows on the wall tablet and on the phone.

- Without a key you get the link to the carrier's tracking page.
- **Live status** (in transit, out for delivery today, delivered): under Settings → Home, enter a free key from DHL (for DHL and Deutsche Post) and/or 17TRACK (Hermes, DPD, GLS, UPS, Amazon …).
- "Out for delivery" and "Delivered" arrive as a push on your phone. Delivered parcels disappear after three days.`,
  },
  {
    id: 'push', group: G.start, title: { de: 'Push aufs Handy', en: 'Push to your phone' }, keywords: 'push handy benachrichtigung iphone android mitteilung', path: '/settings/notify',
    de: `aspectraOS schickt Benachrichtigungen direkt auf dein Handy – ohne zusätzliche App.

1. aspectraOS am Handy über **HTTPS** öffnen (Einstellungen → System → HTTPS bzw. Fernzugriff).
2. **iPhone:** in Safari Teilen → **Zum Home-Bildschirm**, dann aspectraOS vom Home-Bildschirm aus öffnen (ab iOS 16.4).
3. Einstellungen → Benachrichtigungen (Administratoren) bzw. Einstellungen → Konto: **Push auf diesem Gerät einschalten** und erlauben.

- Jeder im Haushalt bekommt Klingel, Timer, Pakete und fertige Drucke. Administratoren können zusätzlich Systemmeldungen bekommen (**Alles**).
- Welche Ereignisse überhaupt gemeldet werden, stellst du unter Benachrichtigungen → Ereignisse ein.
- Die Nachrichten sind Ende-zu-Ende verschlüsselt und laufen über den Push-Dienst deines Browsers (Apple, Google oder Mozilla).`,
    en: `aspectraOS sends notifications straight to your phone – no extra app needed.

1. Open aspectraOS on the phone via **HTTPS** (Settings → System → HTTPS, or remote access).
2. **iPhone:** in Safari tap Share → **Add to Home Screen**, then open aspectraOS from the home screen (iOS 16.4 or later).
3. Settings → Notifications (administrators) or Settings → Account: **Switch on push on this device** and allow it.

- Everyone in the household gets the doorbell, timers, parcels and finished prints. Administrators can also get system messages (**Everything**).
- Which events are reported at all is set under Notifications → Events.
- Messages are end-to-end encrypted and travel via your browser's push service (Apple, Google or Mozilla).`,
  },
  {
    id: 'wall', group: G.wall, title: { de: 'Wandtablet einrichten', en: 'Setting up a wall tablet' }, keywords: 'wandtablet kiosk dashboard tablet widgets bildschirmschoner fotos', path: '/wall',
    de: `Jedes Tablet wird mit aspectraOS zum Wanddisplay.

1. Am Tablet aspectraOS öffnen, anmelden, in der Suche **Wandtablet-Modus** wählen.
2. **Bearbeiten**: Widgets aus der Liste hinzufügen – Uhr, Wetter, Kalender, Müll, Einkaufsliste, Geräte, Kamera, Abfahrten, **Timer & Wecker**, **Pakete**, **Grundriss 3D** und mehr.
3. Widgets ziehen, an der Ecke größer ziehen, rechts einstellen.

- Für Besuch ohne Konto: **Gastzugang** (Einstellungen) mit eigenem Dashboard.
- Bildschirmschoner mit Fotos aus aspectra Photos: in den Dashboard-Einstellungen.
- Klingelt es, erscheint das Kamerabild mit Gong auf allen Tablets.`,
    en: `Any tablet becomes a wall display with aspectraOS.

1. Open aspectraOS on the tablet, sign in, choose **Wall tablet mode** in search.
2. **Edit**: add widgets from the list – clock, weather, calendar, waste, shopping list, devices, camera, departures, **timer & alarm**, **parcels**, **3D floor plan** and more.
3. Drag widgets, pull the corner to resize, adjust them on the right.

- For visitors without an account: **guest access** (Settings) with its own dashboard.
- Screen saver with photos from aspectra Photos: in the dashboard settings.
- When the doorbell rings, the camera picture appears with a chime on every tablet.`,
  },
  {
    id: 'vms', group: G.server, title: { de: 'Virtuelle Maschinen', en: 'Virtual machines' }, keywords: 'vm virtuelle maschine qemu kvm home assistant os haos windows linux iso konsole snapshot sicherung backup', path: '/vms', admin: true,
    de: `In der App **VMs** (im Dock, für Administratoren) laufen ganze Betriebssysteme auf deinem Server – zum Beispiel Home Assistant OS, ein Windows oder ein zweites Linux.

1. Beim ersten Mal **QEMU installieren** (etwa 150 MB).
2. **Neue VM** → **Home Assistant OS** wählen: aspectraOS lädt die neueste Version und startet sie. Für andere Systeme zuerst unter ISO-Dateien eine ISO hochladen oder per Link laden.
3. **Konsole** zeigt den Bildschirm der VM im Browser – mit Tastatur, Strg+Alt+Entf und Einfügen.

- **Netzwerk:** „Eigene IP im Heimnetz“ (Netzwerkbrücke, unten einschalten) – nötig, damit Home Assistant Geräte findet. „Hinter dem Server“ mit Portweiterleitungen geht ohne Brücke.
- **Herunterfahren** fährt sauber herunter, das Quadrat schaltet hart aus.
- Hardware-Virtualisierung (VT-x/AMD-V) im BIOS einschalten, sonst ist es sehr langsam.
- VMs mit „Mit dem Server starten“ laufen nach einem Neustart wieder.
- **Snapshots** (Uhr-Symbol an der VM): halten den Stand der Festplatte fest, etwa vor einem Update im Gast-System. Zurückkehren dauert Sekunden. Geht bei ausgeschalteter VM. Eine Festplatte mit Snapshots lässt sich nicht vergrößern.
- **Sicherung:** Einstellungen → Sicherungen sichert auch die VMs auf eine andere Platte, ein NAS oder in die Cloud – während sie weiterlaufen. Mit dem QEMU-Gast-Agent in der VM (bei Home Assistant OS schon dabei) ist der Stand so sauber wie nach dem Herunterfahren.`,
    en: `In the **VMs** app (in the dock, for administrators), complete operating systems run on your server – for example Home Assistant OS, Windows or a second Linux.

1. The first time, **install QEMU** (about 150 MB).
2. **New VM** → choose **Home Assistant OS**: aspectraOS downloads the latest version and starts it. For other systems, first upload an ISO under ISO files or load it from a link.
3. **Console** shows the VM's screen in the browser – with keyboard, Ctrl+Alt+Del and paste.

- **Network:** "Own IP in the home network" (network bridge, switch it on below) – needed so Home Assistant finds devices. "Behind the server" with port forwarding works without the bridge.
- **Shut down** shuts down cleanly, the square switches off hard.
- Switch on hardware virtualisation (VT-x/AMD-V) in the BIOS, otherwise it is very slow.
- VMs with "Start with the server" run again after a restart.
- **Snapshots** (clock icon on the VM): keep the state of the disk, for example before an update in the guest system. Going back takes seconds. Works while the VM is off. A disk with snapshots cannot be enlarged.
- **Backup:** Settings → Backups also backs up the VMs to another disk, a NAS or the cloud – while they keep running. With the QEMU guest agent in the VM (included in Home Assistant OS) the state is as clean as after a shutdown.`,
  },
  {
    id: 'notify', group: G.start, title: { de: 'Benachrichtigungen & Ereignisse', en: 'Notifications & events' }, keywords: 'ntfy gotify mail webhook ereignisse benachrichtigungen meldungen', path: '/settings/notify', admin: true,
    de: `aspectraOS meldet wichtige Ereignisse: Push aufs Handy, ntfy, Gotify, E-Mail oder Webhook.

- Unter **Ereignisse** wählst du, was gemeldet wird – Updates, abgestürzte Container, volle Festplatten, Backups, Druck fertig, Klingel, Bewegung, Stromausfall, Timer, Pakete …
- **Bewegungsmelder**: nur die ausgewählten Melder lösen eine Meldung aus.
- Für ntfy: Thema ausdenken, in der ntfy-App abonnieren, hier eintragen.`,
    en: `aspectraOS reports important events: push to your phone, ntfy, Gotify, email or webhook.

- Under **Events** you choose what is reported – updates, crashed containers, full disks, backups, print finished, doorbell, motion, power cut, timers, parcels …
- **Motion sensors**: only the selected sensors trigger a message.
- For ntfy: make up a topic, subscribe to it in the ntfy app, enter it here.`,
  },
  {
    id: 'automations', group: G.home, title: { de: 'Automationen', en: 'Automations' }, keywords: 'automation regel wenn dann szene zeitplan container update nachts watchtower', path: '/settings/automations', admin: true,
    de: `Automationen verbinden Ereignisse mit Aktionen: **Wenn** etwas passiert (Uhrzeit, Klingel, jemand kommt heim, günstigster Strom, Paket zugestellt, Timer abgelaufen …), **dann** schalte Geräte, starte Szenen oder schicke eine Nachricht.

Bedingungen wie „jemand ist zu Hause“ oder „nur nachts“ grenzen sie ein.

**Container nachts aktualisieren:** Vorlage „Container nachts aktualisieren (3 Uhr)“ wählen und die Container ankreuzen – auf diesem Server und auf eingebundenen Docker-Hosts. Um 3 Uhr prüft aspectraOS, ob es neue Images gibt, und aktualisiert nur die gewählten Container mit Update, einen nach dem anderen; geht etwas schief, läuft der alte Container wieder. Statt einer Auswahl geht auch „Alle Container mit Update“. Apps aus dem App Store aktualisierst du unter Updates → Apps.`,
    en: `Automations connect events with actions: **when** something happens (a time, the doorbell, someone comes home, cheapest power, parcel delivered, timer finished …), **then** switch devices, start scenes or send a message.

Conditions like "someone is at home" or "only at night" narrow them down.

**Updating containers at night:** pick the template "Update containers at night (3 am)" and tick the containers – on this server and on connected Docker hosts. At 3 am aspectraOS checks for new images and updates only the chosen containers that have one, one after the other; if something goes wrong, the old container runs again. Instead of a selection you can also choose "All containers with an update". Apps from the App Store are updated under Updates → Apps.`,
  },
  {
    id: 'apps', group: G.apps, title: { de: 'Apps installieren', en: 'Installing apps' }, keywords: 'app store installieren nextcloud immich jellyfin vaultwarden', path: '/store',
    de: `Im **App Store** installierst du Dienste mit einem Klick – Nextcloud, Immich, Jellyfin, Vaultwarden und viele mehr. aspectraOS legt Container, Speicher und Adresse an.

- Unter Einstellungen → **Apps & Freigaben** legst du fest, wer welche App sieht.
- Updates der Apps findest du unter **Updates**.`,
    en: `In the **App Store** you install services in one click – Nextcloud, Immich, Jellyfin, Vaultwarden and many more. aspectraOS sets up the container, storage and address.

- Under Settings → **Apps & sharing** you decide who sees which app.
- App updates are under **Updates**.`,
  },
  {
    id: 'docker', group: G.server, title: { de: 'Docker & Container', en: 'Docker & containers' }, keywords: 'docker container compose image volume netzwerk agent host logs', path: '/docker', admin: true,
    de: `Unter **Docker** siehst du alle Container, Images, Volumes und Netzwerke – mit Logs, Neustart und Compose-Projekten.

- Weitere Server bindest du mit **aspectra-agent** ein (Plus neben „Dieser Server“).
- Aufräumen ungenutzter Images: Einstellungen → Speicher.`,
    en: `**Docker** lists all containers, images, volumes and networks – with logs, restart and compose projects.

- Add more servers with **aspectra-agent** (plus next to "This server").
- Clean up unused images: Settings → Storage.`,
  },
  {
    id: 'storage', group: G.server, title: { de: 'Speicher & Freigaben', en: 'Storage & shares' }, keywords: 'festplatte speicher smart smb nfs freigabe netzlaufwerk time machine formatieren', path: '/settings/storage', admin: true,
    de: `Einstellungen → **Speicher** zeigt Festplatten mit Gesundheit (SMART), Belegung und Temperatur.

- Neue Festplatten formatieren und einbinden.
- **Freigaben** per SMB (Windows, Mac, Time Machine) oder NFS.
- **USV**: bei Stromausfall sauber herunterfahren.
- **Verlauf**: CPU, RAM, Temperatur und Netzwerk über Tage und Wochen.`,
    en: `Settings → **Storage** shows your disks with health (SMART), usage and temperature.

- Format and mount new disks.
- **Shares** via SMB (Windows, Mac, Time Machine) or NFS.
- **UPS**: shut down cleanly when the power goes.
- **History**: CPU, RAM, temperature and network over days and weeks.`,
  },
  {
    id: 'backups', group: G.server, title: { de: 'Sicherungen', en: 'Backups' }, keywords: 'backup sicherung restic wiederherstellen vm virtuelle maschine', path: '/settings/backups', admin: true,
    de: `Einstellungen → **Sicherungen** sichert Einstellungen, App-Daten und virtuelle Maschinen verschlüsselt (restic) – auf eine USB-Platte oder ein NAS, einen restic-REST-Server, S3 (z. B. Backblaze) oder WebDAV/Nextcloud. Mit Zeitplan und Wiederherstellen einzelner Stände.

- **Was wird gesichert:** alle oder ausgewählte Apps und VMs. VMs laufen dabei weiter.
- **Wiederherstellen:** Snapshots anzeigen → Wiederherstellen → App oder VM wählen. Eine VM muss dafür ausgeschaltet sein und wird komplett ersetzt; eine gelöschte VM kommt zurück – auch auf einem neu installierten aspectraOS mit demselben Backup-Ziel und Schlüssel.`,
    en: `Settings → **Backups** saves settings, app data and virtual machines encrypted (restic) – to a USB disk or NAS, a restic REST server, S3 (e.g. Backblaze) or WebDAV/Nextcloud. With a schedule and restoring individual snapshots.

- **What is backed up:** all or selected apps and VMs. VMs keep running meanwhile.
- **Restore:** show snapshots → Restore → pick an app or VM. A VM has to be off and is replaced completely; a deleted VM comes back – also on a freshly installed aspectraOS with the same backup target and key.`,
  },
  {
    id: 'remote', group: G.server, title: { de: 'Fernzugriff & HTTPS', en: 'Remote access & HTTPS' }, keywords: 'fernzugriff vpn wireguard unterwegs https zertifikat ssl', path: '/settings/remote', admin: true,
    de: `**Fernzugriff** (WireGuard) bringt dein Handy unterwegs sicher ins Heimnetz: QR-Code in der WireGuard-App scannen, fertig.

**HTTPS** (Einstellungen → System) verschlüsselt die Verbindung im Heimnetz – nötig für Push aufs Handy, Kamera und Zwischenablage im Browser.`,
    en: `**Remote access** (WireGuard) brings your phone safely into your home network when you are out: scan the QR code in the WireGuard app, done.

**HTTPS** (Settings → System) encrypts the connection at home – needed for push to the phone, camera and clipboard in the browser.`,
  },
  {
    id: 'guests', group: G.home, title: { de: 'Gastzugang', en: 'Guest access' }, keywords: 'gast babysitter besuch link zugang', path: '/settings/guests', admin: true,
    de: `Für Babysitter, Besuch oder Ferienwohnung: ein Link mit eigenem Dashboard, ausgewählten Geräten und Ablaufdatum – ohne Konto und ohne Zugriff auf den Rest.`,
    en: `For babysitters, visitors or a holiday flat: a link with its own dashboard, chosen devices and an expiry date – no account and no access to anything else.`,
  },
  {
    id: 'photos', group: G.apps, title: { de: 'aspectra Photos', en: 'aspectra Photos' }, keywords: 'fotos bilder alben galerie', path: '/photos',
    de: `**aspectra Photos** zeigt die Bilder von deinem Server: Zeitleiste, Alben, Favoriten. Alben dienen auch als Bildschirmschoner am Wandtablet.`,
    en: `**aspectra Photos** shows the pictures on your server: timeline, albums, favourites. Albums also work as the screen saver on the wall tablet.`,
  },
  {
    id: 'files', group: G.apps, title: { de: 'Dateien', en: 'Files' }, keywords: 'dateien hochladen ordner teilen', path: '/files',
    de: `**Dateien** ist der Dateimanager deines Servers: hochladen, verschieben, umbenennen, Vorschau.`,
    en: `**Files** is your server's file manager: upload, move, rename, preview.`,
  },
  {
    id: 'printing', group: G.apps, title: { de: '3D-Drucker', en: '3D printers' }, keywords: 'drucker 3d bambu ams druck kamera filament', path: '/printing',
    de: `**aspectra Printing** verbindet deine Bambu-Lab-Drucker: Fortschritt, Kamera, Temperaturen, AMS, Archiv, Statistik und Wartung. „Druck fertig“ kommt als Push.`,
    en: `**aspectra Printing** connects your Bambu Lab printers: progress, camera, temperatures, AMS, archive, statistics and maintenance. "Print finished" arrives as a push.`,
  },
  {
    id: 'users', group: G.start, title: { de: 'Benutzer & Konten', en: 'Users & accounts' }, keywords: 'benutzer konto passwort rolle administrator 2fa passkey', path: '/settings/users',
    de: `Jedes Familienmitglied bekommt ein eigenes Konto. **Administratoren** verwalten Server, Apps und Einstellungen; **Benutzer** sehen ihre freigegebenen Apps, aspectra Home, Timer und Pakete.

Passwort, Profilbild, Zwei-Faktor und Passkeys: Einstellungen → Konto.`,
    en: `Every family member gets their own account. **Administrators** manage the server, apps and settings; **users** see their shared apps, aspectra Home, timers and parcels.

Password, profile picture, two-factor and passkeys: Settings → Account.`,
  },
  {
    id: 'language', group: G.start, title: { de: 'Sprache & Aussehen', en: 'Language & appearance' }, keywords: 'sprache englisch deutsch language english hintergrund farbe dunkel hell', path: '/settings/personalization',
    de: `Einstellungen → **Personalisierung**: Sprache (Deutsch oder English – pro Gerät), Hintergrund, Akzentfarbe und Dock. Hell/Dunkel schaltest du oben rechts um.`,
    en: `Settings → **Personalisation**: language (German or English – per device), wallpaper, accent colour and dock. Switch light/dark at the top right.`,
  },
  {
    id: 'updates', group: G.server, title: { de: 'Updates', en: 'Updates' }, keywords: 'update aktualisieren version system', path: '/updates', admin: true,
    de: `Unter **Updates** aktualisierst du aspectraOS selbst, das System und deine Apps.`,
    en: `Under **Updates** you update aspectraOS itself, the system and your apps.`,
  },
]
