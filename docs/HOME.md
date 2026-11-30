# aspectra Home

Home Assistant in aspectraOS: Lampen, Steckdosen, Kameras, Sensoren, Rollläden, Klima, Ventilatoren,
Szenen und Skripte als Kacheln nach Räumen (Daemon `internal/home`, App *aspectra Home* im Dock,
Adresse `/smarthome`).

## Verbinden

1. In Home Assistant: *Profil → Sicherheit → Langlebige Zugriffstoken → Token erstellen*.
2. aspectra Home → *Verbindung*: Adresse (z. B. `http://homeassistant.local:8123`) und Token eintragen.

aspectraOS prüft beides sofort (REST `GET /api/`) und baut dann eine WebSocket-Verbindung auf
(`/api/websocket`). Darüber lädt es Area-, Device- und Entity-Registry und alle Zustände und
abonniert `state_changed` sowie die Registry-Änderungen. Bricht die Verbindung ab (Neustart von
Home Assistant), verbindet aspectraOS sich selbst wieder (1 s, dann bis zu 60 s Pause).

## Gefunden: hinzufügen oder ignorieren

Unter *Gefunden* stehen alle Geräte, die aspectra Home anzeigen kann, mit Raum und Hersteller.
Ein Klick fügt hinzu oder ignoriert; *Alle hinzufügen* übernimmt alles auf einmal. Ignorierte
lassen sich wieder vorschlagen. Später in Home Assistant angelernte Geräte erscheinen
automatisch wieder hier (das Registry-Update kommt live).

Ein „Gerät“ ist ein Home-Assistant-Gerät mit seinen Entitäten. Entitäten ohne Gerät (Szenen,
Skripte, Vorlagen) erscheinen einzeln. Nicht angezeigt werden: deaktivierte, versteckte und
Diagnose-/Konfigurations-Entitäten, Sensoren außer Temperatur, Feuchte, Leistung, Energie,
Batterie, Helligkeit, CO₂, Feinstaub, Luftdruck, Bodenfeuchte; Geräte ohne passende Entität
(z. B. ein Router mit nur Diagnosewerten).

## Geräte

| Art | Kachel | Steuerung |
|---|---|---|
| Steckdose / Schalter | An/Aus, aktuelle Leistung | Ein/Aus; Leistung (W) und Energie (kWh) aus Sensoren desselben Geräts (`device_class` power/energy) |
| Lampe | Helligkeit, Lampenfarbe | Ein/Aus, Helligkeit, Farbe (Farbfelder und Farbton), Farbtemperatur – je nachdem, was die Lampe kann (`supported_color_modes`) |
| Kamera | Bild, alle 10 s neu | Livebild (MJPEG über `camera_proxy_stream`), sonst Einzelbilder |
| Rollladen | Position | Öffnen, Stopp, Schließen, Position |
| Klima | Ist- und Solltemperatur | Solltemperatur ±, Betriebsart |
| Ventilator | Stufe | Ein/Aus, Stufe, Schwenken |
| Sensor / Melder | Werte (z. B. 21,4 °C · 47 %), „Offen/Zu“, „Bewegung“ | – |
| Szene / Skript | – | Aktivieren bzw. Starten |

Ein Tipp aufs Symbol einer Kachel schaltet direkt (Lampe, Steckdose, Ventilator, Rollladen,
Szene, Skript), ein Tipp auf die Kachel öffnet die Details. Alle Änderungen – auch die aus Home
Assistant selbst oder von Schaltern an der Wand – erscheinen sofort.

**Pro Gerät (Administratoren, in den Details):**
- *Nur Wert anzeigen* – keine Schalter, die Kachel zeigt die Leistung groß und die Energie darunter
  (z. B. eine Steckdose, die nur misst). Auch der Server lehnt dann Schaltbefehle ab.
- *Ausschalten bestätigen* – vor dem Ausschalten (Schalter, Symbol, Helligkeit 0, Rollladen
  schließen, Klima aus) erscheint eine Rückfrage; gilt für alle Benutzer und im Wandtablet-Modus.

**Homescreen:** in den Details *Auf den Homescreen*. Die Kacheln erscheinen unter „Zuhause“
auf dem Homescreen, pro Benutzer gespeichert.

## Rollen und Sicherheit

- Alle angemeldeten Benutzer sehen die hinzugefügten Geräte und Kamerabilder und können ihren
  Homescreen belegen.
- Verbinden, Geräte auswählen und **jeder Steuerbefehl** sind Administratoren vorbehalten.
  Jeder Befehl steht im Audit-Log (`home.control`, Entität, Gerät und Dienst, Ergebnis), ebenso
  Verbinden/Trennen und Hinzufügen/Ignorieren.
- Der Token liegt nur in der aspectraOS-Datenbank und wird nie an den Browser gegeben, auch nicht
  über die Kamera: Bilder holt aspectrad und reicht sie durch. Attribute aus Home Assistant
  werden über eine Positivliste weitergegeben (das Kamera-`access_token` und `entity_picture`
  bleiben auf dem Server).
- Der Browser kann nur feste Dienste der eigenen Domäne der Entität aufrufen (z. B. `light.turn_on`
  mit `brightness_pct` 0–100, `hs_color`, `color_temp_kelvin`; `cover.set_cover_position` 0–100;
  `climate.set_hvac_mode` nur mit Modi, die das Gerät meldet) und nur für Entitäten hinzugefügter
  Geräte. Eine andere `entity_id` im Befehl wird abgelehnt.
- Live-Änderungen gehen über den bestehenden WebSocket des Hubs als Ereignis `home`
  (`state`, `devices`, `status`) – nur für Entitäten hinzugefügter Geräte.

## API

| Methode | Pfad | Rolle |
|---|---|---|
| GET | `/api/home/status` | angemeldet |
| PUT / DELETE | `/api/home/config` (`{url, token}`; leerer Token behält den alten) | Admin |
| GET | `/api/home/devices` (Admins: alle mit `status` new/added/ignored, sonst nur hinzugefügte) | angemeldet |
| PUT | `/api/home/devices` (`{ids, status: "added" \| "ignored" \| ""}`) | Admin |
| PUT | `/api/home/devices/{id}/options` (`{readOnly, confirm}`) | Admin |
| POST | `/api/home/entities/{entity}/call` (`{service, data}`) | Admin |
| GET | `/api/home/camera/{entity}/snapshot` bzw. `/stream` | angemeldet |
| GET / PUT | `/api/home/pins` | angemeldet (eigener Homescreen) |

## Ausprobieren ohne Home Assistant

`backend/cmd/hasim` ist der simulierte Home Assistant der Tests mit einem kleinen Beispielhaus
(5 Räume, Lampen, Steckdosen mit Leistung, Kamera mit Bewegtbild, Sensoren, Rollladen,
Thermostat, Ventilator, Szene, Skript):

```bash
docker run --rm -p 127.0.0.1:18124:8123 -v "$PWD/backend:/src" -v aspectra-gocache:/go -w /src golang:1-trixie go run ./cmd/hasim
```

In der Entwicklungsumgebung als Adresse `http://host.docker.internal:18124` und als Token
`aspectra-demo-token-0123456789` eintragen.
