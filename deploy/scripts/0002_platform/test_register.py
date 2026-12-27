"""Offline release tests. No network or platform credentials are required."""

import contextlib
from email import policy
from email.parser import BytesParser
import importlib.util
import io
import json
from pathlib import Path
import unittest
from unittest import mock

spec = importlib.util.spec_from_file_location("register", Path(__file__).with_name("0001_register.py"))
register = importlib.util.module_from_spec(spec)
spec.loader.exec_module(register)

ARGS = ["--service-origin", "https://workflow.test:8443", "--platform-url", "https://platform.test"]
PLUGIN = ["--plugin", "--version", "1.2.3"]
BUNDLE = b'window.tos.registerPanel({id:"media-workflow",base:"/_saas/media-workflow"})'
ENV = {"REGISTRATION_TOKEN": "registration-secret", "PLUGIN_ADMIN_TOKEN": "plugin-secret"}


class RegistrationTests(unittest.TestCase):
    def setUp(self):
        self.enterContext(mock.patch.dict(register.os.environ, ENV, clear=True))
        self.file = self.enterContext(mock.patch.object(register, "BUNDLE"))
        self.file.open.return_value.__enter__.return_value.read.return_value = BUNDLE
        self.https = self.enterContext(mock.patch.object(register.http.client, "HTTPSConnection", create=True))
        self.http = self.enterContext(mock.patch.object(register.http.client, "HTTPConnection"))

    def run_cli(self, expected, *flags):
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            status = register.main(ARGS + list(flags))
        for value in ENV.values():
            self.assertNotIn(value, out.getvalue() + err.getvalue())
        self.assertEqual(status, expected, err.getvalue())
        return out.getvalue(), err.getvalue()

    def replies(self, *items):
        responses = []
        for status, body in items:
            response = mock.Mock(status=status)
            response.read.return_value = json.dumps(body).encode()
            responses.append(response)
        self.https.return_value.getresponse.side_effect = responses

    def test_default_offline_without_credentials(self):
        with mock.patch.dict(register.os.environ, {}, clear=True):
            for args in ([], PLUGIN):
                yaml, log = self.run_cli(0, *args)
                self.assertIn("url: https://workflow.test:8443/mcp", yaml)
                self.assertIn("saas_url: https://workflow.test:8443/api", yaml)
                self.assertNotIn("example.com", yaml)
                self.assertEqual("sha256=" in log, bool(args))
        self.https.assert_not_called()
        self.http.assert_not_called()

    def test_origin_must_be_explicit_and_safe(self):
        for invalid in ("https://workflow.example.com", "https://EXAMPLE.com.", "http://service.test",
                        "https://name:pass@host.test", "https://platform.test/api", "https://host.test?q",
                        "https://host.test#frag", "https://host.test\n", "https://host.test:65536", "file:///tmp"):
            with self.subTest(origin=invalid), self.assertRaises(register.ReleaseError):
                register.origin(invalid)
        self.assertEqual(register.origin("http://[::1]:9090/"), "http://[::1]:9090")
        self.assertEqual(register.origin("https://workflow.test:443"), "https://workflow.test")
        self.assertEqual(register.origin("http://127.0.0.1"), "http://127.0.0.1")

    def test_fail_before_network(self):
        for flags in (["--plugin"], ["--version", "v1"], ["--plugin", "--version", "v1\nunsafe"],
                      ["--plugin", "--version", "x" * 65]):
            self.run_cli(1, "--apply", *flags)
        with mock.patch.dict(register.os.environ, {"REGISTRATION_TOKEN": "token"}, clear=True):
            self.run_cli(1, "--apply", *PLUGIN)
        with mock.patch.object(register, "METADATA") as metadata:
            metadata.read_bytes.return_value = b'{"lazy":true,"owns":{"panels":[{"id":"other"}]}}'
            self.run_cli(1, "--apply", *PLUGIN)
        with mock.patch.object(register, "SPEC") as template:
            template.read_text.return_value = "apiVersion: nap.service/v1\nid: unexpected"
            self.run_cli(1, "--apply")
        for data in (b"", b"wrong entry", BUNDLE.replace(b'id:"media-workflow"', b'id:"other"')):
            self.file.open.return_value.__enter__.return_value.read.return_value = data
            self.run_cli(1, "--apply", *PLUGIN)
        self.https.assert_not_called()

    def test_no_insecure_fallback_when_tls_unavailable(self):
        with mock.patch.object(register.http.client, "HTTPSConnection", None):
            self.run_cli(1, "--apply")
        self.http.assert_not_called()

    def test_spec_only_without_plugin_credentials(self):
        self.replies((200, {"changed": False}))
        with mock.patch.dict(register.os.environ, {"REGISTRATION_TOKEN": ENV["REGISTRATION_TOKEN"]}, clear=True):
            rendered, log = self.run_cli(0, "--apply")
        self.file.open.assert_not_called()
        self.assertIn("unchanged", log)
        self.https.return_value.request.assert_called_once_with(
            "PUT", "/services/v1/spec", body=rendered.encode(),
            headers={"Authorization": "Bearer registration-secret", "Content-Type": "application/yaml"}
        )

    def test_upload_multipart_and_separate_credentials(self):
        self.replies((200, [{"id": register.PLUGIN_ID, "version": "1.1.0"}]),
                     (200, {"changed": True}),
                     (200, {"id": register.PLUGIN_ID, "version": "1.2.3", "lazy": True, "bundle_size": len(BUNDLE)}))
        self.run_cli(0, "--apply", *PLUGIN)
        preflight, put, upload = self.https.return_value.request.call_args_list
        self.assertEqual(preflight.args, ("GET", "/api/plugins/admin/list"))
        self.assertEqual(preflight.kwargs["headers"], {"x-plugin-admin-token": "plugin-secret"})
        self.assertEqual(put.args, ("PUT", "/services/v1/spec"))
        self.assertNotIn("x-plugin-admin-token", put.kwargs["headers"])
        self.assertEqual(upload.args, ("POST", "/api/plugins/admin"))
        headers = upload.kwargs["headers"]
        self.assertNotIn("Authorization", headers)
        self.assertEqual(headers["x-plugin-admin-token"], "plugin-secret")
        raw = f'Content-Type: {headers["Content-Type"]}\r\n\r\n'.encode() + upload.kwargs["body"]
        parts = BytesParser(policy=policy.default).parsebytes(raw)
        fields = {p.get_param("name", header="content-disposition"): p.get_payload(decode=True)
                  for p in parts.iter_parts()}
        self.assertEqual(fields["id"], b"media-workflow-web")
        self.assertEqual(fields["version"], b"1.2.3")
        self.assertEqual(fields["bundle"], BUNDLE)
        self.assertEqual(json.loads(fields["metadata"]), json.loads(register.METADATA.read_bytes()))

    def test_existing_version_aborts_before_put(self):
        self.replies((200, [{"id": register.PLUGIN_ID, "version": "1.2.3"}]))
        self.run_cli(1, "--apply", *PLUGIN)
        self.assertEqual(self.https.return_value.request.call_count, 1)

    def test_no_redirect_no_failure_body_or_secret_logging(self):
        self.replies((307, {"echo": ENV["REGISTRATION_TOKEN"]}))
        self.run_cli(1, "--apply")
        self.assertEqual(self.https.return_value.request.call_count, 1)
        self.https.return_value.request.side_effect = OSError(ENV["REGISTRATION_TOKEN"])
        self.run_cli(1, "--apply")

    def test_partial_release_reports_the_completed_step(self):
        self.replies((200, []), (200, {"changed": True}), (403, {"echo": ENV["PLUGIN_ADMIN_TOKEN"]}))
        _, log = self.run_cli(1, "--apply", *PLUGIN)
        self.assertIn("ServiceSpec changed", log)
        self.assertIn("POST /api/plugins/admin returned HTTP 403", log)
        self.assertEqual(self.https.return_value.request.call_count, 3)


if __name__ == "__main__":
    unittest.main()
