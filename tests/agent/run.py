#!/usr/bin/env python3
"""End-to-end test: aspectra-agent on a Docker host + aspectrad (dev backend).

Starts the agent image against the local Docker engine, binds it into the dev
backend as a remote host and checks listing, logs, start/stop, the allowlist,
token and certificate pinning. Needs: `make agent`, `make dev` running.
Usage: python3 tests/agent/run.py   (BASE, ADMIN_USER, ADMIN_PASSWORD optional)
"""
import http.cookiejar, json, os, subprocess, sys, time, urllib.error, urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
BASE = os.environ.get("BASE", "http://127.0.0.1:8080")
AGENT_PORT = 17443
AGENT = "aspectra-agent-e2e"
TARGET = "aspectra-agent-e2e-target"
results = []


def check(name, ok, info=""):
    ok = bool(ok)
    results.append(ok)
    print(("PASS " if ok else "FAIL ") + name + ("" if ok or not info else f"  → {str(info)[:300]}"))


def sh(*a, check_rc=True):
    r = subprocess.run(a, capture_output=True, text=True)
    if check_rc and r.returncode:
        raise SystemExit(f"{' '.join(a)}: {r.stderr}")
    return r.stdout.strip()


def creds():
    if os.environ.get("ADMIN_PASSWORD"):
        return os.environ.get("ADMIN_USER", "admin"), os.environ["ADMIN_PASSWORD"]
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
        with op.open(r, timeout=60) as resp:
            raw = resp.read()
            return resp.status, json.loads(raw) if raw else None
    except urllib.error.HTTPError as e:
        raw = e.read()
        try:
            return e.code, json.loads(raw)
        except Exception:
            return e.code, raw.decode(errors="replace")


CURL = ["docker", "run", "--rm", "golang:1-trixie", "curl", "-sk"]


def agent_direct(method, path, token):
    """talk to the agent like another machine on the LAN would (curl: TLS 1.3)"""
    # macOS curl/Python lack TLS 1.3 → use curl from a Linux container
    args = [*CURL, "--tlsv1.3", "-o", "/dev/null", "-w", "%{http_code}", "-X", method, f"https://host.docker.internal:{AGENT_PORT}{path}"]
    if token:
        args += ["-H", "Authorization: Bearer " + token]
    return int(sh(*args, check_rc=False) or 0)


def cleanup():
    for n in (AGENT, TARGET):
        sh("docker", "rm", "-f", n, check_rc=False)
    sh("docker", "volume", "rm", "-f", AGENT + "-data", check_rc=False)


cleanup()
# a disposable container to act on (local image, no registry pull)
sh("docker", "run", "-d", "--name", TARGET, "alpine:3", "sh", "-c", "while true; do echo tick; sleep 1; done")
sh("docker", "run", "-d", "--name", AGENT, "-p", f"127.0.0.1:{AGENT_PORT}:7443",
   "-v", "/var/run/docker.sock:/var/run/docker.sock", "-v", AGENT + "-data:/data", "aspectra-agent:dev")
time.sleep(2)
key = sh("docker", "exec", AGENT, "aspectra-agent", "key")
check("Agent erzeugt Verbindungsschlüssel", key.startswith("aak1_"), key[:12])
check("Agent-Log zeigt den Schlüssel", key in sh("docker", "logs", AGENT) + subprocess.run(["docker", "logs", AGENT], capture_output=True, text=True).stderr)

u, p = creds()
s, _ = api("POST", "/auth/login", {"username": u, "password": p})
if s != 200:
    raise SystemExit(f"login failed: {s}")

url = f"host.docker.internal:{AGENT_PORT}"   # dev backend runs in a container
for old in (api("GET", "/docker/hosts")[1] or []):  # leftovers of an aborted run
    if old["url"].endswith(f":{AGENT_PORT}"):
        api("DELETE", f"/docker/hosts/{old['id']}", {"confirm": old["name"]})
# wrong fingerprint: same token, other certificate pin
import base64
tok, fp = base64.urlsafe_b64decode(key[5:] + "==").decode().split(".")
bad_key = "aak1_" + base64.urlsafe_b64encode(f"{tok}.{'0' * 64}".encode()).decode().rstrip("=")
s, b = api("POST", "/docker/hosts", {"name": "Falsch", "url": url, "key": bad_key})
check("Falsches Zertifikat (Pin) wird abgelehnt", s == 400 and "Zertifikat" in str(b), (s, b))
bad_tok = "aak1_" + base64.urlsafe_b64encode(f"{'1' * 64}.{fp}".encode()).decode().rstrip("=")
s, b = api("POST", "/docker/hosts", {"name": "Falsch", "url": url, "key": bad_tok})
check("Falscher Token wird abgelehnt", s == 400, (s, b))

s, h = api("POST", "/docker/hosts", {"name": "E2E Host", "url": url, "key": key})
check("Host mit gültigem Schlüssel eingebunden", s == 200 and h.get("online"), (s, h))
if s != 200:
    cleanup(); sys.exit(1)
hid = h["id"]
s, hosts = api("GET", "/docker/hosts")
check("Hostliste ohne Token", s == 200 and any(x["id"] == hid and x["online"] for x in hosts) and all("token" not in x for x in hosts), hosts)

s, remote = api("GET", f"/docker/containers?host={hid}")
local = sh("docker", "ps", "-a", "--format", "{{.Names}}").split()
check("Container des Hosts werden gelistet", s == 200 and {c["name"] for c in remote} == set(local), (s, len(remote) if s == 200 else remote))
tid = next((c["id"] for c in remote if c["name"] == TARGET), None) if s == 200 else None
s, d = api("GET", f"/docker/containers/{tid}?host={hid}")
check("Container-Details über den Agent", s == 200 and d["name"] == TARGET and d["running"], (s, str(d)[:200]))
s, info = api("GET", f"/docker/info?host={hid}")
check("Docker-Version des Hosts", s == 200 and info["engine"]["Version"], (s, info))
s, logs = api("GET", f"/docker/containers/{tid}/logs?tail=5&host={hid}")
check("Logs über den Agent", s == 200 and any("tick" in l["line"] for l in logs), (s, logs))
s, st = api("GET", f"/docker/containers/{tid}/stats?host={hid}")
check("Ressourcen über den Agent", s == 200 and "mem" in st, (s, st))
for name in ("images", "volumes", "networks"):
    s, b = api("GET", f"/docker/{name}?host={hid}")
    check(f"{name} über den Agent", s == 200 and isinstance(b, list), (s, str(b)[:200]))

s, _ = api("POST", f"/docker/containers/{tid}/action/stop?host={hid}")
state = sh("docker", "inspect", "-f", "{{.State.Running}}", TARGET)
check("Container auf dem Host stoppen", s == 200 and state == "false", (s, state))
s, _ = api("POST", f"/docker/containers/{tid}/action/start?host={hid}")
state = sh("docker", "inspect", "-f", "{{.State.Running}}", TARGET)
check("Container auf dem Host starten", s == 200 and state == "true", (s, state))

s, b = api("DELETE", f"/docker/containers/{tid}?host={hid}", {"confirm": TARGET, "force": True})
exists = sh("docker", "inspect", "-f", "{{.Name}}", TARGET, check_rc=False)
check("Löschen auf eingebundenem Host wird verweigert", s == 400 and exists, (s, b))
s, b = api("POST", f"/docker/images/pull?host={hid}", {"image": "alpine:3"})
check("Image-Pull auf eingebundenem Host wird verweigert", s == 400, (s, b))

check("Agent erzwingt TLS 1.3 (TLS 1.2 abgelehnt)", sh(*CURL, "--tls-max", "1.2", "-o", "/dev/null", "-w", "%{http_code}", f"https://host.docker.internal:{AGENT_PORT}/_ping", check_rc=False) == "000" and agent_direct("GET", "/_ping", "") == 401)
check("Agent: ohne Token 401", agent_direct("GET", "/v1.44/containers/json", "") == 401)
check("Agent: exec/create verboten (403)", agent_direct("POST", "/v1.44/containers/create", tok) == 403 and agent_direct("POST", f"/v1.44/containers/{TARGET}/exec", tok) == 403)
check("Agent: Dateien aus Container lesen verboten (403)", agent_direct("GET", f"/v1.44/containers/{TARGET}/archive?path=/etc/shadow", tok) == 403)

sh("docker", "exec", AGENT, "aspectra-agent", "rotate")
s, hosts = api("GET", "/docker/hosts")
check("Nach Token-Wechsel ist der alte Zugang ungültig", s == 200 and not next(x for x in hosts if x["id"] == hid)["online"], hosts)

s, b = api("DELETE", f"/docker/hosts/{hid}", {"confirm": "falsch"})
check("Entfernen ohne korrekte Bestätigung abgelehnt", s == 400, (s, b))
s, b = api("DELETE", f"/docker/hosts/{hid}", {"confirm": "E2E Host"})
s2, hosts = api("GET", "/docker/hosts")
check("Host entfernt", s == 200 and not any(x["id"] == hid for x in hosts), (s, b))
s, a = api("GET", "/system/audit")
check("Aktionen im Audit-Log", s == 200 and {"dockerhost.add", "container.stop", "dockerhost.remove"} <= {e["action"] for e in a}, "")

cleanup()
print(f"\n{sum(results)}/{len(results)} checks passed")
sys.exit(0 if all(results) else 1)
