# Virtuelle Maschinen

App *VMs* im Dock (Administratoren). aspectraOS startet ganze Betriebssysteme mit QEMU/KVM.

## Einrichten

1. **QEMU installieren** (Pakete `qemu-system-x86`, `qemu-utils`, `ovmf`, `xz-utils`, etwa 150 MB).
2. **Neue VM** → *Home Assistant OS*: aspectraOS ermittelt die neueste Version über die GitHub-Releases,
   lädt `haos_ova-<Version>.qcow2.xz`, entpackt sie, vergrößert die Festplatte und startet die VM
   (UEFI, Autostart an).
3. Andere Systeme: ISO unter *ISO-Dateien* hochladen oder per https-Link laden, dann *Linux*,
   *Windows* oder *Anderes System* wählen.

## Betrieb

- Jede VM läuft als vorübergehende systemd-Einheit `aspectra-vm-<id>`; Herunterfahren und Neustart
  gehen über QMP (ACPI), „Hart ausschalten“ beendet den Prozess.
- **Konsole** im Browser: noVNC über `GET /api/vms/<id>/console` (WebSocket, nur Administratoren);
  der VNC-Server der VM lauscht nur auf einem Unix-Socket.
- **Netzwerk:** *Eigene IP im Heimnetz* über die Brücke `br0` (systemd-networkd, `ClientIdentifier=mac`,
  damit der Server seine IP behält) oder *Hinter dem Server (NAT)* mit Portweiterleitungen.
- Die IP-Adresse zeigt aspectraOS, wenn der Gast-Agent (QEMU Guest Agent) läuft – bei Home Assistant OS
  von Haus aus.
- VMs mit Autostart starten 20 Sekunden nach aspectrad.
- Festplatten können nur wachsen; Löschen verlangt den eingetippten Namen.

## Snapshots und Sicherung

- **Snapshots** sind qcow2-interne Snapshots der Festplatte (`qemu-img snapshot`), angelegt,
  zurückgesetzt und gelöscht bei ausgeschalteter VM (`POST /api/vms/<id>/snapshots` mit
  `action` = create | apply | delete). Höchstens 20 pro VM. Eine Festplatte mit Snapshots lässt sich
  nicht vergrößern (Einschränkung von qemu-img).
- **Sicherung** (Einstellungen → Sicherungen): restic sichert `<Datenordner>/vms/<id>/` (Einstellungen,
  Festplatte, UEFI-Variablen) mit, alle oder ausgewählte VMs. Laufende VMs laufen weiter: QEMU schreibt
  während der Sicherung in eine Zwischendatei (`blockdev-snapshot-sync` → `backup-overlay.qcow2`),
  danach wird sie per `block-commit` zurückgeführt. Mit Gast-Agent werden die Dateisysteme des Gasts
  für den Moment des Umschaltens eingefroren (`guest-fsfreeze`), sonst ist der Stand wie nach einem
  Stromausfall. Bricht aspectrad dazwischen ab, führt der nächste Start der VM die Zwischendatei zurück.
- Während der Sicherung lässt sich die VM nicht starten, ändern oder löschen.
- **Wiederherstellen:** Snapshots anzeigen → Wiederherstellen → VM. Eine vorhandene VM muss aus sein
  und wird ersetzt; eine gelöschte kommt zurück, auch auf einem neu installierten System mit demselben
  Ziel und Schlüssel. Tags im Repository: `vm:<id>:<Name>`.

Daten: `<Datenordner>/vms/<id>/` (Festplatte, UEFI-Variablen), ISOs in `<Datenordner>/vms/isos/`.
