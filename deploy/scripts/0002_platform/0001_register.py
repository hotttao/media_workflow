"""Validate a Media Workflow release offline. Only --apply contacts the platform."""

import argparse
import hashlib
import http.client
import ipaddress
import json
import os
from pathlib import Path
import re
import secrets
import sys
from urllib.parse import urlsplit


ROOT = Path(__file__).resolve().parents[3]
SPEC = ROOT / "deploy/0001_platform/0001_service.yaml"
METADATA = ROOT / "deploy/0001_platform/0002_plugin.json"
BUNDLE = ROOT / "ui_workflow/dist/catalog-plugin/media-workflow.js"
PLUGIN_ID = "media-workflow-web"
ADMIN_PATH = "/api/plugins/admin"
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


def load_release(service, plugin):
    # This is a renderer for the checked-in template only. Fail closed when its
    # shape changes rather than trying to parse general YAML with the stdlib.
    try:
        template = SPEC.read_text(encoding="utf-8")
        if plugin:
            metadata = json.loads(METADATA.read_bytes(), object_pairs_hook=unique_object)
            with BUNDLE.open("rb") as file:
                bundle = file.read(MAX_BUNDLE + 1)
    except (OSError, ValueError, RecursionError):
        raise ReleaseError("Check the release files and run yarn build:catalog in ui_workflow") from None
    shape = (
        r"apiVersion: nap\.service/v1\nid: media-workflow\nlabel: Media Workflow\n"
        r"description: [\w ，、。.\-]+\ngroup: Tools\nmcp:\n"
        r"  url: https://workflow\.example\.com/mcp\n"
        r"saas_url: https://workflow\.example\.com/api\nui_panel: media-workflow\n?"
    )
    if not re.fullmatch(shape, template):
        raise ReleaseError("Unexpected Media Workflow ServiceSpec template")
    spec = template.replace("https://workflow.example.com", service).encode()
    if not plugin:
        return spec, None, None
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
    return spec, metadata, bundle


def credential(name):
    value = os.environ.get(name, "")
    if not value or not value.isascii() or not value.isprintable() or " " in value:
        raise ReleaseError(f"Missing or invalid {name}")
    return value


def request(platform, method, path, headers, body=None):
    # Direct connections only. http.client neither follows redirects nor
    # forwards headers through an environment-configured proxy.
    url = urlsplit(platform)
    client = http.client.HTTPConnection
    if url.scheme == "https":
        client = getattr(http.client, "HTTPSConnection", None)
        if client is None:
            raise ReleaseError("Python TLS support unavailable. Check the Python ssl module.")
    conn = client(url.hostname, url.port, timeout=20)
    try:
        conn.request(method, path, body=body, headers=headers)
        response = conn.getresponse()
        if response.status != 200:
            raise ReleaseError(f"{method} {path} returned HTTP {response.status}. Check platform state before retrying.")
        raw = response.read((2 << 20) + 1)
        if len(raw) > 2 << 20:
            raise ReleaseError("Unexpected response size. Check platform state before retrying.")
        return json.loads(raw, object_pairs_hook=unique_object)
    except (OSError, http.client.HTTPException, ValueError, RecursionError):
        raise ReleaseError(f"{method} {path} could not be verified. Check platform state before retrying.") from None
    finally:
        conn.close()


def multipart(version, metadata, bundle):
    boundary = "workflow-" + secrets.token_hex(24)
    chunks = []
    fields = {
        "id": PLUGIN_ID,
        "version": version,
        "metadata": json.dumps(metadata, separators=(",", ":")),
    }
    for key, value in fields.items():
        chunks.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{key}"\r\n\r\n{value}\r\n'.encode())
    chunks.extend([
        f'--{boundary}\r\nContent-Disposition: form-data; name="bundle"; filename="media-workflow.js"\r\n'
        'Content-Type: application/javascript\r\n\r\n'.encode(),
        bundle, f"\r\n--{boundary}--\r\n".encode(),
    ])
    return f"multipart/form-data; boundary={boundary}", b"".join(chunks)


def publish(platform, spec, version, metadata, bundle):
    registration = credential("REGISTRATION_TOKEN")
    if version:
        admin = {"x-plugin-admin-token": credential("PLUGIN_ADMIN_TOKEN")}
        rows = request(platform, "GET", ADMIN_PATH + "/list", admin)
        if not isinstance(rows, list) or not all(
            isinstance(r, dict) and isinstance(r.get("id"), str) and isinstance(r.get("version"), str)
            for r in rows
        ):
            raise ReleaseError("Could not verify the current plugin version")
        if any(r["id"] == PLUGIN_ID and r["version"] == version for r in rows):
            raise ReleaseError("Plugin version already in use. Choose a new version.")
        content_type, payload = multipart(version, metadata, bundle)

    result = request(platform, "PUT", "/services/v1/spec", {
        "Authorization": "Bearer " + registration, "Content-Type": "application/yaml"
    }, spec)
    if not isinstance(result, dict) or not isinstance(result.get("changed"), bool):
        raise ReleaseError("Invalid ServiceSpec receipt. Check platform state before retrying.")
    print("ServiceSpec changed" if result["changed"] else "ServiceSpec unchanged", file=sys.stderr)
    if version:
        result = request(platform, "POST", ADMIN_PATH, {**admin, "Content-Type": content_type}, payload)
        if not (
            isinstance(result, dict)
            and result.get("id") == PLUGIN_ID
            and result.get("version") == version
            and result.get("lazy") is True
            and result.get("bundle_size") == len(bundle)
        ):
            raise ReleaseError("Invalid plugin receipt. Verify the plugin and ServiceSpec before retrying.")
        print("Plugin uploaded. Check its enabled state separately.", file=sys.stderr)


def main(argv=None):
    cli = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    cli.add_argument("--service-origin", required=True, help="Workflow origin hosting /api and /mcp")
    cli.add_argument("--platform-url", required=True, help="Platform origin")
    cli.add_argument("--apply", action="store_true", help="PUT the complete ServiceSpec using REGISTRATION_TOKEN")
    cli.add_argument("--plugin", action="store_true", help="Also plan a plugin upload using PLUGIN_ADMIN_TOKEN")
    cli.add_argument("--version", help="Explicit new plugin version, required with --plugin")
    args, extra = cli.parse_known_args(argv)
    if extra:
        cli.error("Unexpected arguments. Supply credentials through environment variables only.")
    try:
        if args.plugin != (args.version is not None) or (
            args.plugin and not re.fullmatch(r"[A-Za-z0-9._+-]{1,64}", args.version)
        ):
            raise ReleaseError("Use --plugin together with --version and a new plugin version")
        service = origin(args.service_origin)
        platform = origin(args.platform_url)
        spec, metadata, bundle = load_release(service, args.plugin)
        print(spec.decode(), end="" if spec.endswith(b"\n") else "\n")
        if args.plugin:
            print(f"{PLUGIN_ID} {len(bundle)} bytes sha256={hashlib.sha256(bundle).hexdigest()}", file=sys.stderr)
        print(f"Target {platform} | ServiceSpec" + (f" + plugin {args.version}" if args.plugin else ""), file=sys.stderr)
        if args.apply:
            publish(platform, spec, args.version, metadata, bundle)
        else:
            print("Offline validation only. No platform requests sent.", file=sys.stderr)
        return 0
    except ReleaseError as exc:
        print(f"Release failed. {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
