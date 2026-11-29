"""Minimal stand-in for the GitHub releases API, serving tests/qemu/out/fx.
Only versions listed in fx/visible are published (the test edits that file)."""
import http.server, json, os, sys

FX = sys.argv[1]
PORT = int(sys.argv[2])
ASSET = "aspectraos-update-amd64.tar.gz"


class H(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def do_GET(self):
        host = self.headers.get("Host")
        if self.path.startswith("/repos/test/aspectraos/releases"):
            vis = open(os.path.join(FX, "visible")).read().split() if os.path.exists(os.path.join(FX, "visible")) else []
            rels = [{"tag_name": "v" + v, "name": "aspectraOS " + v, "body": "Testrelease " + v, "html_url": "http://example.invalid",
                     "draft": False, "prerelease": False, "published_at": "2026-11-29T10:00:00Z",
                     "assets": [{"name": n, "url": f"http://{host}/dl/{v}/{n}", "size": os.path.getsize(os.path.join(FX, v, n))} for n in (ASSET, ASSET + ".sig")]}
                    for v in vis]
            body = json.dumps(rels).encode()
            self.send_response(200); self.send_header("Content-Type", "application/json"); self.end_headers(); self.wfile.write(body)
            return
        if self.path.startswith("/dl/"):
            _, _, v, n = self.path.split("/", 3)
            p = os.path.join(FX, os.path.basename(v), os.path.basename(n))
            if os.path.exists(p):
                self.send_response(200); self.send_header("Content-Length", str(os.path.getsize(p))); self.end_headers()
                with open(p, "rb") as f:
                    self.wfile.write(f.read())
                return
        self.send_response(404); self.end_headers()


http.server.ThreadingHTTPServer(("0.0.0.0", PORT), H).serve_forever()
