"""Consume one builtin.copy operation from a trusted local catalog account."""
import argparse
import http.client
import json
import os
import uuid


def call(port, name, data, write=False):
    item = {"input": data}
    if write:
        item["request_key"] = str(uuid.uuid4())
    request = {
        "jsonrpc": "2.0", "id": 1, "method": "tools/call",
        "params": {"name": name, "arguments": {"items": [item]}},
    }
    headers = {
        "Authorization": "Bearer " + os.environ["CATALOG_WORKER_TOKEN"],
        "Content-Type": "application/json",
        "Accept": "application/json, text/event-stream",
        "MCP-Protocol-Version": "2025-03-26",
    }
    # A lost response is retried using the same key. No redirects or proxies.
    for attempt in range(2):
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
        try:
            conn.request("POST", "/mcp", json.dumps(request), headers)
            res = conn.getresponse()
            if res.status != 200:
                raise SystemExit(f"{name}: HTTP {res.status}")
            obj = json.load(res)
            if "error" in obj:
                raise SystemExit(f"{name}: failed or unauthorized")
            row = obj["result"]["structuredContent"]["results"][0]
            if "code" in row:
                raise SystemExit(f"{name}: {row['code']}")
            return row["data"]
        except (OSError, http.client.HTTPException, ValueError):
            if attempt:
                raise SystemExit(f"{name}: check job state before retrying")
        finally:
            conn.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=18093)
    parser.add_argument("--device", default="demo")
    args = parser.parse_args()
    step = call(args.port, "claim_job_step", {"binding": "pull:" + args.device}, True)
    if not step:
        print("No pending jobs")
        return
    if step["node"]["capability"] != "builtin.copy" or list(step["inputs"]) != ["image"]:
        raise SystemExit("Unsupported operation. Wait for lease expiry or cancel this job.")
    receipt = {k: step[k] for k in ("job_id", "operation_id", "lease_id")}
    src = call(args.port, "get_resource", {
        "resource_id": step["inputs"]["image"], "include_content": True,
    })
    # Byte copy is deterministic and incurs no external side effects. A real
    # provider must instead reconcile step["operation_id"] on redelivery.
    receipt["content_base64"] = src["content_base64"]
    job = call(args.port, "complete_job_step", receipt, True)
    print(job["job_id"], job["status"])


if __name__ == "__main__":
    main()
