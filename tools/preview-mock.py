#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""本地预览 app/dist/index.html：只 mock 前端要的几个接口，不需要装到 NAS。

用途：改界面覆盖层（app/ui/overlay/）时，不用每次打 fpk 上机验证。
生产接口形状取自 dist 里的 axios 调用：

    GET  <base>api/icons?page&pageSize&service_name&title  -> {"data": [...], "total": N}
    GET  <base>api/services/<id>                            -> {...}
    GET  <base>api/check/<name>                             -> {"count": N}
    POST/PUT/DELETE 任意                                     -> {}

用法：
    python tools/preview-mock.py            # http://127.0.0.1:18080/app/customIcon/
    python tools/preview-mock.py 9000       # 换端口

真实数据的字段以线上为准，这里只保证列表页/表单页能正常渲染。
"""

import base64
import json
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlparse

ROOT = Path(__file__).resolve().parent.parent
DIST = ROOT / "app" / "dist" / "index.html"
ICON = ROOT / "app" / "ui" / "images" / "icon_256.png"
PREFIX = "/app/customIcon"
PORT = int(sys.argv[1]) if len(sys.argv) > 1 else 18080

ICON_B64 = "data:image/png;base64," + base64.b64encode(ICON.read_bytes()).decode()

NAMES = ["fnOS", "qBittorrent", "Jellyfin", "Home Assistant", "qBittorrent-Web",
         "Alist", "Immich", "Navidrome", "Syncthing", "Transmission",
         "Gitea", "Portainer", "Uptime Kuma", "Vaultwarden"]
PORTS = ["8080", "8096", "8123", "5244", "2283", "4533", "8384", "9091", "3000", "9000"]
PATHS = ["/", "/web/index.html", "/#/dashboard", "/admin", "/v2/", "/"]


def rows():
    out = []
    for i, name in enumerate(NAMES):
        out.append({
            "id": i + 1,
            "title": name,
            "service_name": "trim.app.%s.customIcon.%d" % (name.lower().replace(" ", ""), 7000 + i),
            "iconBase64": ICON_B64,
            "type": "iframe" if i % 3 else "new",
            "url": "http://192.168.10.10:%s%s" % (PORTS[i % len(PORTS)], PATHS[i % len(PATHS)]),
            "full_url": "/app/customIcon/p/%s%s" % (PORTS[i % len(PORTS)], PATHS[i % len(PATHS)]),
            "url_type": "1",
            "if_admin": "f",
            "permission": "all",
        })
    return out


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        sys.stderr.write((fmt % args) + "\n")

    def _send(self, code, body, ctype="application/json; charset=utf-8"):
        if isinstance(body, str):
            body = body.encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        parsed = urlparse(self.path)
        path = parsed.path
        if path.startswith(PREFIX + "/api/"):
            return self.api(path[len(PREFIX + "/api"):], parse_qs(parsed.query))
        if path in (PREFIX, PREFIX + "/") or path.startswith(PREFIX + "/add") or path.startswith(PREFIX + "/edit/"):
            return self._send(200, DIST.read_bytes(), "text/html; charset=utf-8")
        if path.startswith(PREFIX + "/p/"):
            # 模拟网关转发：把端口和路径回显出来，方便验证「打开」跳到哪
            rest = path[len(PREFIX + "/p/"):]
            port = rest.split("/")[0]
            body = (
                '<!doctype html><meta charset="utf-8"><title>PROXIED APP %s</title>'
                '<h1 id="proxied">PROXIED APP</h1><p>port=%s</p><p>path=/%s</p>'
            ) % (port, port, rest)
            return self._send(200, body, "text/html; charset=utf-8")
        return self._send(404, "not found: " + path, "text/plain; charset=utf-8")

    def do_POST(self):
        length = int(self.headers.get("Content-Length") or 0)
        self.rfile.read(length)
        return self._send(200, json.dumps({"code": 200, "data": {}}))

    do_PUT = do_POST
    do_DELETE = do_POST

    def api(self, sub, query):
        data = rows()
        if sub == "/icons":
            page = int(query.get("page", ["1"])[0])
            size = int(query.get("pageSize", ["10"])[0])
            service_name = query.get("service_name", [""])[0]
            title = query.get("title", [""])[0]
            matched = [r for r in data
                       if (not service_name or service_name in r["service_name"])
                       and (not title or title in r["title"])]
            chunk = matched[(page - 1) * size: page * size]
            return self._send(200, json.dumps({"data": chunk, "total": len(matched)}))
        if sub.startswith("/services/"):
            return self._send(200, json.dumps(data[0]))
        if sub.startswith("/check/"):
            return self._send(200, json.dumps({"count": 0}))
        return self._send(200, json.dumps({}))


if __name__ == "__main__":
    try:
        sys.stdout.reconfigure(encoding="utf-8")
    except Exception:
        pass
    server = ThreadingHTTPServer(("127.0.0.1", PORT), Handler)
    print("预览 http://127.0.0.1:%d%s/  （数据是 mock，仅用于看界面）" % (PORT, PREFIX), flush=True)
    server.serve_forever()
