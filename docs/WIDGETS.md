# Widgets und Wandtablet

Homescreen und Wandtablet bestehen aus denselben Widgets. Der Homescreen wird über den Stift oben
rechts bearbeitet, das Wandtablet im Editor (Benutzermenü → Wandtablet-Modus → Bearbeiten).

## Editor

- **Auswählen:** Widget anklicken. Rechts: Größe (Vorlagen 1×1 bis 4×3), Einstellungen, Reihenfolge,
  Duplizieren, Entfernen. Ohne Auswahl: Elemente zum Hinzufügen und Einstellungen der Ansicht
  (Name, Abdunkeln).
- **Größe:** am runden Griff unten rechts ziehen – rastet auf Spalten (1–4) und Zeilen (1–3) ein.
- **Verschieben:** Widget ziehen oder ←/→.
- **Format:** Gerätevorlagen (iPad, Galaxy Tab, Fire HD, Monitor, Handy) oder eigene Größe, quer/hoch.
- **Zoom der Arbeitsfläche:** −/+, „Einpassen“, „100 %“, Strg/⌘ + Mausrad, Zwei-Finger-Geste. Der
  Browser-Zoom bleibt unverändert.
- **Tastatur:** Entf (entfernen), Strg/⌘+D (duplizieren), Strg/⌘+Z / Strg/⌘+Umschalt+Z (rückgängig /
  wiederholen), Esc (Auswahl aufheben).

## Wetter

Daten von [Open-Meteo](https://open-meteo.com) (frei, ohne Schlüssel). aspectrad fragt ab; übermittelt
werden nur der Suchbegriff bzw. auf zwei Nachkommastellen (~1 km) gerundete Koordinaten. Antworten
werden 10 Minuten zwischengespeichert. Der Browser spricht nur mit aspectraOS.

## Musik

Konten gehören zum Benutzer; andere Benutzer sehen sie nicht.

**Navidrome / Subsonic** – spielt im Browser des Geräts (ideal fürs Wandtablet mit Lautsprecher).
Adresse, Benutzer und Passwort eintragen. aspectrad meldet sich mit dem Subsonic-Token an
(`md5(Passwort + Salt)`, das Passwort selbst geht nicht an Navidrome) und reicht Stream (mit Range,
also Springen im Titel) und Cover durch.

**Spotify** – steuert Spotify-Connect-Geräte (Handy, Lautsprecher, PC); Spotify erlaubt das nur mit
Premium.

1. Auf developer.spotify.com/dashboard eine App anlegen (Web API).
2. Als Redirect URI die Adresse aus dem Widget eintragen (`https://<aspectraOS>/api/music/spotify/callback`).
   Spotify verlangt https – dafür *System → HTTPS* einschalten und aspectraOS über https öffnen.
3. Client-ID eintragen, „Bei Spotify anmelden“.

Anmeldung mit PKCE (kein Client-Secret). Tokens liegen nur auf dem Server und werden selbst
erneuert; Cover kommen über aspectraOS (nur von Spotifys Bildserver).

## 3D-Drucker

Daten aus aspectra Printing, live über den Hub: Fortschritt, Restzeit und Fertigzeit, Datei und
Schicht, Temperaturen, AMS-Farben; optional Kamerabild (ab mittlerer Breite) und Statistik der
letzten 30 Tage.
