#!/usr/bin/env python3
"""A stand-in for Wings that accepts every request, for compare.py
scenarios that create servers. It answers GET /api/system and server
details with plausible JSON and everything else with 204.

    python3 fake_wings.py 8099
"""
import json
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Handler(BaseHTTPRequestHandler):
    def _reply(self):
        length = int(self.headers.get("Content-Length") or 0)
        if length:
            self.rfile.read(length)
        path = self.path.split("?")[0]
        if path.endswith("/files/contents"):
            if "big" in self.path:
                raw = b"x" * (5 * 1024 * 1024)
            elif "missing" in self.path:
                return self._json(404, {"error": "The requested resource was not found on the system."})
            else:
                raw = b"motd=Hello\nport=25565\n"
            self.send_response(200)
            self.send_header("Content-Type", "text/plain")
            self.send_header("Content-Length", str(len(raw)))
            self.end_headers()
            self.wfile.write(raw)
            return
        if path.endswith("/files/list-directory"):
            return self._json(200, [
                {"name": "server.properties", "created": "2024-03-01T10:00:00.123456+00:00", "modified": "2024-03-02T11:30:00+02:00", "mode": "-rw-r--r--", "mode_bits": "644", "size": 1024, "directory": False, "file": True, "symlink": False, "mime": "text/plain"},
                {"name": "plugins", "created": "2024-03-01T10:00:00Z", "modified": "2024-03-01T10:00:00Z", "mode": "drwxr-xr-x", "mode_bits": "755", "size": 4096, "directory": True, "file": False, "symlink": False, "mime": "inode/directory"},
                {"name": "odd"},
            ])
        if path.endswith("/files/compress"):
            return self._json(200, {"name": "archive-2024.tar.gz", "created": "2024-03-01T10:00:00Z", "modified": "2024-03-01T10:00:00Z", "mode": "-rw-r--r--", "mode_bits": "644", "size": 10, "directory": False, "file": True, "symlink": False, "mime": "application/gzip"})
        if self.command == "GET" and self.path.startswith("/api/system"):
            body = {"architecture": "amd64", "cpu_count": 4, "kernel_version": "6.1", "os": "linux", "version": "1.11.0"}
        elif self.command == "GET" and self.path.startswith("/api/servers/"):
            body = {"state": "offline", "is_suspended": False, "utilization": {"memory_bytes": 0, "memory_limit_bytes": 0, "cpu_absolute": 0, "network": {"rx_bytes": 0, "tx_bytes": 0}, "uptime": 0, "state": "offline", "disk_bytes": 0}}
        else:
            self.send_response(204)
            self.end_headers()
            return
        raw = json.dumps(body).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def _json(self, status, body):
        raw = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    do_GET = do_POST = do_PUT = do_PATCH = do_DELETE = _reply

    def log_message(self, fmt, *args):
        sys.stderr.write("wings: " + fmt % args + "\n")


if __name__ == "__main__":
    ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1]) if len(sys.argv) > 1 else 8099), Handler).serve_forever()
