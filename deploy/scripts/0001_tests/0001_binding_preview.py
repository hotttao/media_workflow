"""Exercise the public sample-only MCP endpoint with an actual descriptor set."""
import argparse
import base64
import json
from pathlib import Path
import subprocess
import tempfile
from urllib.request import Request, urlopen


def main():
    cli = argparse.ArgumentParser()
    cli.add_argument("--endpoint", default="http://127.0.0.1:18092/mcp")
    args = cli.parse_args()
    root = Path(__file__).resolve().parents[3]
    with tempfile.TemporaryDirectory() as directory:
        path = Path(directory) / "writing.pb"
        subprocess.run(["protoc", "-Iexamples", "--include_imports",
                        f"--descriptor_set_out={path}", "examples/writing.proto"],
                       cwd=root, check=True)
        descriptor = base64.b64encode(path.read_bytes()).decode("ascii")

    version = "2025-11-25"

    def rpc(method, params, index=None):
        body = {"jsonrpc": "2.0", "method": method, "params": params}
        if index is not None:
            body["id"] = index
        req = Request(args.endpoint, json.dumps(body).encode(), headers={
            "Content-Type": "application/json", "MCP-Protocol-Version": version,
            "Accept": "application/json, text/event-stream"})
        with urlopen(req, timeout=10) as res:
            if index is None:
                assert res.status in (200, 202, 204)
                return
            reply = json.load(res)
        assert reply["id"] == index, reply
        return reply

    init = rpc("initialize", {"protocolVersion": version, "capabilities": {},
                              "clientInfo": {"name": "binding-example", "version": "1"}}, 1)
    assert init["result"]["protocolVersion"] == version, init
    rpc("notifications/initialized", {})
    tools = rpc("tools/list", {}, 2)["result"]["tools"]
    name = "preview_workflow_bindings"
    assert [tool["name"] for tool in tools] == [name], tools

    def call(index, items):
        return rpc("tools/call", {"name": name, "arguments": {
            "descriptor_set": descriptor, "items": items}}, index)

    first = {"id": "compose", "source": "writing.Brief", "target": "writing.DraftRequest",
             "value": {"topic": "春季展览", "language": "zh"},
             "fields": [{"from": 1, "to": 10}, {"from": 2, "to": 20}]}
    second = {"id": "shorten", "source": "writing.Draft", "target": "writing.SummaryRequest",
              "value": {"text": "示例初稿"}, "fields": [{"from": 1, "to": 3}]}
    response = call(3, [first, second])["result"]
    expected = [{"id": "compose", "value": {"prompt": "春季展览", "locale": "zh"}},
                {"id": "shorten", "value": {"source": "示例初稿"}}]
    assert not response.get("isError") and response["structuredContent"]["results"] == expected, response
    print(json.dumps(expected, ensure_ascii=False))
    missing = dict(first, id="incomplete", value={"language": "zh"})
    mixed = call(4, [first, missing])["result"]
    assert mixed["isError"] and mixed["structuredContent"]["results"] == [
        expected[0], {"id": "incomplete", "error": "missing_value"}], mixed
    for i, invalid in enumerate(([first, first], [], [dict(first, fields=[])]), 5):
        result = call(i, invalid)
        assert result["error"]["code"] == -32602, result
    outputs = [
        {"id": "draft", "source": "writing.DraftResponse", "target": "writing.Draft",
         "fields": [{"from": 1, "to": 1}], "value": {"body": "示例初稿"}},
        {"id": "summary", "source": "writing.SummaryResponse", "target": "writing.Summary",
         "fields": [{"from": 1, "to": 1}], "value": {"abstract_text": "示例摘要"}},
    ]
    mapped = call(8, outputs)["result"]["structuredContent"]["results"]
    assert mapped == [{"id": "draft", "value": second["value"]},
                      {"id": "summary", "value": {"text": "示例摘要"}}], mapped
    print("MCP initialization, discovery, projections, partial failure and invalid batches passed")


if __name__ == "__main__":
    main()
