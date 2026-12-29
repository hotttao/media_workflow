"""Offline release tests. No network or platform credentials are required."""

import contextlib
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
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
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.bundle = self.root / "plugin.js"
        self.bundle.write_bytes(BUNDLE)
        self.enterContext(mock.patch.object(register, "ROOT", self.root))
        self.enterContext(mock.patch.object(register, "BUNDLE", self.bundle))
        self.cli = self.enterContext(mock.patch.object(register.subprocess, "run"))
        self.cli.return_value.returncode = 0

    def run_cli(self, expected, *flags):
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            status = register.main(ARGS + list(flags))
        for value in ENV.values():
            self.assertNotIn(value, out.getvalue() + err.getvalue())
        self.assertEqual(status, expected, err.getvalue())

    def test_default_offline_without_credentials(self):
        for i, args in enumerate(([], PLUGIN)):
            root = self.root / f"release{i}"
            self.run_cli(0, *args, "--release-dir", str(root))
            cmd, = self.cli.call_args.args
            self.assertEqual(cmd, ["infra", "service", "apply", "-f", str(root / "service.yaml"), "--dry-run"])
            self.assertEqual(self.cli.call_args.kwargs["env"], {"PLATFORM_URL": "https://platform.test"})
            yaml = (root / "service.yaml").read_text()
            self.assertIn("url: https://workflow.test:8443/mcp", yaml)
            self.assertIn("saas_url: https://workflow.test:8443/api", yaml)
            self.assertIn("ui_panel: media-workflow", yaml)
            for value in ["example.com", *ENV.values(), str(self.root)]:
                self.assertNotIn(value, yaml)
            if args:
                self.assertIn('plugin:\n  id: media-workflow-web\n  version: "1.2.3"\n'
                              '  lazy: true\n  bundle: ./dist/media-workflow.js\n', yaml)
                self.assertEqual((root / "dist/media-workflow.js").read_bytes(), BUNDLE)
            else:
                self.assertNotIn("plugin:", yaml)
                self.assertFalse((root / "dist").exists())

    def test_keep_exact_release_without_overwriting(self):
        root = self.root / "release"
        args = [*PLUGIN, "--release-dir", str(root)]
        self.run_cli(0, *args)
        self.bundle.write_bytes(BUNDLE + b"// another build")
        self.run_cli(1, *args, "--apply")
        self.assertEqual((root / "dist/media-workflow.js").read_bytes(), BUNDLE)
        self.cli.assert_called_once()

    def test_delegate_once_with_correct_credential_scope_and_clean_up(self):
        for flags, upload in (([], False), (PLUGIN, True), ([*PLUGIN, "--spec-only"], False)):
            with self.subTest(flags=flags):
                self.cli.reset_mock()
                with mock.patch.dict(register.os.environ, {"INFRA_CLI": "/opt/Infra CLI/infra"}):
                    self.run_cli(0, "--apply", *flags)
                self.cli.assert_called_once()
                cmd, = self.cli.call_args.args
                self.assertEqual(cmd[:4], ["/opt/Infra CLI/infra", "service", "apply", "-f"])
                self.assertFalse(Path(cmd[4]).parent.exists())
                self.assertEqual(cmd[5:], ["--spec-only"] if "--spec-only" in flags else [])
                env = self.cli.call_args.kwargs["env"]
                self.assertEqual(env["REGISTRATION_TOKEN"], ENV["REGISTRATION_TOKEN"])
                self.assertEqual(env.get("PLUGIN_ADMIN_TOKEN"), ENV["PLUGIN_ADMIN_TOKEN"] if upload else None)
                for value in ENV.values():
                    self.assertNotIn(value, repr(cmd))

    def test_no_bundle_needed_for_existing_panel(self):
        self.bundle.unlink()
        with mock.patch.dict(register.os.environ, {"PLATFORM_URL": "https://infra.test",
                                                   "REGISTRATION_TOKEN": ENV["REGISTRATION_TOKEN"]}, clear=True):
            self.assertEqual(register.main(["--service-origin", "https://workflow.test", "--apply"]), 0)
        self.assertEqual(self.cli.call_args.kwargs["env"]["PLATFORM_URL"], "https://infra.test")

    def test_failure_never_retries_or_exposes_exception(self):
        self.cli.return_value.returncode = 7
        self.run_cli(7, "--apply", *PLUGIN)
        self.cli.assert_called_once()
        self.cli.side_effect = OSError(ENV["REGISTRATION_TOKEN"])
        self.run_cli(1, "--apply", *PLUGIN)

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
        with mock.patch.object(register, "METADATA") as metadata:
            metadata.read_bytes.return_value = b'{"lazy":true,"owns":{"panels":[{"id":"other"}]}}'
            self.run_cli(1, "--apply", *PLUGIN)
        with mock.patch.object(register, "SPEC") as template:
            template.read_text.return_value = "apiVersion: nap.service/v1\nid: unexpected"
            self.run_cli(1, "--apply")
        for data in (b"", b"wrong entry", BUNDLE.replace(b'id:"media-workflow"', b'id:"other"')):
            self.bundle.write_bytes(data)
            self.run_cli(1, "--apply", *PLUGIN)
        self.bundle.rename(self.root / "other")
        self.bundle.symlink_to(self.root / "other")
        self.run_cli(1, "--apply", *PLUGIN)
        self.cli.assert_not_called()


@unittest.skipUnless(os.environ.get("INFRA_CLI"), "set INFRA_CLI and run build:plugin for the CLI check")
class BuiltPluginTests(unittest.TestCase):
    def test_real_cli_can_preview_the_built_bundle_on_the_local_bridge(self):
        command = [sys.executable, "-IB", str(Path(__file__).with_name("0002_local.py")),
                   "preview", "--gateway", "172.20.0.1/16", *PLUGIN]
        env = {"INFRA_CLI": os.environ["INFRA_CLI"], "PATH": os.environ["PATH"]}
        receipt = json.loads(subprocess.check_output(command, env=env, timeout=15))
        self.assertEqual(receipt["stage"], "dry-run")
        self.assertEqual(receipt["service_id"], "media-workflow")
        self.assertEqual(receipt["plugin"]["id"], "media-workflow-web")
        self.assertEqual(receipt["plugin"]["version"], "1.2.3")
        self.assertEqual(receipt["plugin"]["sha256"], hashlib.sha256(register.BUNDLE.read_bytes()).hexdigest())


if __name__ == "__main__":
    unittest.main()
