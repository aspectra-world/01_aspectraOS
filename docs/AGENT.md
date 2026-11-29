# aspectra-agent – weitere Docker-Hosts einbinden

Der aspectra-agent ist ein kleiner Container (≈ 11 MB), der auf einem anderen Rechner mit
Docker läuft (NAS, Raspberry Pi, VPS …). aspectraOS zeigt dann im Bereich **Docker** auch
dessen Container an.

## Einrichten

Auf dem anderen Docker-Host:

```bash
docker run -d --name aspectra-agent --restart unless-stopped \
  -p 7443:7443 -v /var/run/docker.sock:/var/run/docker.sock \
  -v aspectra-agent:/data ghcr.io/aspectra-world/aspectra-agent:latest
docker logs aspectra-agent          # zeigt den Verbindungsschlüssel (aak1_…)
```

In aspectraOS: **Docker → Docker-Host einbinden**: Name, Adresse (`192.168.1.20:7443`)
und Schlüssel eintragen. Ohne veröffentlichtes Image lässt es sich mit `make agent` lokal bauen
(`aspectra-agent:<version>`).

Schlüssel erneut anzeigen: `docker exec aspectra-agent aspectra-agent key`
Zugang widerrufen (neuer Token, alte Verbindungen ungültig): `docker exec aspectra-agent aspectra-agent rotate`

## Was erlaubt ist

| Erlaubt | Nicht erlaubt |
|---|---|
| Container, Images, Volumes, Netzwerke auflisten | Container erstellen, löschen, `exec`, `attach` |
| Container-Details, Ressourcen, Logs (auch live) | Dateien aus Containern lesen/schreiben (`archive`, `export`) |
| Container starten, stoppen, neu starten | Images ziehen, bauen, löschen; Volumes/Netzwerke ändern |
| | Swarm, Plugins, Secrets, Systemeinstellungen |

Die Liste ist im Agent fest hinterlegt (`backend/internal/agent`). Alles andere beantwortet er
mit 403, unabhängig davon, was aspectraOS sendet.

## Sicherheit

- **HTTPS (nur TLS 1.3)** mit selbst erzeugtem Zertifikat. Der Verbindungsschlüssel enthält den
  SHA-256-Fingerabdruck des Zertifikats; aspectraOS akzeptiert nur genau dieses Zertifikat
  (kein „Zertifikat trotzdem vertrauen“, kein Man-in-the-Middle).
- **Token** (256 Bit) bei jeder Anfrage. Nach 10 Fehlversuchen in 10 Minuten sperrt der Agent
  die Adresse vorübergehend. Der Token wird nie an Docker weitergereicht und nie an den
  Browser gesendet.
- Der Agent braucht Zugriff auf den Docker-Socket des Hosts. Wer den Verbindungsschlüssel hat,
  kann Container dieses Hosts sehen (inklusive Umgebungsvariablen) und starten/stoppen.
  Den Schlüssel wie ein Passwort behandeln.
- Port 7443 nur im lokalen Netz bzw. per VPN erreichbar machen, nicht ins Internet freigeben.
