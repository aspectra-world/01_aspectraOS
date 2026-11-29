"""API smoke/security test for aspectrad. Run against a FRESH instance (no users).

    BASE=http://host:8080 python3 tests/api/smoke.py
Exit code 0 = all checks passed. Prints one line per check.
"""
import http.cookiejar, json, os, sys, urllib.request, urllib.error, secrets

BASE = os.environ.get("BASE", "http://localhost:8080")
results = []

class Client:
    def __init__(self):
        self.jar = http.cookiejar.CookieJar()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))
    def csrf(self):
        for c in self.jar:
            if c.name == "aspectra_csrf":
                return c.value
        return ""
    def req(self, method, path, body=None, csrf=True):
        data = json.dumps(body).encode() if body is not None else None
        r = urllib.request.Request(BASE + "/api" + path, data=data, method=method)
        if data is not None:
            r.add_header("Content-Type", "application/json")
        if csrf and method != "GET":
            r.add_header("X-CSRF-Token", self.csrf())
        try:
            with self.op.open(r, timeout=120) as resp:
                raw = resp.read()
                return resp.status, (json.loads(raw) if raw and resp.headers.get_content_type() == "application/json" else raw)
        except urllib.error.HTTPError as e:
            raw = e.read()
            try:
                return e.code, json.loads(raw)
            except Exception:
                return e.code, raw

def check(name, cond, info=""):
    results.append(cond)
    print(("PASS " if cond else "FAIL ") + name + ("" if cond else f"  -> {info}"))

admin = Client()
pw = os.environ.get("ADMIN_PASSWORD") or "Adm1n-" + secrets.token_urlsafe(9)
s, b = admin.req("GET", "/setup")
check("setup required on fresh instance", s == 200 and b["needsSetup"] is True, b)
s, b = admin.req("POST", "/setup", {"username": "admin", "displayName": "Admin", "password": "short"})
check("weak password rejected", s == 400, (s, b))
s, b = admin.req("POST", "/setup", {"username": "admin", "displayName": "Admin", "password": pw})
check("first admin created", s == 200 and b["role"] == "admin", (s, b))
other = Client()
s, b = other.req("POST", "/setup", {"username": "evil", "displayName": "x", "password": "x" * 12})
check("second setup refused", s == 403, (s, b))
s, b = admin.req("GET", "/auth/me")
check("session works", s == 200 and b["username"] == "admin", (s, b))
s, b = other.req("GET", "/docker/containers")
check("unauthenticated request refused", s == 401, s)
s, b = admin.req("POST", "/users", {"username": "u1", "displayName": "U", "password": "x" * 12, "role": "user"}, csrf=False)
check("POST without CSRF token refused", s == 403, (s, b))
upw = "User-" + secrets.token_urlsafe(9)
s, b = admin.req("POST", "/users", {"username": "family", "displayName": "Family", "password": upw, "role": "user"})
check("admin creates user", s == 200, (s, b))
user = Client()
s, b = user.req("POST", "/auth/login", {"username": "family", "password": upw})
check("user login", s == 200 and b["role"] == "user", (s, b))
for p in ["/docker/containers", "/updates/settings", "/users", "/system/audit"]:
    s, b = user.req("GET", p)
    check(f"user forbidden: GET {p}", s == 403, s)
s, b = user.req("POST", "/apps/jellyfin/install", {})
check("user cannot install apps", s == 403, s)
s, b = user.req("GET", "/apps")
check("user can list apps", s == 200 and len(b["apps"]) >= 7, s)
s, b = admin.req("GET", "/apps")
ids = {a["id"] for a in b["apps"]}
check("catalog contains required apps", {"immich", "jellyfin", "nextcloud", "home-assistant", "pihole", "adguard-home", "syncthing"} <= ids, ids)
check("catalog has no invalid manifests", not b["catalogErrors"], b["catalogErrors"])
s, b = admin.req("GET", "/apps/../../etc/passwd")
check("path traversal does not expose files", s in (400, 404) or (isinstance(b, bytes) and b"root:" not in b and b"<div id=\"root\">" in b), s)
s, b = admin.req("POST", "/apps/nope/install", {})
check("unknown app rejected", s == 404, s)
s, b = admin.req("GET", "/docker/info")
check("docker engine version reported", s == 200 and b["engine"]["Version"] != "", (s, b))
check("compose version reported", s == 200 and b["compose"] != "", b)
s, b = admin.req("GET", "/docker/containers")
check("containers listed", s == 200 and isinstance(b, list), s)
s, b = admin.req("GET", "/docker/containers/;rm%20-rf")
check("invalid container id rejected", s == 400, s)
s, b = admin.req("POST", "/docker/images/pull", {"image": "nginx; rm -rf /"})
check("invalid image ref rejected", s == 400, s)
s, b = admin.req("GET", "/system/info")
check("system info", s == 200 and b["cpuCores"] > 0, b)
s, b = admin.req("GET", "/system/stats")
check("system stats", s == 200 and b["memTotal"] > 0, b)
s, b = admin.req("POST", "/system/power", {"action": "reboot", "confirm": ""})
check("power action requires confirmation", s == 400, s)
s, b = admin.req("PUT", "/system/hostname", {"hostname": "bad host;"})
check("invalid hostname rejected", s == 400, s)
s, b = admin.req("PUT", "/updates/settings", {"autoCheck": True, "checkHours": 0, "autoApps": "off", "windowStart": "03:00", "windowEnd": "05:00", "notifySuccess": True, "notifyFailure": True, "autoDocker": False, "autoSystem": False, "paused": False})
check("invalid update settings rejected", s == 400, s)
s, b = admin.req("GET", "/updates/settings")
check("update defaults are conservative", s == 200 and b["autoApps"] == "off" and not b["autoDocker"] and not b["autoSystem"], b)
s, b = admin.req("GET", "/photos/status")
check("photos status without immich", s == 200 and not b["authorized"], b)
s, b = admin.req("PUT", "/photos/config", {"url": "file:///etc/passwd", "apiKey": "x" * 30})
check("photos rejects non-http url", s == 400, s)
s, b = admin.req("GET", "/photos/media/original/not-a-uuid")
check("photos rejects invalid asset id", s == 400, s)
# password change ends other sessions
user2 = Client()
user2.req("POST", "/auth/login", {"username": "family", "password": upw})
npw = "New-" + secrets.token_urlsafe(10)
s, b = user.req("POST", "/auth/password", {"current": upw, "new": npw})
check("password change", s == 200, (s, b))
s, b = user2.req("GET", "/auth/me")
check("other sessions revoked after password change", s == 401, s)
s, b = user.req("GET", "/auth/me")
check("current session kept after password change", s == 200, s)
s, b = admin.req("DELETE", "/users/1")
check("cannot delete own account", s == 400, s)
s, b = admin.req("GET", "/system/audit")
check("audit log records actions", s == 200 and any(e["action"] == "user.create" for e in b), len(b) if isinstance(b, list) else b)
check("audit log contains no plaintext password", upw not in json.dumps(b) and pw not in json.dumps(b), "")
s, b = admin.req("POST", "/auth/logout", {})
s, b = admin.req("GET", "/auth/me")
check("logout ends session", s == 401, s)
# rate limit last (blocks this IP for a while)
if os.environ.get("SKIP_RATELIMIT") == "1":
    print(f"\n{sum(results)}/{len(results)} checks passed")
    sys.exit(0 if all(results) else 1)
attacker = Client()
codes = [attacker.req("POST", "/auth/login", {"username": "admin", "password": "wrong-password"})[0] for _ in range(9)]
check("login rate limited after repeated failures", codes[0] == 401 and codes[-1] == 429, codes)
print(f"\n{sum(results)}/{len(results)} checks passed")
sys.exit(0 if all(results) else 1)
