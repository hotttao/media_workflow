"""The local bridge exposes only Infra's back-channel API on the Docker network."""
import importlib.util
import io
import json
from types import SimpleNamespace
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

spec = importlib.util.spec_from_file_location("local", Path(__file__).with_name("0002_local.py"))
local = importlib.util.module_from_spec(spec)
spec.loader.exec_module(local)
ORIGIN = "http://172.20.0.1:18093"


class LocalTests(unittest.TestCase):
    def test_private_interface_only(self):
        self.assertEqual(str(local.bridge("172.20.0.1/16").ip), "172.20.0.1")
        for raw in ("172.20.0.1", "0.0.0.0/0", "172.20.0.1/8", "127.0.0.1/8",
                    "10.1.0.0/16", "192.168.8.255/24", "8.8.8.8/16", "::1/64"):
            with self.subTest(raw=raw), self.assertRaises(ValueError):
                local.bridge(raw)

    def test_independent_spec_and_preview(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(local.register.subprocess, "run") as cli:
            cli.return_value.returncode = 0
            root = Path(tmp) / "release"
            options = ["--gateway", "172.20.0.1/16"]
            self.assertEqual(local.main(["preview", *options, "--release-dir", str(root)]), 0)
            self.assertIn("--dry-run", cli.call_args.args[0])
            self.assertEqual(cli.call_args.kwargs["env"]["PLATFORM_URL"], "http://127.0.0.1:18000")
            self.assertEqual(local.main(["publish", *options, "--spec-only"]), 0)
            self.assertNotIn("--dry-run", cli.call_args.args[0])
            self.assertIn("--spec-only", cli.call_args.args[0])
            yaml = (root / "service.yaml").read_text()
        self.assertIn("id: media-workflow\n", yaml)
        self.assertIn("url: " + ORIGIN + "/mcp", yaml)
        self.assertIn("saas_url: " + ORIGIN + "/api", yaml)
        self.assertIn("ui_panel: media-workflow", yaml)
        self.assertNotIn("media-app", yaml)

    def test_consent_is_local_and_endpoints_are_pinned(self):
        doc = dict(issuer=local.LOCAL, authorization_endpoint=local.LOCAL + "/oauth/authorize",
                   registration_endpoint=local.LOCAL + "/oauth/register", token_endpoint=local.LOCAL + "/oauth/token",
                   revocation_endpoint=local.LOCAL + "/oauth/revoke")
        result = json.loads(local.metadata(json.dumps(doc), ORIGIN))
        self.assertEqual(result["authorization_endpoint"], local.LOCAL + "/oauth/authorize")
        self.assertEqual(result["token_endpoint"], ORIGIN + "/oauth/token")
        for key in doc:
            with self.subTest(key=key), self.assertRaises(ValueError):
                local.metadata(json.dumps({**doc, key: "https://other.test"}), ORIGIN)
        self.assertNotIn("/oauth/authorize", local.POST)
        self.assertNotIn("/api/session", local.POST)

    def relay(self, request, status, peer="172.20.0.9", error=None):
        server = SimpleNamespace(network=local.bridge("172.20.0.1/16").network, authority="172.20.0.1:18093")
        socket = Mock()
        socket.makefile.return_value = io.BytesIO(request.encode())
        with patch.object(local.http.client, "HTTPConnection") as conn:
            conn.return_value.request.side_effect = error
            res = conn.return_value.getresponse.return_value
            res.status = 200
            res.getheader.return_value = None
            res.read.side_effect = [b"{}", b""]
            local.Local(socket, (peer, 54321), server)
        self.assertTrue(socket.sendall.call_args_list[0].args[0].startswith(f"HTTP/1.0 {status} ".encode()))
        return conn

    def test_route_and_network_checks_before_forward(self):
        request = "POST /mcp HTTP/1.1\r\nHost: 172.20.0.1:18093\r\n"
        self.relay(request + "\r\n", 403, peer="172.21.0.2").assert_not_called()
        self.relay(request.replace("172.20.0.1", "localhost") + "\r\n", 403).assert_not_called()
        self.relay(request + "Origin: http://localhost\r\n\r\n", 403).assert_not_called()
        self.relay(request + "Authorization: a\r\nAuthorization: b\r\n\r\n", 400).assert_not_called()
        self.relay(request + "Content-Length: 2097153\r\n\r\n", 413).assert_not_called()
        self.relay(request.replace("/mcp", "/api/session") + "\r\n", 404).assert_not_called()
        self.relay(request + "\r\n", 502, error=ConnectionRefusedError())

    def test_protocol_headers_forwarded_without_platform_cookies(self):
        conn = self.relay("POST /mcp HTTP/1.1\r\nHost: 172.20.0.1:18093\r\nCookie: private=example\r\n"
                          "Mcp-Method: tools/call\r\nMcp-Name: get_resource\r\n"
                          "Authorization: Bearer example\r\nContent-Length: 2\r\n\r\n{}", 200)
        conn.assert_called_once_with("127.0.0.1", 18093, timeout=32)
        conn.return_value.request.assert_called_once_with("POST", "/mcp", b"{}", {
            "Authorization": "Bearer example", "Mcp-Method": "tools/call", "Mcp-Name": "get_resource"
        })

    def test_panel_session_and_catalog_through_bridge(self):
        for method, path in (("GET", "/api/session"), ("POST", "/api/catalog")):
            request = (f"{method} {path} HTTP/1.1\r\nHost: 172.20.0.1:18093\r\n"
                       "Cookie: private=example\r\nX-Workspace-ID: spoofed\r\n"
                       "Authorization: Bearer example\r\n")
            body = b"{}" if method == "POST" else b""
            conn = self.relay(request + f"Content-Length: {len(body)}\r\n\r\n" + body.decode(), 200)
            conn.return_value.request.assert_called_once_with(method, path, body, {"Authorization": "Bearer example"})
            self.relay(request + "\r\n", 403, peer="172.21.0.2").assert_not_called()
            self.relay(request.replace("172.20.0.1", "localhost") + "\r\n", 403).assert_not_called()
            self.relay(request + "Origin: http://localhost\r\n\r\n", 403).assert_not_called()
            self.relay(request + "Authorization: Bearer dup\r\n\r\n", 400).assert_not_called()
            self.relay(request + "Transfer-Encoding: chunked\r\n\r\n", 400).assert_not_called()

    def test_no_browser_login_logout_or_other_get_routes(self):
        for method, path, code in (("GET", "//api/session", 404), ("GET", "/api/catalog", 404), ("GET", "/api/session?x", 404),
                                   ("GET", "/api/session/", 404), ("GET", "/mcp", 404),
                                   ("POST", "/api/session", 404), ("DELETE", "/api/session", 501),
                                   ("HEAD", "/api/session", 501), ("PUT", "/api/catalog", 501)):
            self.relay(f"{method} {path} HTTP/1.1\r\nHost: 172.20.0.1:18093\r\n\r\n", code).assert_not_called()
