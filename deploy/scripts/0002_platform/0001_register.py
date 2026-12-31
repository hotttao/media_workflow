"""Stage an offline Workflow release, or run one online infra service v2 command."""

import argparse
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import sys
from urllib.parse import urlsplit


ROOT = Path(__file__).resolve().parents[3]
SPEC = ROOT / "deploy/0001_platform/0001_service.yaml"
METADATA = ROOT / "deploy/0001_platform/0002_plugin.json"
BUNDLE = ROOT / "ui_workflow/dist/catalog-plugin/media-workflow.js"
MAX_BUNDLE = 20 << 20


class ReleaseError(Exception):
    """Only safe, operator-facing messages may be printed."""


def origin(raw):
    """Require an origin, excluding userinfo, paths, placeholders and controls."""
    if not raw.isascii() or re.search(r"[\s\x00-\x1f\x7f@?#%\\]", raw):
        raise ReleaseError("Invalid origin")
    try:
        url = urlsplit(raw)
        host, port = url.hostname, url.port
    except ValueError:
        raise ReleaseError("Invalid origin") from None
    if not host or url.path not in ("", "/") or url.netloc.endswith(":") or port == 0:
        raise ReleaseError("Expected an origin without a path")
    try:
        ip = ipaddress.ip_address(host)
    except ValueError:
        if len(host) > 253 or not all(
            re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", label)
            for label in host.split(".")
        ):
            raise ReleaseError("Invalid host") from None
        if host == "example.com" or host.endswith(".example.com"):
            raise ReleaseError("Replace the example.com placeholder") from None
        loopback = host == "localhost"
    else:
        loopback = ip.is_loopback
        host = f"[{ip}]" if ip.version == 6 else str(ip)
    if url.scheme != "https" and not (url.scheme == "http" and loopback):
        raise ReleaseError("HTTPS required except for loopback tests")
    default = 443 if url.scheme == "https" else 80
    return f"{url.scheme}://{host}" + (f":{port}" if port and port != default else "")


def unique_object(pairs):
    if len(dict(pairs)) != len(pairs):
        raise ReleaseError("Duplicate JSON keys")
    return dict(pairs)


def select_operations(access, exclude, read_only):
    # Only render the checked-in block lists. Infra validates the complete YAML
    # during preview. Filtering a panel write also removes its GET hint.
    rows = access.split("  - source: ")
    if len(rows) != 5 or rows[0]:
        raise ReleaseError("Unexpected access template")
    excluded = set(exclude)
    known = set()
    selected = []
    for row in rows[1:]:
        header, _, operations = row.partition("    operations:\n")
        source = header.partition("\n")[0]
        if not re.fullmatch(r"(?:      - [a-z][a-z_.0-9]+\n)+", operations):
            raise ReleaseError("Unexpected operation list")
        names = [line.removeprefix("      - ") for line in operations.splitlines()]
        known.update(f"{source}:{name}" for name in names if name != "session.read")
        if source == "app" and "app" in excluded:
            known.add("app")
            continue
        if read_only and source == "panel" and "session.read" in names:
            excluded.update(f"panel:{name}" for name in names if name != "session.read")
        kept = [name for name in names if f"{source}:{name}" not in excluded]
        if kept:
            selected.append("  - source: " + header + "    operations:\n")
            selected.extend(f"      - {name}\n" for name in kept)
    if not excluded <= known:
        raise ReleaseError("Expected --exclude SOURCE:OPERATION from the template")
    return "".join(selected)


def prepare(args, service):
    version = args.version
    if not re.fullmatch(r"[A-Za-z0-9._+-]{1,64}", version) or version == "REPLACE_VERSION":
        raise ReleaseError("Specify a valid panel plugin version")
    try:
        template = SPEC.read_text(encoding="utf-8")
        metadata = json.loads(METADATA.read_bytes(), object_pairs_hook=unique_object)
        if not BUNDLE.is_file() or BUNDLE.is_symlink() or not BUNDLE.resolve().is_relative_to(ROOT):
            raise ReleaseError("Expected a regular local plugin bundle")
        with BUNDLE.open("rb") as file:
            bundle = file.read(MAX_BUNDLE + 1)
    except (OSError, ValueError, RecursionError):
        raise ReleaseError("Check the release files and run npm --prefix ui_workflow run build:plugin") from None
    panel = {"id": "media-workflow", "label": "Media Workflow"}
    if not isinstance(metadata, dict) or metadata.get("lazy") is not True or metadata != {
        "lazy": True, "owns": {"panels": [panel]}
    }:
        raise ReleaseError("Invalid lazy panel metadata")
    if not 0 < len(bundle) <= MAX_BUNDLE:
        raise ReleaseError("Plugin bundle must be nonempty and at most 20 MiB")
    markers = (b"window.tos", b"registerPanel", b"/_saas/media-workflow", b"nap.panel/v1")
    if not all(part in bundle for part in markers) or not re.search(
        rb"""\bid\s*:\s*["']media-workflow["']""", bundle
    ):
        raise ReleaseError("Expected the media-workflow workspace panel bundle")

    header, _, access = template.partition("access:\n")
    if (not header.startswith("apiVersion: nap.service/v2\nid: media-workflow\n")
            or header.count("https://workflow.example.com") != 2
            or header.count('version: "REPLACE_VERSION"') != 1):
        raise ReleaseError("Unexpected Media Workflow ServiceSpec template")
    digest = hashlib.sha256(bundle).hexdigest()
    header = header.replace("https://workflow.example.com", service).replace("REPLACE_VERSION", version)
    # Pin these exact bytes. The generic CLI checks plugin.sha256 before upload.
    operations = select_operations(access, args.exclude, args.panel_read_only)
    spec = header + f'  sha256: "{digest}"\naccess:\n' + operations
    root = args.release_dir
    try:
        root.mkdir(mode=0o700)
        (root / "dist").mkdir()
        (root / "dist/media-workflow.js").write_bytes(bundle)
        (root / "service.yaml").write_text(spec, encoding="utf-8")
    except FileExistsError:
        raise ReleaseError("Use a new release directory. Existing releases cannot be overwritten.") from None
    except OSError:
        raise ReleaseError("Cannot create the release files. Check the output directory.") from None
    print(json.dumps({"service_id": "media-workflow", "version": version, "plugin_sha256": digest}))
    return 0


def publish(args, platform):
    credential = os.environ.get("SERVICE_CREDENTIAL", "")
    if not re.fullmatch(r"[!-~]+", credential):
        raise ReleaseError("Set SERVICE_CREDENTIAL in the publishing environment")
    env = {k: os.environ[k] for k in ("PATH", "SSL_CERT_FILE", "SSL_CERT_DIR") if k in os.environ}
    env.update(PLATFORM_URL=platform, SERVICE_CREDENTIAL=credential)
    cmd = [os.environ.get("INFRA_CLI", "infra"), "service", args.action]
    if args.action in ("preview", "submit"):
        cmd.extend(["-f", str(args.release_dir / "service.yaml")])
    else:
        cmd.extend(["--id", "media-workflow"])
    if args.action == "submit":
        cmd.extend(["--base-version", str(args.base_version), "--request-id", args.request_id])
        if args.replace_version is not None:
            cmd.extend(["--replace-version", str(args.replace_version)])
        if args.confirm_digest is not None:
            cmd.extend(["--confirm-digest", args.confirm_digest])
    elif args.action == "withdraw":
        cmd.extend(["--version", str(args.version), "--digest", args.digest])
    try:
        # Preserve the complete status and exit code. Never auto-confirm or retry.
        return subprocess.run(cmd, env=env, check=False).returncode
    except OSError:
        raise ReleaseError("Check the infra executable (INFRA_CLI).") from None


def release_options(actions, *, local=False):
    stage = actions.add_parser("prepare", help="Create a new review directory offline", allow_abbrev=False)
    if not local:
        stage.add_argument("--service-origin", required=True, help="Workflow origin hosting /api and /mcp")
    stage.add_argument("--version", required=True, help="Plugin version for this build")
    stage.add_argument("--exclude", action="append", default=[], metavar="SOURCE:OPERATION",
                       help="Repeat to omit commands, e.g. agent:create_workflow_draft. Use app to omit all App access")
    stage.add_argument("--panel-read-only", action="store_true", help="Omit panel writes and their session hints")
    online = {}
    for action in ("preview", "submit", "status", "withdraw"):
        parser = actions.add_parser(action, help=f"Run infra service {action} online", allow_abbrev=False)
        if not local:
            parser.add_argument("--platform-url", default=os.environ.get("PLATFORM_URL", ""), help="Platform origin")
        online[action] = parser
    for parser in (stage, online["preview"], online["submit"]):
        parser.add_argument("--release-dir", type=Path, required=True, help="Directory containing service.yaml and dist/")
    submit = online["submit"]
    submit.add_argument("--base-version", required=True, type=int, help="Current service version, 0 for first release")
    submit.add_argument("--request-id", required=True, help="Stable ID for this submission")
    submit.add_argument("--replace-version", type=int, help="Pending version to replace")
    submit.add_argument("--confirm-digest", help="Reviewed impact digest from preview")
    online["withdraw"].add_argument("--version", required=True, type=int, help="Pending service version")
    online["withdraw"].add_argument("--digest", required=True, help="Pending service digest")
    return stage


def parse(cli, argv):
    args, extra = cli.parse_known_args(argv)
    if extra:
        cli.error("Unexpected arguments. Supply credentials through environment variables only.")
    if args.action == "submit" and (
        args.base_version < 0 or (args.replace_version is not None and args.replace_version <= 0)
    ):
        cli.error("Invalid base or replacement version")
    if args.action == "withdraw" and args.version <= 0:
        cli.error("Expected a positive pending version")
    return args


def main(argv=None):
    cli = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    release_options(cli.add_subparsers(dest="action", required=True))
    args = parse(cli, argv)
    try:
        if args.action == "prepare":
            return prepare(args, origin(args.service_origin))
        return publish(args, origin(args.platform_url))
    except ReleaseError as exc:
        print(f"Release failed. {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
