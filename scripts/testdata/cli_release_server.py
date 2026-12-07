#!/usr/bin/env python3
"""Serve a prepared static CLI download tree on an ephemeral loopback port."""

import sys
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


directory = Path(sys.argv[1])
port_file = Path(sys.argv[2])
class Handler(SimpleHTTPRequestHandler):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=str(directory), **kwargs)

    def log_message(self, *_args):
        pass


with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
    port_file.write_text(str(server.server_port))
    server.serve_forever()
