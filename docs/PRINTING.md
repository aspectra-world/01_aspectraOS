# aspectra Printing

3D-Druck mit Bambu-Lab-Druckern, übernommen aus dem Druck-Modul von aspectra.home und in
aspectraOS eingebaut (Daemon `internal/printing`, App unter *Printing* im Dock).

## Drucker einrichten

1. Am Drucker den **LAN-Modus** aktivieren (bei neuerer Firmware zusätzlich den Entwicklermodus).
   Dort stehen IP-Adresse und **Zugangscode**, die Seriennummer unter *Einstellungen → Gerät*.
2. aspectra Printing → *Einstellungen → Drucker hinzufügen*.

Ohne LAN-Modus kann ein Drucker über das **Bambu-Konto** eingebunden werden (Status lesen, Licht
schalten – Bambu lässt über das Konto keine Druckaufträge anderer Programme zu).

## Funktionen

| Bereich | Was es kann |
|---|---|
| Drucker | Live-Kamera (A1/P1 über Port 6000, P2S/X1/H2 über RTSPS mit ffmpeg), Kammertemperatur, AMS HT, Status, Fortschritt, Restzeit, Schicht, Düse/Bett, Licht, Geschwindigkeit, Pause/Fortsetzen/Abbrechen, AMS-Fächer, HMS-Meldungen mit Bambu-Texten, Temperaturverlauf (6 h/24 h/7 Tage), Meldungsverlauf, Steckdose |
| Dateien | geslicte 3MF hochladen (Platten, Zeit, Gewicht, Filamente, Vorschaubild), sofort drucken oder einreihen; Warteschlange mit Reihenfolge und „Druckbett frei – nächsten starten“; Prüfung, ob das Filament auf den Spulen reicht |
| Archiv | jeder Druck automatisch: 3MF vom Drucker (FTPS), Vorschaubild, Filament je AMS-Fach mit Kosten, Strom je Druck, Kamerabild am Ende, Zeitraffer des Druckers; Bewertung, Fehlergrund, Schlagwörter, Notizen, eigene Fotos, nochmal drucken, CSV-Export |
| Statistik | Drucke, Erfolgsquote, Druckzeit, Kosten, Verlauf, Material und Farben, Fehlergründe, häufigste Drucke, Genauigkeit der Slicer-Schätzung, Kalender der letzten 12 Monate |
| Filament | Spulen mit Rest, Preis und AMS-Platz (ersetzt das Inventar aus aspectra.home); wird nach jedem Druck automatisch abgezogen; Bambu-Spulen mit RFID folgen ihrem Fach; „Im Drucker, aber noch nicht erfasst“ mit einem Klick übernehmen |
| Wartung | Aufgaben nach Druckstunden und/oder Tagen, fertiger Plan für P2S und A1 mit einem Klick (`plans.go`), „zuletzt erledigt“ nachtragbar, Verlauf, Meldung `print.maintenance`, sobald etwas fällig wird. P2S: Achsen nach Bambus nutzungsabhängigen Abständen (als Stunden oder Tage), der Rest sind Erfahrungswerte. X1, P1 und H2 haben keinen fertigen Plan |
| Einstellungen | Drucker, Bambu-Konto, Home Assistant mit Energiezähler, Strompreis und Schalter der Steckdose (Auto-Aus nach dem Druck, sobald die Düse unter 50 °C ist), Druckoptionen, Slicer-Link. Ist Home Assistant in aspectra Home verbunden, nutzt Printing diese Verbindung (kein eigener Token) und die Steckdose wird aus den Geräten von aspectra Home gewählt; eine eigene Verbindung hat Vorrang. |

Bedienen, Hochladen und Einstellungen sind Administratoren vorbehalten; Benutzer sehen alles.

## Verbindungen

| Dienst | Port | |
|---|---|---|
| MQTT über TLS | 8883 | Status und Befehle, Benutzer `bblp`, Passwort = Zugangscode |
| FTPS (implizites TLS) | 990 | Druckdateien und Zeitraffer; die Datenverbindung muss die TLS-Sitzung wiederverwenden |
| Kamera (TLS) | 6000 | JPEG-Bilder (A1, P1) |
| Kamera (RTSPS) | 322 | H.264 1080p (P2S, X1, H2), von ffmpeg in MJPEG umgewandelt |

**Verbindung – wie in aspectra.home, empfohlen über das Bambu-Konto:** Nach der Anmeldung in den
Einstellungen den Drucker „übernehmen“. Status, Fortschritt, Temperaturen, AMS, Meldungen und Licht laufen
über Bambus MQTT-Broker; der Drucker bleibt normal in der Cloud (kein LAN-only-, kein Entwicklermodus,
Bambu Handy/Studio funktionieren weiter). Kamera und Dateien (Archiv, Zeitraffer, „Auf den Drucker
kopieren“) gehen direkt im Heimnetz mit dem Zugangscode aus dem Konto. Die Adresse findet aspectraOS
selbst: Bambu-Drucker melden sich alle paar Sekunden per UDP-Broadcast (Port 2021, Multicast 1990) mit
IP und Seriennummer; ändert sich die IP (DHCP), wird sie nachgezogen (nicht bei einem von Hand
eingetragenen Hostnamen). Starten, Pausieren und Abbrechen lässt Bambu über das Konto nur der eigenen
App – eine Datei wird deshalb auf den Drucker kopiert (`/<Name>.gcode.3mf`) und am Display oder in
Bambu Handy gestartet.

Ohne Konto: LAN-only-Modus mit IP, Seriennummer und Zugangscode; dann geht auch Druckstart und Steuerung.

**P2S (und H2) im LAN-only-Modus:** Das Modell wird an der Seriennummer erkannt (`22E…` = P2S). Am Drucker müssen
LAN-Modus und **Entwicklermodus** an sein, sonst lehnt er Befehle ab (HMS `0500_0500_0001_0007`, mit
Hinweis in der App). Für die Kamera „LAN Only Liveview“ einschalten. Druckaufträge gehen im neuen
Format (`ftp:///cache/<name>.gcode.3mf`, MD5 der Plate-G-Code, AMS-Zuordnung auf alle Projekt-Filamente
aufgefüllt, `ams_mapping2`). Installationen von vor 0.4.0 haben kein ffmpeg; die Kamera zeigt dann
einen Knopf „ffmpeg installieren“.

Die Zertifikate der Drucker sind selbst signiert; die Verbindung bleibt im Heimnetz. Zugangscode
und Home-Assistant-Token liegen in `/var/lib/aspectra/printing/printing.db` (0600) und werden nie an
den Browser gesendet.

## Tests

- `make test` – Unit-Tests mit simuliertem Drucker, FTP und Home Assistant.
- `tests/printing/run.sh` – der echte MQTT-, FTPS- und Kamera-Code gegen `backend/tools/printersim`
  (simulierter A1: Anmeldung, AMS, Firmware, Licht, falscher Code, Upload mit Sitzungs-Wiederverwendung,
  Druckstart mit AMS-Zuordnung, Pause/Fortsetzen, Archiv, Kosten, Kamerabild, Zeitraffer).
- `tests/printing/run-p2s.sh` – simulierter P2S plus RTSPS-Kamera (mediamtx): AMS HT, Kammertemperatur,
  Kamera über ffmpeg, Ablehnung des alten Befehlsformats mit lesbarem Hinweis, Druck im neuen Format bis ins Archiv;
  außerdem der Konto-Modus (Simulator als Bambu-Broker): Status übers Konto, Adresse aus der Ankündigung,
  Kamera und Datei-Kopie im Heimnetz, Druckstart abgelehnt.
