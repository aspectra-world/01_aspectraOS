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
| Container starten, stoppen, neu starten | Images bauen oder löschen; Volumes/Netzwerke ändern |
| Image-Infos und Registry-Digests lesen (Update-Prüfung) | Container frei anlegen oder Images beliebig ziehen |
| **Update eines bestehenden Containers** (ab 0.3.0, siehe unten) | |
| **Sicherung und Wiederherstellung** der Container (ab 0.13.0, siehe unten) | |
| **Systemupdates und Neustart des Hosts** (ab 0.14.0, nur mit `AGENT_ALLOW_HOST_UPDATES=1`, siehe unten) | Andere Befehle auf dem Host |
| | Swarm, Plugins, Secrets, Systemeinstellungen |

Die Liste ist im Agent fest hinterlegt (`backend/internal/agent`). Alles andere beantwortet er
mit 403, unabhängig davon, was aspectraOS sendet.

## Container-Updates (ab Agent 0.3.0)

aspectraOS prüft bei jeder Update-Suche, ob es für die Images der Container auf dem Host neuere
Versionen in der Registry gibt. Ein Klick auf *Aktualisieren* lässt den Agent genau eine Aktion
ausführen:

1. neues Image für denselben Namen/Tag laden (mit den Registry-Zugangsdaten des Hosts),
2. den Container anhalten und umbenennen (Sicherung),
3. einen neuen Container mit identischer Konfiguration anlegen (Ports, Volumes, Netzwerke mit
   Aliasen, Umgebung, Labels, Neustart-Richtlinie, Ressourcen-Limits). Werte, die nur aus dem alten
   Image stammten (z. B. dessen Standard-Umgebung oder Startbefehl), übernimmt der neue Container
   aus dem neuen Image,
4. starten und warten, bis er stabil läuft bzw. sein Healthcheck „healthy“ meldet,
5. alten Container entfernen. Volumes bleiben immer erhalten.

Scheitert Schritt 3 oder 4, entfernt der Agent den neuen Container und startet den alten wieder
unter seinem Namen. Nicht aktualisiert werden Container, die auf einen festen Digest gepinnt sind,
mit einer Image-ID gestartet wurden, das Netzwerk eines anderen Containers nutzen oder der Agent
selbst. Compose-Container werden wie oben neu erstellt; ihre Compose-Labels bleiben erhalten.

**Agent aktualisieren** (ältere Agents zeigen in aspectraOS „zu alt für Updates“). aspectraOS zeigt
unter *Updates → Docker-Hosts* bei jedem Host mit älterem Agent den fertigen Befehl zum Kopieren an
(auch in einer Variante mit Host-Netz für Netzwerkwerte). Er lädt das Image und erstellt den
Container in einem Schritt neu:

```bash
docker pull ghcr.io/aspectra-world/aspectra-agent:latest
docker rm -f aspectra-agent
docker run -d --name aspectra-agent --restart unless-stopped \
  -p 7443:7443 -v /var/run/docker.sock:/var/run/docker.sock \
  -v aspectra-agent:/data ghcr.io/aspectra-world/aspectra-agent:latest
```

Schlüssel und Zertifikat liegen im Volume `aspectra-agent` und bleiben gleich – die Verbindung in
aspectraOS muss nicht neu eingerichtet werden.

## Nach einem Neustart des Hosts

Der Agent läuft mit `--restart unless-stopped` und kommt mit Docker von selbst wieder hoch. Ist er
nach einem Neustart aus:

```bash
docker start aspectra-agent                 # Agent jetzt starten
docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' aspectra-agent   # sollte unless-stopped sein
systemctl is-enabled docker                 # Docker selbst muss beim Booten starten
sudo systemctl enable --now docker          # falls nicht
```

Ab Agent 0.10.3 prüft der Agent bei jedem Start seine Neustart-Regel und setzt sie auf
`unless-stopped`, falls der Container ohne `--restart` angelegt wurde. Dass Docker selbst beim
Booten startet, kann der Agent nicht einstellen.

## Agent aktualisieren (ab Agent 0.10.3)

*Updates → Docker-Hosts → Agent aktualisieren*: Der Agent lädt das neueste Image seines Tags
(`ghcr.io/aspectra-world/aspectra-agent:latest`). Ist es neuer, startet er einen kurzlebigen
Hilfscontainer aus dem neuen Image (`aspectra-agent replace <id>`, nur mit dem Docker-Socket, ohne
Netzwerk, entfernt sich selbst). Der Helfer erstellt den Agent-Container mit denselben Einstellungen
neu – Name, Port, Volume (Schlüssel und Zertifikat bleiben), Netzwerk, Neustart-Regel – und stellt
den alten wieder her, wenn der neue nicht startet. Ältere Agents einmal von Hand aktualisieren:

```bash
docker pull ghcr.io/aspectra-world/aspectra-agent:latest && docker rm -f aspectra-agent && \
docker run -d --name aspectra-agent --restart unless-stopped -p 7443:7443 \
  -v /var/run/docker.sock:/var/run/docker.sock -v aspectra-agent:/data ghcr.io/aspectra-world/aspectra-agent:latest
```

## Ressourcen auf dem Homescreen (ab Agent 0.6.0)

Unter *Homescreen → Server wählen* lassen sich neben diesem Server auch eingebundene Docker-Hosts
anzeigen: CPU (mit Verlauf und Kernzahl), Arbeitsspeicher, Speicher, Temperatur und Laufzeit.
Der Agent liest dafür selbst `/proc` und `/sys` (`GET /aspectra/v1/stats`, mit Token, nur lesend):

- CPU, Last, Arbeitsspeicher und Laufzeit sind die des Hosts – ein Container sieht diese Werte ohne
  zusätzliche Rechte.
- **Speicher** ist das Dateisystem, auf dem das Volume des Agents liegt, also Dockers Datenplatte.
- **Netzwerk** zeigt der Agent nur, wenn er im Netz des Hosts läuft (`--network host`, dann ohne
  `-p 7443:7443`); im normalen Bridge-Netz sähe er nur seinen eigenen Verkehr und lässt den Wert weg.

Ältere Agents zeigen auf dem Homescreen „zu alt für Ressourcen“ – Aktualisieren wie oben beschrieben.

## Herunterfahren bei Stromausfall (ab Agent 0.11.0)

Mit einer USV (*Einstellungen → USV*) kann aspectraOS bei Stromausfall auch Docker-Hosts sauber
herunterfahren. Das muss auf dem Host ausdrücklich erlaubt werden – Agent mit
`-e AGENT_ALLOW_POWEROFF=1` starten. Der Agent startet dann einen kurzlebigen, privilegierten
Hilfscontainer im PID-Namensraum des Hosts, der systemd um ein sauberes Herunterfahren bittet. Nur für
Hosts mit systemd; ohne die Variable lehnt der Agent ab.

## Systemupdates des Hosts (ab Agent 0.14.0)

*Updates → Docker-Hosts* zeigt die offenen Pakete des Betriebssystems und installiert sie. Für Debian,
Ubuntu, Raspberry Pi OS und andere Systeme mit `apt` und systemd. Das muss auf dem Host ausdrücklich
erlaubt werden:

```bash
docker pull ghcr.io/aspectra-world/aspectra-agent:latest
docker rm -f aspectra-agent
docker run -d --name aspectra-agent --restart unless-stopped \
  -p 7443:7443 -e AGENT_ALLOW_HOST_UPDATES=1 -v /var/run/docker.sock:/var/run/docker.sock \
  -v aspectra-agent:/data ghcr.io/aspectra-world/aspectra-agent:latest
```

Der Agent startet dafür einen kurzlebigen, privilegierten Hilfscontainer im PID-Namensraum des Hosts.
Er kann nur fest hinterlegte Schritte ausführen: nachsehen, aktualisieren, Protokoll lesen, neu starten.
aspectraOS kann keine eigenen Befehle oder Paketnamen mitgeben.

- Aktualisiert wird mit `apt-get upgrade --with-new-pkgs`: neue Kernel kommen mit, nichts wird entfernt,
  geänderte Konfigurationsdateien bleiben. Ein Wechsel auf die nächste Debian-Version gehört nicht dazu.
- Das Update läuft als eigener Dienst (`aspectra-host-upgrade.service`) auf dem Host. Startet Docker dabei
  neu, läuft es weiter, und aspectraOS verbindet sich danach wieder.
- Protokoll: `/var/log/aspectra-host-upgrade.log` (nur für root lesbar).
- Wer den Agent-Schlüssel hat, kann mit dieser Erlaubnis den Host aktualisieren und neu starten.

## Sicherung (ab Agent 0.13.0)

*Einstellungen → Sicherungen → Docker-Hosts*. Der Agent liefert je Container einen tar-Strom: die
Konfiguration (`container.json`) und alle beschreibbaren Volumes und Ordner. aspectraOS speichert ihn mit
restic. Gelesen wird über einen kurzlebigen Hilfscontainer aus dem Agent-Image, in dem nur die Ordner
dieses Containers eingebunden sind. Nicht gesichert werden nur lesend eingebundene Ordner und
ganze Systemordner des Hosts (`/etc`, `/home`, `/usr`, `/proc`, Docker-Socket …); Unterordner wie
`/etc/pihole` oder `/home/anna/fotos` gehören dazu.

Beim Wiederherstellen hält der Agent den Container an, legt die bisherigen Daten im selben Ordner beiseite
(`.aspectra-vor-wiederherstellung`), spielt den Stand ein und startet. Scheitert etwas, kommen die
bisherigen Daten zurück. Fehlt der Container, legt der Agent ihn aus der Konfiguration neu an, aber nur,
wenn er diese Konfiguration selbst signiert hat.

| Variable | Wirkung |
|---|---|
| `AGENT_DISABLE_BACKUP=1` | Sicherung und Wiederherstellung ganz abschalten |
| `AGENT_ALLOW_RECREATE=1` | fehlende Container auch aus Sicherungen eines anderen Agents neu anlegen (Umzug auf einen neuen Host) |

## Sicherheit

- **HTTPS (nur TLS 1.3)** mit selbst erzeugtem Zertifikat. Der Verbindungsschlüssel enthält den
  SHA-256-Fingerabdruck des Zertifikats; aspectraOS akzeptiert nur genau dieses Zertifikat
  (kein „Zertifikat trotzdem vertrauen“, kein Man-in-the-Middle).
- **Token** (256 Bit) bei jeder Anfrage. Nach 10 Fehlversuchen in 10 Minuten sperrt der Agent
  die Adresse vorübergehend. Der Token wird nie an Docker weitergereicht und nie an den
  Browser gesendet.
- Der Agent braucht Zugriff auf den Docker-Socket des Hosts. Wer den Verbindungsschlüssel hat,
  kann Container dieses Hosts sehen (inklusive Umgebungsvariablen), starten/stoppen und ab 0.13.0
  ihre Daten lesen und überschreiben (abschaltbar mit `AGENT_DISABLE_BACKUP=1`).
  Den Schlüssel wie ein Passwort behandeln.
- Port 7443 nur im lokalen Netz bzw. per VPN erreichbar machen, nicht ins Internet freigeben.
