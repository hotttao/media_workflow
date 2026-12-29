"""Prepare Media Workflow for infra service apply. Only --apply contacts the platform."""

import argparse
from contextlib import nullcontext
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
from urllib.parse import urlsplit


ROOT = Path(__file__).resolve().parents[3]
SPEC = ROOT / "deploy/0001_platform/0001_service.yaml"
METADATA = ROOT / "deploy/0001_platform/0002_plugin.json"
BUNDLE = ROOT / "ui_workflow/dist/catalog-plugin/media-workflow.js"
PLUGIN_ID = "media-workflow-web"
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


def load_release(service, version):
    # This is a renderer for the checked-in template only. Fail closed when its
    # shape changes rather than trying to parse general YAML with the stdlib.
    try:
        template = SPEC.read_text(encoding="utf-8")
        if version:
            metadata = json.loads(METADATA.read_bytes(), object_pairs_hook=unique_object)
            if not BUNDLE.is_file() or BUNDLE.is_symlink() or not BUNDLE.resolve().is_relative_to(ROOT):
                raise ReleaseError("Expected a regular local plugin bundle")
            with BUNDLE.open("rb") as file:
                bundle = file.read(MAX_BUNDLE + 1)
    except (OSError, ValueError, RecursionError):
        raise ReleaseError("Check the release files and run npm --prefix ui_workflow run build:plugin") from None
    shape = (
        r"apiVersion: nap\.service/v1\nid: media-workflow\nlabel: Media Workflow\n"
        r"description: [\w ，、。.\-]+\ngroup: Tools\nmcp:\n"
        r"  url: https://workflow\.example\.com/mcp\n"
        r"saas_url: https://workflow\.example\.com/api\nui_panel: media-workflow\n?"
    )
    if not re.fullmatch(shape, template):
        raise ReleaseError("Unexpected Media Workflow ServiceSpec template")
    spec = template.replace("https://workflow.example.com", service).encode()
    if not version:
        return spec, None
    panel = {"id": "media-workflow", "label": "Media Workflow"}
    if not isinstance(metadata, dict) or metadata.get("lazy") is not True or metadata != {
        "lazy": True, "owns": {"panels": [panel]}
    }:
        raise ReleaseError("Invalid lazy panel metadata")
    if not 0 < len(bundle) <= MAX_BUNDLE:
        raise ReleaseError("Plugin bundle must be nonempty and at most 20 MiB")
    # Sanity check the intended entry point without executing provider code.
    markers = (b"window.tos", b"registerPanel", b"/_saas/media-workflow")
    if not all(part in bundle for part in markers) or not re.search(
        rb"""\bid\s*:\s*["']media-workflow["']""", bundle
    ):
        raise ReleaseError("Expected the media-workflow workspace panel bundle")
    declaration = (
        f"plugin:\n  id: {PLUGIN_ID}\n  version: {json.dumps(version)}\n"
        "  lazy: true\n  bundle: ./dist/media-workflow.js\n"
    )
    return spec.rstrip(b"\n") + b"\n" + declaration.encode(), bundle


def release_options(cli):
    cli.add_argument("--plugin", action="store_true", help="Include the independently built UI bundle")
    cli.add_argument("--version", help="Plugin version, required with --plugin")
    cli.add_argument("--spec-only", action="store_true", help="Submit a reference without installing the plugin")
    cli.add_argument("--release-dir", type=Path, help="Keep the declaration and bundle together in a new directory")


def release(platform, service, args, apply):
    if args.plugin != (args.version is not None) or (
        args.plugin and not re.fullmatch(r"[A-Za-z0-9._+-]{1,64}", args.version)
    ):
        raise ReleaseError("Use --plugin together with --version and a valid plugin version")

    spec, bundle = load_release(service, args.version)
    inherit = ["PATH", "SSL_CERT_FILE", "SSL_CERT_DIR"]
    if apply:
        inherit.append("REGISTRATION_TOKEN")
        if args.plugin and not args.spec_only:
            inherit.append("PLUGIN_ADMIN_TOKEN")
    env = {name: os.environ[name] for name in inherit if name in os.environ}
    env["PLATFORM_URL"] = platform

    # The CLI resolves bundle relative to service.yaml. Stage only the bytes
    # checked above, never a symlink back into the build tree.
    try:
        if args.release_dir:
            args.release_dir.mkdir(mode=0o700)
            directory = nullcontext(args.release_dir)
        else:
            directory = tempfile.TemporaryDirectory(prefix="media-workflow-")
        with directory as folder:
            root = Path(folder)
            if bundle is not None:
                (root / "dist").mkdir()
                (root / "dist/media-workflow.js").write_bytes(bundle)
            manifest = root / "service.yaml"
            manifest.write_bytes(spec)
            command = [os.environ.get("INFRA_CLI", "infra"), "service", "apply", "-f", str(manifest)]
            if not apply:
                command.append("--dry-run")
            if args.spec_only:
                command.append("--spec-only")
            # Preserve the structured receipt and exit status, including partial failures.
            return subprocess.run(command, env=env, check=False).returncode
    except FileExistsError:
        raise ReleaseError("Use a new release directory. Existing releases cannot be overwritten.") from None
    except OSError:
        raise ReleaseError("Check the release directory and the infra executable (INFRA_CLI).") from None


def main(argv=None):
    cli = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    cli.add_argument("--service-origin", required=True, help="Workflow origin hosting /api and /mcp")
    cli.add_argument("--platform-url", default=os.environ.get("PLATFORM_URL", ""), help="Platform origin")
    cli.add_argument("--apply", action="store_true", help="Publish instead of running an offline preview")
    release_options(cli)
    args, extra = cli.parse_known_args(argv)
    if extra:
        cli.error("Unexpected arguments. Supply credentials through environment variables only.")
    try:
        return release(origin(args.platform_url), origin(args.service_origin), args, args.apply)
    except ReleaseError as exc:
        print(f"Release failed. {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
