"""Claim one automatic image step and deliver its result via the pinned image-use web bridge."""
import argparse
import base64
import hashlib
import io
import json
import os
from pathlib import Path
import re
import signal
import stat
import subprocess
import sys
import time
from uuid import UUID

sys.path.insert(0, str(Path(__file__).resolve().parent))
from pull_copy import call

BRIDGE = Path(__file__).resolve().parents[1] / "image_use_bridge.py"
BINDING = "pull:chatgpt-auto"
CAPABILITY = "chatgpt.image.auto"
ACCOUNT = "MEDIA_IMAGE_USE_ACCOUNT_SHA256"
BROWSER = "MEDIA_IMAGE_USE_BROWSER_ID"
MAX = 1 << 20
PIXELS = 12_000_000
TYPES = {"image/png": "png", "image/jpeg": "jpg"}


class Check(RuntimeError):
    """Safe diagnostics. Provider payloads and upstream logs stay private."""


def private(directory):
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    info = directory.lstat()
    if directory.resolve() != directory or not stat.S_ISDIR(info.st_mode) or info.st_mode & 0o077:
        raise Check("Use a private state directory (0700) without symlinks")


def bridge(args, action, request=None, *, renew=None, deadline=None):
    command = [sys.executable, "-IB", str(BRIDGE), action, "--backend", "web",
               "--root", str(args.state / "image-use"), "--input-root", str(args.state / "inputs"),
               "--upstream", str(args.upstream), "--size", "auto", "--web-model", "Instant,Auto",
               "--project", "", "--timeout", str(args.timeout)]
    # The Catalog token and prompt must never enter a browser command line.
    keys = ("PATH", "HOME", "USER", "LOGNAME", "LANG", "DISPLAY", "WAYLAND_DISPLAY",
            "DBUS_SESSION_BUS_ADDRESS", "XDG_RUNTIME_DIR", "XDG_CONFIG_HOME", "XDG_DATA_HOME",
            "XDG_CACHE_HOME", ACCOUNT, BROWSER)
    env = {name: os.environ[name] for name in keys if name in os.environ}
    body = json.dumps(request or {}).encode()
    if deadline is None:
        deadline = time.monotonic() + 45
    with subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                          start_new_session=True, env=env) as proc:
        try:
            while True:
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise Check(f"image-use {action} timed out. Recover the original operation only")
                try:
                    raw, _ = proc.communicate(body, timeout=min(15, remaining))
                    break
                except subprocess.TimeoutExpired:
                    # communicate resumes the same child, including a partial stdin write.
                    body = None
                    if renew:
                        renew()
        finally:
            if proc.poll() is None:
                try:
                    os.killpg(proc.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
    try:
        reply = json.loads(raw) if len(raw) <= 65536 else None
    except ValueError:
        reply = None
    if proc.returncode or not isinstance(reply, dict) or reply.get("ok") is not True:
        raise Check(f"image-use {action} unconfirmed. Check the original ledger and browser binding")
    return reply


def references(args, folder, inputs, renew):
    paths = []
    for port in sorted(inputs):
        renew()
        rid = inputs[port]
        src = call(args.port, "get_resource", {"resource_id": rid, "include_content": True})
        data = base64.b64decode(src["content_base64"], validate=True)
        if (src["resource_id"] != rid or src["mime_type"] not in TYPES or not 0 < len(data) <= MAX
                or hashlib.sha256(data).hexdigest() != src["sha256"]):
            raise Check("Input attachment identity, size or digest mismatch")
        path = folder / (port + "." + TYPES[src["mime_type"]])
        with path.open("xb") as output:
            output.write(data)
        paths.append(str(path))
    return paths


def delivery(data, media_type):
    from PIL import Image, ImageOps

    with Image.open(io.BytesIO(data), formats=("PNG", "JPEG", "WEBP")) as source:
        pixels = source.width * source.height
        if (pixels > 40_000_000 or getattr(source, "is_animated", False)
                or Image.MIME.get(source.format) != media_type):
            raise Check("Invalid image format, frame count or dimensions")
        source.load()
        if media_type in TYPES and len(data) <= MAX and pixels <= PIXELS:
            return data
        # Keep the bridge's original intact. Only the Catalog copy is flattened
        # and encoded for the 1 MiB / 12 MP delivery contract.
        image = ImageOps.exif_transpose(source)
        if pixels > PIXELS:
            scale = (PIXELS / pixels) ** 0.5
            image.thumbnail((max(1, int(image.width * scale)), max(1, int(image.height * scale))),
                            Image.Resampling.LANCZOS)
        if "A" in image.getbands() or "transparency" in image.info:
            rgba = image.convert("RGBA")
            image = Image.new("RGB", rgba.size, "white")
            image.paste(rgba, mask=rgba.getchannel("A"))
        else:
            image = image.convert("RGB")
        while True:
            for quality in (94, 88, 80, 72):
                output = io.BytesIO()
                image.save(output, "JPEG", quality=quality, optimize=True)
                if output.tell() <= MAX:
                    return output.getvalue()
            image.thumbnail((max(1, image.width * 3 // 4), max(1, image.height * 3 // 4)), Image.Resampling.LANCZOS)


def verified_image(args, key, result):
    path = args.state / "image-use" / key / "output.png"
    if (result.get("generation_key") != key or result.get("path") != str(path)
            or path.resolve() != path):
        raise Check("Image path or generation key mismatch")
    info = path.lstat()
    if (not stat.S_ISREG(info.st_mode) or info.st_mode & 0o077
            or not 0 < info.st_size <= 64 * MAX or result.get("size") != info.st_size):
        raise Check("Invalid private image file")
    data = path.read_bytes()
    sha = hashlib.sha256(data).hexdigest()
    if result.get("sha256") != sha or result.get("artifact_id") != "image-" + sha:
        raise Check("Image artifact digest mismatch")
    return delivery(data, result["media_type"])


def consume(args):
    for directory in (args.state, args.state / "image-use", args.state / "inputs"):
        private(directory)
    bridge(args, "init")
    if bridge(args, "preflight").get("ready") is not True:
        raise Check("ChatGPT relay is not ready. Check the selected browser, account and composer")
    queue = {"binding": BINDING}
    if args.job_id:
        queue["job_id"] = args.job_id
    step = call(args.port, "claim_job_step", queue, True)
    if not step:
        return None
    lease = {k: step[k] for k in ("job_id", "operation_id", "lease_id")}
    node, inputs = step["node"], step["inputs"]
    prompt = node.get("prompt")
    if ((args.job_id and lease["job_id"] != args.job_id)
            or any(str(UUID(value)) != value for value in lease.values())
            or node.get("binding") != BINDING or node.get("capability") != CAPABILITY
            or node.get("automatic_image") is not True or node.get("interactive_image") or node.get("video_definition_id")
            or not isinstance(prompt, str) or not prompt.strip() or len(prompt) > 7500 or "\0" in prompt
            or not isinstance(inputs, dict) or len(inputs) > 4
            or sorted(inputs) != [f"image_{i+1:02d}" for i in range(len(inputs))]
            or any(str(UUID(rid)) != rid for rid in inputs.values())):
        raise Check("Claim does not match the requested automatic image job or ordered image inputs")

    def renew():
        active = call(args.port, "renew_job_step", lease, True)
        if any(active.get(k) != value for k, value in lease.items()):
            raise Check("Lease changed. Stop and check the original operation")

    # Never derive a new generation identity from a replacement lease or new configuration.
    key = hashlib.sha256(("media-workflow:image-use:" + lease["operation_id"]).encode()).hexdigest()
    identity = [lease["job_id"], node, inputs, os.environ[ACCOUNT], os.environ[BROWSER]]
    fingerprint = hashlib.sha256(json.dumps(identity, sort_keys=True).encode()).hexdigest()
    folder = args.state / "inputs" / key
    intent = folder / "intent.sha256"
    lookup = bridge(args, "lookup", {"key": key}, renew=renew)
    if lookup.get("state") == "absent":
        if step.get("reconcile") is not False or folder.exists():
            raise Check("Original image-use operation missing. Do not resubmit on a new lease")
        folder.mkdir(mode=0o700)
        images = references(args, folder, inputs, renew)
        with intent.open("x") as record:
            record.write(fingerprint)
            record.flush()
            os.fsync(record.fileno())
        renew()
        deadline = time.monotonic() + args.timeout + 30
        submitted = bridge(args, "submit", {"key": key, "prompt": prompt, "images": images},
                           renew=renew, deadline=deadline)
        if submitted.get("reference") != key:
            raise Check("image-use submit reference mismatch. Do not resubmit")
    elif lookup.get("state") == "found" and lookup.get("reference") == key:
        if not intent.is_file() or intent.read_text() != fingerprint:
            raise Check("Original job, browser or account does not match the saved operation")
        deadline = time.monotonic() + args.timeout
    else:
        raise Check("Unexpected image-use lookup response. Do not resubmit")

    while time.monotonic() < deadline:
        renew()
        result = bridge(args, "observe", {"key": key}, renew=renew, deadline=deadline)
        if result.get("state") == "succeeded":
            data = verified_image(args, key, result)
            renew()
            return call(args.port, "complete_job_step", {
                **lease, "content_base64": base64.b64encode(data).decode(), "evidence_kind": "worker_generated",
            }, True)
        if result.get("state") == "needs_human":
            call(args.port, "pause_job_step", {**lease, "reason": "result_unknown"}, True)
            raise Check("Image job paused. Inspect the original conversation before taking further action")
        if result.get("state") != "generating":
            raise Check("Original image-use conversation needs review. No output delivered")
        time.sleep(min(10, max(0, deadline - time.monotonic())))
    raise Check("Image result pending. Reclaim this job using the same private state, never submit a second prompt")


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--port", type=int, default=18093)
    parser.add_argument("--job-id", type=UUID, help="Only claim this approved job UUID")
    parser.add_argument("--state", required=True, type=Path, help="Persistent private directory for this worker")
    parser.add_argument("--upstream", type=Path, default=os.environ.get("MEDIA_WORKER_IMAGE_USE_CLI"))
    parser.add_argument("--timeout", type=int, default=600, help="Generation timeout in seconds (30–1800)")
    args = parser.parse_args()
    if not 0 < args.port <= 65535 or not 30 <= args.timeout <= 1800:
        parser.error("Invalid port or timeout")
    if not args.upstream or not args.upstream.is_file():
        parser.error("Supply the pinned image-use executable via --upstream or MEDIA_WORKER_IMAGE_USE_CLI")
    if (not os.environ.get("CATALOG_WORKER_TOKEN") or not os.environ.get(BROWSER)
            or not re.fullmatch("[0-9a-f]{64}", os.environ.get(ACCOUNT, ""))):
        parser.error(f"Set CATALOG_WORKER_TOKEN, {BROWSER} and {ACCOUNT}")
    try:
        from PIL import Image
    except ImportError:
        parser.error("Install Pillow in the Worker environment before claiming jobs")
    os.umask(0o077)
    args.job_id = str(args.job_id) if args.job_id else None
    args.state = args.state.absolute()
    args.upstream = args.upstream.resolve()
    try:
        job = consume(args)
    except Check as error:
        raise SystemExit(str(error)) from None
    except (OSError, ValueError, KeyError, TypeError, AttributeError, subprocess.SubprocessError, Image.DecompressionBombError):
        raise SystemExit("Invalid lease, local state or image. Check the original job before recovery") from None
    print(job["job_id"] + " " + job["status"] if job else "No pending job")


if __name__ == "__main__":
    main()
