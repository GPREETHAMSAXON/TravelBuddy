#!/usr/bin/env python3
"""End-to-end check of the assistant on live data.

Needs the core API (seeded with Visakhapatnam) and the AI service running,
sharing AI_INTERNAL_TOKEN / INTERNAL_TOKEN. Presses the six quick actions as
a new traveller and checks each answer is grounded in the live catalog:
it used tools, showed cards, names real places, and every rupee amount in
the text appears in what the tools returned.

    python3 scripts/assistant_smoke.py http://localhost:8080
"""

from __future__ import annotations

import json
import re
import sys
import time
import urllib.error
import urllib.request
import uuid

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://localhost:8080").rstrip("/")
MONEY = re.compile(r"₹\s?(\d{1,3}(?:,\d{2,3})*|\d+)")


def call(method, path, token=None, body=None, expect=200):
    req = urllib.request.Request(
        BASE + path, method=method,
        data=json.dumps(body).encode() if body is not None else None,
        headers={"Content-Type": "application/json"},
    )
    if token:
        req.add_header("Authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            status, raw, ctype = r.status, r.read(), r.headers.get("Content-Type", "")
    except urllib.error.HTTPError as e:
        status, raw, ctype = e.code, e.read(), e.headers.get("Content-Type", "")
    if status != expect:
        sys.exit(f"{method} {path}: {status}, want {expect}: {raw[:300]!r}")
    if ctype.startswith("text/event-stream"):
        events = []
        for block in raw.decode().strip().split("\n\n"):
            lines = dict(line.split(": ", 1) for line in block.split("\n") if ": " in line)
            events.append((lines.get("event"), json.loads(lines.get("data", "{}"))))
        return events
    return json.loads(raw) if raw else None


def amounts(value, into):
    if isinstance(value, dict):
        if isinstance(value.get("amountMinor"), int):
            into.add(round(value["amountMinor"] / 100))
        for v in value.values():
            amounts(v, into)
    elif isinstance(value, list):
        for v in value:
            amounts(v, into)


def main() -> None:
    places = call("GET", "/v1/places?city=visakhapatnam&limit=50")["items"]
    names = [p["name"] for p in places]
    if not names:
        sys.exit("no places: run the Visakhapatnam seed first")
    email = f"smoke-{uuid.uuid4().hex[:8]}@example.com"
    token = call("POST", "/v1/auth/register", body={
        "displayName": "Smoke Test", "email": email, "password": "a good password", "role": "traveller",
        "consents": {"termsVersion": "2026-12-01", "privacyVersion": "2026-12-01"}}, expect=201)["accessToken"]
    actions = call("GET", "/v1/assistant/quick-actions?city=visakhapatnam", token)["items"]
    assert len(actions) == 6, actions
    session = call("POST", "/v1/assistant/sessions", token, {"city": "visakhapatnam"}, expect=201)["id"]
    expect = {  # quick action -> (card type expected, what the text must name)
        "best_beaches": ("place", [n for n, p in zip(names, places, strict=True) if p["category"]["slug"] == "beach"]),
        "must_visit": ("place", names),
        "plan_itinerary": ("itinerary", names),
        "cab_fare": ("fare", ["Auto", "Mini cab", "Sedan"]),
        "food": (None, ["food", "RK Beach", "street", "buddy"]),
        "find_buddies": (None, ["buddy", "buddies", "verified"]),
    }
    failures = []
    for qa in actions:
        start = time.perf_counter()
        events = call("POST", f"/v1/assistant/sessions/{session}/messages", token, {"quickAction": qa["id"]})
        took = time.perf_counter() - start
        text = "".join(d["text"] for e, d in events if e == "delta")
        cards = [d for e, d in events if e == "card"]
        done = next((d for e, d in events if e == "done"), {})
        allowed: set[int] = set()
        amounts(cards, allowed)
        card_type, mentions = expect[qa["id"]]
        problems = []
        if done.get("status") != "complete":
            problems.append(f"status {done.get('status')}")
        if not any(e == "status" for e, _ in events):
            problems.append("no tool was used")
        if card_type and not any(c["type"] == card_type for c in cards):
            problems.append(f"no {card_type} card")
        if not any(m.lower() in text.lower() for m in mentions):
            problems.append(f"names none of {mentions[:4]}")
        for m in MONEY.finditer(text):
            v = int(m.group(1).replace(",", ""))
            if not any(abs(v - a) <= 1 for a in allowed):
                problems.append(f"₹{v} is not in the tool results")
        print(f"{'OK  ' if not problems else 'FAIL'} {qa['label']:22} {took:5.2f}s  {len(cards)} cards  {text[:90]!r}")
        if problems:
            failures.append((qa["label"], problems))
    for label, problems in failures:
        print(f"  {label}: {'; '.join(problems)}")
    if failures:
        sys.exit(1)
    print("assistant smoke test passed: six quick actions answered from live data")


if __name__ == "__main__":
    main()
