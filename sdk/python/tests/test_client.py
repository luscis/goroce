import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import tempfile
import threading
import unittest
from unittest.mock import patch

from goroce import APIError, Client


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        code, data, headers = 200, b"", {}
        if self.path.startswith("/api/v1/devices?"):
            data = json.dumps([self.path, self.headers["Authorization"]]).encode()
        elif self.path == "/api/v1/performance/stream":
            data = b': keepalive\n\ndata: {"ID":1}\n\ndata: [2,\ndata: 3]\n\n'
        elif self.path == "/api/v1/session":
            data = json.dumps(self.headers["Authorization"]).encode()
        elif self.path == "/api/v1/operations":
            code, headers = 302, {"Location": "/api/v1/session"}
        else:
            code = 404
        self.reply(code, data, headers)

    def do_POST(self):
        data = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        if self.path == "/api/v1/devices/9/scan":
            self.reply(502, b"unknown host", {"X-GoRoCE-Host-Key": '{"Challenge":"abc"}'})
        elif self.path == "/api/v1/join-scripts":
            self.reply(200, b"\xff\x00")
        elif self.path == "/api/v1/tokens":
            self.reply(201, data)
        else:
            self.reply(404)

    def do_DELETE(self):
        self.reply(204 if self.path == "/api/v1/join-scripts/node%20%23" else 404)

    def reply(self, code, data=b"", headers=None):
        self.send_response(code)
        for name, value in (headers or {}).items():
            self.send_header(name, value)
        self.end_headers()
        self.wfile.write(data)


class ClientTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        cls.addClassCleanup(server.server_close)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        cls.addClassCleanup(thread.join)
        cls.addClassCleanup(server.shutdown)
        cls.url = "http://127.0.0.1:%d" % server.server_port
        cls.client = Client(cls.url, token="test")

    def test_catalog(self):
        catalog = Path(__file__).resolve().parents[3] / "cmd/goroce/api.txt"
        reference = (catalog.parents[2] / "docs/api-reference.md").read_text(encoding="utf-8")
        rows = [row for row in reference.splitlines() if row.startswith("| `")]
        self.assertEqual(len(rows), len(catalog.read_text().splitlines()))
        with patch.object(self.client, "_request") as transport:
            for line in catalog.read_text().splitlines():
                name, method, path, *flags = line.split()
                with self.subTest(name=name):
                    row = next(r for r in rows if r.startswith(f"| `{method} {path}` |"))
                    self.assertEqual(row.split("|")[2].strip().strip("`").split()[0], name)
                    self.assertIn(f"`{name.replace('-', '_')}(", row)
                    args = [9] if "{id}" in path else ["node-1"] if "{name}" in path else []
                    kwargs = {"query": {"q": "x"}}
                    if "json" in flags:
                        args.append({"test": True})
                        kwargs["body"] = args[-1]
                    for flag in ("stream", "binary"):
                        if flag in flags:
                            kwargs[flag] = True
                    getattr(self.client, name.replace("-", "_"))(*args, query=kwargs["query"])
                    transport.assert_called_once_with(method, path.format(id=9, name="node-1"), **kwargs)
                    transport.reset_mock()

    def test_transport(self):
        self.assertEqual(self.client.list_devices(query={"q": ["A&B", "a b"]}),
                         ["/api/v1/devices?q=A%26B&q=a+b", "Bearer test"])
        self.assertEqual(Client(self.url, session="s").get_session(), "Session s")
        payload = {"Name": "巡检", "Days": 7, "Permissions": ["scan"]}
        self.assertEqual(self.client.issue_token(payload), payload)
        self.assertIsNone(self.client.revoke_join_script("node #"))
        self.assertEqual(self.client.issue_join_scripts([{"Name": "node-1", "Target": "10.20.0.21"}]), b"\xff\x00")
        self.assertEqual(list(self.client.stream_performance()), [{"ID": 1}, [2, 3]])

    def test_failures(self):
        with self.assertRaises(APIError) as err:
            self.client.scan_device(9)
        self.assertEqual(err.exception.status, 502)
        self.assertEqual(err.exception.host_key, {"Challenge": "abc"})
        with self.assertRaises(APIError) as err:
            self.client.list_operations()
        self.assertEqual(err.exception.status, 302)
        with self.assertRaises(ValueError):
            Client("http://controller.example", token="test")
        with self.assertRaises(ValueError):
            self.client.download_node()
        with self.assertRaises(ValueError):
            self.client.revoke_join_script("../node")
        with self.assertRaises(ValueError):
            self.client.scan_device(0)

    def test_token_file(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "token"
            path.write_text("private\n")
            path.chmod(0o600)
            client = Client(self.url, token_file=path)
            self.assertEqual(client.list_devices(query={"q": "x"})[1], "Bearer private")
            path.chmod(0o644)
            with self.assertRaises(ValueError):
                Client(self.url, token_file=path)
