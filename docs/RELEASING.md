# Releases und aspectraOS-Updates

Installierte Systeme prüfen die GitHub-Releases von **aspectra-world/01_aspectraOS**
(voreingestellt beim Bauen über `UPDATE_REPO`) und installieren neue Versionen auf Klick.

## Was ein Update enthält

`aspectraos-update-amd64.tar.gz` mit `aspectrad` (Daemon inkl. Weboberfläche), dem App-Katalog
und `VERSION`, dazu `….tar.gz.sig` (Ed25519-Signatur). Debian-Pakete und Docker werden weiterhin
über *Updates → System* per apt aktualisiert.

## Ablauf auf dem Gerät

1. Neueste Version abfragen (stabil oder auch Beta), nur wenn sie neuer ist als die installierte.
2. Paket laden, **Signatur prüfen** gegen den öffentlichen Schlüssel, der in `aspectrad`
   einkompiliert ist (`keys/update.pub`). Ohne gültige Signatur wird nichts verändert.
3. Entpacken (nur normale Dateien, keine Pfade außerhalb), `VERSION` und Katalog prüfen,
   neues `aspectrad version` probeweise ausführen.
4. Ein Helfer (eigene systemd-Unit) sichert die laufende Version nach `/opt/aspectra/rollback`,
   tauscht Daemon und Katalog, startet `aspectrad` neu und wartet, bis `/api/health` die neue
   Version meldet. Sonst: alte Dateien zurück, Neustart, Auftrag „zurückgerollt“.
5. Der neu gestartete Daemon übernimmt das Ergebnis in den Update-Verlauf; der Browser lädt die
   neue Oberfläche automatisch.

## Einmalig einrichten

1. Signaturschlüssel (liegt bereits vor, sonst `make signing-key`):
   - `keys/update.pub` – öffentlich, wird eingecheckt und in jedes Build eingebaut.
   - `.secrets/update.key` – **geheim**, nie einchecken (steht in `.gitignore`). Sicher
     aufbewahren (Passwortmanager): ohne ihn können installierte Systeme keine Updates mehr
     annehmen, ein neuer Schlüssel erfordert eine Neuinstallation per ISO.
2. Auf GitHub: *Settings → Secrets and variables → Actions → New repository secret*
   `ASPECTRA_SIGNING_KEY` = Inhalt von `.secrets/update.key`.

## Neue Version veröffentlichen

1. `CHANGELOG.md` um `## X.Y.Z – Datum` ergänzen (DE + EN), committen.
2. `git tag vX.Y.Z && git push origin vX.Y.Z`
3. Die Action `release` testet, baut und signiert das Update-Paket, die ISO und das
   aspectra-agent-Image und legt das GitHub-Release an. Tags mit Bindestrich
   (`v0.3.0-beta.1`) werden als Beta veröffentlicht.

Lokal ohne GitHub Actions: `make release VERSION=X.Y.Z` erzeugt Paket und Signatur in `release/`;
`make iso VERSION=X.Y.Z` die ISO. Beides von Hand an ein GitHub-Release hängen.

Private Repositorys: auf dem Gerät unter *Updates → Automatisch → aspectraOS-Updates* einen
GitHub-Token mit Lesezugriff auf Releases hinterlegen.
