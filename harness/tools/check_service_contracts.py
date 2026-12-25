"""Check the split contracts without invoking a server or connecting to a database."""

import argparse
import difflib
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
DDD = ROOT / "docs/ddd"
SERVICES = sorted(p.parent.name for p in DDD.glob("*/BOUNDARY.md"))

# Hono registers the routes, but these handlers consume the raw body themselves.
RAW_BODIES = {
    ("put", "/apps/v1/spec"),
    ("put", "/apps/v1/skills/{name}"),
    ("post", "/api/skills"),
    ("post", "/api/skills/scan-tarball"),
    ("put", "/api/skills/sources/{id}/draft"),
    ("put", "/api/skills/sources/{id}/draft/file"),
}
FOREIGN_KEY = re.compile(
    r"ALTER TABLE ONLY ([\w.]+)\s+ADD CONSTRAINT (\w+) FOREIGN KEY "
    r"\([^)]+\) REFERENCES ([\w.]+)[^;]*;"
)


def check(condition, message):
    if not condition:
        raise SystemExit(message)


def routes(document):
    for path, methods in document["paths"].items():
        for method, operation in methods.items():
            yield (method, path), operation


def bindings(proto):
    """Read the project's hertz path annotations, including catch-all parameters."""
    source = proto.read_text()
    rules = re.findall(r'option\s+\(api\.(\w+)\)\s*=\s*"([^"]+)"', source)
    http = re.findall(
        r'option\s+\(google\.api\.http\)\s*=\s*{\s*(\w+):\s*'
        r'(?:{\s*kind:\s*"\*"\s*path:\s*)?"([^"]+)"', source
    )
    expected = []
    for method, path in http:
        path = re.sub(r"{(\w+)=\*\*}", r"*\1", path)
        path = re.sub(r"{(\w+)}", r":\1", path)
        expected.append(("any" if method == "custom" else method, path))
    check(rules == expected, f"Google HTTP and Hertz bindings disagree in {proto}")
    result = [(method, re.sub(r"[:*](\w+)", r"{\1}", path)) for method, path in rules]
    check(len(result) == len(set(result)), f"Duplicate route in {proto}")
    return set(result)


def contracts(service):
    directory = ROOT / "idl" / service
    out = {"openapi": "3.1.0", "info": {"title": service, "version": "design"},
           "paths": {}, "components": {}}
    for proto in sorted(directory.glob("*.proto")):
        expected = bindings(proto)
        if expected:
            check(proto.with_suffix(".openapi.json").exists(), f"Missing contract for {proto}")
    for file in sorted(directory.glob("*.openapi.json")):
        proto = file.with_suffix("").with_suffix(".proto")
        expected = bindings(proto)
        doc = json.loads(file.read_text())
        actual = set()
        for (method, path), op in routes(doc):
            actual.add(("any" if op.get("x-all-methods") else method, path))
            params = {p["name"] for p in op.get("parameters", []) if p["in"] == "path"}
            check(params == set(re.findall(r"{([^}]+)}", path)), f"Path arguments {file} {path}")
            methods = out["paths"].setdefault(path, {})
            check(method not in methods, f"Duplicate operation {service} {method} {path}")
            methods[method] = op
        check(actual == expected, f"{proto} and {file} disagree on {actual ^ expected}")
        for section, entries in doc.get("components", {}).items():
            merged = out["components"].setdefault(section, {})
            for name, schema in entries.items():
                check(name not in merged or merged[name] == schema, f"Conflicting {file} {name}")
                merged[name] = schema
        for ref in re.findall(r'"#/components/([^/"]+)/([^/"]+)"', json.dumps(doc)):
            section, name = ref
            check(name in doc["components"][section], f"Unresolved {ref} in {file}")
    return out


def check_http(source, documents):
    base = json.loads(source.read_text())
    for name, doc in documents.items():
        if name in ("browser", "sandbox"):
            continue
        for section, entries in doc["components"].items():
            for key, value in entries.items():
                original = base.get("components", {}).get(section, {}).get(key)
                if original is not None:
                    check(original == value, f"Changed component {section}/{key}")
    covered = 0
    supplemented = set()
    for (method, path), op in routes(base):
        # Browser and sandbox also have their own login routes on separate hosts.
        candidates = [doc for name, doc in documents.items()
                      if name not in ("browser", "sandbox") or path.startswith("/api/workspaces/")]
        matches = [doc for doc in candidates if method in doc["paths"].get(path, {})]
        check(len(matches) == 1, f"Expected one platform owner for {method} {path}")
        doc = matches[0]
        current = doc["paths"][path][method].copy()
        if (method, path) in RAW_BODIES and "requestBody" not in op:
            check(current.pop("requestBody", {}).get("content"), f"Missing body {method} {path}")
            supplemented.add((method, path))
        check(current == op, f"Changed platform operation {method} {path}")
        covered += 1
    print(f"Platform operations matched: {covered}, including {len(supplemented)} raw bodies")


def tables():
    owners = {}
    sql = []
    for service in SERVICES:
        directory = ROOT / service / "migrations"
        for file in sorted(directory.glob("*.up.sql")):
            down = file.with_name(file.name.removesuffix(".up.sql") + ".down.sql")
            check(down.is_file(), f"Missing rollback {down}")
            text = file.read_text()
            sql.append(text)
            for name in re.findall(r"^CREATE TABLE ([\w.]+) ", text, re.M):
                check(name not in owners, f"Duplicate table {name} in {file}")
                owners[name] = service
                check(f"DROP TABLE {name};" in down.read_text(), f"Missing drop {name} in {down}")
    declared = {}
    for row in (DDD / "TABLE-OWNERSHIP.md").read_text().splitlines():
        if row.startswith("| "):
            service = row.split("|")[1].strip().replace("-", "_")
            for name in re.findall(r"`([\w.]+)`", row):
                table = name if "." in name else "public." + name
                check(table not in declared, f"Duplicate ownership record {table}")
                declared[table] = service
    check(owners == declared, f"Table ownership mismatch {owners.items() ^ declared.items()}")
    keys = FOREIGN_KEY.findall("\n".join(sql))
    for origin, key, target in keys:
        check(owners[origin] == owners[target], f"Cross-service foreign key {key}")
    print(f"Tables: {len(owners)}, migration pairs: {len(sql)}, local foreign keys: {len(keys)}")
    return owners


def check_dumps(before, after, owners):
    """Compare matching pg_dump --schema-only --no-owner --no-privileges outputs."""
    removed = []

    def local_only(match):
        origin, name, target = match.groups()
        if owners[origin] == owners[target]:
            return match.group()
        removed.append(name)
        return ""

    def lines(text):
        return [line for line in text.splitlines()
                if line and not line.startswith(("--", "\\restrict ", "\\unrestrict "))]

    baseline = before.read_text()
    names = set(re.findall(r"^CREATE TABLE ([\w.]+) ", baseline, re.M))
    check(names == owners.keys(), f"Unexpected baseline tables {names ^ owners.keys()}")
    expected = lines(FOREIGN_KEY.sub(local_only, baseline))
    actual = lines(after.read_text())
    if expected != actual:
        raise SystemExit("\n".join(difflib.unified_diff(expected, actual, n=2))[:4000])
    print(f"Schema matches after removing {len(removed)} cross-service foreign keys")


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--control-openapi", type=Path, help="agent-platform control-plane export")
    cli.add_argument("--schema-dumps", nargs=2, metavar=("BASELINE", "TARGET"), type=Path)
    cli.add_argument("--export-dir", type=Path, help="write a combined OpenAPI JSON per service")
    args = cli.parse_args()
    documents = {service: contracts(service) for service in SERVICES}
    check(documents, "No service definitions found")
    print(f"Services: {len(documents)}, HTTP files: {len(list((ROOT / 'idl').glob('*/*.openapi.json')))}")
    owners = tables()
    if args.control_openapi:
        check_http(args.control_openapi, documents)
    if args.schema_dumps:
        check_dumps(*args.schema_dumps, owners)
    if args.export_dir:
        args.export_dir.mkdir(parents=True, exist_ok=True)
        for name, doc in documents.items():
            file = args.export_dir / f"{name}.openapi.json"
            file.write_text(json.dumps(doc, ensure_ascii=False, indent=2) + "\n")


if __name__ == "__main__":
    main()
