# Sicherungen

*Einstellungen → Sicherungen*. aspectraOS sichert mit [restic](https://restic.net): verschlüsselt,
dedupliziert, mit Aufbewahrungsregeln.

## Ziele

- **NAS (SMB)** und **NAS (NFS):** aspectraOS bindet das NAS nur während einer Sicherung oder
  Wiederherstellung unter `/mnt/aspectra-backup` ein. Das Passwort steht nie in der Prozessliste; die
  Anmeldedatei wird nach dem Einbinden gelöscht. Pakete: `cifs-utils`, `nfs-common`, `smbclient`
  (auf älteren Systemen per Knopf installierbar).
- *Platte am Server:* absoluter Pfad. *Nextcloud/WebDAV* über rclone. *S3*. *restic REST-Server*.

**Verbindung testen** schreibt und liest eine Probedatei und zeigt freien Platz und eine schon vorhandene
Sicherung.

### Zweites Ziel

Eine Kopie an einem zweiten Ort, nach jeder Sicherung oder einmal pro Woche (`restic copy`, dasselbe
Repository-Format, derselbe Schlüssel). Aufbewahrung und Fehler werden getrennt geführt: Klappt die
Kopie nicht, bleibt die eigentliche Sicherung gültig und die Oberfläche zeigt eine Warnung.
Stände des zweiten Ziels lassen sich genauso ansehen und wiederherstellen.

## Was gesichert wird

- **aspectraOS** (immer): Datenbanken als konsistente Kopie (`VACUUM INTO`), Profile, Druckarchiv,
  Zertifikate, `/etc`.
- **Apps:** `/var/lib/aspectra/apps/<app>`. Mit „Apps kurz anhalten“ stoppt jede App nur, solange sie
  gelesen wird.
- **Virtuelle Maschinen**, laufend, siehe [VMS.md](VMS.md#snapshots-und-sicherung).
- **Ordner:** Freigaben und Datenplatten.
- **Docker-Hosts** mit aspectra-agent, siehe [AGENT.md](AGENT.md#sicherung-ab-agent-0130). Ein Snapshot je
  Container, Tags `host:<id>:<Name>`, `ctr:<Name>`. Bricht der Strom ab, entsteht kein Snapshot.

Alles aus einem Lauf trägt dasselbe Tag `run:<Zeit>` und erscheint als ein Eintrag.

**Zeitplan:** Uhrzeit und Wochentage. Eine verpasste Sicherung wird etwa zehn Minuten nach dem Start
nachgeholt. Danach `restic forget` (Tage, Wochen, Monate) und `prune`.

**Probe:** sonntags `restic check --read-data-subset 5%`, dann wird die Datenbank zurückgeholt und geprüft.

## Wiederherstellen

Stand wählen, dann aspectraOS, App, VM, Ordner oder Container. Vorher entsteht ein Sicherheits-Snapshot des
jetzigen Stands (restic-Host `aspectraos-safety`, 30 Tage). Klappt der nicht, wird nichts verändert.

**Schneller Rollback:** `<Datenordner>/restore-points/` hält die letzten 10 Stände der Einstellungen (täglich,
vor Updates, von Hand, vor Wiederherstellungen). Beim Zurücksetzen startet aspectrad neu und tauscht die
Dateien vor dem Öffnen der Datenbank; geht das schief, bleibt der bisherige Stand. Backup-Ziel und Schlüssel
bleiben immer die heutigen. Paketversionen setzt ein Rollback nicht zurück.

**Neuer Server:** aspectraOS installieren, dasselbe Ziel eintragen, *Vorhandene Sicherung verbinden* mit dem
alten Schlüssel, Stand öffnen, *Alles wiederherstellen*.

### Einzelne Dateien

Apps, Ordner und Container einer Sicherung lassen sich durchsehen; Dateien kommen einzeln, Ordner als
ZIP, Container als TAR. Auf dem Server ändert sich dabei nichts.

### Eigene Container auf dem Server

Container, die nicht aus dem App Store stammen, laufen über denselben Weg wie die der Docker-Hosts,
nur ohne Agent. Das Hilfs-Image dafür baut aspectrad aus sich selbst, es wird nichts nachgeladen.

## Schlüssel

aspectraOS erzeugt einen zufälligen Repository-Schlüssel. **Ohne ihn lässt sich nichts wiederherstellen.** Unter
„Schlüssel anzeigen“ kopieren oder herunterladen und außerhalb des Servers aufbewahren (Abruf wird protokolliert).

Ohne aspectraOS kommt man mit restic an die Daten:

```bash
export RESTIC_REPOSITORY=<Ziel> RESTIC_PASSWORD=<Schlüssel>
restic snapshots
restic restore latest --host aspectraos --target /restore
```
