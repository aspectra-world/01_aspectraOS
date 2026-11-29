# Eigene App-Store-Quellen

Administratoren können im **App Store → Quellen** weitere App-Kataloge per Link einbinden,
ähnlich wie bei CasaOS. Die Apps erscheinen danach im Store mit dem Kennzeichen
**„Nicht geprüft“** und dem Namen ihrer Quelle.

## Unterstützte Links

- **https** ist Pflicht, Zugangsdaten im Link (`https://user:pass@…`) werden abgelehnt.
- ZIP- oder tar.gz-Archiv, z. B. `https://example.org/mein-katalog.zip`
- GitHub-Repository: `https://github.com/<owner>/<repo>` (lädt `…/archive/HEAD.zip`) oder
  `https://github.com/<owner>/<repo>/tree/<branch>`
- Weiterleitungen werden nur auf andere https-Adressen verfolgt (höchstens 5).
- Beispiel: der schlanke offizielle CasaOS-Store `https://github.com/IceWhaleTech/_appstore/archive/refs/heads/main.zip`
  (1,2 MB; im Test 128 Apps importiert, 34 aus Sicherheitsgründen übersprungen, etwa 15 s inkl. Icons).
  Das volle Repository `IceWhaleTech/CasaOS-AppStore` ist mit Screenshots rund 250 MB groß und wird
  wegen der Größengrenze abgelehnt.

## Formate

**aspectraOS-Katalog** – wie `catalog/` in diesem Repository, an beliebiger Stelle im Archiv:

```
<irgendwo>/apps/<id>/app.yml
<irgendwo>/apps/<id>/compose.yml
<irgendwo>/apps/<id>/icon.svg   (optional, sonst wird ein Platzhalter erzeugt)
```

**CasaOS-AppStore** – Ordner mit `docker-compose.yml` und `x-casaos`-Metadaten
(z. B. `Apps/<Name>/docker-compose.yml`). Beim Import wird daraus ein aspectraOS-Manifest:

| CasaOS | aspectraOS |
|---|---|
| `name` (sonst Ordnername) | `id` (klein, `a–z0–9-`) |
| `x-casaos.title` / `tagline` / `description` (`de_de`, sonst `en_us`) | `name` / `tagline` / `description` |
| Image-Tag des `main`-Service | `version` |
| `x-casaos.port_map`, `index` | `port`, `path` |
| `x-casaos.category` | `media`, `files`, `home`, `network`, sonst `tools` |
| `/DATA/AppData/$AppID/…`, andere `/DATA/…` | `${APP_DATA_DIR}/…` |
| `$PUID`, `$PGID` | Felder im Installationsdialog (Standard 1000) |
| `icon.png`, `screenshot-*.png` im Ordner | Icon und Screenshots |
| `x-casaos.icon` (https-Link), wenn kein `icon.png` im Ordner liegt | Icon wird beim Import geladen (höchstens 1 MB, 15 s, 8 gleichzeitig), als PNG neu kodiert; sonst Platzhalter |

Es wird kein CasaOS-Code verwendet, nur das Dateiformat gelesen.

## Sicherheit

- Nur Administratoren können Quellen hinzufügen, aktualisieren oder entfernen; jede Aktion steht im Audit-Log.
- Grenzen: Download höchstens 150 MB und 3 Minuten, entpackt höchstens 300 MB und 60 000 Einträge,
  Compose-Dateien höchstens 512 KB, Bilder höchstens 4 MB, 600 Apps und 12 Quellen.
- Entpackt werden nur Manifeste, Compose-Dateien und Bilder. Archive mit absoluten Pfaden oder `..`
  werden komplett abgelehnt; Symlinks, Geräte und Ordner-Einträge werden nie angelegt.
- Jede Compose-Datei einer Fremd-App wird geprüft. **Abgelehnt** werden:
  Docker-Socket (`docker.sock`), `privileged`, `pid`/`ipc`/`userns_mode`/`cgroup: host`,
  Capabilities `ALL`, `SYS_ADMIN`, `SYS_MODULE`, `SYS_RAWIO`, `SYS_PTRACE`, `SYS_BOOT`,
  `security_opt` mit `unconfined`, `build`, `extends`, die Abschnitte `include`, `configs` und
  `secrets`, `env_file` außerhalb des App-Ordners sowie Bind-Mounts von Host-Pfaden außerhalb von
  `${APP_DATA_DIR}` (erlaubt sind nur `/etc/localtime` und `/etc/timezone`).
  Abgelehnte Apps stehen in der Quellenliste unter „übersprungen“ mit Grund.
- Eine App-ID, die es schon gibt (eingebauter Katalog oder frühere Quelle), wird übersprungen –
  Fremdquellen können keine geprüften Apps ersetzen.
- Vor der Installation einer Fremd-App muss bestätigt werden, dass sie nicht geprüft ist.
- Eine Quelle lässt sich erst entfernen, wenn keine ihrer Apps mehr installiert ist.
- Schlägt eine Aktualisierung fehl, bleibt der vorherige Stand der Quelle aktiv.

## Ablage

`/var/lib/aspectra/store-sources/<id>/apps/…` (umgewandelter Katalog), die Liste der Quellen in der
Datenbank (`settings`, Schlüssel `store.sources`).
