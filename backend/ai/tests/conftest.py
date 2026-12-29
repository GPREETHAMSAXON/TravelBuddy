import json

import pytest

from app import agent
from app.embed import HashEmbedder
from app.llm.scripted import ScriptedLLM
from evals.fixture import FixtureCore


def parse(chunks: list[str]) -> list[tuple[str, dict]]:
    out = []
    for c in chunks:
        lines = c.strip().split("\n")
        name = lines[0].removeprefix("event: ")
        data = json.loads(lines[1].removeprefix("data: "))
        out.append((name, data))
    return out


async def ask(message, llm=None, core=None, history=None, rounds=5):
    core = core or FixtureCore()
    req = agent.ChatRequest(
        session_id="s1",
        user_id="00000000-0000-0000-0000-000000000001",
        city_slug="visakhapatnam",
        city_name="Visakhapatnam",
        message=message,
        history=history or [],
    )
    chunks = [
        c
        async for c in agent.run(
            req, llm or ScriptedLLM(), core, HashEmbedder(), agent.Prices(1, 5), rounds
        )
    ]
    events = parse(chunks)
    text = "".join(d["text"] for n, d in events if n == "delta")
    cards = [d for n, d in events if n == "card"]
    done = next(d for n, d in events if n == "done")
    return text, cards, done, events, core


@pytest.fixture
def anyio_backend():
    return "asyncio"
