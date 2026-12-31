"""Exercise Catalog leases and the real bridge ledger with no network or browser."""
import base64
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch
from uuid import uuid4

sys.path.insert(0, str(Path(__file__).resolve().parent))
import pull_image_use as worker
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import image_use_bridge as ledger

try:
    from PIL import Image
except ImportError:
    Image = None

ENV = {worker.ACCOUNT: "a" * 64, worker.BROWSER: "fixture-browser",
       "CATALOG_WORKER_TOKEN": "worker-secret", "SERVICE_CREDENTIAL": "publisher-secret"}


def picture(fmt, size=(4, 4), **options):
    data = io.BytesIO()
    Image.new("RGB", size, "orange").save(data, fmt, **options)
    return data.getvalue()


@unittest.skipIf(Image is None, "Install Pillow to exercise image delivery")
class AutomaticImage(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch.dict(os.environ, ENV, clear=True))
        self.addCleanup(os.umask, os.umask(0o077))
        state = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.args = SimpleNamespace(state=state, port=18093, job_id=str(uuid4()), timeout=30)
        self.step = dict(job_id=self.args.job_id, operation_id=str(uuid4()), lease_id=str(uuid4()), reconcile=False,
                         inputs={}, node=dict(binding=worker.BINDING, capability=worker.CAPABILITY,
                                              automatic_image=True, prompt="测试生成"))
        self.sent = []
        self.result = picture("PNG")
        self.receipts = []
        self.refs = {}
        self.observations = []
        self.calls = self.enterContext(patch.object(worker, "call", side_effect=self.catalog))
        self.enterContext(patch.object(worker, "bridge", side_effect=self.bridge))
        self.enterContext(patch.object(ledger, "run_generation", side_effect=self.generate))

    def catalog(self, port, method, data, write=False):
        self.assertEqual(port, self.args.port)
        self.assertEqual(write, method != "get_resource")
        if method == "claim_job_step":
            expected = {"binding": "pull:chatgpt-auto"}
            if self.args.job_id:
                expected["job_id"] = self.args.job_id
            self.assertEqual(data, expected)
            return self.step
        if method == "get_resource":
            self.assertTrue(data["include_content"])
            return self.refs[data["resource_id"]]
        for key in ("operation_id", "job_id", "lease_id"):
            self.assertEqual(data[key], self.step[key])
        if method == "complete_job_step":
            self.assertEqual(data["evidence_kind"], "worker_generated")
            self.receipts.append(base64.b64decode(data["content_base64"], validate=True))
            return {"job_id": self.step["job_id"], "status": "succeeded"}
        if method == "pause_job_step":
            self.assertEqual(data["reason"], "result_unknown")
            return {"status": "paused"}
        self.assertEqual(method, "renew_job_step")
        return self.step

    def bridge(self, args, action, request=None, **kwargs):
        if action == "preflight":
            return {"ready": True}
        if action == "observe" and self.observations:
            return self.observations.pop()
        config = SimpleNamespace(action=action, root=args.state / "image-use", input_root=args.state / "inputs",
                                 size="auto", web_model="Instant,Auto", project="")
        return ledger.dispatch(config, request or {})

    def generate(self, args, request, folder):
        self.sent.append(request)
        self.original = folder / "output.png"
        self.original.write_bytes(self.result)
        ledger.seal(folder)

    def reclaim(self):
        self.step.update(lease_id=str(uuid4()), reconcile=True)

    def test_text_only_exact_copy_and_no_job_filter(self):
        self.args.job_id = None
        self.assertEqual(worker.consume(self.args)["status"], "succeeded")
        self.assertEqual(self.sent[0]["images"], [])
        self.assertEqual(self.sent[0]["prompt"], self.step["node"]["prompt"])
        self.assertEqual(self.receipts, [self.result])

    def test_four_references_remain_ordered(self):
        images = []
        for i in range(4, 0, -1):
            rid = str(uuid4())
            data = picture("JPEG", (i, 2))
            self.refs[rid] = dict(resource_id=rid, content_base64=base64.b64encode(data).decode(),
                                  sha256=hashlib.sha256(data).hexdigest(), mime_type="image/jpeg")
            self.step["inputs"][f"image_{i:02d}"] = rid
            images.insert(0, data)
        self.result = images[0]
        worker.consume(self.args)
        self.assertEqual([Path(path).read_bytes() for path in self.sent[0]["images"]], images)
        self.assertEqual(self.receipts, [self.result])

    def test_reject_wrong_job_mode_or_inputs(self):
        node = self.step["node"]
        for change in (dict(job_id=str(uuid4())), dict(node={**node, "automatic_image": False}),
                       dict(node={**node, "interactive_image": True}), dict(node={**node, "capability": "other"}),
                       dict(node={**node, "binding": "pull:other"}), dict(node={**node, "prompt": " "}),
                       dict(inputs={"image_02": str(uuid4())}),
                       dict(inputs={f"image_{i:02d}": str(uuid4()) for i in range(1, 6)})):
            with self.subTest(change=change), patch.dict(self.step, change), self.assertRaises(worker.Check):
                worker.consume(self.args)
        self.assertFalse(self.sent)

    def test_bad_input_never_reaches_browser(self):
        rid = str(uuid4())
        self.step["inputs"] = {"image_01": rid}
        self.refs[rid] = dict(resource_id=rid, content_base64="YQ==", mime_type="image/png", sha256="x")
        with self.assertRaises(worker.Check):
            worker.consume(self.args)
        self.assertFalse(self.sent)

    def test_unknown_reclaim_or_changed_payload_never_resubmits(self):
        self.reclaim()
        with self.assertRaisesRegex(worker.Check, "missing"):
            worker.consume(self.args)
        self.step["reconcile"] = False
        worker.consume(self.args)
        self.reclaim()
        self.step["node"]["prompt"] = "different"
        with self.assertRaisesRegex(worker.Check, "does not match"):
            worker.consume(self.args)
        self.assertEqual(len(self.sent), 1)

    def test_lost_completion_resends_only_the_artifact_under_new_lease(self):
        def lost(*args):
            result = self.catalog(*args)
            if args[1] == "complete_job_step":
                raise TimeoutError
            return result

        self.calls.side_effect = lost
        with self.assertRaises(TimeoutError):
            worker.consume(self.args)
        self.reclaim()
        self.calls.side_effect = self.catalog
        worker.consume(self.args)
        self.assertEqual(self.receipts, [self.result, self.result])
        self.assertEqual(len(self.sent), 1)

    def test_oversized_png_returns_jpeg_but_keeps_the_original(self):
        self.result = picture("PNG", (1000, 800), compress_level=0)
        self.assertGreater(len(self.result), worker.MAX)
        worker.consume(self.args)
        self.assertEqual(self.original.read_bytes(), self.result)
        self.assertLessEqual(len(self.receipts[0]), worker.MAX)
        with Image.open(io.BytesIO(self.receipts[0])) as copy:
            self.assertEqual((copy.format, copy.size), ("JPEG", (1000, 800)))

    def test_timeout_recovers_by_observation_only(self):
        self.observations.append({"state": "generating"})
        clock = [0]
        with patch.object(worker.time, "monotonic", side_effect=lambda: clock[0]), \
                patch.object(worker.time, "sleep", side_effect=lambda _: clock.__setitem__(0, 100)):
            with self.assertRaisesRegex(worker.Check, "pending"):
                worker.consume(self.args)
        self.assertFalse(self.receipts)
        self.reclaim()
        worker.consume(self.args)
        self.assertEqual(len(self.sent), 1)
        self.assertEqual(self.receipts, [self.result])

    def test_needs_human_pauses_job_without_sending_result(self):
        self.observations.append({"state": "needs_human"})
        with self.assertRaisesRegex(worker.Check, "paused"):
            worker.consume(self.args)
        self.assertEqual(self.calls.call_args.args[1], "pause_job_step")
        self.assertFalse(self.receipts)

    def test_missing_browser_preflight_does_not_claim(self):
        with patch.object(worker, "bridge", return_value={"ready": False}):
            with self.assertRaisesRegex(worker.Check, "not ready"):
                worker.consume(self.args)
        self.calls.assert_not_called()

    def test_foreign_lookup_reference_never_submits(self):
        def wrong_reference(args, action, request=None, **kwargs):
            if action == "lookup":
                return {"state": "found", "reference": "f" * 64}
            return self.bridge(args, action, request, **kwargs)

        with patch.object(worker, "bridge", side_effect=wrong_reference):
            with self.assertRaisesRegex(worker.Check, "lookup"):
                worker.consume(self.args)
        self.assertFalse(self.sent)

    def test_changed_account_cannot_claim_a_previous_result(self):
        worker.consume(self.args)
        self.reclaim()
        with patch.dict(os.environ, {worker.ACCOUNT: "b" * 64}):
            with self.assertRaisesRegex(worker.Check, "does not match"):
                worker.consume(self.args)
        self.assertEqual(len(self.sent), 1)
        self.assertEqual(len(self.receipts), 1)

    def test_reject_mismatched_artifact(self):
        self.observations.append({"state": "succeeded", "generation_key": "f" * 64})
        with self.assertRaisesRegex(worker.Check, "mismatch"):
            worker.consume(self.args)
        self.assertFalse(self.receipts)


class BridgeProcess(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch.dict(os.environ, ENV, clear=True))
        self.args = SimpleNamespace(state=Path("/private"), upstream=Path("/mock/image-use"), timeout=60)
        self.popen = self.enterContext(patch.object(subprocess, "Popen"))
        self.child = self.popen.return_value.__enter__.return_value
        self.child.returncode = 0
        self.child.communicate.side_effect = [subprocess.TimeoutExpired("bridge", 15), (b'{"ok":true}', None)]

    def test_heartbeat_reuses_one_process_and_keeps_credentials_separate(self):
        renew = Mock()
        worker.bridge(self.args, "submit", {"prompt": "private-prompt"}, renew=renew)
        renew.assert_called_once()
        self.popen.assert_called_once()
        env = self.popen.call_args.kwargs["env"]
        self.assertEqual(env, {key: ENV[key] for key in (worker.ACCOUNT, worker.BROWSER)})
        self.assertNotIn("private-prompt", repr(self.popen.call_args))
        first, second = self.child.communicate.call_args_list
        self.assertEqual(json.loads(first.args[0]), {"prompt": "private-prompt"})
        self.assertIsNone(second.args[0])

    def test_stale_lease_stops_bridge_process_group(self):
        self.child.poll.return_value = None
        with patch.object(worker.os, "killpg") as kill, self.assertRaises(SystemExit):
            worker.bridge(self.args, "submit", renew=Mock(side_effect=SystemExit("stale")))
        kill.assert_called_once_with(self.child.pid, worker.signal.SIGKILL)
        self.popen.assert_called_once()


if __name__ == "__main__":
    unittest.main()
