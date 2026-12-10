"""Boots, installs and tests the aspectraOS ISO in QEMU. Runs inside tests/qemu/Dockerfile.

Phases (each reported PASS/FAIL in /out/report.txt):
  1. ISO boots to the installer menu via legacy BIOS (SeaBIOS)
  2. ISO boots to the installer menu via UEFI (OVMF)
  3. Unattended installation onto an empty virtual disk
  4. First boot from disk via UEFI: DHCP, web UI reachable, API smoke/security tests
  5. Docker runs on the installed system; image pull works
  5b. 0.11 features: shares, UPS, packages, VMs (console), push, parcels, floor plan, timer
  6. Reboot via web UI; users/sessions/data/VMs/push persist; services come back
  7. Boot from disk via legacy BIOS
"""
import socket
import json, os, platform, shutil, subprocess, sys, time, urllib.request, http.cookiejar, secrets

ISO = "/iso/aspectraOS.iso"
OUT = "/out"
DISK = "/work/disk.qcow2"
EXTRA = "/work/extra.qcow2"  # a second, empty disk to format from the UI
os.makedirs("/work", exist_ok=True)
NATIVE = platform.machine() in ("x86_64", "AMD64")
ACCEL = ["-accel", "kvm"] if NATIVE and os.path.exists("/dev/kvm") else ["-accel", "tcg,thread=multi"]
SLOW = 1 if "kvm" in ACCEL[1] else 8   # timeout multiplier under emulation
report = []


def log(msg):
    print(msg, flush=True)


def result(name, ok, info=""):
    report.append((name, ok, info))
    log(("PASS " if ok else "FAIL ") + name + ("" if ok else f"  -> {info}"))
    with open(f"{OUT}/report.txt", "w") as f:
        f.write(f"aspectraOS QEMU test – {time.strftime('%Y-%m-%d %H:%M:%S')} – accel={ACCEL[1]}\n")
        for n, o, i in report:
            f.write(("PASS " if o else "FAIL ") + n + ("" if o else f"  -> {i}") + "\n")


def ovmf_vars():
    shutil.copy("/usr/share/OVMF/OVMF_VARS_4M.fd", "/work/vars.fd")
    return ["-drive", "if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.fd",
            "-drive", "if=pflash,format=raw,file=/work/vars.fd"]


def qemu(name, args, serial_log):
    cmd = ["qemu-system-x86_64", "-m", "3072", "-smp", "4", *ACCEL, "-machine", "q35", "-display", "none",
           "-serial", f"file:{serial_log}", "-monitor", "none", "-no-reboot", *args]
    log(f"» {name}: {' '.join(cmd)}")
    return subprocess.Popen(cmd, stdout=subprocess.DEVNULL, stderr=open(serial_log + ".stderr", "w"))


def wait_serial(path, needle, timeout, proc=None):
    end = time.time() + timeout
    while time.time() < end:
        try:
            if needle in open(path, errors="replace").read():
                return True
        except FileNotFoundError:
            pass
        if proc and proc.poll() is not None:
            return needle in open(path, errors="replace").read()
        time.sleep(3)
    return False


def stop(p):
    if p.poll() is None:
        p.terminate()
        try:
            p.wait(30)
        except subprocess.TimeoutExpired:
            p.kill()


# ---------------------------------------------------------------- 1 + 2
p = qemu("bios-iso", ["-cdrom", ISO, "-boot", "d"], f"{OUT}/1-bios-iso.log")
result("ISO bootet per Legacy-BIOS bis zum Installer-Menü", wait_serial(f"{OUT}/1-bios-iso.log", "installieren", 120 * SLOW // 4))
stop(p)
p = qemu("uefi-iso", [*ovmf_vars(), "-cdrom", ISO, "-boot", "d"], f"{OUT}/2-uefi-iso.log")
result("ISO bootet per UEFI bis zum Installer-Menü", wait_serial(f"{OUT}/2-uefi-iso.log", "installieren", 180 * SLOW // 4))
stop(p)

# ---------------------------------------------------------------- 3 install
subprocess.run(["xorriso", "-osirrox", "on", "-indev", ISO, "-extract", "/live/vmlinuz", "/work/vmlinuz",
                "-extract", "/live/initrd.img", "/work/initrd.img"], check=True, capture_output=True)
subprocess.run(["qemu-img", "create", "-f", "qcow2", DISK, "24G"], check=True, capture_output=True)
subprocess.run(["qemu-img", "create", "-f", "qcow2", EXTRA, "2G"], check=True, capture_output=True)
append = "boot=live components aspectra.mode=install aspectra.install=auto aspectra.disk=/dev/vda aspectra.hostname=aspectra-test console=tty1 console=ttyS0,115200n8"
p = qemu("install", ["-kernel", "/work/vmlinuz", "-initrd", "/work/initrd.img", "-append", append, "-cdrom", ISO,
                     "-drive", f"file={DISK},if=virtio,format=qcow2", "-nic", "user,model=virtio-net-pci"], f"{OUT}/3-install.log")
ok = wait_serial(f"{OUT}/3-install.log", "ASPECTRA_INSTALL_OK", 900 * SLOW, p)
failed = "ASPECTRA_INSTALL_FAILED" in open(f"{OUT}/3-install.log", errors="replace").read()
result("Unbeaufsichtigte Installation auf leere Festplatte", ok and not failed, "siehe out/3-install.log")
try:
    p.wait(120)
except subprocess.TimeoutExpired:
    stop(p)
if not ok:
    sys.exit(1)

# ---------------------------------------------------------------- 4 first boot (UEFI)
BASE = "http://127.0.0.1:18080"
NET = ["-nic", "user,model=virtio-net-pci,hostfwd=tcp:0.0.0.0:18080-:80"]


def boot_disk(name, uefi=True):
    fw = ovmf_vars() if uefi else []
    return qemu(name, [*fw, "-drive", f"file={DISK},if=virtio,format=qcow2", "-drive", f"file={EXTRA},if=virtio,format=qcow2", *NET], f"{OUT}/{name}.log")


def wait_http(timeout):
    end = time.time() + timeout
    while time.time() < end:
        try:
            with urllib.request.urlopen(BASE + "/api/health", timeout=5) as r:
                if r.status == 200:
                    return True
        except Exception:
            time.sleep(5)
    return False


p = boot_disk("4-first-boot-uefi", uefi=True)
t0 = time.time()
up = wait_http(600 * SLOW // 2)
result("Erststart von Festplatte (UEFI), DHCP und Weboberfläche erreichbar", up, "siehe out/4-first-boot-uefi.log")
if not up:
    stop(p); sys.exit(1)
log(f"  web UI after {int(time.time() - t0)} s")
with urllib.request.urlopen(BASE + "/") as r:
    html = r.read().decode()
result("Weboberfläche wird ausgeliefert", "<div id=\"root\">" in html, html[:200])
serial = open(f"{OUT}/4-first-boot-uefi.log", errors="replace").read()
result("Konsole zeigt Hostname und Adresse", "aspectra-test" in serial and "http://" in serial, "issue not on serial")

ADMIN_PW = "Qemu-" + secrets.token_urlsafe(12)
smoke = subprocess.run([sys.executable, "/tests/api/smoke.py"], env=dict(os.environ, BASE=BASE, ADMIN_PASSWORD=ADMIN_PW, SKIP_RATELIMIT="1"), capture_output=True, text=True, timeout=900)
open(f"{OUT}/4-smoke.txt", "w").write(smoke.stdout + smoke.stderr)
result("API-, Anmelde- und Sicherheitstests auf installiertem System", smoke.returncode == 0, smoke.stdout.strip().splitlines()[-1] if smoke.stdout else smoke.stderr[-300:])



class Client:
    def __init__(self):
        self.jar = http.cookiejar.CookieJar()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))

    def req(self, method, path, body=None):
        data = json.dumps(body).encode() if body is not None else None
        r = urllib.request.Request(BASE + "/api" + path, data=data, method=method)
        if data is not None:
            r.add_header("Content-Type", "application/json")
        for c in self.jar:
            if c.name == "aspectra_csrf":
                r.add_header("X-CSRF-Token", c.value)
        try:
            with self.op.open(r, timeout=300) as resp:
                raw = resp.read()
                return resp.status, json.loads(raw) if raw else None
        except urllib.error.HTTPError as e:
            raw = e.read()
            try:
                return e.code, json.loads(raw)
            except Exception:
                return e.code, raw.decode(errors="replace")


def login():
    c = Client()
    s, b = c.req("POST", "/auth/login", {"username": "admin", "password": ADMIN_PW})
    return c if s == 200 else None


import urllib.error  # noqa: E402

# ---------------------------------------------------------------- 5 docker + system on the real OS
c = login()
result("Anmeldung als Administrator", c is not None)
if c is None:
    stop(p); sys.exit(1)
s, info = c.req("GET", "/system/info")
result("System läuft als installiertes aspectraOS (managed)", s == 200 and info["managed"] and info["hostname"] == "aspectra-test", info)
result("Betriebssystem ist aspectraOS/Debian 13", "aspectraOS" in info.get("os", ""), info.get("os"))
s, d = c.req("GET", "/docker/info")
result("Docker Engine und Compose laufen", s == 200 and d["engine"]["Version"] and d["compose"], d)
s, net = c.req("GET", "/system/network")
result("Netzwerk per DHCP konfiguriert", s == 200 and net["config"]["mode"] == "dhcp" and any(i["addrs"] for i in net["interfaces"]), net)
s, disks = c.req("GET", "/system/disks")
result("Speichergeräte werden erkannt", s == 200 and any(x["name"] == "vda" for x in disks), disks)
s, j = c.req("POST", "/docker/images/pull", {"image": "ghcr.io/project-zot/zot-minimal:latest"})
ok = False
if s == 200:
    end = time.time() + 600 * SLOW // 2
    while time.time() < end:
        s2, b = c.req("GET", f"/jobs/{j['id']}")
        if b["job"]["status"] != "running":
            ok = b["job"]["status"] == "succeeded"
            break
        time.sleep(5)
result("Image-Download über Docker im installierten System", ok, (s, j))
s, imgs = c.req("GET", "/docker/images")
result("Heruntergeladenes Image wird angezeigt", s == 200 and any("zot-minimal" in t for i in imgs for t in i["RepoTags"]), "")
s, upd = c.req("POST", "/updates/check")
result("Update-Prüfung auf echtem System (apt + Docker)", s == 200 and upd["docker"]["installed"] != "" and not upd["system"].get("error"), upd if s != 200 else {k: upd[k] for k in ("docker", "compose", "system")})

def disk_mount(name):
    s, ds = c.req("GET", "/system/disks")
    for d in ds if s == 200 else []:
        if d["name"] == name:
            return [ch.get("mountpoint") for ch in d.get("children") or []], d
    return [], None

s, ds = c.req("GET", "/system/disks")
sysd = [d for d in ds if any((ch.get("mountpoint") == "/") for ch in d.get("children") or [])] if s == 200 else []
_, extra = disk_mount("vdb")
result("Systemlaufwerk gesperrt, zweite Platte formatierbar", bool(sysd) and not sysd[0]["formattable"] and extra and extra["formattable"], ds if s != 200 else [(d["name"], d["formattable"], d.get("reason")) for d in ds])
if c.req("POST", "/system/disks/vdb/format", {"confirm": "vda", "name": "daten"})[0] != 400:
    result("Formatieren verlangt den richtigen Laufwerksnamen", False, "")
s, j = c.req("POST", "/system/disks/vdb/format", {"confirm": "vdb", "name": "daten"})
fjob = {"status": f"start {s}: {j}"}
if s == 200:
    for _ in range(int(60 * SLOW)):
        time.sleep(3)
        s2, b = c.req("GET", f"/jobs/{j['id']}")
        if s2 == 200 and b["job"]["status"] not in ("running", "queued"):
            fjob = dict(b["job"], log=b.get("log", "")[-800:])
            break
mps, _ = disk_mount("vdb")
result("Zweite Festplatte formatiert und unter /mnt/aspectra/daten eingehängt", fjob.get("status") == "succeeded" and "/mnt/aspectra/daten" in mps, {"job": fjob, "mounts": mps})

s, j = c.req("POST", "/updates/system", {"confirm": True})
sysjob = {"status": f"start {s}: {j}"}
if s == 200:
    for _ in range(int(240 * SLOW)):
        time.sleep(5)
        s2, b = c.req("GET", f"/jobs/{j['id']}")
        if s2 == 200 and b["job"]["status"] not in ("running", "queued"):
            sysjob = dict(b["job"], log=b.get("log", "")[-600:])
            break
result("Systemupdate über die Oberfläche (apt außerhalb der Daemon-Sandbox)", sysjob.get("status") == "succeeded", sysjob)
s, logs = c.req("GET", "/system/logs?unit=aspectrad&lines=50")
result("Systemlogs abrufbar (journald)", s == 200 and "aspectrad" in logs["log"], str(logs)[:200])


# ---------------------------------------------------------------- 5b features of 0.11 on the real OS
def wait_job(jid, minutes):
    for _ in range(int(minutes * 60 * SLOW / 5)):
        time.sleep(5)
        s2, b = c.req("GET", f"/jobs/{jid}")
        if s2 == 200 and b["job"]["status"] not in ("running", "queued"):
            return dict(b["job"], log=(b.get("log") or "")[-800:])
    return {"status": "timeout"}


def install(pkgset):
    s, j = c.req("POST", f"/system/packages/{pkgset}")
    return wait_job(j["id"], 30) if s == 200 else {"status": f"start {s}: {j}"}


def ws_first_frame(path):
    """opens a websocket with the session cookie, returns the first binary payload"""
    cookie = "; ".join(f"{k.name}={k.value}" for k in c.jar)
    sk = socket.create_connection(("127.0.0.1", 18080), timeout=60)
    key = __import__("base64").b64encode(os.urandom(16)).decode()
    sk.sendall((f"GET {path} HTTP/1.1\r\nHost: 127.0.0.1:18080\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"
                f"Sec-WebSocket-Key: {key}\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Protocol: binary\r\nCookie: {cookie}\r\n\r\n").encode())
    buf = b""
    while b"\r\n\r\n" not in buf:
        d = sk.recv(4096)
        if not d:
            break
        buf += d
    head, _, rest = buf.partition(b"\r\n\r\n")
    if b" 101 " not in head.split(b"\r\n")[0]:
        sk.close()
        return head.split(b"\r\n")[0].decode(errors="replace")
    while len(rest) < 2 + 12:
        d = sk.recv(4096)
        if not d:
            break
        rest += d
    sk.close()
    n = rest[1] & 0x7F
    return rest[2:2 + min(n, 12)]


# shares (Samba + NFS from the image)
fp = "/mnt/aspectra/daten"
s, sh = c.req("PUT", "/shares", [{"name": "daten", "path": fp, "smb": True, "nfs": True, "nfsClients": "10.0.2.0/24"}])
st = sh.get("status", {}) if isinstance(sh, dict) else {}
result("Netzwerkfreigabe (SMB + NFS) eingerichtet, Dienste laufen", s == 200 and st.get("smb") and st.get("nfs"), (s, sh))
s, ups = c.req("GET", "/ups")
result("USV-Software (NUT) ist installiert", s == 200 and ups.get("installed"), (s, ups))
for pkgset in ("shares", "ups"):
    job = install(pkgset)
    result(f"Paketsatz „{pkgset}“ lässt sich (nach-)installieren", job.get("status") == "succeeded", job)
s, sh = c.req("GET", "/shares")
result("Freigaben laufen nach dem Nachinstallieren von Paketen weiter", s == 200 and sh["status"].get("smb") and sh["status"].get("nfs"), (s, sh))

# virtual machines
job = install("vm")
result("QEMU für VMs über die Oberfläche installiert", job.get("status") == "succeeded", job)
s, vi = c.req("GET", "/vms")
result("VM-Verwaltung meldet QEMU als verfügbar", s == 200 and vi.get("available"), (s, vi))
vm_ids = {}
for name, fw, auto in (("qemu-test", "bios", False), ("autostart", "uefi", True)):
    s, j = c.req("POST", "/vms", {"name": name, "os": "other", "cpus": 1, "memoryMB": 256, "diskGB": 1, "firmware": fw, "net": "nat", "autostart": auto})
    job = wait_job(j["id"], 5) if s == 200 else {"status": f"start {s}: {j}"}
    s, vi = c.req("GET", "/vms")
    vm_ids[name] = next((v["id"] for v in vi.get("vms", []) if v["name"] == name), None) if s == 200 else None
    result(f"VM „{name}“ ({fw}) angelegt", job.get("status") == "succeeded" and vm_ids[name], job)


def vm_state(vid):
    s, vi = c.req("GET", "/vms")
    return next((v["state"] for v in vi.get("vms", []) if v["id"] == vid), None) if s == 200 else None


vid = vm_ids.get("qemu-test")
if vid:
    s, b = c.req("POST", f"/vms/{vid}/start")
    for _ in range(20):
        if vm_state(vid) == "running":
            break
        time.sleep(3)
    time.sleep(5)
    result("VM startet (systemd-Unit läuft)", s == 200 and vm_state(vid) == "running", (s, b, vm_state(vid)))
    banner = ws_first_frame(f"/api/vms/{vid}/console")
    result("VM-Konsole liefert den VNC-Bildschirm über WebSocket", isinstance(banner, bytes) and banner.startswith(b"RFB 003."), banner)
    s, b = c.req("POST", f"/vms/{vid}/reset")
    result("VM-Neustart über QMP", s == 200, (s, b))
    s, b = c.req("POST", f"/vms/{vid}/stop")
    time.sleep(3)
    result("VM ausschalten", s == 200 and vm_state(vid) == "stopped", (s, b, vm_state(vid)))
    if c.req("DELETE", f"/vms/{vid}", {"confirm": "falsch"})[0] != 400:
        result("Löschen einer VM verlangt ihren Namen", False, "")
    s, b = c.req("DELETE", f"/vms/{vid}", {"confirm": "qemu-test"})
    result("VM gelöscht", s == 200 and vm_state(vid) is None, (s, b))
aid = vm_ids.get("autostart")
for _ in range(20):
    if aid and vm_state(aid) == "running":
        break
    time.sleep(3)
result("VM mit Autostart läuft nach dem Anlegen (UEFI)", aid and vm_state(aid) == "running", vm_state(aid) if aid else "nicht angelegt")

# VM backup with restic (the VM keeps running), snapshots, restore of a deleted VM
def vm_info(vid):
    s, vi = c.req("GET", "/vms")
    return next((v for v in vi.get("vms", []) if v["id"] == vid), None) if s == 200 else None


if aid:
    s, b = c.req("PUT", "/backup", {"target": {"type": "local", "path": "/mnt/aspectra/daten/restic"}, "keep": {"daily": 7}, "keySaved": True})
    result("Sicherung auf die zweite Platte eingerichtet", s == 200, (s, b))
    s, j = c.req("POST", "/backup/run")
    job = wait_job(j["id"], 20) if s == 200 else {"status": f"start {s}: {j}"}
    s2, bst = c.req("GET", "/backup")
    v = vm_info(aid) or {}
    result("Sicherung mit laufender VM (VM läuft weiter, Festplatte zurückgeführt)",
           job.get("status") == "succeeded" and not bst["state"].get("warning") and v.get("state") == "running" and not v.get("backup"),
           {"job": job, "state": bst.get("state"), "vm": v.get("state")})
    s, sn = c.req("GET", "/backup/snapshots")
    snap = (sn.get("snapshots") or [{}])[0] if s == 200 else {}
    result("Snapshot der Sicherung enthält die VM", any(x["id"] == aid and x["name"] == "autostart" for x in snap.get("vms") or []), (s, snap))
    c.req("POST", f"/vms/{aid}/stop")
    time.sleep(3)
    ok1 = c.req("POST", f"/vms/{aid}/snapshots", {"action": "create", "name": "vor Test"})[0] == 200
    ok2 = any(x["name"] == "vor Test" for x in (vm_info(aid) or {}).get("snapshots") or [])
    ok3 = c.req("POST", f"/vms/{aid}/snapshots", {"action": "apply", "name": "vor Test"})[0] == 200
    ok4 = c.req("POST", f"/vms/{aid}/snapshots", {"action": "delete", "name": "vor Test"})[0] == 200
    result("VM-Snapshot anlegen, zurückkehren, löschen (qemu-img)", ok1 and ok2 and ok3 and ok4, (ok1, ok2, ok3, ok4, vm_info(aid)))
    s, b = c.req("DELETE", f"/vms/{aid}", {"confirm": "autostart"})
    gone = vm_info(aid) is None
    s, j = c.req("POST", "/backup/restore", {"snapshot": snap.get("id", ""), "vm": aid})
    job = wait_job(j["id"], 20) if s == 200 else {"status": f"start {s}: {j}"}
    v = vm_info(aid) or {}
    result("Gelöschte VM aus der Sicherung wiederhergestellt", gone and job.get("status") == "succeeded" and v.get("name") == "autostart", {"gone": gone, "job": job, "vm": v})
    s, b = c.req("POST", f"/vms/{aid}/start")
    for _ in range(20):
        if vm_state(aid) == "running":
            break
        time.sleep(3)
    result("Wiederhergestellte VM startet", vm_state(aid) == "running", (s, b, vm_state(aid)))

# parcels, floor plan, timer
s, pa = c.req("POST", "/parcels", {"code": "00340434161234567890", "name": "QEMU-Paket"})
result("Paket zur Verfolgung hinzugefügt", s == 200 and pa.get("id"), (s, pa))
plan = {"levels": ["Erdgeschoss"], "wallHeight": 2.5,
        "rooms": [{"id": "r1", "name": "Wohnzimmer", "level": 0, "x": 0, "z": 0, "w": 5, "d": 4, "floor": "wood"}],
        "items": [{"id": "i1", "kind": "sofa", "level": 0, "x": 1, "z": 1, "rot": 90, "w": 2.2, "d": 0.9, "h": 0.8}], "devices": []}
s, fpl = c.req("PUT", "/home/floorplan", plan)
result("3D-Grundriss gespeichert", s == 200 and len(fpl.get("items", [])) == 1, (s, fpl))
s, t = c.req("POST", "/clock/timers", {"label": "QEMU", "seconds": 2})
time.sleep(8)
s2, cl = c.req("GET", "/clock")
result("Timer läuft ab und klingelt", s == 200 and any(x["id"] == t["id"] and x["ringing"] for x in cl.get("timers", [])), (s, t, s2, cl))

# push: subscription with a valid P-256 key (the curve's base point); sending is covered by unit tests.
# Last and scope "home": the fake FCM endpoint answers 404 to any push, and such devices are dropped.
G = bytes.fromhex("046b17d1f2e12c4247f8bce6e563a440f277037d812deb33a0f4a13945d898c2964fe342e2fe1a7f9b8ee7eb4a7c0f9e162bce33576b315ececbb6406837bf51f5")
b64u = lambda b: __import__("base64").urlsafe_b64encode(b).decode().rstrip("=")
s, pi = c.req("GET", "/push")
push_key = pi.get("key") if s == 200 else None
result("Push: VAPID-Schlüssel wird erzeugt", bool(push_key), (s, pi))
s, dev = c.req("POST", "/push", {"endpoint": "https://fcm.googleapis.com/fcm/send/qemu-test", "keys": {"p256dh": b64u(G), "auth": b64u(os.urandom(16))}, "name": "QEMU-Handy", "scope": "home"})
result("Push: Gerät wird angemeldet", s == 200 and dev.get("id"), (s, dev))
s, bad_dev = c.req("POST", "/push", {"endpoint": "https://evil.example.com/x", "keys": {"p256dh": b64u(G), "auth": b64u(os.urandom(16))}})
result("Push: unbekannter Push-Dienst wird abgelehnt", s == 400, (s, bad_dev))


# ---------------------------------------------------------------- 6 reboot + persistence
s, _ = c.req("POST", "/system/power", {"action": "reboot", "confirm": "reboot"})
result("Neustart über Weboberfläche ausgelöst", s == 200, s)
time.sleep(20)
# -no-reboot makes QEMU exit on guest reboot → start again from the same disk
try:
    p.wait(300 * SLOW // 2)
except subprocess.TimeoutExpired:
    stop(p)
p = boot_disk("6-reboot-uefi", uefi=True)
up = wait_http(600 * SLOW // 2)
result("System kommt nach Neustart zurück", up)
c = login() if up else None
result("Benutzer und Passwort nach Neustart vorhanden (persistent)", c is not None)
if c:
    s, users = c.req("GET", "/users")
    result("Weitere Benutzer persistent", s == 200 and any(u["username"] == "family" for u in users), users)
    s, imgs = c.req("GET", "/docker/images")
    result("Docker-Daten persistent", s == 200 and any("zot-minimal" in t for i in imgs for t in i["RepoTags"]), "")
    mps, _ = disk_mount("vdb")
    result("Formatierte Festplatte nach Neustart wieder eingehängt", "/mnt/aspectra/daten" in mps, mps)
    s, sh = c.req("GET", "/shares")
    result("Freigaben laufen nach Neustart", s == 200 and sh["status"].get("smb") and sh["status"].get("nfs"), (s, sh))
    if aid:
        for _ in range(30):
            if vm_state(aid) == "running":
                break
            time.sleep(3)
        result("VM mit Autostart läuft nach Neustart", vm_state(aid) == "running", vm_state(aid))
    s, pi = c.req("GET", "/push")
    result("Push: Schlüssel und Gerät nach Neustart erhalten", s == 200 and pi.get("key") == push_key and any(d["name"] == "QEMU-Handy" for d in pi.get("devices", [])), (s, pi))
    s, pl = c.req("GET", "/parcels")
    result("Pakete nach Neustart erhalten", s == 200 and "00340434161234567890" in json.dumps(pl), (s, str(pl)[:300]))
    s, fpl = c.req("GET", "/home/floorplan")
    result("Grundriss nach Neustart erhalten", s == 200 and fpl.get("rooms", [{}])[0].get("name") == "Wohnzimmer", (s, fpl))
    s, a = c.req("GET", "/system/audit")
    result("Audit-Log persistent", s == 200 and any(e["action"] == "system.power" for e in a), "")

# ---------------------------------------------------------------- 6b aspectraOS self-update
FX = "/out/fx"
if c and os.path.exists(f"{FX}/versions"):
    n1, n2, n3 = open(f"{FX}/versions").read().split()
    gh = subprocess.Popen([sys.executable, "/tests/qemu/fake_github.py", FX, "8099"])
    for _ in range(50):  # wait until the fake GitHub accepts connections
        try:
            socket.create_connection(("127.0.0.1", 8099), timeout=1).close()
            break
        except OSError:
            time.sleep(0.2)

    def publish(v):
        open(f"{FX}/visible", "w").write(v)

    def health():
        try:
            with urllib.request.urlopen(BASE + "/api/health", timeout=5) as r:
                return json.loads(r.read()).get("version")
        except Exception:
            return None

    def self_update(expect_version):
        """start the update, wait for the job to end; returns (job, running version)"""
        global c
        s, j = c.req("POST", "/updates/aspectra", {"confirm": True})
        if s != 200:
            return {"status": f"start {s}: {j}"}, health()
        end = time.time() + 900 * SLOW // 2
        last = None
        while time.time() < end:
            time.sleep(8)
            try:
                c2 = login()
                if c2:
                    c = c2
                    s2, b = c.req("GET", f"/jobs/{j['id']}")
                    if s2 == 200:
                        last = b["job"]
                        if last["status"] not in ("running", "interrupted"):
                            return last, health()
            except Exception:
                pass
        return last or {"status": "timeout"}, health()

    before = health()
    publish(n1)
    s, st = c.req("PUT", "/updates/aspectra/config", {"repo": "test/aspectraos", "channel": "stable", "apiBase": "http://10.0.2.2:8099"})
    result("aspectraOS-Update wird im Repository gefunden", s == 200 and st.get("update") and st["release"]["version"] == n1 and st.get("canInstall"), st)
    job, v = self_update(n1)
    result(f"aspectraOS-Update {before} → {n1} mit einem Klick (Signatur, Tausch, Neustart)", job.get("status") == "succeeded" and v == n1, {"job": job.get("status"), "error": job.get("error"), "running": v})
    s, ap = c.req("GET", "/apps")
    result("Nach dem Update: Anmeldung, Daten und App-Katalog intakt", s == 200 and len(ap["apps"]) >= 7, s)

    publish(n2)
    c.req("GET", "/updates/aspectra?check=1")
    job, v = self_update(n2)
    result("Defektes Update wird automatisch zurückgerollt", job.get("status") == "rolled_back" and v == n1, {"job": job.get("status"), "error": job.get("error"), "running": v})

    publish(n3)
    c.req("GET", "/updates/aspectra?check=1")
    job, v = self_update(n3)
    result("Update mit falscher Signatur wird abgelehnt, System unverändert", job.get("status") == "failed" and "Signatur" in (job.get("error") or "") and v == n1, {"job": job.get("status"), "error": job.get("error"), "running": v})
    gh.terminate()
else:
    log("  (self-update fixtures missing – phase skipped)")
stop(p)

# ---------------------------------------------------------------- 7 legacy BIOS boot from disk
p = boot_disk("7-bios-disk", uefi=False)
result("Start von Festplatte per Legacy-BIOS", wait_http(600 * SLOW // 2))
stop(p)

passed = sum(1 for _, o, _ in report if o)
log(f"\n{passed}/{len(report)} Prüfungen bestanden")
sys.exit(0 if passed == len(report) else 1)
