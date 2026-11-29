"""End-to-end test for app lifecycle and updates (acceptance criteria of 02_aspectraOS_docker_updates.md).

Runs against an isolated aspectrad instance (tests/e2e/compose.yml) with a local
OCI registry, so update detection can be tested by re-pushing a tag.

    python3 tests/e2e/run.py          (from the repository root; needs Docker)
"""
import http.cookiejar, json, os, secrets, subprocess, sys, time, urllib.error, urllib.request

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
DATA = os.path.join(ROOT, "tests", ".e2e-data")
BASE = "http://127.0.0.1:8090/api"
IMG = "localhost:5555/aspectra-test/web:latest"
# build/push under a different local name (same registry) so the app's local tag stays untouched
PUSH = "127.0.0.1:5555/aspectra-test/web:latest"
ENV = dict(os.environ, ASPECTRA_ROOT=ROOT)
COMPOSE = ["docker", "compose", "-f", os.path.join(ROOT, "tests/e2e/compose.yml")]
results = []


def sh(*cmd, check=True):
    r = subprocess.run(cmd, capture_output=True, text=True, env=ENV)
    if check and r.returncode != 0:
        raise RuntimeError(f"{' '.join(cmd)}: {r.stderr.strip()}")
    return r.stdout.strip()


def check(name, cond, info=""):
    results.append(bool(cond))
    print(("PASS " if cond else "FAIL ") + name + ("" if cond else f"  -> {info}"), flush=True)


jar = http.cookiejar.CookieJar()
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))


def api(method, path, body=None):
    data = json.dumps(body).encode() if body is not None else None
    r = urllib.request.Request(BASE + path, data=data, method=method)
    if data is not None:
        r.add_header("Content-Type", "application/json")
    for c in jar:
        if c.name == "aspectra_csrf":
            r.add_header("X-CSRF-Token", c.value)
    try:
        with op.open(r, timeout=600) as resp:
            raw = resp.read()
            ct = resp.headers.get_content_type()
            return resp.status, json.loads(raw) if ct == "application/json" and raw else raw.decode()
    except urllib.error.HTTPError as e:
        raw = e.read()
        try:
            return e.code, json.loads(raw)
        except Exception:
            return e.code, raw.decode()


def wait_health(timeout=240):
    end = time.time() + timeout
    while time.time() < end:
        try:
            with urllib.request.urlopen(BASE + "/health", timeout=3):
                return True
        except Exception:
            time.sleep(2)
    return False


def wait_job(job_id, timeout=300):
    end = time.time() + timeout
    while time.time() < end:
        s, b = api("GET", f"/jobs/{job_id}")
        if s == 200 and b["job"]["status"] != "running":
            return b["job"], b["log"]
        time.sleep(2)
    raise TimeoutError(f"job {job_id}")


def fetch(port):
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{port}/", timeout=5) as r:
            return r.read().decode().strip()
    except Exception as e:
        return f"ERR {e}"


def push(version, broken=False):
    sh("docker", "build", "-q", "--build-arg", f"VERSION={version}", "--build-arg", f"BROKEN={1 if broken else 0}",
       "-t", PUSH, os.path.join(ROOT, "tests/e2e/image"))
    sh("docker", "push", "-q", PUSH)
    sh("docker", "image", "rm", PUSH, check=False)


def read_env(app):
    out = {}
    with open(os.path.join(DATA, "apps", app, ".env")) as f:
        for line in f:
            if "=" in line and not line.startswith("#"):
                k, v = line.rstrip("\n").split("=", 1)
                out[k] = v.strip("'")
    return out


def cleanup():
    for app in ("testweb", "testweb2"):
        sh("docker", "compose", "-p", f"aspectra-app-{app}", "down", "-v", "--remove-orphans", check=False)
    sh(*COMPOSE, "stop", "backend", check=False)
    sh("docker", "run", "--rm", "-v", f"{os.path.dirname(DATA)}:/t", "alpine:3", "rm", "-rf", "/t/.e2e-data", check=False)
    os.makedirs(DATA, exist_ok=True)


# ---------------------------------------------------------------------------
cleanup()
sh(*COMPOSE, "up", "-d", "registry", "backend")
sh("docker", "image", "rm", IMG, check=False)
push(1)
check("backend starts", wait_health())
pw = "E2e-" + secrets.token_urlsafe(10)
s, _ = api("POST", "/setup", {"username": "admin", "displayName": "E2E", "password": pw})
check("admin setup", s == 200, s)

# install two apps
s, j = api("POST", "/apps/testweb/install", {"env": {"GREETING": "hi"}})
check("install testweb started", s == 200, j)
job, log = wait_job(j["id"])
check("install testweb succeeded", job["status"] == "succeeded", (job["error"], log[-800:]))
check("testweb serves v1", fetch(18081) == "testweb version 1", fetch(18081))
s, j = api("POST", "/apps/testweb2/install", {})
job, _ = wait_job(j["id"])
check("install testweb2 succeeded", job["status"] == "succeeded", job["error"])
s, b = api("GET", "/apps/testweb")
check("app status running", b["status"]["state"] == "running", b.get("status"))

# persistent data markers
with open(os.path.join(DATA, "apps/testweb/data/marker.txt"), "w") as f:
    f.write("keep-me")
sh("docker", "exec", "aspectra-app-testweb-web-1", "sh", "-c", "echo keep-named > /named/marker")
env_before = read_env("testweb")

# 7. versions
s, b = api("GET", "/docker/info")
check("docker engine version matches CLI", b["engine"]["Version"] == sh("docker", "version", "--format", "{{.Server.Version}}"), b)
check("compose version matches aspectrad's compose", b["compose"] == sh(*COMPOSE, "exec", "-T", "backend", "docker", "compose", "version", "--short").lstrip("v"), b)

# 1. detection
s, r = api("POST", "/updates/check")
check("no update before new image", s == 200 and not any(a["imageUpdates"] for a in r["apps"]), r.get("apps"))
push(2)
s, r = api("POST", "/updates/check")
upd = {a["id"]: a for a in r["apps"]}
check("image update detected for both apps", all(upd.get(x, {}).get("imageUpdates") for x in ("testweb", "testweb2")), r.get("apps"))
check("update count", r["count"] >= 2, r["count"])

# 2 + 4. single update keeps config and data
s, j = api("POST", "/updates/apps/testweb", {})
check("single app update started", s == 200, j)
s2, b2 = api("POST", "/updates/apps/testweb", {})
check("parallel update of same app refused", s2 == 409, (s2, b2))
job, log = wait_job(j["id"])
check("single app update succeeded", job["status"] == "succeeded", (job["error"], log[-800:]))
check("testweb serves v2 after update", fetch(18081) == "testweb version 2", fetch(18081))
check("testweb2 untouched (still v1)", fetch(18082) == "testweb version 1", fetch(18082))
check("digests recorded and changed", job["fromDigests"] and job["toDigests"] and job["fromDigests"] != job["toDigests"], (job["fromDigests"], job["toDigests"]))
env_after = read_env("testweb")
check("secrets and env preserved", env_before["DB_PASSWORD"] == env_after["DB_PASSWORD"] and env_after["GREETING"] == "hi", "env changed")
check("bind-mount data preserved", open(os.path.join(DATA, "apps/testweb/data/marker.txt")).read() == "keep-me")
check("named volume preserved", sh("docker", "exec", "aspectra-app-testweb-web-1", "cat", "/named/marker", check=False) == "keep-named")
check("config backup written", len(os.listdir(os.path.join(DATA, "apps/testweb/backups"))) >= 1)

# 3. multiple apps sequentially
push(3)
api("POST", "/updates/check")
s, b = api("POST", "/updates/apps", {})
check("update-all accepted", s == 200 and set(b["queued"]) == {"testweb", "testweb2"}, (s, b))
end = time.time() + 300
while time.time() < end:
    s, jobs = api("GET", "/jobs?kind=app-update")
    recent = [x for x in jobs if x["startedAt"] >= int(time.time()) - 300 and x["toVersion"] == "1.0.0"]
    if len([x for x in jobs[:2] if x["status"] != "running"]) == 2 and {x["target"] for x in jobs[:2]} == {"testweb", "testweb2"}:
        break
    time.sleep(3)
a, b_ = jobs[1], jobs[0]  # older first
check("both apps updated", a["status"] == "succeeded" and b_["status"] == "succeeded", (a["status"], b_["status"]))
check("updates ran one after another", a["finishedAt"] <= b_["startedAt"], (a["finishedAt"], b_["startedAt"]))
check("both serve v3", fetch(18081) == "testweb version 3" and fetch(18082) == "testweb version 3", (fetch(18081), fetch(18082)))

# 5 + 6. failing update → detected, best-effort rollback
push(4, broken=True)
api("POST", "/updates/check")
s, j = api("POST", "/updates/apps/testweb", {})
job, log = wait_job(j["id"])
check("failed update detected", job["status"] in ("rolled_back", "failed"), job["status"])
check("failure reported with readable error", "nicht bereit" in job["error"] or "Zeitüberschreitung" in job["error"], job["error"])
check("rollback performed and documented as best effort", job["status"] == "rolled_back" and "NICHT rückgängig" in job["recovery"], job["recovery"])
check("app serves previous version after rollback", fetch(18081) == "testweb version 3", fetch(18081))
check("data still present after failed update", open(os.path.join(DATA, "apps/testweb/data/marker.txt")).read() == "keep-me")

# 8. history and logs
s, hist = api("GET", "/jobs?kind=app-update,docker-update,system-update")
check("update history available", s == 200 and len(hist) >= 4, len(hist))
s, text = api("GET", f"/jobs/{job['id']}/log")
check("job log downloadable", s == 200 and "Healthcheck" in text, text[:200])
check("no secrets in logs", env_after["DB_PASSWORD"] not in text and all(env_after["DB_PASSWORD"] not in json.dumps(h) for h in hist))

# 9. auto-update settings
settings = {"autoCheck": True, "checkHours": 6, "autoApps": "selected", "windowStart": "02:00", "windowEnd": "04:00",
            "notifySuccess": True, "notifyFailure": True, "autoDocker": False, "autoSystem": False, "paused": True}
s, _ = api("PUT", "/updates/settings", settings)
s, got = api("GET", "/updates/settings")
check("auto-update settings saved", got == settings, got)
s, _ = api("PUT", "/apps/testweb/autoupdate", {"enabled": True})
check("per-app auto-update toggle", s == 200)
settings.update(autoApps="off", autoCheck=False, paused=False)
api("PUT", "/updates/settings", settings)
s, got = api("GET", "/updates/settings")
check("auto updates can be disabled", got["autoApps"] == "off" and not got["autoCheck"], got)

# 10. restart during update → consistent "interrupted" state
push(5)
api("POST", "/updates/check")
s, j = api("POST", "/updates/apps/testweb2", {})
sh(*COMPOSE, "kill", "backend")  # hard crash while the job runs
sh(*COMPOSE, "up", "-d", "backend")
check("backend back after restart", wait_health())
s, b = api("GET", f"/jobs/{j['id']}")
check("interrupted job not left 'running'", b["job"]["status"] == "interrupted", b["job"]["status"])
check("interrupted job explains what happened", "beendet" in b["job"]["error"], b["job"]["error"])
s, j = api("POST", "/updates/apps/testweb2", {})
job, _ = wait_job(j["id"])
check("update works again after interruption", job["status"] == "succeeded" and fetch(18082) == "testweb version 5", (job["status"], fetch(18082)))

# uninstall
s, j = api("POST", "/apps/testweb2/uninstall", {"deleteData": False, "confirm": "testweb2"})
wait_job(j["id"])
check("uninstall keeps data by default", os.path.exists(os.path.join(DATA, "apps/testweb2/.env")))
s, b = api("POST", "/apps/testweb/uninstall", {"deleteData": True, "confirm": "wrong"})
check("uninstall requires confirmation", s == 400, s)
s, j = api("POST", "/apps/testweb/uninstall", {"deleteData": True, "confirm": "testweb"})
wait_job(j["id"])
check("uninstall with deleteData removes data", not os.path.exists(os.path.join(DATA, "apps/testweb")))
check("no app containers left", sh("docker", "ps", "-aq", "--filter", "label=com.docker.compose.project=aspectra-app-testweb") == "")

print(f"\n{sum(results)}/{len(results)} checks passed", flush=True)
cleanup()
sys.exit(0 if all(results) else 1)
