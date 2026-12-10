# Sicherungen (restic)

*Einstellungen → Sicherungen*. aspectraOS sichert mit [restic](https://restic.net): verschlüsselt,
dedupliziert, mit Aufbewahrungsregeln.

**Was gesichert wird:** die aspectraOS-Datenbank (Benutzer, Einstellungen, Automationen …, als
konsistente Kopie über `VACUUM INTO`) und die Ordner der installierten Apps (`/var/lib/aspectra/apps/<app>`:
Compose-Datei, `.env`, Daten). Auf Wunsch nur ausgewählte Apps. Mit „Apps anhalten“ (Standard) werden
die Apps während des Lesens gestoppt, damit Datenbanken darin sauber sind.

Dazu die **virtuellen Maschinen** (alle, ausgewählte oder keine): Einstellungen, Festplatte und
UEFI-Variablen. Laufende VMs laufen dabei weiter, siehe [VMS.md](VMS.md#snapshots-und-sicherung).

**Ziele:**
- *USB-Platte / NAS:* ein eingehängter Ordner (absoluter Pfad).
- *WebDAV / Nextcloud:* über rclone; Nextcloud-App-Passwort verwenden.
- *S3:* Endpunkt, Bucket, Schlüssel (AWS, Backblaze B2, MinIO, Wasabi …).
- *restic REST-Server:* z. B. auf dem NAS.

**Schlüssel:** aspectraOS erzeugt beim ersten Start einen zufälligen Repository-Schlüssel. Ohne ihn
lässt sich nichts wiederherstellen – unter „Schlüssel anzeigen“ kopieren oder herunterladen und
außerhalb des Servers aufbewahren (Abruf wird protokolliert).

**Zeitplan und Aufbewahrung:** Uhrzeit und Wochentage; danach `restic forget --prune` mit
x täglichen, y wöchentlichen, z monatlichen Ständen.

**Wiederherstellungstest:** „Wiederherstellung testen“ (und sonntags automatisch nach dem Backup):
`restic check --read-data-subset 5%`, dann wird die Datenbank aus dem neuesten Snapshot in einen
Temp-Ordner zurückgeholt und von SQLite geprüft (`PRAGMA integrity_check`).

**App wiederherstellen:** Snapshots anzeigen → Wiederherstellen → App. Die App wird angehalten, ihr
Ordner durch den Stand aus dem Snapshot ersetzt und wieder gestartet. Die bisherigen Daten bleiben als
`<app>.before-restore-<Zeit>` daneben liegen.

**Komplett-Wiederherstellung auf neuer Hardware:** aspectraOS neu installieren, dann auf der Konsole:

```bash
export RESTIC_REPOSITORY=<Ziel> RESTIC_PASSWORD=<Schlüssel>
systemctl stop aspectrad
restic restore latest --target /restore
cp /restore/var/lib/aspectra/backup-staging/aspectra.db /var/lib/aspectra/aspectra.db
cp -a /restore/var/lib/aspectra/apps/. /var/lib/aspectra/apps/
systemctl start aspectrad
```

Systeme vor 0.10.0 haben restic noch nicht: die Seite bietet „restic installieren“ (apt) an.
Ereignisse „Backup erfolgreich/fehlgeschlagen“ gehen an die Benachrichtigungen.

**VM wiederherstellen:** Snapshots anzeigen → Wiederherstellen → VM. Die VM muss ausgeschaltet sein
und wird komplett ersetzt; eine gelöschte VM kommt zurück.
