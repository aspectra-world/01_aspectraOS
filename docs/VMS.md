# Virtuelle Maschinen

*Docker → VMs* (Administratoren). aspectraOS startet ganze Betriebssysteme mit QEMU/KVM.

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

Daten: `<Datenordner>/vms/<id>/` (Festplatte, UEFI-Variablen), ISOs in `<Datenordner>/vms/isos/`.
