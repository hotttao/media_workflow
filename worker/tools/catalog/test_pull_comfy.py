"""Loopback fixtures only. No model or GPU is required."""
import base64
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import sqlite3
import sys
import tempfile
import threading
from types import SimpleNamespace
import unittest
from unittest.mock import patch
from uuid import uuid4

sys.path.insert(0, str(Path(__file__).resolve().parent))
import pull_comfy

PIXEL = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="


class Protocol(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def send_data(self, value):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(value if isinstance(value, bytes) else json.dumps(value).encode())

    def do_POST(self):
        state = self.server
        body = self.rfile.read(int(self.headers["Content-Length"]))
        if self.path == "/mcp":
            params = json.loads(body)["params"]
            item = params["arguments"]["items"][0]
            name = params["name"]
            if name == "claim_job_step":
                data = state.step
            elif name == "renew_job_step":
                state.renewed += 1
                data = state.step
            elif name == "get_resource":
                data = {"content_base64": PIXEL, "mime_type": "image/png",
                        "sha256": hashlib.sha256(base64.b64decode(PIXEL)).hexdigest()}
            elif name == "complete_job_step":
                state.receipts.append(item)
                if len(state.receipts) == 1:
                    return  # First acknowledgement lost after the write.
                data = {"job_id": state.step["job_id"], "status": "succeeded"}
            else:
                self.send_error(404)
                return
            self.send_data({"result": {"structuredContent": {"results": [{"data": data}]}}})
            return
        assert "Authorization" not in self.headers
        if self.path == "/upload/image":
            name = "workflow-" + state.step["operation_id"] + ".png"
            assert name.encode() in body
            self.send_data({"name": name, "type": "input"})
        elif self.path == "/prompt":
            state.prompts.append(json.loads(body))
            if state.drop_prompt:
                return
            self.send_data({"prompt_id": state.step["operation_id"]})
        else:
            self.send_error(404)

    def do_GET(self):
        state = self.server
        key = state.step["operation_id"]
        assert "Authorization" not in self.headers
        if self.path == "/history/" + key:
            image = {"filename": "result.png", "type": "output"}
            self.send_data({key: {"outputs": {"2": {"images": [image]}}}} if state.done else {})
        elif self.path.startswith("/view?"):
            self.send_data(base64.b64decode(PIXEL))
        else:
            self.send_error(404)


class TestComfy(unittest.TestCase):
    def setUp(self):
        server = self.server = ThreadingHTTPServer(("127.0.0.1", 0), Protocol)
        server.prompts, server.receipts = [], []
        server.done, server.drop_prompt, server.renewed = True, False, 0
        server.step = {
            "job_id": str(uuid4()), "operation_id": str(uuid4()), "lease_id": str(uuid4()),
            "inputs": {"image": str(uuid4())}, "reconcile": False,
            "node": {"binding": "pull:comfy", "capability": "comfy.image",
                     "params": {"url": "ignored", "path": "ignored", "prompt": "ignored"}},
        }
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        graph = Path(temp.name) / "trusted.json"
        graph.write_text(json.dumps({
            "1": {"class_type": "LoadImage", "inputs": {"image": "fixture.png"}},
            "2": {"class_type": "SaveImage", "inputs": {"images": ["1", 0]}},
        }))
        self.args = SimpleNamespace(port=server.server_port, comfy_port=server.server_port,
                                    device="comfy", capability="comfy.image", timeout=0,
                                    input="1", output="2", workflow=graph)
        self.db = sqlite3.connect(":memory:")
        self.addCleanup(self.db.close)
        env = patch.dict(os.environ, CATALOG_WORKER_TOKEN="fixture")
        env.start()
        self.addCleanup(env.stop)

    def test_success_and_receipt_retry(self):
        result = pull_comfy.consume(self.args, self.db)
        self.assertEqual(result["status"], "succeeded")
        self.assertEqual(len(self.server.prompts), 1)
        self.assertNotIn("ignored", json.dumps(self.server.prompts))
        self.assertEqual(self.server.renewed, 2)
        self.assertEqual(len(self.server.receipts), 2)
        self.assertEqual(self.server.receipts[0], self.server.receipts[1])
        self.assertEqual(self.server.receipts[0]["input"]["content_base64"], PIXEL)

    def test_unknown_does_not_submit_again(self):
        self.server.drop_prompt = True
        with self.assertRaises(pull_comfy.http.client.RemoteDisconnected):
            pull_comfy.consume(self.args, self.db)
        self.server.done = False
        with self.assertRaises(pull_comfy.Unknown):
            pull_comfy.consume(self.args, self.db)
        self.server.step.update(reconcile=True, lease_id=str(uuid4()))
        # A new worker with no local state is also restricted to history.
        self.db.execute("DELETE FROM prompts")
        with self.assertRaises(pull_comfy.Unknown):
            pull_comfy.consume(self.args, self.db)
        self.assertEqual(self.server.receipts, [])
        self.server.done = True
        self.assertEqual(pull_comfy.consume(self.args, self.db)["status"], "succeeded")
        self.assertEqual(len(self.server.prompts), 1)


if __name__ == "__main__":
    unittest.main()
