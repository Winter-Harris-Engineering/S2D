#!/usr/bin/env python3
"""Serve a prepared static release mirror on an ephemeral loopback port.

A request for .../releases returns a page of releases/index.json, honoring the
per_page and page query parameters as the GitHub release list does.
"""

import json
import sys
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit


directory = Path(sys.argv[1])
port_file = Path(sys.argv[2])
class Handler(SimpleHTTPRequestHandler):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=str(directory), **kwargs)

    def do_GET(self):
        request = urlsplit(self.path)
        if not request.path.endswith("/releases"):
            return super().do_GET()
        index = Path(self.translate_path(request.path)) / "index.json"
        if not index.is_file():
            return self.send_error(404)
        query = parse_qs(request.query)
        size = int(query.get("per_page", ["30"])[0])
        page = int(query.get("page", ["1"])[0])
        releases = json.loads(index.read_text(encoding="utf-8"))
        body = json.dumps(releases[(page - 1) * size:page * size]).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_args):
        pass


with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
    port_file.write_text(str(server.server_port))
    server.serve_forever()
