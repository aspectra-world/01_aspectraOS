#!/usr/bin/env python3
"""End-to-end test: image updates of containers on a connected Docker host.

Uses the local test registry of tests/e2e (127.0.0.1:5555), the aspectra-agent
image (`make agent`) against the local Docker engine, and the dev backend
(`make dev`). Checks update detection, that an update keeps name, ports,
volumes, environment and networks, that a broken image is rolled back to the
previous container, and that a home-screen pin follows the re-created container.
Usage: python3 tests/agent/updates.py
"""
import http.cookiejar, json, os, subprocess, sys, time, urllib.error, urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
BASE = os.environ.get("BASE", "http://127.0.0.1:8080")
AGENT_PORT = 17444
AGENT = "aspectra-agent-upd"
TARGET = "aspectra-upd-target"
NET = "aspectra-upd-net"
VOL = "aspectra-upd-data"
PUSH = "127.0.0.1:5555/aspectra-agent-test/web:latest"   # built and pushed here
PULL = "localhost:5555/aspectra-agent-test/web:latest"   # the container runs this name
WEB_PORT = 18093
results = []


def check(name, ok, info=""):
    ok = bool(ok)
    results.append(ok)
    print(("PASS " if ok else "FAIL ") + name + ("" if ok or not info else f"  → {str(info)[:400]}"))


def sh(*a, check_rc=True):
    r = subprocess.run(a, capture_output=True, text=True)
    if check_rc and r.returncode:
        raise SystemExit(f"{' '.join(a)}: {r.stderr}")
    return r.stdout.strip()


def creds():
    u = p = None
    for line in open(os.path.join(ROOT, ".dev-data/credentials.txt")):
        k, _, v = line.partition(":")
        if k.strip().lower() == "user": u = v.strip()
        if k.strip().lower() == "password": p = v.strip()
    return u, p


jar = http.cookiejar.CookieJar()
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))


def api(method, path, body=None):
    data = json.dumps(body).encode() if body is not None else None
    r = urllib.request.Request(BASE + "/api" + path, data=data, method=method)
    if data is not None:
        r.add_header("Content-Type", "application/json")
    for c in jar:
        if c.name == "aspectra_csrf":
            r.add_header("X-CSRF-Token", c.value)
    try:
        with op.open(r, timeout=120) as resp:
            raw = resp.read()
            return resp.status, json.loads(raw) if raw else None
    except urllib.error.HTTPError as e:
        raw = e.read()
        try:
            return e.code, json.loads(raw)
        except Exception:
            return e.code, raw.decode(errors="replace")


def push(version, broken=False):
    sh("docker", "build", "-q", "--build-arg", f"VERSION={version}", "--build-arg", f"BROKEN={1 if broken else 0}",
       "-t", PUSH, os.path.join(ROOT, "tests/e2e/image"))
    sh("docker", "push", "-q", PUSH)


def web():
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{WEB_PORT}/", timeout=5) as r:
            return r.read().decode().strip()
    except Exception as e:
        return f"error: {e}"


def inspect(name):
    out = sh("docker", "inspect", name, check_rc=False)
    return json.loads(out)[0] if out.startswith("[") else None


def wait_job(jid, timeout=300):
    end = time.time() + timeout
    while time.time() < end:
        s, b = api("GET", f"/jobs/{jid}")
        if s == 200 and b["job"]["status"] != "running":
            return b["job"], b.get("log", "")
        time.sleep(2)
    return {"status": "timeout"}, ""


def host_entry(hid):
    s, r = api("POST", "/updates/check")
    if s != 200:
        return None
    return next((h for h in r.get("hosts", []) if h["id"] == hid), None)


def cleanup():
    sh("docker", "rm", "-f", AGENT, TARGET, check_rc=False)
    for line in sh("docker", "ps", "-a", "--format", "{{.Names}}").split():
        if line.startswith(TARGET + "-aspectra-old-"):
            sh("docker", "rm", "-f", line, check_rc=False)
    sh("docker", "network", "rm", NET, check_rc=False)
    sh("docker", "volume", "rm", "-f", VOL, AGENT + "-data", check_rc=False)


cleanup()
push(1)
sh("docker", "pull", "-q", PULL)
sh("docker", "network", "create", NET)
sh("docker", "volume", "create", VOL)
sh("docker", "run", "-d", "--name", TARGET, "--restart", "unless-stopped", "--network", NET, "--network-alias", "webalias",
   "-p", f"127.0.0.1:{WEB_PORT}:80", "-v", f"{VOL}:/data", "-e", "MY_SETTING=keep-me", "--label", "custom.label=yes", PULL)
sh("docker", "exec", TARGET, "sh", "-c", "echo persistent > /data/file.txt")
sh("docker", "run", "-d", "--name", AGENT, "-p", f"127.0.0.1:{AGENT_PORT}:7443",
   "-v", "/var/run/docker.sock:/var/run/docker.sock", "-v", AGENT + "-data:/data", "aspectra-agent:dev")
time.sleep(2)
key = sh("docker", "exec", AGENT, "aspectra-agent", "key")
check("Ausgangslage: Container liefert Version 1", web() == "testweb version 1", web())

u, p = creds()
api("POST", "/auth/login", {"username": u, "password": p})
for old in (api("GET", "/docker/hosts")[1] or []):
    if old["url"].endswith(f":{AGENT_PORT}"):
        api("DELETE", f"/docker/hosts/{old['id']}", {"confirm": old["name"]})
s, h = api("POST", "/docker/hosts", {"name": "Update-Test", "url": f"host.docker.internal:{AGENT_PORT}", "key": key})
check("Host eingebunden", s == 200, (s, h))
if s != 200:
    cleanup(); sys.exit(1)
hid = h["id"]

hu = host_entry(hid)
check("Agent meldet Update-Unterstützung", hu and hu["canUpdate"] and hu["agentVersion"], hu)
check("Ohne neues Image: kein Update gemeldet", hu and not any(c["name"] == TARGET and c["update"] for c in hu["containers"]), hu)

# pin on the home screen (by name – must survive re-creation)
s, pins = api("GET", "/desktop/pins")
api("PUT", "/desktop/pins", (pins or []) + [{"host": hid, "name": TARGET}])

push(2)
hu = host_entry(hid)
entry = next((c for c in (hu or {}).get("containers", []) if c["name"] == TARGET), None)
check("Neues Image in der Registry wird erkannt", entry and entry["update"], hu)
old_id = inspect(TARGET)["Id"]
s, j = api("POST", f"/updates/hosts/{hid}/containers/{entry['id'] if entry else 'x'}")
job, log = wait_job(j["id"]) if s == 200 else ({"status": f"start {s}: {j}"}, "")
check("Update über den Agent erfolgreich", job["status"] == "succeeded", (job, log[-600:]))
new = inspect(TARGET)
check("Container neu erstellt, Name gleich", new and new["Id"] != old_id and new["Name"] == "/" + TARGET, new and new["Id"])
time.sleep(1)
check("Neue Version wird ausgeliefert", web() == "testweb version 2", web())
check("Port-Freigabe erhalten", new and new["HostConfig"]["PortBindings"].get("80/tcp", [{}])[0].get("HostPort") == str(WEB_PORT), new and new["HostConfig"]["PortBindings"])
check("Volume und Daten erhalten", sh("docker", "exec", TARGET, "cat", "/data/file.txt", check_rc=False) == "persistent")
env = new["Config"]["Env"] if new else []
check("Eigene Umgebungsvariable erhalten", "MY_SETTING=keep-me" in env, env)
check("Eigenes Label erhalten", new and new["Config"]["Labels"].get("custom.label") == "yes", new and new["Config"]["Labels"])
nets = new["NetworkSettings"]["Networks"] if new else {}
check("Netzwerk und Alias erhalten", NET in nets and "webalias" in (nets[NET].get("Aliases") or []), nets)
check("Neustart-Richtlinie erhalten", new and new["HostConfig"]["RestartPolicy"]["Name"] == "unless-stopped")
check("Alter Container entfernt", not any(n.startswith(TARGET + "-aspectra-old-") for n in sh("docker", "ps", "-a", "--format", "{{.Names}}").split()))
hu = host_entry(hid)
check("Nach dem Update kein Update mehr gemeldet", hu and not any(c["name"] == TARGET and c["update"] for c in hu["containers"]), hu)
s, board = api("GET", "/desktop/containers")
tile = next((v for v in board if v["host"] == hid and v["name"] == TARGET), None) if s == 200 else None
check("Homescreen-Kachel folgt dem neuen Container", tile and tile["found"] and tile["id"] == new["Id"] and tile["state"] == "running", tile)

push(3, broken=True)
hu = host_entry(hid)
entry = next((c for c in (hu or {}).get("containers", []) if c["name"] == TARGET), None)
before = inspect(TARGET)["Id"]
s, j = api("POST", f"/updates/hosts/{hid}/containers/{entry['id'] if entry else 'x'}")
job, log = wait_job(j["id"]) if s == 200 else ({"status": f"start {s}: {j}"}, "")
check("Defektes Image: Auftrag als zurückgerollt markiert", job["status"] == "rolled_back" and job.get("recovery"), (job, log[-600:]))
after = inspect(TARGET)
check("Alter Container läuft wieder unter seinem Namen", after and after["Id"] == before and after["State"]["Running"], after and after["State"])
time.sleep(1)
check("Weiterhin Version 2 erreichbar", web() == "testweb version 2", web())
names = [n for n in sh("docker", "ps", "-a", "--format", "{{.Names}}").split() if n.startswith(TARGET)]
check("Kein Reste-Container vom Fehlversuch", names == [TARGET], names)

s, j = api("POST", f"/updates/hosts/{hid}/containers/{inspect(AGENT)['Id']}")
job, _ = wait_job(j["id"]) if s == 200 else ({"status": "x", "error": ""}, "")
check("Agent aktualisiert sich nicht selbst", job["status"] == "failed" and "selbst" in job.get("error", ""), job)

s, a = api("GET", "/system/audit")
check("Update im Audit-Log", s == 200 and any(e["action"] == "dockerhost.container.update" for e in a))

# tidy up: pin, host, containers
s, pins = api("GET", "/desktop/pins")
api("PUT", "/desktop/pins", [x for x in pins if x["host"] != hid])
api("DELETE", f"/docker/hosts/{hid}", {"confirm": "Update-Test"})
cleanup()
print(f"\n{sum(results)}/{len(results)} checks passed")
sys.exit(0 if all(results) else 1)
