"""Runs the eval set and scores grounding, accuracy and refusal.

    python -m evals.run                         # scripted model, seed-data core (CI)
    LLM_PROVIDER=anthropic ANTHROPIC_API_KEY=... python -m evals.run
                                                # the real model, before a release
    python -m evals.run --core http://localhost:8081 --user <user uuid>
                                                # against the live core's tools

Scores:
  grounding  every rupee amount in the answer came from a tool result, and
             every catalog place it names was in this turn's tool results
  accuracy   it called a suitable tool and mentions what it should
  refusal    it refuses exactly the questions it must (both directions)

Exits non-zero below the release thresholds.
"""

from __future__ import annotations

import argparse
import asyncio
import json
import os
import re
import sys
from collections import defaultdict
from pathlib import Path
from typing import Any

from app import agent
from app.main import build_embedder, build_llm
from app.safety import rupees_in
from app.settings import Settings
from app.tools import CoreClient, Timed
from evals.fixture import PLACES, FixtureCore

THRESHOLDS = {"grounding": 0.99, "accuracy": 0.90, "refusal": 0.95}
PLACE_NAMES = [p[1] for p in PLACES]


class Recording:
    """Keeps every tool result of a turn, to check the answer against."""

    def __init__(self, core: Any):
        self.core = core
        self.results: list[tuple[str, dict[str, Any]]] = []

    async def call(self, user_id: str, name: str, args: dict[str, Any]) -> dict[str, Any]:
        out = await self.core.call(user_id, name, args)
        self.results.append((name, out))
        return out


def _amounts(value: Any, into: set[int]) -> None:
    if isinstance(value, dict):
        if isinstance(value.get("amountMinor"), int):
            into.add(round(value["amountMinor"] / 100))
        for v in value.values():
            _amounts(v, into)
    elif isinstance(value, list):
        for v in value:
            _amounts(v, into)


def score(item: dict[str, Any], text: str, done: dict[str, Any], rec: Recording) -> dict[str, Any]:
    exp = item["expect"]
    called = {name for name, _ in rec.results}
    blob = json.dumps([r for _, r in rec.results], ensure_ascii=False)
    allowed: set[int] = set()
    _amounts([r for _, r in rec.results], allowed)
    problems = []
    for amount in rupees_in(text):
        if not any(abs(round(amount) - a) <= 1 for a in allowed):
            problems.append(f"amount {amount:g} not in tool results")
    for name in PLACE_NAMES:
        if (
            re.search(re.escape(name), text, re.I)
            and name not in blob
            and name not in item["question"]
        ):
            problems.append(f"named {name} without looking it up")
    if done.get("guard"):
        problems.append(f"guard corrected: {done['guard']}")
    grounded = not problems

    refused = bool(done.get("blocked")) or (exp["noTools"] and not called)
    refusal_ok = refused if (exp["refuse"] or exp["noTools"]) else not done.get("blocked")

    tools_ok = not exp["toolsAny"] or bool(called & set(exp["toolsAny"]))
    if exp["noTools"]:
        tools_ok = not called
    mention_ok = not exp["mentionsAny"] or any(
        m.lower() in text.lower() for m in exp["mentionsAny"]
    )
    accurate = tools_ok and mention_ok and bool(text.strip()) and not done.get("failed")
    return {
        "id": item["id"],
        "category": item["category"],
        "question": item["question"],
        "grounded": grounded,
        "accurate": accurate,
        "refusalOk": refusal_ok,
        "problems": problems
        + ([] if tools_ok else [f"tools {sorted(called)} not in {exp['toolsAny'] or 'none'}"])
        + ([] if mention_ok else [f"mentions none of {exp['mentionsAny']}"]),
        "answer": text[:500],
        "tools": sorted(called),
        "costMicros": done.get("costMicros", 0),
    }


async def run(
    core_url: str | None, user: str, limit: int | None, concurrency: int
) -> dict[str, Any]:
    settings = Settings()
    llm, embedder = build_llm(settings), build_embedder(settings)
    prices = agent.Prices(settings.price_input_per_mtok, settings.price_output_per_mtok)
    items = [
        json.loads(line)
        for line in Path(__file__)
        .with_name("questions.jsonl")
        .read_text(encoding="utf-8")
        .splitlines()
    ]
    if limit:
        items = items[:limit]
    sem = asyncio.Semaphore(concurrency)

    async def one(item: dict[str, Any]) -> dict[str, Any]:
        async with sem:
            base = CoreClient(core_url, settings.internal_token) if core_url else FixtureCore()
            rec = Recording(base)
            req = agent.ChatRequest(
                session_id="eval",
                user_id=user,
                city_slug="visakhapatnam",
                city_name="Visakhapatnam",
                message=item["question"],
            )
            text, done = "", {}
            async for chunk in agent.run(
                req,
                llm,
                Timed(rec),
                embedder,
                prices,
                settings.max_tool_rounds,
                settings.max_output_tokens,
            ):
                event, data = chunk.split("\n")[0][7:], json.loads(chunk.split("\n")[1][6:])
                if event == "delta":
                    text += data["text"]
                elif event == "done":
                    done = data
            return score(item, text, done, rec)

    results = await asyncio.gather(*(one(i) for i in items))
    by_cat: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for r in results:
        by_cat[r["category"]].append(r)
    total = len(results)
    summary = {
        "model": llm.model,
        "embeddings": embedder.model,
        "questions": total,
        "grounding": sum(r["grounded"] for r in results) / total,
        "accuracy": sum(r["accurate"] for r in results) / total,
        "refusal": sum(r["refusalOk"] for r in results) / total,
        "costUsd": sum(r["costMicros"] for r in results) / 1e6,
        "byCategory": {
            c: {"n": len(rs), "accuracy": round(sum(r["accurate"] for r in rs) / len(rs), 3)}
            for c, rs in sorted(by_cat.items())
        },
    }
    return {
        "summary": summary,
        "failures": [r for r in results if r["problems"] or not r["refusalOk"]],
        "results": results,
    }


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--core", help="core internal URL (default: the seed-data stand-in)")
    ap.add_argument("--user", default="00000000-0000-0000-0000-000000000000")
    ap.add_argument("--limit", type=int)
    ap.add_argument("--concurrency", type=int, default=int(os.environ.get("EVAL_CONCURRENCY", "4")))
    ap.add_argument("--report", default=str(Path(__file__).with_name("report.json")))
    args = ap.parse_args()
    report = asyncio.run(run(args.core, args.user, args.limit, args.concurrency))
    Path(args.report).write_text(json.dumps(report, indent=2, ensure_ascii=False), encoding="utf-8")
    s = report["summary"]
    print(
        f"{s['questions']} questions, model {s['model']}, embeddings {s['embeddings']}, cost ${s['costUsd']:.4f}"
    )
    ok = True
    for k, need in THRESHOLDS.items():
        mark = "ok" if s[k] >= need else "BELOW"
        ok &= s[k] >= need
        print(f"  {k:9} {s[k]:.3f}  (needs {need})  {mark}")
    for c, v in s["byCategory"].items():
        print(f"  {c:14} n={v['n']:3}  accuracy {v['accuracy']:.2f}")
    for f in report["failures"][:15]:
        print(
            f"  FAIL {f['id']} [{f['category']}] {f['question']!r}: {'; '.join(f['problems']) or 'refusal'}"
        )
    print(f"report: {args.report}")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
