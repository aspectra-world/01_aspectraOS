# Haushalt: Grundriss, Timer, Pakete

## 3D-Grundriss

*aspectra Home → Grundriss*. Alle sehen den Plan und schalten Geräte per Antippen; Administratoren
bearbeiten ihn.

- Räume (Rechtecke mit Wänden, Boden, Wandfarbe, optional einem Home-Assistant-Bereich), Möbel aus
  34 Formen (Sofa bis Fahrrad, frei skalierbar und einfärbbar), Geräte mit Höhe.
- Bis 6 Stockwerke, Raumhöhe 2–5 m. Gespeichert als Einstellung `home.floorplan` (höchstens 512 KiB,
  80 Räume, 600 Möbel, 300 Geräte), Maße in Metern.
- Bedienung: ein Finger/linke Maustaste dreht, zwei Finger/Mausrad zoomen. Im Editor Möbel und Geräte
  direkt ziehen, Räume erst antippen. Tastatur: Entf, R (drehen), Strg/⌘+Z.
- Gezeichnet mit three.js; der Code wird nur geladen, wenn der Grundriss geöffnet wird.
- Widget „Grundriss 3D“ fürs Wandtablet (Stockwerk und Ansicht einstellbar).

## Timer & Wecker

Timer und Wecker liegen auf dem Server: alle Tablets zeigen dieselben und klingeln gleichzeitig; wer an
einem Gerät stoppt, stoppt überall. Timer 1 s bis 24 h (höchstens 20), Wecker mit Wochentagen
(ohne Tage einmalig), drei Töne, Schlummern 9 Minuten. Ein Timer klingelt höchstens 10 Minuten, ein
Wecker 15 Minuten. Ereignisse `clock.timer` (standardmäßig gemeldet) und `clock.alarm` (aus).

## Pakete

Sendungsnummer oder ganzen Mailtext einfügen; aspectraOS erkennt DHL, Deutsche Post, Hermes, DPD, GLS,
UPS, Amazon und FedEx an der Form der Nummer. Höchstens 40 Pakete; zugestellte verschwinden nach drei
Tagen.

Live-Status (alle 20 Minuten zwischen 6 und 22 Uhr) nur mit eigenem, kostenlosem Schlüssel
(*Einstellungen → Zuhause*):

- **DHL Shipment Tracking – Unified** (developer.dhl.com) für DHL und Deutsche Post,
- **17TRACK** (api.17track.net) für fast alle anderen Dienste.

Ohne Schlüssel gibt es den Link zur Sendungsverfolgung des Dienstes. Schlüssel bleiben auf dem Server.
Ereignisse: `parcel.out` (wird heute zugestellt), `parcel.delivered`.
