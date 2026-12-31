"""Release tests use no platform or real credentials."""

import base64
import contextlib
import hashlib
import http.server
import importlib.util
import io
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest import mock

spec = importlib.util.spec_from_file_location("register", Path(__file__).with_name("0001_register.py"))
register = importlib.util.module_from_spec(spec)
spec.loader.exec_module(register)

PREPARE = ["prepare", "--service-origin", "https://workflow.test:8443", "--version", "1.2.3"]
BUNDLE = b'window.tos.registerPanel({id:"media-workflow",hostApi:"nap.panel/v1",base:"/_saas/media-workflow"})'
ENV = {"REGISTRATION_TOKEN": "registration-secret", "PLUGIN_ADMIN_TOKEN": "plugin-secret",
       "SERVICE_CREDENTIAL": "service-secret", "PLATFORM_URL": "https://platform.test"}
DIGEST = "a" * 64


class RegistrationTests(unittest.TestCase):
    def setUp(self):
        self.enterContext(mock.patch.dict(register.os.environ, ENV, clear=True))
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.bundle = self.root / "plugin.js"
        self.bundle.write_bytes(BUNDLE)
        self.release = self.root / "release"
        self.flags = ["--release-dir", str(self.release)]
        self.enterContext(mock.patch.object(register, "ROOT", self.root))
        self.enterContext(mock.patch.object(register, "BUNDLE", self.bundle))
        self.cli = self.enterContext(mock.patch.object(register.subprocess, "run"))
        self.cli.return_value.returncode = 0

    def run_cli(self, expected, *flags):
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            status = register.main(list(flags))
        for value in ENV.values():
            self.assertNotIn(value, out.getvalue() + err.getvalue())
        self.assertEqual(status, expected, err.getvalue())
        return out.getvalue()

    def test_offline_snapshot_and_no_overwrite(self):
        with mock.patch.dict(register.os.environ, {}, clear=True):
            receipt = json.loads(self.run_cli(0, *PREPARE, *self.flags))
        digest = hashlib.sha256(BUNDLE).hexdigest()
        self.assertEqual(receipt, {"service_id": "media-workflow", "version": "1.2.3", "plugin_sha256": digest})
        yaml = (self.release / "service.yaml").read_text()
        self.assertTrue(yaml.startswith("apiVersion: nap.service/v2\nid: media-workflow\n"))
        self.assertIn("url: https://workflow.test:8443/mcp", yaml)
        self.assertIn("saas_url: https://workflow.test:8443/api", yaml)
        self.assertIn('ui_panel: media-workflow\nplugin:\n  id: media-workflow-web\n  version: "1.2.3"\n'
                      f'  lazy: true\n  bundle: ./dist/media-workflow.js\n  sha256: "{digest}"\n', yaml)
        for value in ["example.com", *ENV.values(), str(self.root), "client_id", "user_id", "bridge"]:
            self.assertNotIn(value, yaml)
        self.bundle.write_bytes(BUNDLE + b"// another build")
        self.run_cli(1, *PREPARE, *self.flags)
        self.assertEqual((self.release / "dist/media-workflow.js").read_bytes(), BUNDLE)
        self.cli.assert_not_called()

    def access(self, *exclude):
        self.run_cli(0, *PREPARE, *self.flags, *exclude)
        yaml = (self.release / "service.yaml").read_text()
        result = {}
        for row in yaml.split("  - source: ")[1:]:
            route, operations = row.split("    operations:\n")
            names = [line.strip().removeprefix("- ") for line in operations.splitlines()]
            self.assertEqual(len(names), len(set(names)))
            self.assertNotIn(route, result)
            result[route] = set(names)
        agent = result.pop("agent\n")
        hints = result.pop("panel\n    method: GET\n    path: /api/session\n")
        panel = result.pop("panel\n    method: POST\n    path: /api/catalog\n")
        app = result.pop("app\n    method: POST\n    path: /api/catalog\n", set())
        self.assertEqual(result, {})
        return agent, hints, panel, app

    def test_access_matches_catalog_and_separates_device_commands(self):
        agent, hints, panel, app = self.access()
        # Check the declarations against the tools installed by cmd/catalog,
        # including the runtime package's local wrapper around catalog.Define.
        tools = {}
        handler = Path(__file__).resolve().parents[3] / "workflow/biz/handler"
        for package in ("definition", "draft", "runtime", "assembly"):
            for path in (handler / package).glob("*.go"):
                if not path.name.endswith("_test.go"):
                    tools.update(re.findall(r'(?:catalog\.Define|tool)\("([a-z_]+)",\s*"[^"\n]*",\s*(true|false),',
                                            path.read_text()))
        reads = {name for name, write in tools.items() if write == "false"}
        devices = {"claim_job_step", "renew_job_step", "stage_job_video_part", "complete_job_step", "pause_job_step"}
        self.assertEqual(len(tools), 43)
        self.assertEqual(agent, reads | {"create_workflow_draft"})
        self.assertEqual(hints, {"session.read"} | (panel - reads))
        self.assertEqual(panel | app, tools.keys() - devices)
        self.assertEqual(panel, tools.keys() - devices - {
            "get_definition", "create_workflow_draft", "retain_resource", "release_resource",
            "invoke_workflow_capability", "assemble_clip",
        })
        self.assertEqual(app, (reads - {"list_workflow_recipes", "inspect_field_removal"}) | {
            "create_definition", "register_definition", "invoke_workflow_capability", "create_workflow_draft",
            "save_workflow_draft", "publish_workflow", "submit_job", "cancel_job", "import_resource",
            "retain_resource", "release_resource", "assemble_clip",
        })

    def test_exclusions_affect_only_requested_source_and_matching_hint(self):
        agent, hints, panel, app = self.access("--exclude", "agent:create_workflow_draft",
                                               "--exclude", "panel:save_workflow_draft",
                                               "--exclude", "app:assemble_clip")
        self.assertNotIn("create_workflow_draft", agent)
        self.assertNotIn("save_workflow_draft", panel | hints)
        self.assertIn("retry_job", hints & panel)
        self.assertTrue({"save_workflow_draft", "create_workflow_draft"} <= app)
        self.assertNotIn("assemble_clip", app)

    def test_read_only_panel_without_app(self):
        agent, hints, panel, app = self.access("--panel-read-only", "--exclude", "app")
        self.assertEqual(hints, {"session.read"})
        self.assertEqual(panel, agent - {"get_definition", "create_workflow_draft"})
        self.assertFalse(app)

    def test_online_commands_delegate_once_without_rebuilding(self):
        self.bundle.unlink()
        file = ["-f", str(self.release / "service.yaml")]
        service = ["--id", "media-workflow"]
        first = ["--base-version", "0", "--request-id", "build-1"]
        upgrade = ["--base-version", "1", "--request-id", "build-3", "--replace-version", "2",
                   "--confirm-digest", DIGEST]
        withdraw = ["--version", "2", "--digest", DIGEST]
        for action, flags, forwarded in [
            ("preview", self.flags, file),
            ("submit", self.flags + first, file + first),
            ("submit", self.flags + upgrade, file + upgrade),
            ("status", [], service),
            ("withdraw", withdraw, service + withdraw),
        ]:
            with self.subTest(action=action), mock.patch.dict(os.environ, {"INFRA_CLI": "/opt/Infra CLI/infra"}):
                self.cli.reset_mock()
                self.run_cli(0, action, *flags)
                self.cli.assert_called_once_with(["/opt/Infra CLI/infra", "service", action, *forwarded], check=False,
                                                 env={k: ENV[k] for k in ("PLATFORM_URL", "SERVICE_CREDENTIAL")})

    def test_no_implicit_write_confirmation_or_credentials_as_flags(self):
        for flags in (["submit", *self.flags], ["submit", *self.flags, "--base-version", "0"],
                      ["submit", *self.flags, "--request-id", "only"], ["withdraw", "--version", "2"],
                      ["status", "--service-credential", ENV["SERVICE_CREDENTIAL"]],
                      ["preview", *self.flags, "--apply"], [*PREPARE, *self.flags, "--spec-only"]):
            with self.subTest(flags=flags), contextlib.redirect_stderr(io.StringIO()) as err:
                with self.assertRaises(SystemExit):
                    register.main(flags)
                self.assertNotIn(ENV["SERVICE_CREDENTIAL"], err.getvalue())
        with mock.patch.dict(os.environ, {"SERVICE_CREDENTIAL": ""}):
            self.run_cli(1, "status")
        self.cli.assert_not_called()

    def test_failure_never_retries_or_exposes_exception(self):
        self.cli.return_value.returncode = 7
        self.run_cli(7, "submit", *self.flags, "--base-version", "1", "--request-id", "build")
        self.cli.assert_called_once()
        self.cli.side_effect = OSError(ENV["SERVICE_CREDENTIAL"])
        self.run_cli(1, "status")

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
        for version in ("v1\nunsafe", "x" * 65, "REPLACE_VERSION"):
            self.run_cli(1, *PREPARE[:-1], version, *self.flags)
        for exclude in ("agent:unknown", "app:claim_job_step", "panel:session.read"):
            self.run_cli(1, *PREPARE, *self.flags, "--exclude", exclude)
        with mock.patch.object(register, "METADATA") as metadata:
            metadata.read_bytes.return_value = b'{"lazy":true,"owns":{"panels":[{"id":"other"}]}}'
            self.run_cli(1, *PREPARE, *self.flags)
        with mock.patch.object(register, "SPEC") as template:
            template.read_text.return_value = "apiVersion: nap.service/v1\nid: unexpected"
            self.run_cli(1, *PREPARE, *self.flags)
        for data in (b"", b"wrong entry", BUNDLE.replace(b'id:"media-workflow"', b'id:"other"')):
            self.bundle.write_bytes(data)
            self.run_cli(1, *PREPARE, *self.flags)
        self.bundle.rename(self.root / "other")
        self.bundle.symlink_to(self.root / "other")
        self.run_cli(1, *PREPARE, *self.flags)
        self.assertFalse(self.release.exists())
        self.cli.assert_not_called()


@unittest.skipUnless(os.environ.get("INFRA_CLI"), "set INFRA_CLI and run build:plugin for the CLI check")
class BuiltPluginTests(unittest.TestCase):
    def test_real_cli_uses_same_bundle_for_preview_and_submission(self):
        received = []

        class Fixture(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_POST(self):
                data = self.rfile.read(int(self.headers.get("Content-Length", "0")))
                received.append((self.command, self.path, self.headers.get("Authorization"), data))
                state = {"preview": "preview", "withdraw": "withdrawn"}.get(self.path.split("/")[-1], "pending")
                self.send_response(200)
                self.end_headers()
                self.wfile.write(json.dumps({
                    "service_id": "media-workflow", "result": {"version": 1, "state": state, "digest": DIGEST},
                }).encode())

            do_GET = do_POST

        with tempfile.TemporaryDirectory() as tmp, http.server.HTTPServer(("127.0.0.1", 0), Fixture) as server:
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            root = Path(tmp) / "release"
            release = ["--release-dir", str(root)]
            env = {"INFRA_CLI": os.environ["INFRA_CLI"], "PATH": os.environ["PATH"],
                   "PLATFORM_URL": f"http://127.0.0.1:{server.server_port}", "SERVICE_CREDENTIAL": "fixture"}
            command = [sys.executable, "-IB", str(Path(__file__).with_name("0001_register.py"))]
            try:
                subprocess.check_output([*command[:2], str(Path(__file__).with_name("0002_local.py")),
                                         "prepare", "--gateway", "172.20.0.1/16", "--version", "1.2.3", *release],
                                        env={}, timeout=15)
                for args in (["preview", *release], ["submit", *release, "--base-version", "0", "--request-id", "one"],
                             ["status"], ["withdraw", "--version", "1", "--digest", DIGEST]):
                    result = json.loads(subprocess.check_output([*command, *args], env=env, timeout=15))
                    self.assertEqual(result["service_id"], "media-workflow")
                (root / "dist/media-workflow.js").write_bytes(BUNDLE + b"// changed")
                changed = subprocess.run([*command, "preview", *release], env=env, capture_output=True, timeout=15)
                self.assertNotEqual(changed.returncode, 0)
                self.assertIn(b"sha256", changed.stderr)
            finally:
                server.shutdown()
                thread.join()

        self.assertEqual([(method, path, auth) for method, path, auth, _ in received], [
            (method, "/services/v2/media-workflow/" + action, "Bearer fixture")
            for method, action in [("POST", "preview"), ("POST", "submit"), ("GET", "status"), ("POST", "withdraw")]
        ])
        preview, submit, status, withdraw = [data for *_, data in received]
        declaration = json.loads(preview)
        self.assertEqual(json.loads(submit), dict(declaration, base_version=0, request_id="one"))
        self.assertEqual(status, b"")
        self.assertEqual(json.loads(withdraw), {"version": 1, "digest": DIGEST})
        bundle = register.BUNDLE.read_bytes()
        self.assertEqual(base64.b64decode(declaration["plugin_base64"]), bundle)
        spec = declaration["spec"]
        self.assertIn("http://172.20.0.1:18093/mcp", spec)
        self.assertIn("http://172.20.0.1:18093/api", spec)
        self.assertIn(hashlib.sha256(bundle).hexdigest(), spec)
        self.assertNotIn("bundle:", spec)


if __name__ == "__main__":
    unittest.main()
