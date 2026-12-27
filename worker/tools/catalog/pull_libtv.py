"""Run a single explicitly approved reference-image operation via the official LibTV CLI."""
import argparse
import base64
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import sqlite3
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit
from uuid import UUID

sys.path.insert(0, str(Path(__file__).resolve().parent))
from pull_copy import call

HOST = "libtv-res.liblib.art"
MAX = 1 << 20
TYPES = {"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif"}
# The child only receives its own credentials. No prompt, upload URL or token in argv.
LAUNCH = """
import json, runpy, sys
from pathlib import Path
script, *args = json.load(sys.stdin)
sys.path.insert(0, str(Path(script).parent))
sys.argv = [script, *args]
runpy.run_path(script, run_name='__main__')
"""


class Check(RuntimeError):
    """A local check failed or delivery status is unknown."""


def cli(scripts, name, *params):
    result = subprocess.run([sys.executable, "-IB", "-c", LAUNCH],
        input=json.dumps([str(scripts / (name + ".py")), *params]).encode(),
        env={"LIBTV_ACCESS_KEY": os.environ["LIBTV_ACCESS_KEY"], "LANG": "C.UTF-8"},
        stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=35)
    if result.returncode or len(result.stdout) > 4 * MAX:
        raise Check("Check LibTV operation and script compatibility. Do not send a second request.")
    return json.loads(result.stdout)


def fetch(url):
    u = urlsplit(url)
    if u.scheme != "https" or u.netloc != HOST or u.query or u.fragment:
        raise Check("Unexpected result location")
    conn = http.client.HTTPSConnection(HOST, timeout=10)
    try:
        conn.request("GET", u.path)
        response = conn.getresponse()
        data = response.read(MAX + 1)
        if response.status != 200 or not 0 < len(data) <= MAX:
            raise Check("Check image size or availability, then reconcile the same session")
        return data
    finally:
        conn.close()


def image_url(messages, source):
    urls = set()
    for m in messages:
        if m.get("role") == "assistant" and isinstance(m.get("content"), str):
            urls.update(re.findall(r"https://libtv-res\.liblib\.art/[\w./%-]+\.(?:png|jpg|jpeg)(?![\w?])", m["content"]))
    urls.discard(source)
    if len(urls) > 1:
        raise Check("Multiple images need manual review. No result was selected.")
    return next(iter(urls), None)


def consume(args, db):
    binding = "pull:" + args.device
    prompt = args.prompt.read_text().strip()
    if not 1 <= len(prompt) <= 2000 or prompt.startswith("-"):
        raise Check("Provide a trusted local image prompt")
    job = str(UUID(args.job))
    db.execute("""CREATE TABLE IF NOT EXISTS operations (
        id TEXT PRIMARY KEY, binding TEXT, session_id TEXT, source TEXT, output BLOB)""")
    step = call(args.port, "claim_job_step", {"binding": binding, "job_id": job}, True)
    if not step:
        return None
    if (step["job_id"] != job or step["node"]["binding"] != binding
            or step["node"]["capability"] != "libtv.image" or list(step["inputs"]) != ["image"]):
        raise Check("Lease differs from the approved job or image capability")
    lease = {k: step[k] for k in ("job_id", "operation_id", "lease_id")}
    op = str(UUID(step["operation_id"]))
    digest = hashlib.sha256(json.dumps([job, binding, step["inputs"], prompt]).encode()).hexdigest()
    row = db.execute("SELECT binding,session_id,source,output FROM operations WHERE id=?", (op,)).fetchone()

    def renew():
        call(args.port, "renew_job_step", lease, True)

    if row:
        original, sid, source, output = row
        if original != digest:
            raise Check("Restore the configuration of this operation")
    else:
        if step["reconcile"]:
            raise Check("This operation may have been submitted by another worker. Check its original journal.")
        src = call(args.port, "get_resource", {"resource_id": step["inputs"]["image"], "include_content": True})
        data = base64.b64decode(src["content_base64"], validate=True)
        if len(data) > MAX or hashlib.sha256(data).hexdigest() != src["sha256"]:
            raise Check("Invalid input attachment")
        renew()
        sid = str(UUID(cli(args.scripts, "create_session")["sessionId"]))
        renew()
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / ("reference." + TYPES[src["mime_type"]])
            path.write_bytes(data)
            source = cli(args.scripts, "upload_file", str(path))["url"]
        if not re.fullmatch(r"https://libtv-res\.liblib\.art/[\w./%-]+", source):
            raise Check("Unexpected upload destination")
        renew()
        # A crash between this commit and sending is uncertain and requires manual review.
        with db:
            db.execute("INSERT INTO operations VALUES(?,?,?,?,NULL)", (op, digest, sid, source))
        result = cli(args.scripts, "create_session", prompt + "\n参考图：" + source, "--session-id", sid)
        if result["sessionId"] != sid:
            raise Check("Check the original project before continuing")
        output = None

    deadline = time.monotonic() + args.timeout
    while not output:
        renew()
        url = image_url(cli(args.scripts, "query_session", sid)["messages"], source)
        if url:
            renew()
            output = fetch(url)
            with db:
                db.execute("UPDATE operations SET output=? WHERE id=?", (output, op))
        elif time.monotonic() >= deadline:
            raise Check("Pending operation " + op + ". Check the same session. Do not resubmit.")
        else:
            time.sleep(8)
    renew()
    return call(args.port, "complete_job_step",
                {**lease, "content_base64": base64.b64encode(output).decode("ascii")}, True)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--scripts", type=Path, required=True, help="Trusted official libtv-skill scripts directory")
    p.add_argument("--prompt", type=Path, required=True)
    p.add_argument("--job", required=True, help="Approved job UUID")
    p.add_argument("--device", default="libtv")
    p.add_argument("--port", default=18093, type=int)
    p.add_argument("--timeout", default=300, type=int)
    p.add_argument("--state", type=Path, default=Path(".worker-state/libtv.sqlite3"))
    p.add_argument("--approve-upload-and-charge", action="store_true")
    args = p.parse_args()
    if not args.approve_upload_and_charge:
        p.error("Reference upload and potential billing require --approve-upload-and-charge")
    if not all(os.environ.get(k) for k in ["CATALOG_WORKER_TOKEN", "LIBTV_ACCESS_KEY"]):
        p.error("Set both service credentials")
    if not 0 < args.port <= 65535 or not 0 < args.timeout <= 3600:
        p.error("Invalid port or timeout")
    args.scripts = args.scripts.resolve()
    if not all((args.scripts / (x + ".py")).is_file() for x in ("upload_file", "create_session", "query_session")):
        p.error("Missing official LibTV scripts")
    os.umask(0o077)
    args.state.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    db = sqlite3.connect(args.state)
    try:
        job = consume(args, db)
        print(job["job_id"] + " " + job["status"] if job else "No pending step for this job")
    except Check as e:
        raise SystemExit(str(e))
    except (ValueError, OSError, KeyError, TypeError, sqlite3.Error, subprocess.SubprocessError, http.client.HTTPException):
        raise SystemExit("Check lease and original LibTV session. No implicit resubmission.")
    finally:
        db.close()


if __name__ == "__main__":
    main()
