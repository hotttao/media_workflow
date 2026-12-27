"""Offline LibTV lease recovery checks. Never use real provider credentials."""
import base64
import hashlib
from pathlib import Path
import sqlite3
import sys
import tempfile
from types import SimpleNamespace
from unittest import TestCase, main
from unittest.mock import patch
from uuid import uuid4

sys.path.insert(0, str(Path(__file__).resolve().parent))
import pull_libtv as worker


class Provider(TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        prompt = Path(tmp.name) / "prompt"
        prompt.write_text("生成一张产品图")
        self.db = sqlite3.connect(":memory:")
        self.addCleanup(self.db.close)
        self.args = SimpleNamespace(port=18093, prompt=prompt, device="demo", job=str(uuid4()), scripts=Path(tmp.name), timeout=1)
        self.step = dict(job_id=self.args.job, operation_id=str(uuid4()), lease_id=str(uuid4()), inputs={"image": "ref"},
                         node={"capability": "libtv.image", "binding": "pull:demo"}, reconcile=False)
        self.sid = str(uuid4())
        self.sent = self.uploads = 0
        self.receipt_lost = self.send_lost = False

    def remote(self, port, method, item, write=False):
        if method == "claim_job_step":
            self.assertEqual(item["job_id"], self.args.job)
            return self.step
        if method == "get_resource":
            return {"mime_type": "image/png", "sha256": hashlib.sha256(b"ref").hexdigest(), "content_base64": "cmVm"}
        if method == "complete_job_step":
            self.assertEqual(base64.b64decode(item["content_base64"]), b"result")
            if self.receipt_lost:
                raise TimeoutError
            return {"status": "succeeded"}
        self.assertEqual(method, "renew_job_step")

    def cli(self, scripts, name, *args):
        if name == "create_session":
            if args:
                self.assertEqual(args[-1], self.sid)
                self.sent += 1
                if self.send_lost:
                    raise TimeoutError
            return {"sessionId": self.sid}
        if name == "upload_file":
            self.uploads += 1
            return {"url": "https://libtv-res.liblib.art/test/ref.png"}
        self.assertEqual((name, args), ("query_session", (self.sid,)))
        return {"messages": [{"role": "assistant", "content": "![closeup](https://libtv-res.liblib.art/test/result.png)"}]}

    def run_once(self):
        with patch.object(worker, "call", self.remote), patch.object(worker, "cli", self.cli), \
                patch.object(worker, "fetch", return_value=b"result"):
            return worker.consume(self.args, self.db)

    def test_lost_submit(self):
        self.send_lost = True
        with self.assertRaises(TimeoutError):
            self.run_once()
        self.step["reconcile"] = True
        self.assertEqual(self.run_once()["status"], "succeeded")
        self.assertEqual((self.sent, self.uploads), (1, 1))

    def test_lost_receipt(self):
        self.receipt_lost = True
        with self.assertRaises(TimeoutError):
            self.run_once()
        self.receipt_lost = False
        self.step["reconcile"] = True
        self.assertEqual(self.run_once()["status"], "succeeded")
        self.assertEqual((self.sent, self.uploads), (1, 1))

    def test_unknown_or_mismatched_job(self):
        self.step["reconcile"] = True
        with self.assertRaises(worker.Check):
            self.run_once()
        self.step.update(reconcile=False, job_id=str(uuid4()))
        with self.assertRaises(worker.Check):
            self.run_once()
        self.assertEqual((self.sent, self.uploads), (0, 0))

    def test_bad_location(self):
        with self.assertRaises(worker.Check):
            worker.fetch("https://not.example.org/image.png")
        self.assertIsNone(worker.image_url([{"role": "user", "content": "https://libtv-res.liblib.art/test/a.png"}], ""))


if __name__ == "__main__":
    main()
