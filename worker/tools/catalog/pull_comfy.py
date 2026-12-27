"""Run one approved, local ComfyUI API workflow for a leased image step."""
import argparse
import base64
import hashlib
import http.client
import json
import os
from pathlib import Path
import sqlite3
import sys
import time
from urllib.parse import urlencode
from uuid import UUID, uuid4

# Isolated execution (-I) excludes this trusted sibling module from sys.path.
sys.path.insert(0, str(Path(__file__).resolve().parent))
from pull_copy import call

MAX = 1 << 20
EXTENSIONS = {"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif"}


class Unknown(RuntimeError):
    """A result could still arrive. Never submit another prompt implicitly."""


def local(port, path, body=None, mime="application/json", image=False):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=8)
    try:
        conn.request("GET" if body is None else "POST", path, body, {"Content-Type": mime})
        reply = conn.getresponse()
        if reply.status != 200:
            raise Unknown(f"ComfyUI HTTP {reply.status}. Check operation before retrying.")
        raw = reply.read(MAX + 1)
        if len(raw) > MAX:
            raise Unknown("ComfyUI response exceeds 1 MiB")
        return raw if image else json.loads(raw)
    finally:
        conn.close()


def upload(port, operation, resource):
    data = base64.b64decode(resource["content_base64"], validate=True)
    mime = resource["mime_type"]
    if mime not in EXTENSIONS or len(data) > MAX or hashlib.sha256(data).hexdigest() != resource["sha256"]:
        raise ValueError("invalid input attachment")
    name = f"workflow-{operation}.{EXTENSIONS[mime]}"
    boundary = uuid4().hex
    body = (
        f'--{boundary}\r\nContent-Disposition: form-data; name="image"; filename="{name}"\r\n'
        f"Content-Type: {mime}\r\n\r\n"
    ).encode() + data + f"\r\n--{boundary}--\r\n".encode()
    uploaded = local(port, "/upload/image", body, f"multipart/form-data; boundary={boundary}")
    if uploaded["name"] != name or uploaded.get("subfolder") or uploaded.get("type") != "input":
        raise Unknown("Unexpected ComfyUI upload destination")
    return name


def load_graph(args):
    raw = args.workflow.read_bytes()
    if len(raw) > MAX:
        raise ValueError("API workflow exceeds 1 MiB")
    graph = json.loads(raw)
    if (graph[args.input]["class_type"] != "LoadImage"
            or not isinstance(graph[args.input]["inputs"]["image"], str)
            or graph[args.output]["class_type"] != "SaveImage"):
        raise ValueError("Select one LoadImage input and one SaveImage output")
    binding = json.dumps([args.comfy_port, args.input, args.output, args.capability, args.device])
    return graph, hashlib.sha256(binding.encode() + raw).hexdigest()


def result(port, prompt, output):
    record = local(port, "/history/" + prompt).get(prompt)
    if not record:
        return None
    if record.get("status", {}).get("status_str") == "error":
        return {"failed": True}
    images = record["outputs"][output]["images"]
    if len(images) != 1 or images[0]["type"] != "output":
        raise Unknown("Expected exactly one output image")
    name, folder = images[0]["filename"], images[0].get("subfolder", "")
    if (not name or "/" in name or "\\" in name or "\\" in folder
            or folder.startswith("/") or ".." in folder.split("/") or name in (".", "..")):
        raise Unknown("Unexpected output location")
    query = urlencode({"filename": name, "subfolder": folder, "type": "output"})
    data = local(port, "/view?" + query, image=True)
    return {"content_base64": base64.b64encode(data).decode("ascii")}


def consume(args, db):
    graph, config = load_graph(args)
    db.execute("CREATE TABLE IF NOT EXISTS prompts (operation TEXT PRIMARY KEY, config TEXT, prompt TEXT)")
    binding = "pull:" + args.device
    step = call(args.port, "claim_job_step", {"binding": binding}, True)
    if not step:
        return None
    if (step["node"]["capability"] != args.capability or step["node"]["binding"] != binding
            or list(step["inputs"]) != ["image"]):
        raise Unknown("Queue does not match the configured capability and single image port")
    lease = {k: step[k] for k in ("job_id", "operation_id", "lease_id")}
    op = str(UUID(lease["operation_id"]))
    saved = db.execute("SELECT config,prompt FROM prompts WHERE operation=?", (op,)).fetchone()
    if saved and config != saved[0]:
        raise Unknown("Restore the local workflow used for the original operation")
    prompt = saved[1] if saved else op
    call(args.port, "renew_job_step", lease, True)
    if not saved and not step["reconcile"]:
        src = call(args.port, "get_resource", {
            "resource_id": step["inputs"]["image"], "include_content": True,
        })
        graph[args.input]["inputs"]["image"] = upload(args.comfy_port, op, src)
        call(args.port, "renew_job_step", lease, True)
        # Persist intent before /prompt. On crashes or lost replies, look up the
        # same UUID via /history, even for old servers with no deduplication.
        with db:
            db.execute("INSERT INTO prompts VALUES(?,?,?)", (op, config, op))
        body = json.dumps({"prompt": graph, "prompt_id": op, "client_id": op}).encode()
        response = local(args.comfy_port, "/prompt", body)
        prompt = str(UUID(response["prompt_id"]))
        with db:
            db.execute("UPDATE prompts SET prompt=? WHERE operation=?", (prompt, op))

    deadline = time.monotonic() + args.timeout
    renew = time.monotonic() + 20
    while True:
        if time.monotonic() >= renew:
            call(args.port, "renew_job_step", lease, True)
            renew = time.monotonic() + 20
        receipt = result(args.comfy_port, prompt, args.output)
        if receipt is not None:
            return call(args.port, "complete_job_step", {**lease, **receipt}, True)
        if time.monotonic() >= deadline:
            raise Unknown(f"No confirmed result for {prompt}. Never resubmit automatically.")
        time.sleep(1)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--workflow", type=Path, required=True, help="Trusted API-format JSON")
    parser.add_argument("--input", required=True, help="LoadImage node ID")
    parser.add_argument("--output", required=True, help="SaveImage node ID")
    parser.add_argument("--comfy-port", type=int, default=8188)
    parser.add_argument("--port", type=int, default=18093)
    parser.add_argument("--device", default="comfy")
    parser.add_argument("--capability", default="comfy.image")
    parser.add_argument("--timeout", type=int, default=300)
    parser.add_argument("--state", type=Path, default=Path(".worker-state/comfy.sqlite3"))
    args = parser.parse_args()
    if not (0 < args.port <= 65535 and 0 < args.comfy_port <= 65535 and 1 <= args.timeout <= 3600):
        parser.error("Invalid port or timeout")
    os.umask(0o077)
    args.state.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    db = sqlite3.connect(args.state)
    try:
        job = consume(args, db)
        print(job["job_id"] + " " + job["status"] if job else "No pending jobs")
    except (Unknown, OSError, ValueError, KeyError, TypeError, sqlite3.Error, http.client.HTTPException) as exc:
        if isinstance(exc, Unknown):
            raise SystemExit(str(exc))
        raise SystemExit("Check local configuration, lease and ComfyUI history. No implicit resubmission.")
    finally:
        db.close()


if __name__ == "__main__":
    main()
