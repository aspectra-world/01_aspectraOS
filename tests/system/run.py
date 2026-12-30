#!/usr/bin/env python3
"""System tests with the real programs: aspectrad under systemd in a container.

  backup  a NAS (SMB and NFS), restic, a real aspectra-agent on the local Docker
          engine, restoring, rollback, a "new server" that takes a backup over
  vm      real QEMU (emulated, no KVM needed) with a tiny guest system: start,
          snapshots while running, clean shutdown, crash restart, TPM, clone
  move    two servers: a running VM moves from one to the other
  host    a Docker host of its own (older Debian, own Docker, aspectra-agent):
          system updates while Docker restarts, reboot, live terminal, stack control

Build first:
  docker build -t aspectra-test-system tests/system
  docker build -t aspectra-test-nas -f tests/system/nas.Dockerfile tests/system
  docker build -t aspectra-test-host -f tests/system/host.Dockerfile tests/system   (host only)
  docker build -f agent/Dockerfile --build-arg VERSION=9.9.9 -t aspectra-agent:test backend
  backend/bin/aspectrad-systest: go build ./cmd/aspectrad for the local architecture
Usage: python3 tests/system/run.py backup|vm|move|host [--keep]
Only containers, volumes and the network named aos-st-* are touched.
"""
import http.cookiejar, json, os, subprocess, sys, time, urllib.error, urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
PART = sys.argv[1]
KEEP = "--keep" in sys.argv
P = f"aos-st-{PART}"
NET = P + "-net"
results, T0 = [], time.time()


def check(name, ok, info=""):
    results.append(bool(ok))
    print(f"{time.time() - T0:5.0f}s " + ("PASS " if ok else "FAIL ") + name + ("" if ok or info == "" else f"  → {str(info)[:900]}"), flush=True)
    return bool(ok)


def sh(*a, rc=True, inp=None):
    r = subprocess.run(a, capture_output=True, text=True, input=inp)
    if rc and r.returncode:
        raise SystemExit(f"{' '.join(a)}: {r.stderr or r.stdout}")
    return r.stdout.strip()


def cleanup():
    names = [n for n in sh("docker", "ps", "-a", "--format", "{{.Names}}").split() if n.startswith(P + "-")]
    if names:
        sh("docker", "rm", "-f", "-v", *names, rc=False)
    for v in sh("docker", "volume", "ls", "-q").split():
        if v.startswith(P + "-"):
            sh("docker", "volume", "rm", v, rc=False)
    sh("docker", "network", "rm", NET, rc=False)


class Server:
    """one aspectraOS: container with systemd, aspectrad and its own data"""

    def __init__(self, name, port):
        self.name, self.base = f"{P}-{name}", f"http://127.0.0.1:{port}"
        self.jar = http.cookiejar.CookieJar()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))
        sh("docker", "run", "-d", "--name", self.name, "--hostname", name, "--network", NET, "--privileged", "--cgroupns", "private",
           "--tmpfs", "/run", "--tmpfs", "/run/lock", "--tmpfs", "/tmp", "-v", self.name + "-data:/var/lib/aspectra",
           "-p", f"127.0.0.1:{port}:80", "aspectra-test-system")
        self.sh("mkdir -p /opt/aspectra/bin /opt/aspectra/catalog; touch /etc/aspectra-release")
        sh("docker", "cp", os.path.join(ROOT, "backend/bin/aspectrad-systest"), self.name + ":/opt/aspectra/bin/aspectrad")
        sh("docker", "cp", os.path.join(ROOT, "catalog") + "/.", self.name + ":/opt/aspectra/catalog")
        sh("docker", "cp", os.path.join(ROOT, "os/overlay/etc/systemd/system/aspectrad.service"), self.name + ":/etc/systemd/system/aspectrad.service")
        self.sh("mount --make-rshared /; mkdir -p /etc/systemd/system/aspectrad.service.d; printf '[Service]\\nEnvironment=ASPECTRA_MANAGED=1\\n' > /etc/systemd/system/aspectrad.service.d/t.conf;"
                "for i in $(seq 50); do systemctl daemon-reload 2>/dev/null && break; sleep .2; done; systemctl start --no-block aspectrad")
        self.up()

    def sh(self, cmd, rc=False):
        return sh("docker", "exec", self.name, "sh", "-c", cmd, rc=rc)

    def up(self, old=""):
        for _ in range(150):
            try:
                if (not old or self.sh("systemctl show -p InvocationID --value aspectrad") != old) and self.api("GET", "/setup")[0] == 200:
                    return True
            except OSError:
                pass
            time.sleep(.2)
        print(self.sh("systemctl status aspectrad; journalctl -u aspectrad -n 40 --no-pager"))
        raise SystemExit(self.name + " does not answer")

    def inv(self):
        return self.sh("systemctl show -p InvocationID --value aspectrad")

    def api(self, method, path, body=None):
        r = urllib.request.Request(self.base + "/api" + path, data=json.dumps(body).encode() if body is not None else None, method=method)
        r.add_header("Content-Type", "application/json")
        for c in self.jar:
            if c.name == "aspectra_csrf":
                r.add_header("X-CSRF-Token", c.value)
        try:
            with self.op.open(r, timeout=90) as resp:
                raw = resp.read()
                return resp.status, json.loads(raw) if raw else None
        except urllib.error.HTTPError as e:
            raw = e.read().decode(errors="replace")
            try:
                return e.code, json.loads(raw)
            except ValueError:
                return e.code, raw

    def job(self, method, path, body=None, limit=120):
        """starts a job and waits for it → (ok, log)"""
        s, j = self.api(method, path, body)
        if s != 200:
            return False, j
        for _ in range(limit * 4):
            try:
                s, d = self.api("GET", f"/jobs/{j['id']}")
            except OSError:
                time.sleep(.3); continue
            if s == 200 and d["job"]["status"] not in ("running", "queued"):
                return d["job"]["status"] == "succeeded", d["job"].get("error", "") + "\n" + d.get("log", "")
            time.sleep(.25)
        return False, "timeout"


def login(srv, name, pw):
    return srv.api("POST", "/auth/login", {"username": name, "password": pw})[0] == 200


PW = "Test-" + os.urandom(8).hex()


def backup():
    sh("docker", "run", "-d", "--name", P + "-nas", "--hostname", "nas", "--network", NET, "--network-alias", "nas", "--privileged", "-v", P + "-nasdata:/srv/nas", "aspectra-test-nas")
    agent = P + "-agent"
    sh("docker", "run", "-d", "--name", agent, "--network", NET, "--network-alias", "dockerhost", "-v", "/var/run/docker.sock:/var/run/docker.sock",
       "-v", agent + "-data:/data", "aspectra-agent:test")
    a = Server("eins", 18181)
    s, b = a.api("POST", "/setup", {"username": "anna", "displayName": "Anna", "password": PW})
    check("aspectraOS eingerichtet", s == 200, b)
    s, d = a.api("GET", "/backup")
    check("Backup-Seite: NAS-Programme erkannt", s == 200 and d["installed"] and d["managed"] and d["nasReady"], d)

    smb = {"type": "smb", "host": "nas", "share": "backup", "path": "server eins", "user": "anna", "secret": "geheim, mit = Sonderzeichen"}
    s, b = a.api("POST", "/backup/shares", smb)
    check("SMB-Freigaben suchen", s == 200 and {"backup", "filme"} <= set(b["shares"]), b)
    s, b = a.api("POST", "/backup/test", smb)
    check("SMB: Verbindung testen", s == 200 and b["free"] > 0 and not b["existing"], b)
    s, b = a.api("POST", "/backup/test", {**smb, "secret": "falsch"})
    check("SMB: falsches Passwort verständlich gemeldet", s == 400 and "nmeld" in str(b), b)
    s, b = a.api("POST", "/backup/test", {**smb, "share": "gibtsnicht"})
    check("SMB: falsche Freigabe verständlich gemeldet", s == 400 and "reigabe" in str(b), b)
    nfs = {"type": "nfs", "host": "nas", "share": "/srv/nas/nfs", "path": "server"}
    s, b = a.api("POST", "/backup/shares", nfs)
    check("NFS-Freigaben suchen", s == 200 and b["shares"] == ["/srv/nas/nfs"], b)
    s, b = a.api("POST", "/backup/test", nfs)
    check("NFS: Verbindung testen", s == 200 and b["free"] > 0, b)
    check("Nach dem Test ist nichts mehr eingebunden", a.sh("grep -c aspectra-backup /proc/mounts") == "0" and a.sh("ls /run/aspectra* 2>/dev/null | grep -c cred") in ("", "0"))

    # a Docker host with a database-like container (volume) and one without data
    db = P + "-db"
    vol = P + "-dbvol"
    sh("docker", "run", "-d", "--name", db, "--label", "test=1", "-e", "MODE=x", "--restart", "unless-stopped", "-v", vol + ":/var/lib/db", "alpine:3",
       "sh", "-c", "trap 'exit 0' TERM; mkdir -p /var/lib/db/sub; [ -f /var/lib/db/rows ] || { echo gut > /var/lib/db/rows; ln -s rows /var/lib/db/link; head -c 30000000 /dev/urandom > /var/lib/db/sub/blob; chown 999:998 /var/lib/db/rows; chmod 640 /var/lib/db/rows; }; while :; do sleep 1; done")
    key = sh("docker", "exec", agent, "aspectra-agent", "key")
    s, h = a.api("POST", "/docker/hosts", {"name": "Keller", "url": "dockerhost:7443", "key": key})
    if not check("Docker-Host per Agent eingebunden", s == 200, h):
        return
    s, b = a.api("GET", f"/backup/hosts/{h['id']}")
    mine = next((c for c in b.get("containers", []) if c["name"] == db), None) if s == 200 else None
    check("Container des Hosts mit Volume gelistet", mine and mine["mounts"][0]["path"] == "/var/lib/db" and not mine["mounts"][0].get("reason"), mine or b)
    blob = sh("docker", "exec", db, "sha256sum", "/var/lib/db/sub/blob").split()[0]

    cfg = {**d["config"], "target": smb, "hosts": [{"id": h["id"], "containers": [db], "skip": [], "stop": True}],
           "schedule": {"enabled": True, "at": "03:00", "days": []}, "keySaved": True}
    s, b = a.api("PUT", "/backup", cfg)
    check("Ziel, Zeitplan und Auswahl gespeichert, Passwort nicht lesbar", s == 200 and "Sonderzeichen" not in json.dumps(b), b)
    ok, log = a.job("POST", "/backup/run")
    s, st = a.api("GET", "/backup")
    check("Sicherung auf das SMB-NAS", ok and not st["state"]["lastError"] and not st["state"]["warning"], (st["state"], log))
    files = sh("docker", "exec", P + "-nas", "ls", "/srv/nas/smb/server eins", rc=False)
    check("Repository liegt auf dem NAS", "snapshots" in files and "config" in files, files)
    check("Container läuft nach der Sicherung wieder", sh("docker", "inspect", "-f", "{{.State.Running}}", db) == "true")
    ok, log = a.job("POST", "/backup/check")
    check("Probe-Wiederherstellung bestanden", ok, log)

    def snaps(srv):
        s, b = srv.api("GET", "/backup/snapshots")
        return b["snapshots"] if s == 200 else []
    ss = snaps(a)
    main = next((x for x in ss if x["system"]), None)
    ctr = next((x for x in ss if x["container"] == db), None)
    if not check("Eine Sicherung, zwei Teile (Server und Container)", main and ctr and main["run"] == ctr["run"], ss):
        return

    # container ruined → restored in place
    sh("docker", "exec", db, "sh", "-c", "echo kaputt > /var/lib/db/rows; rm -r /var/lib/db/sub; echo neu > /var/lib/db/neu")
    ok, log = a.job("POST", "/backup/restore", {"snapshot": ctr["id"], "host": h["id"], "container": db})
    out = sh("docker", "exec", db, "sh", "-c", "cat /var/lib/db/link; stat -c '%u:%g %a' /var/lib/db/rows; sha256sum /var/lib/db/sub/blob; ls -A /var/lib/db", rc=False)
    check("Container zurückgespielt: Inhalt, Rechte, Links", ok and out.startswith("gut\n999:998 640\n" + blob) and "neu" not in out, (out, log))
    safety = next((x for x in snaps(a) if x["safety"] and x["container"] == db), None)
    check("Stand vor der Wiederherstellung ist selbst gesichert", safety)
    ok, log = a.job("POST", "/backup/restore", {"snapshot": safety["id"], "host": h["id"], "container": db}) if safety else (False, "")
    check("Wiederherstellung wieder rückgängig gemacht", ok and sh("docker", "exec", db, "cat", "/var/lib/db/rows", rc=False) == "kaputt", log)
    # container and volume deleted → created again
    sh("docker", "rm", "-f", db); sh("docker", "volume", "rm", vol)
    ok, log = a.job("POST", "/backup/restore", {"snapshot": ctr["id"], "host": h["id"], "container": db})
    out = sh("docker", "exec", db, "sh", "-c", "cat /var/lib/db/rows; echo $MODE", rc=False)
    pol = sh("docker", "inspect", "-f", "{{.HostConfig.RestartPolicy.Name}} {{.State.Running}} {{index .Config.Labels \"test\"}}", db, rc=False)
    check("Gelöschter Container samt Volume wieder da", ok and out == "gut\nx" and pol == "unless-stopped true 1", (out, pol, log))
    check("Keine Hilfscontainer übrig", not [n for n in sh("docker", "ps", "-a", "--format", "{{.Names}} {{.Image}}").splitlines() if "aspectra-agent:test" in n and agent not in n])

    # aspectraOS: rollback from the local restore point
    s, p = a.api("POST", "/backup/points")
    check("Stand gemerkt", s == 200, p)
    s, b = a.api("DELETE", f"/docker/hosts/{h['id']}", {"confirm": "Keller"})  # the mistake
    check("Docker-Host entfernt", s == 200 and a.api("GET", "/docker/hosts")[1] == [], b)
    s, d = a.api("GET", "/backup")
    pt = next(x for x in d["points"] if x["reason"] == "manual")
    inv = a.inv()
    s, b = a.api("POST", f"/backup/points/{pt['id']}/rollback")
    check("Rollback gestartet", s == 200, b)
    a.up(inv)
    s, hosts = a.api("GET", "/docker/hosts")
    check("Rollback: Docker-Host wieder da, noch angemeldet", s == 200 and [x["name"] for x in hosts] == ["Keller"], hosts)
    ok, log = a.job("POST", "/backup/run")
    check("Nach dem Rollback läuft die Sicherung weiter", ok, log)

    # NFS as a second target
    a.api("PUT", "/backup", {**cfg, "target": nfs})
    ok, log = a.job("POST", "/backup/run")
    s, st = a.api("GET", "/backup")
    check("Sicherung auf das NFS-NAS", ok and not st["state"]["warning"], (st["state"], log))
    # NAS switched off → clear error, nothing hangs
    s, k = a.api("POST", "/backup/key")
    a.api("PUT", "/backup", {**cfg, "target": {**smb, "secret": smb["secret"]}})
    sh("docker", "stop", "-t", "1", P + "-nas")
    t = time.time()
    ok, log = a.job("POST", "/backup/run")
    s, st = a.api("GET", "/backup")
    check(f"NAS aus: klare Meldung nach {time.time() - t:.0f}s", not ok and "NAS" in st["state"]["lastError"] and time.time() - t < 60, (st["state"]["lastError"], log))
    sh("docker", "start", P + "-nas"); time.sleep(2)

    # a new server takes the backup over with the key
    n = Server("zwei", 18182)
    n.api("POST", "/setup", {"username": "neu", "displayName": "Neu", "password": PW + "2"})
    s, b = n.api("POST", "/backup/test", smb)
    check("Neuer Server erkennt die fremde Sicherung", s == 200 and b["existing"] and not b["readable"], b)
    s, d2 = n.api("GET", "/backup")
    n.api("PUT", "/backup", {**d2["config"], "target": smb})
    s, b = n.api("POST", "/backup/connect", {"key": "falscher-schluessel"})
    check("Falscher Schlüssel abgelehnt", s == 400, b)
    s, b = n.api("POST", "/backup/connect", {"key": k["key"]})
    check("Mit dem Schlüssel verbunden", s == 200, b)
    m = next((x for x in snaps(n) if x["system"] and not x["safety"]), None)
    inv = n.inv()
    s, b = n.api("POST", "/backup/restore", {"snapshot": m["id"], "all": True}) if m else (0, "no snapshot")
    check("„Alles wiederherstellen“ gestartet", s == 200, b)
    if s == 200:
        n.up(inv)
        n.jar.clear()
        ok = login(n, "anna", PW)
        s, hosts = n.api("GET", "/docker/hosts")
        s, d = n.api("GET", "/backup")
        check("Neuer Server: Benutzer, Docker-Hosts und Backup-Ziel übernommen", ok and [x["name"] for x in hosts] == ["Keller"] and d["config"]["target"]["host"] == "nas", (ok, hosts, d))
    check("Kein Passwort und kein Schlüssel im Log", not any(x in a.sh("journalctl -u aspectrad --no-pager") for x in ("Sonderzeichen", k["key"])))


def host():
    import threading
    deb = P + "-debian"
    sh("docker", "run", "-d", "--name", deb, "--hostname", "keller", "--network", NET, "--network-alias", "keller", "--privileged", "--cgroupns", "private",
       "--restart", "always", "--tmpfs", "/run", "--tmpfs", "/run/lock", "-v", deb + "-docker:/var/lib/docker", "aspectra-test-host")

    def on(cmd, rc=False):
        return sh("docker", "exec", deb, "sh", "-c", cmd, rc=rc)

    def until(f, secs):
        end = time.time() + secs
        while time.time() < end:
            x = f()
            if x:
                return x
            time.sleep(.5)
        return f()
    a = Server("eins", 18184)
    a.api("POST", "/setup", {"username": "anna", "displayName": "Anna", "password": PW})
    if not check("Docker auf dem Debian-Host läuft", until(lambda: "ok" in on("docker info >/dev/null 2>&1 && echo ok"), 40), on("systemctl status docker --no-pager | tail -20")):
        return
    p1 = subprocess.Popen(["docker", "save", "aspectra-agent:test", "alpine:3"], stdout=subprocess.PIPE)
    subprocess.run(["docker", "exec", "-i", deb, "docker", "load", "-q"], stdin=p1.stdout, check=True, stdout=subprocess.DEVNULL)

    def agent(extra=""):
        on("docker rm -f aspectra-agent 2>/dev/null; docker run -d --name aspectra-agent --restart unless-stopped -p 7443:7443 " + extra +
           " -v /var/run/docker.sock:/var/run/docker.sock -v aspectra-agent:/data aspectra-agent:test", rc=True)
        time.sleep(1)
    agent()
    s, h = a.api("POST", "/docker/hosts", {"name": "Keller", "url": "keller:7443", "key": on("docker exec aspectra-agent aspectra-agent key")})
    if not check("Docker-Host eingebunden", s == 200, h):
        return
    hid = h["id"]

    def state(fresh=False):
        s, r = a.api("POST" if fresh else "GET", "/updates/check" if fresh else "/updates")
        return next((x for x in r["hosts"] if x["id"] == hid), {}) if s == 200 else {"error": r}
    x = state(True)
    check("Ohne Erlaubnis auf dem Host: aus", x.get("systemState") == "off", x)
    ok, log = a.job("POST", f"/updates/hosts/{hid}/system")
    check("… und ein Update wird abgelehnt", not ok and "nicht freigegeben" in str(log), log)
    s, b = a.api("POST", f"/updates/hosts/{hid}/reboot")
    check("… ein Neustart auch", s == 502 and "nicht freigegeben" in str(b), b)

    agent("-e AGENT_ALLOW_HOST_UPDATES=1")
    x = state(True)
    sy = x.get("system") or {}
    before = len(sy.get("packages", []))
    check(f"Offene Systemupdates gefunden ({before})", x.get("systemState") == "ok" and before > 5 and "Debian" in sy["os"] and any(p.get("security") for p in sy["packages"]), x)
    check("Kein Neustart nötig gemeldet", sy.get("reboot") is False, sy)

    # live terminal: two containers in one stream, watched through a restart
    for n, dep in (("db", ""), ("web", "db:service_started:false")):
        on(f"docker run -d --name st-{n} --label com.docker.compose.project=st --label com.docker.compose.service={n} --label com.docker.compose.depends_on={dep} alpine:3 "
           f"sh -c \"trap 'echo {n} ende; exit 0' TERM; echo {n} beginnt; while :; do sleep .2; done\"", rc=True)
    s, cs = a.api("GET", f"/docker/containers?host={hid}")
    ids = {c["name"]: c["id"] for c in cs}
    stack = [ids["st-web"], ids["st-db"]]
    seen, stop = [], []

    def listen():
        try:
            with a.op.open(f"{a.base}/api/docker/logs?host={hid}&ids={','.join(stack)}", timeout=60) as r:
                for line in r:
                    if line.startswith(b"data: "):
                        seen.append(json.loads(line[6:]))
                    if stop:
                        return
        except OSError as e:
            seen.append({"stream": "x", "line": str(e), "id": ""})
    threading.Thread(target=listen, daemon=True).start()
    txt = lambda: [e["line"].split(" ", 1)[-1] if e["stream"] in ("stdout", "stderr") else e["stream"] + ":" + e["line"] for e in seen]
    check("Terminal zeigt beide Container", until(lambda: {"db beginnt", "web beginnt"} <= set(txt()), 10), seen)
    s, b = a.api("POST", f"/docker/stack/restart?host={hid}", {"ids": stack})
    check("Stack neu gestartet", s == 200, b)
    check("Terminal zeigt Ende, Neustart und Anfang", until(lambda: txt().count("db beginnt") == 2 and txt().count("web beginnt") == 2 and txt().count("web ende") == 1 and txt().count("state:Container gestartet") == 2, 15), txt())
    s, b = a.api("POST", f"/docker/stack/stop?host={hid}", {"ids": stack})
    check("Stack gestoppt, im Terminal zu sehen", s == 200 and until(lambda: sum("gestoppt" in t for t in txt()) == 2, 10) and on("docker ps -q --filter label=com.docker.compose.project=st") == "", (b, txt()))
    t = on("docker inspect -f '{{.State.FinishedAt}}' st-web st-db").split()
    check("Gestoppt in der richtigen Reihenfolge (web vor db)", t[0] < t[1], t)
    s, b = a.api("POST", f"/docker/stack/start?host={hid}", {"ids": stack})
    check("Stack gestartet", s == 200 and len(on("docker ps -q --filter label=com.docker.compose.project=st").split()) == 2, b)
    stop.append(1)
    for path, body in ((f"/docker/stack/stop?host={hid}", {"ids": [ids["aspectra-agent"]]}), (f"/docker/containers/{ids['aspectra-agent']}/action/stop?host={hid}", None)):
        s, b = a.api("POST", path, body)
        check("Der Agent lässt sich nicht aus der Ferne stoppen", s == 400, b)

    # the upgrade; Docker (and the agent with it) restarts in the middle
    s, j = a.api("POST", f"/updates/hosts/{hid}/system")
    check("Systemupdate gestartet", s == 200, j)
    until(lambda: "Unpacking" in on("cat /var/log/aspectra-host-upgrade.log"), 90)
    s, b = a.api("POST", f"/updates/hosts/{hid}/system")
    check("Zweiter Klick startet kein zweites Update", s != 200 or b["id"] == j["id"], b)
    on("systemctl restart docker")
    end = until(lambda: (lambda d: d if d["job"]["status"] not in ("running", "queued") else None)(a.api("GET", f"/jobs/{j['id']}")[1]), 200)
    log = end.get("log", "") if end else ""
    check("Update läuft trotz Docker-Neustart durch", end and end["job"]["status"] == "succeeded", (end or {}).get("job"))
    check("… mit Hinweis auf Trennung und Rückkehr", "unterbrochen" in log and "Wieder verbunden" in log, log[-1500:])
    want = on("grep -o ':Installed .*' /var/log/aspectra-host-upgrade.log | cut -c2-").splitlines()
    got = [l[9:] for l in log.splitlines() if l[9:].startswith("Installed ")]
    check(f"… Protokoll lückenlos, keine Zeile doppelt ({len(got)} Pakete)", len(want) >= before and want == got, (want, got))
    left = on("apt-get -s --with-new-pkgs upgrade | grep -c '^Inst '")
    check("Danach ist nichts mehr offen", left == "0" and state()["system"]["packages"] == [], (left, state()))
    check("Protokoll auf dem Host nur für root lesbar", on("stat -c %a /var/log/aspectra-host-upgrade.log") == "600")
    check("Keine Hilfscontainer übrig", until(lambda: "aspectra-agent-host" not in on("docker ps -a --format '{{.Names}}'"), 10), on("docker ps -a"))

    # a package source that fails is said, not hidden
    on("cp -r /etc/apt /etc/apt.gut; echo 'deb http://127.0.0.1:9/debian trixie main' > /etc/apt/sources.list.d/kaputt.list")
    x = state(True)
    on("rm /etc/apt/sources.list.d/kaputt.list; touch /run/reboot-required")
    check("Kaputte Paketquelle wird genannt", "127.0.0.1:9" in str((x.get("system") or {}).get("error")), x)
    x = state(True)
    check("Nötiger Neustart wird gemeldet", x["system"]["reboot"], x)
    was = sh("docker", "inspect", "-f", "{{.State.StartedAt}}", deb)
    s, b = a.api("POST", f"/updates/hosts/{hid}/reboot")
    check("Neustart des Hosts ausgelöst", s == 200, b)
    check("Host hat neu gestartet", until(lambda: sh("docker", "inspect", "-f", "{{.State.StartedAt}}", deb) != was, 60))
    check("Agent ist von selbst wieder da", until(lambda: a.api("GET", "/docker/hosts")[1][0]["online"], 60), a.api("GET", "/docker/hosts"))


def vm():
    a = Server("vm", 18183)
    a.api("POST", "/setup", {"username": "anna", "displayName": "Anna", "password": PW})
    a.sh("mkdir -p /var/lib/aspectra/vms/isos; D=$(ls -d /var/lib/aspectra/vms/isos /var/lib/aspectra/isos 2>/dev/null | head -1); cp /guest.iso $D/guest.iso")
    s, info = a.api("GET", "/vms")
    if not any(i["name"] == "guest.iso" for i in info["isos"]):
        r = subprocess.run(["docker", "exec", a.name, "curl", "-s", "http://127.0.0.1/"], capture_output=True)
        check("ISO-Ordner gefunden", False, info); return
    check("QEMU erkannt, TPM möglich", info["available"] and info["tpm"], info)

    def st(i):
        return next((v for v in a.api("GET", "/vms")[1]["vms"] if v["id"] == i), None)

    def count(i):
        out = a.sh(f"qemu-img dd -U -f qcow2 -O raw bs=512 count=2 if=/var/lib/aspectra/vms/{i}/disk.qcow2 of=/tmp/s{i} 2>/dev/null; tr -d '\\0' < /tmp/s{i}; rm -f /tmp/s{i}")
        n = 0
        for l in out.splitlines():
            if l.startswith("COUNT"):
                n = int(l.split()[1])
        return n, "CLEAN" in out

    def until(f, secs):
        end = time.time() + secs
        while time.time() < end:
            x = f()
            if x:
                return x
            time.sleep(.5)
        return f()

    def new(name, **kw):
        body = {"name": name, "os": "linux", "cpus": 1, "memoryMB": 512, "diskGB": 1, "firmware": "bios", "net": "nat", "ports": [], "iso": "guest.iso", "autostart": False, **kw}
        ok, log = a.job("POST", "/vms", body)
        v = next((v for v in a.api("GET", "/vms")[1]["vms"] if v["name"] == name), None)
        if not check(f"VM „{name}“ angelegt", ok and v, log):
            return None
        if v["state"] == "stopped":
            s, b = a.api("POST", f"/vms/{v['id']}/start")
            check(f"VM „{name}“ gestartet", s == 200, b)
        return v["id"]

    i = new("Test")
    tpm = new("Win", os="windows", firmware="uefi", tpm=True, memoryMB=1024)
    if not i or not tpm:
        return
    if not check("Gast-System läuft (zählt)", until(lambda: count(i)[0] > 2, 90), (st(i), a.api("GET", f"/vms/{i}/log")[1])):
        return
    v = st(i)
    check("Auslastung wird angezeigt", until(lambda: st(i)["memory"] > 0 and st(i)["since"] > 0, 10), v)
    v = st(tpm)
    check("Windows-11-VM mit TPM und Secure Boot läuft", v["state"] == "running" and a.sh(f"systemctl is-active aspectra-tpm-{tpm}") == "active", (v, a.api("GET", f"/vms/{tpm}/log")[1]))

    # snapshot of the running machine, memory included
    s, b = a.api("POST", f"/vms/{i}/snapshots", {"action": "create", "name": "Vor Update"})
    c1 = count(i)[0]
    check("Snapshot der laufenden VM", s == 200 and st(i)["state"] == "running" and st(i)["snapshots"][0]["live"], (b, st(i)))
    until(lambda: count(i)[0] > c1 + 8, 40)
    c2 = count(i)[0]
    s, b = a.api("POST", f"/vms/{i}/snapshots", {"action": "apply", "name": "Vor Update"})
    c3 = count(i)[0]
    check(f"Zurück zum Snapshot im Betrieb (Zähler {c1} → {c2} → {c3})", s == 200 and c2 > c1 + 5 and c3 < c2 and st(i)["state"] == "running", b)
    check("VM läuft danach weiter", until(lambda: count(i)[0] > c3 + 1, 20))

    # the daemon restarts (update of aspectraOS): machines keep running
    pid = a.sh(f"systemctl show -p MainPID --value aspectra-vm-{i}")
    inv = a.inv(); a.sh("systemctl restart aspectrad"); a.up(inv)
    check("Neustart von aspectraOS lässt VMs laufen", a.sh(f"systemctl show -p MainPID --value aspectra-vm-{i}") == pid and st(i)["state"] == "running")

    # QEMU crashes → comes back by itself
    a.sh(f"kill -9 {pid}")
    np = until(lambda: (lambda x: x if x not in ("0", pid) else "")(a.sh(f"systemctl show -p MainPID --value aspectra-vm-{i}")), 30)
    check("Abgestürzte VM startet von selbst wieder", np and st(i)["state"] == "running", st(i))
    check("… und das Gast-System läuft", until(lambda: 0 < count(i)[0] < 20 or count(i)[0] > 60, 90))

    # clean shutdown through the unit (as when the server is switched off)
    until(lambda: count(i)[0] > 0, 5); time.sleep(1)
    a.sh(f"systemctl stop aspectra-vm-{i}")
    check("Server fährt herunter: VM wird sauber beendet", count(i)[1], a.api("GET", f"/vms/{i}/log")[1])
    v = st(i)
    check("Danach aus, kein Fehler", v["state"] == "stopped" and not v["problem"], v)
    ok, log = a.job("POST", f"/vms/{i}/clone", {"name": "Kopie"})
    k = next((v for v in a.api("GET", "/vms")[1]["vms"] if v["name"] == "Kopie"), None)
    check("Klon angelegt, eigene MAC", ok and k and k["mac"] != v["mac"], (k, log))

    # backup and restore of a running machine on a local disk
    a.sh("mkdir -p /mnt/platte")
    s, d = a.api("GET", "/backup")
    s, b = a.api("PUT", "/backup", {**d["config"], "target": {"type": "local", "path": "/mnt/platte/backup"}, "vms": [i]})
    a.api("POST", f"/vms/{i}/start"); a.api("POST", f"/vms/{tpm}/stop")
    until(lambda: st(i)["state"] == "running", 10); time.sleep(12)
    ok, log = a.job("POST", "/backup/run", limit=200)
    check("Laufende VM gesichert, läuft weiter", ok and st(i)["state"] == "running" and not a.api("GET", "/backup")[1]["state"]["warning"], (log, st(i)))
    s, b = a.api("GET", "/backup/snapshots")
    sn = next((x for x in b["snapshots"] if x["vms"]), None) if s == 200 else None
    if check("VM steht in der Sicherung", sn, b):
        ok, log = a.job("POST", "/backup/restore", {"snapshot": sn["id"], "vm": i}, limit=200)
        check("VM im laufenden Betrieb zurückgespielt und wieder gestartet", ok and until(lambda: st(i)["state"] == "running", 15), (log, st(i)))
        check("Snapshot in der VM ist noch da", [x["name"] for x in st(i)["snapshots"] or []] == ["Vor Update"], st(i))
        check("Gast-System läuft nach der Wiederherstellung", until(lambda: count(i)[0] > 0, 90))
    s, b = a.api("POST", f"/vms/{i}/shutdown")
    check("Herunterfahren aus der Oberfläche", s == 200 and until(lambda: st(i)["state"] == "stopped", 60) and count(i)[1], (b, st(i)))
    s, b = a.api("GET", f"/vms/{i}/log")
    check("Protokoll der VM lesbar", s == 200 and b["log"], b)


def move():
    alt, neu = Server("alt", 18185), Server("neu", 18186)
    for x in (alt, neu):
        x.api("POST", "/setup", {"username": "anna", "displayName": "Anna", "password": PW})
        x.sh("mkdir -p /var/lib/aspectra/vms/isos; cp /guest.iso /var/lib/aspectra/vms/isos/guest.iso")
    vms = lambda x: x.api("GET", "/vms")[1]

    def count(x, i):
        out = x.sh(f"qemu-img dd -U -f qcow2 -O raw bs=512 count=2 if=/var/lib/aspectra/vms/{i}/disk.qcow2 of=/tmp/s 2>/dev/null; tr -d '\\0' < /tmp/s; rm -f /tmp/s")
        return max([int(l.split()[1]) for l in out.splitlines() if l.startswith("COUNT")] + [0])

    def until(f, secs):
        end = time.time() + secs
        while time.time() < end and not f():
            time.sleep(.5)
        return f()

    ok, log = alt.job("POST", "/vms", {"name": "Umzug", "os": "linux", "cpus": 1, "memoryMB": 512, "diskGB": 1, "firmware": "bios", "net": "nat", "ports": [], "iso": "guest.iso", "autostart": True})
    v = vms(alt)["vms"][0]
    i = v["id"]
    if not check("VM läuft auf dem alten Server", ok and until(lambda: count(alt, i) > 2, 120), (log, v)):
        return
    s, b = alt.api("POST", f"/vms/{i}/move", {"code": "aosvm-kaputt"})
    check("Falscher Code wird abgelehnt, VM läuft weiter", s == 400 and vms(alt)["vms"][0]["state"] == "running", b)
    s, r = neu.api("PUT", "/vms/receive", {"on": True})
    check("Neuer Server zeigt einen Code", s == 200 and r["code"].startswith("aosvm-") and vms(neu)["receiving"], r)
    ok, log = alt.job("POST", f"/vms/{i}/move", {"code": r["code"]}, limit=240)
    check("Umzug gemeldet als fertig", ok, log)
    w = next(iter(vms(neu)["vms"]), None)
    check("VM läuft auf dem neuen Server, gleiche MAC", w and w["state"] == "running" and w["mac"] == v["mac"] and w["autostart"], w)
    check("Gast-System läuft dort", w and until(lambda: count(neu, i) > 0, 120))
    o = vms(alt)["vms"][0]
    check("Alter Server: aus, startet nicht von selbst, als umgezogen markiert", o["state"] == "stopped" and not o["autostart"] and o["moved"] == "neu", o)
    check("Code ist verbraucht", until(lambda: not vms(neu)["receiving"], 10) and alt.api("POST", f"/vms/{i}/move", {"code": r["code"]})[0] == 400)


cleanup()
sh("docker", "network", "create", NET)
try:
    {"backup": backup, "vm": vm, "move": move, "host": host}[PART]()
finally:
    if not all(results) or not results:
        for n in sh("docker", "ps", "--format", "{{.Names}}").split():
            if n.startswith(P) and n.split("-")[-1] in ("eins", "zwei", "vm", "alt", "neu"):
                print(f"--- {n}\n" + sh("docker", "exec", n, "journalctl", "-u", "aspectrad", "-n", "25", "--no-pager", rc=False))
    if not KEEP:
        cleanup()
print(f"\n{sum(results)}/{len(results)} checks passed in {time.time() - T0:.0f}s")
sys.exit(0 if all(results) else 1)
