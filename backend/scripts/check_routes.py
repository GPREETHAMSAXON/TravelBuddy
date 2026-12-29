#!/usr/bin/env python3
"""Fail if the Go server's routes and the OpenAPI spec disagree.

Usage:
    go -C api run ./cmd/api -routes > /tmp/routes.txt
    python3 scripts/check_routes.py openapi/travelbuddy.yaml /tmp/routes.txt

Every "METHOD /path" the server registers must be documented in the spec,
and every operation in the spec must be served. Path parameters match by
position, so /v1/bookings/{id} equals /v1/bookings/{bookingId}.
"""
from __future__ import annotations

import re
import sys
from pathlib import Path

import yaml

METHODS = {"get", "put", "post", "delete", "patch", "head", "options"}


def normalize(path: str) -> str:
    return re.sub(r"\{[^}/]+\}", "{}", path.rstrip("/") or "/")


def spec_routes(spec_path: Path) -> set[tuple[str, str]]:
    spec = yaml.safe_load(spec_path.read_text(encoding="utf-8"))
    out: set[tuple[str, str]] = set()
    for path, item in (spec.get("paths") or {}).items():
        for method in item:
            if method.lower() in METHODS:
                out.add((method.upper(), normalize(path)))
    return out


def server_routes(routes_path: Path) -> set[tuple[str, str]]:
    out: set[tuple[str, str]] = set()
    for line in routes_path.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line:
            continue
        method, _, path = line.partition(" ")
        out.add((method.upper(), normalize(path)))
    return out


def main(argv: list[str]) -> int:
    if len(argv) != 3:
        print(__doc__, file=sys.stderr)
        return 2
    spec, server = spec_routes(Path(argv[1])), server_routes(Path(argv[2]))
    undocumented = sorted(server - spec)
    unimplemented = sorted(spec - server)
    for m, p in undocumented:
        print(f"served but not in OpenAPI spec: {m} {p}")
    for m, p in unimplemented:
        print(f"in OpenAPI spec but not served:  {m} {p}")
    if undocumented or unimplemented:
        return 1
    print(f"OK: {len(spec)} operations match")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
