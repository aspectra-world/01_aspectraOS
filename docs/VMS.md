# Virtuelle Maschinen

App *VMs* im Dock (Administratoren). aspectraOS startet ganze Betriebssysteme mit QEMU/KVM.

## Einrichten

1. **QEMU installieren** (Pakete `qemu-system-x86`, `qemu-utils`, `ovmf`, `swtpm`, `xz-utils`, etwa 150 MB).
2. **Neue VM** → *Home Assistant OS*: aspectraOS ermittelt die neueste Version über die GitHub-Releases,
   lädt `haos_ova-<Version>.qcow2.xz`, entpackt sie, vergrößert die Festplatte und startet die VM
   (UEFI, Autostart an).
3. Andere Systeme: ISO unter *ISO-Dateien* hochladen oder per https-Link laden, dann *Linux*,
   *Windows* oder *Anderes System* wählen.

## Betrieb

- Jede VM läuft als vorübergehende systemd-Einheit `aspectra-vm-<id>`, unabhängig von aspectrad (ein
  Update von aspectraOS lässt sie laufen). Herunterfahren und Neustart gehen über QMP (ACPI).
- **Server fährt herunter:** `ExecStop` ruft `aspectrad vm-shutdown` auf; die VM bekommt bis zu zwei
  Minuten für ein sauberes Herunterfahren.
- **Absturz:** `Restart=on-failure`, höchstens 5 Starts in 10 Minuten, Ereignis „VM hat ein Problem“.
- **Server-Festplatte voll:** QEMU hält die VM an (`werror=enospc`), *Fortsetzen* setzt sie fort.
- Der Maschinentyp (`machine`) wird beim ersten Start festgeschrieben, damit ein QEMU-Update die
  virtuelle Hardware nicht ändert.
- Vor dem Start prüft aspectraOS freien Arbeitsspeicher und Speicherplatz.
- **Windows 11:** TPM 2.0 über `swtpm` (Einheit `aspectra-tpm-<id>`) und Secure-Boot-Firmware.
  Mit *Schnelle Treiber* nutzt Windows virtio; die Treiber-ISO `virtio-win.iso` (Fedora) liegt dann als
  zweite CD bei.
- **USB:** Geräte des Servers werden nach Hersteller-/Produkt-ID durchgereicht.
- **Klonen** (`POST /api/vms/<id>/clone`) kopiert die Festplatte einer ausgeschalteten VM ohne Snapshots.
- **Protokoll:** `GET /api/vms/<id>/log` (journalctl der Einheit).
- **Konsole** im Browser: noVNC über `GET /api/vms/<id>/console` (WebSocket, nur Administratoren);
  der VNC-Server der VM lauscht nur auf einem Unix-Socket.
- **Netzwerk:** *Eigene IP im Heimnetz* über die Brücke `br0` (systemd-networkd, `ClientIdentifier=mac`,
  damit der Server seine IP behält) oder *Hinter dem Server (NAT)* mit Portweiterleitungen.
- Die IP-Adresse zeigt aspectraOS, wenn der Gast-Agent (QEMU Guest Agent) läuft – bei Home Assistant OS
  von Haus aus.
- VMs mit Autostart starten 20 Sekunden nach aspectrad.
- Festplatten können nur wachsen; Löschen verlangt den eingetippten Namen.

## Grafikkarte weitergeben (VFIO)

- Voraussetzung: KVM und IOMMU (VT-d/AMD-Vi). *Einschalten* in der VM schreibt
  `/etc/default/grub.d/aspectra-iommu.cfg` und wirkt ab dem nächsten Neustart.
- Weitergegeben wird die ganze Karte mit Ton und USB-C. Teilt sie ihre IOMMU-Gruppe mit einem fremden
  Gerät, lehnt aspectraOS ab.
- `aspectrad vm-gpu take|give <Adresse>` bindet sie vor jedem Start an `vfio-pci` und gibt sie danach
  zurück (ExecStartPre/ExecStopPost der VM-Unit, also auch nach einem Absturz).
- Der Arbeitsspeicher einer solchen VM ist fest belegt, Live-Snapshots gehen nicht.
- **Nicht mit echter Hardware getestet.**

## Umzug auf einen anderen Server

Der neue Server öffnet für eine Stunde Port 8377 (TLS 1.3) und zeigt einen Code mit seinen Adressen,
einem Einmal-Geheimnis und dem Fingerabdruck eines nur dafür erzeugten Zertifikats. Der alte fährt die
VM herunter, schickt ihren Ordner mit Prüfsumme und lässt sie ausgeschaltet liegen (kein Autostart).
Der neue prüft das Abbild (`qemu-img check`, keine Verweise auf andere Dateien), übernimmt die
MAC-Adresse und startet sie, wenn sie vorher lief. Schlägt etwas fehl, startet sie auf dem alten wieder.

## Snapshots und Sicherung

- **Snapshots** sind qcow2-interne Snapshots. Bei ausgeschalteter VM über `qemu-img snapshot`,
  im Betrieb über QMP (`snapshot-save`/`-load`/`-delete`) samt Arbeitsspeicher; die VM steht dabei
  still (`POST /api/vms/<id>/snapshots` mit
  `action` = create | apply | delete). Höchstens 20 pro VM. Eine Festplatte mit Snapshots lässt sich
  nicht vergrößern (Einschränkung von qemu-img).
- **Sicherung** (Einstellungen → Sicherungen): restic sichert `<Datenordner>/vms/<id>/` (Einstellungen,
  Festplatte, UEFI-Variablen) mit, alle oder ausgewählte VMs. Laufende VMs laufen weiter: QEMU schreibt
  während der Sicherung in eine Zwischendatei (`blockdev-snapshot-sync` → `backup-overlay.qcow2`),
  danach wird sie per `block-commit` zurückgeführt. Mit Gast-Agent werden die Dateisysteme des Gasts
  für den Moment des Umschaltens eingefroren (`guest-fsfreeze`), sonst ist der Stand wie nach einem
  Stromausfall. Bricht aspectrad dazwischen ab, führt der nächste Start der VM die Zwischendatei zurück.
- Während der Sicherung lässt sich die VM nicht starten, ändern oder löschen.
- **Wiederherstellen:** Stand wählen → VM. Eine laufende VM wird heruntergefahren, ihr jetziger Stand
  gesichert, ersetzt und wieder gestartet; eine gelöschte kommt zurück, auch auf einem neu installierten System mit demselben
  Ziel und Schlüssel. Tags im Repository: `vm:<id>:<Name>`.

Daten: `<Datenordner>/vms/<id>/` (Festplatte, UEFI-Variablen), ISOs in `<Datenordner>/vms/isos/`.
