"""Publish or relay Workflow on the private Linux Docker bridge of a local Infra."""
import argparse
import http.client
import http.server
import importlib.util
import ipaddress
import json
from pathlib import Path
import shutil
import sys

spec = importlib.util.spec_from_file_location("register", Path(__file__).with_name("0001_register.py"))
register = importlib.util.module_from_spec(spec)
spec.loader.exec_module(register)

HOST = "127.0.0.1"
PORT = 18093
LOCAL = f"http://{HOST}:{PORT}"
DISCOVERY = "/.well-known/oauth-authorization-server"
POST = {"/mcp", "/api/catalog", "/oauth/register", "/oauth/token", "/oauth/revoke"}
HEADERS = ("Accept", "Content-Type", "Authorization", "Mcp-Method", "Mcp-Name",
           "Mcp-Protocol-Version", "Mcp-Session-Id", "Last-Event-ID")


def bridge(raw):
    if "/" not in raw:
        raise ValueError("Missing bridge prefix length")
    addr = ipaddress.IPv4Interface(raw)
    ranges = ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")
    if not any(addr.network.subnet_of(ipaddress.ip_network(r)) for r in ranges):
        raise ValueError("Expected a private Docker bridge")
    if addr.ip in (addr.network.network_address, addr.network.broadcast_address):
        raise ValueError("Expected a bridge host address")
    return addr


def metadata(raw, origin):
    # The browser grants consent on loopback. Only the server-to-server
    # endpoints need to be reachable from the identity container.
    doc = json.loads(raw, object_pairs_hook=register.unique_object)
    if not isinstance(doc, dict) or len(raw) > 16384:
        raise ValueError("Invalid metadata")
    if doc.get("issuer") != LOCAL or doc.get("authorization_endpoint") != LOCAL + "/oauth/authorize":
        raise ValueError("Unexpected authorization server")
    for field, path in (("token", "/token"), ("registration", "/register"), ("revocation", "/revoke")):
        key = field + "_endpoint"
        if doc.get(key) != LOCAL + "/oauth" + path:
            raise ValueError("Unexpected endpoint")
        doc[key] = origin + "/oauth" + path
    return json.dumps(doc).encode()


class Local(http.server.BaseHTTPRequestHandler):
    timeout = 35

    def log_message(self, *args):
        pass

    def do_GET(self):
        self.relay(self.path in (DISCOVERY, "/api/session"))

    def do_POST(self):
        self.relay(self.path in POST)

    def relay(self, allowed):
        h = self.headers
        # BaseHTTPRequestHandler normalizes leading double slashes in self.path.
        # Match the original request target as well as the parsed allowlist.
        if not allowed or self.requestline.split()[1] != self.path:
            return self.send_error(404)
        if (ipaddress.ip_address(self.client_address[0]) not in self.server.network
                or h.get_all("Host") != [self.server.authority] or "Origin" in h):
            return self.send_error(403)
        if "Transfer-Encoding" in h or any(len(h.get_all(k, [])) > 1 for k in (*HEADERS, "Content-Length")):
            return self.send_error(400)
        size = h.get("Content-Length", "0")
        if not size.isascii() or not size.isdecimal() or len(size) > 8 or int(size) > 2 << 20:
            return self.send_error(413)
        body = self.rfile.read(int(size))
        if len(body) != int(size):
            return self.send_error(400)
        headers = {k: h[k] for k in HEADERS if k in h}
        conn = http.client.HTTPConnection(HOST, PORT, timeout=32)
        started = False
        try:
            conn.request(self.command, self.path, body, headers)
            res = conn.getresponse()
            if 300 <= res.status < 400:
                return self.send_error(502)
            content = None
            if self.path == DISCOVERY and res.status == 200:
                content = metadata(res.read(16385), "http://" + self.server.authority)
            started = True
            self.send_response(res.status)
            self.send_header("Cache-Control", "no-store")
            for k in ("Content-Type", "Mcp-Session-Id", "Mcp-Protocol-Version", "WWW-Authenticate"):
                if res.getheader(k):
                    self.send_header(k, res.getheader(k))
            self.end_headers()
            if content is None:
                shutil.copyfileobj(res, self.wfile)
            else:
                self.wfile.write(content)
        except (OSError, ValueError, register.ReleaseError, http.client.HTTPException):
            self.close_connection = True
            if not started:
                self.send_error(502)
        finally:
            conn.close()


def main(argv=None):
    cli = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    cli.add_argument("action", choices=("serve", "preview", "publish"))
    cli.add_argument("--gateway", required=True, type=bridge, help="Infra Docker gateway with prefix length")
    register.release_options(cli)
    args, extra = cli.parse_known_args(argv)
    if extra:
        cli.error("Unexpected arguments. Supply credentials through environment variables only.")
    authority = f"{args.gateway.ip}:{PORT}"
    if args.action == "serve":
        if args.plugin or args.version is not None or args.spec_only or args.release_dir:
            cli.error("Release options only apply to preview and publish")
        with http.server.ThreadingHTTPServer((str(args.gateway.ip), PORT), Local) as server:
            server.network = args.gateway.network
            server.authority = authority
            server.serve_forever()
        return
    return register.release("http://127.0.0.1:18000", "http://" + authority, args, args.action == "publish")


if __name__ == "__main__":
    try:
        sys.exit(main())
    except register.ReleaseError as error:
        sys.exit(str(error))
