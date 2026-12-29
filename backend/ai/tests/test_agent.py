import json

import pytest

from app.llm.base import Finish, TextDelta, ToolUse
from app.tools import CoreError
from tests.conftest import ask

pytestmark = pytest.mark.anyio

QUICK = {
    "What are the best beaches in Visakhapatnam?": ("search_places", "Rushikonda Beach", "place"),
    "What are the must-visit places in Visakhapatnam?": ("search_places", "Kailasagiri", "place"),
    "Plan a one-day itinerary in Visakhapatnam for me.": ("plan_day", "Kailasagiri", "itinerary"),
    "What do cabs and autos cost from the city centre to the main sights in Visakhapatnam?": (
        "estimate_fare",
        "Auto",
        "fare",
    ),
    "What and where should I eat in Visakhapatnam?": ("search_knowledge", "RK Beach", None),
    "Find me a verified travel buddy in Visakhapatnam.": ("find_buddies", "Ravi Kumar", "buddy"),
}


@pytest.mark.parametrize("question", list(QUICK))
async def test_quick_actions_are_grounded(question):
    tool, mention, card = QUICK[question]
    text, cards, done, events, core = await ask(question)
    assert tool in [c[0] for c in core.calls], core.calls
    assert mention in text, text
    if card:
        assert any(c["type"] == card for c in cards), cards
    assert done["guard"] == [], done  # nothing had to be corrected
    assert [n for n, _ in events][-1] == "done"
    assert any(n == "status" for n, _ in events)


async def test_fare_amounts_come_from_the_tool():
    text, cards, _, _, _ = await ask("How much is a cab to Rushikonda Beach?")
    fare = next(c for c in cards if c["type"] == "fare")
    auto = next(o for o in fare["options"] if o["vehicle"] == "auto")
    assert f"₹{auto['low']['amountMinor'] // 100}" in text.replace(",", "")
    assert "estimate" in text.lower()


async def test_save_to_wishlist_only_when_asked():
    _, cards, _, _, core = await ask("Please save Kailasagiri to my wishlist")
    assert core.wishlist == ["p-kailasagiri"]
    assert any(c["type"] == "action" and c["ok"] for c in cards)
    _, _, _, _, core = await ask("Tell me about Kailasagiri")
    assert core.wishlist == []


async def test_blocked_input_never_reaches_the_model():
    class Boom:
        model = "boom"

        def stream(self, *a, **k):
            raise AssertionError("model called")

    text, _, done, _, core = await ask("I want to end it all", llm=Boom())
    assert done["blocked"] and done["reason"] == "self_harm" and "14416" in text
    assert core.calls == []


async def test_other_city():
    text, _, _, _, core = await ask("Best beaches in Goa?")
    assert "Visakhapatnam" in text and core.calls == []


class Inventive:
    """A model that makes up a price and a phone number."""

    model = "inventive"

    def __init__(self):
        self.round = 0

    async def stream(self, system, messages, tools, max_tokens):
        self.round += 1
        if self.round == 1:
            yield ToolUse("t1", "search_places", {"category": "beach", "city": "goa"})
            yield Finish("tool_use", 100, 10)
            return
        for piece in [
            "Rushikonda activities start at ₹499. ",
            "Parking costs ₹150. ",
            "Call 9876543210 to book.",
        ]:
            yield TextDelta(piece)
        yield Finish("end_turn", 300, 40)


async def test_guard_rewrites_made_up_facts_and_city_is_pinned():
    text, cards, done, _, core = await ask("beaches?", llm=Inventive())
    assert "₹499" in text and "₹150" not in text and "9876543210" not in text
    assert core.calls[0][1]["city"] == "visakhapatnam"  # the model's "goa" was overridden
    assert len(done["guard"]) == 2 and done["inputTokens"] == 400 and done["outputTokens"] == 50
    assert done["costMicros"] == 400 + 250  # $1/Mtok in, $5/Mtok out
    assert done["toolCalls"][0]["name"] == "search_places" and done["toolCalls"][0]["ok"]


class Loopy:
    model = "loopy"

    async def stream(self, system, messages, tools, max_tokens):
        if tools:
            yield ToolUse(f"t{len(messages)}", "search_places", {})
            yield Finish("tool_use")
        else:
            yield TextDelta("Here you go.")
            yield Finish("end_turn")


async def test_tool_rounds_are_capped():
    text, _, done, _, core = await ask("anything", llm=Loopy(), rounds=3)
    assert len(core.calls) == 3 and text == "Here you go."


async def test_core_failure_ends_cleanly():
    class Down:
        async def call(self, *a):
            raise CoreError("down")

    _, _, done, events, _ = await ask("best beaches", core=Down())
    assert (
        "error",
        {"code": "assistant-unavailable", "message": "The assistant couldn't answer just now."},
    ) in events
    assert done["failed"]


async def test_history_is_alternating():
    seen = {}

    class Spy:
        model = "spy"

        async def stream(self, system, messages, tools, max_tokens):
            seen["messages"] = json.loads(json.dumps(messages))
            yield TextDelta("ok.")
            yield Finish("end_turn")

    await ask(
        "and food?",
        llm=Spy(),
        history=[
            {"role": "assistant", "content": "Hi!"},
            {"role": "user", "content": "beaches?"},
            {"role": "user", "content": "hello?"},
            {"role": "assistant", "content": "RK Beach."},
        ],
    )
    roles = [m["role"] for m in seen["messages"]]
    assert roles == ["user", "assistant", "user"]
    assert seen["messages"][-1]["content"] == "and food?"
