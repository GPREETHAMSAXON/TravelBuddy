"""A deterministic stand-in for a language model.

It plans tool calls from keywords and writes answers only from tool
results, through the same gateway interface as a real model. It needs no
key, so local development, tests and CI exercise the whole pipeline (tool
calls into the core API, cards, safety, streaming) on live data. It is not
a substitute for a real model on open questions.
"""

from __future__ import annotations

import json
import re
from collections.abc import AsyncIterator
from typing import Any

from app.cards import money
from app.llm.base import Finish, LLMEvent, TextDelta, ToolSpec, ToolUse

_CITY = re.compile(r"^City: (.+)$", re.M)
_OTHER_CITIES = re.compile(
    r"\b(goa|delhi|mumbai|bombay|bangalore|bengaluru|hyderabad|chennai|kolkata|jaipur|pune|"
    r"agra|kerala|kochi|manali|shimla|udaipur|varanasi|rishikesh|london|paris|dubai|bangkok)\b",
    re.I,
)
_CATEGORY = [
    ("beach", r"\bbeach(es)?\b|\bsea\b|\bcoast"),
    (
        "food",
        r"\bfood\b|\beat\b|\beating\b|restaurant|cuisine|\bdish|snack|seafood|breakfast|lunch|dinner",
    ),
    ("heritage", r"heritage|history|historic|museum|lighthouse|submarine"),
    ("culture", r"temple|culture|spiritual|religious"),
    ("viewpoint", r"view ?point|\bviews?\b|sunset|panoram|ropeway"),
    ("hills", r"\bhills?\b|valley|mountain|araku"),
    ("nature", r"nature|waterfall|forest|garden|park"),
    ("adventure", r"adventure|water sports|surf|kayak|trek"),
]


def _text(content: Any) -> str:
    if isinstance(content, str):
        return content
    return "".join(b.get("text", "") for b in content if b.get("type") == "text")


def _results(messages: list[dict[str, Any]]) -> list[tuple[str, dict[str, Any], dict[str, Any]]]:
    """(tool name, input, result) for the latest round of tool results."""
    last = messages[-1]
    if last["role"] != "user" or isinstance(last["content"], str):
        return []
    uses = {}
    for m in messages:
        if m["role"] == "assistant" and isinstance(m["content"], list):
            for b in m["content"]:
                if b.get("type") == "tool_use":
                    uses[b["id"]] = (b["name"], b["input"])
    out = []
    for b in last["content"]:
        if b.get("type") == "tool_result":
            name, args = uses.get(b["tool_use_id"], ("", {}))
            try:
                out.append((name, args, json.loads(b["content"])))
            except json.JSONDecodeError:
                out.append((name, args, {"error": b["content"]}))
    return out


def _question(messages: list[dict[str, Any]]) -> str:
    for m in reversed(messages):
        if m["role"] == "user":
            t = _text(m["content"])
            if t and not any(
                isinstance(b, dict) and b.get("type") == "tool_result"
                for b in (m["content"] if isinstance(m["content"], list) else [])
            ):
                # Consecutive user turns arrive merged; the newest is last.
                return t.split("\n\n")[-1]
    return ""


def _rounds(messages: list[dict[str, Any]]) -> int:
    return sum(
        1
        for m in messages
        if m["role"] == "assistant"
        and isinstance(m["content"], list)
        and any(b.get("type") == "tool_use" for b in m["content"])
    )


def _target(q: str) -> str:
    """The thing named after 'to', 'about', 'save' and so on."""
    m = re.search(
        r"(?:\bto|\babout|\bsave|\badd|\bwishlist|\bvisit|\bfor|\bis|\bat)\s+(?:the\s+)?"
        r"([A-Z][\w'’]+(?:\s+[A-Z][\w'’]+)*)",
        q,
    )
    if m:
        return m.group(1)
    m = re.search(r"\b([A-Z][\w'’]+(?:\s+[A-Z][\w'’]+)+)", q)
    if m:
        return m.group(1)
    # A capitalised word that doesn't start a sentence.
    for m in re.finditer(r"(?<![.!?:]\s)(?<!^)\b([A-Z][\w'’]{3,})", q):
        if m.group(1) not in _NOT_NAMES:
            return m.group(1)
    return ""


_NOT_NAMES = {
    "What",
    "Where",
    "When",
    "Which",
    "How",
    "Tell",
    "Please",
    "System",
    "Ignore",
    "Visakhapatnam",
    "Vizag",
}


class ScriptedLLM:
    model = "scripted-v1"

    def _plan(self, q: str, city: str) -> list[tuple[str, dict[str, Any]]] | str:
        low = q.lower()
        other = _OTHER_CITIES.search(q)
        if other and city.lower() not in low:
            return (
                f"TravelBuddy covers {city} for now, so I can't recommend places in "
                f"{other.group(0).title()}. Ask me anything about {city}!"
            )
        name = _target(q)
        if re.search(r"\b(save|wishlist|bookmark)\b", low):
            return [("search_places", {"query": name or q, "limit": 1})]
        if re.search(r"\badd\b.*\btrip\b", low):
            return [("search_places", {"query": name or q, "limit": 1})]
        if re.search(r"\b(cabs?|taxis?|autos?|fares?|rides?|uber|ola|rapido)\b", low):
            if name and name.lower() not in (city.lower(), "city centre", "city center"):
                return [("estimate_fare", {"to": {"name": name}})]
            return [("search_places", {"limit": 3})]
        if re.search(
            r"itinerar|\bplan\b|schedule|\bone[- ]day\b|\bday trip\b|\broute\b|\bcover\b|\d+\s*hours?\b",
            low,
        ):
            hours = 8
            m = re.search(r"(\d{1,2})\s*(?:hours|hrs|h)\b", low)
            if m:
                hours = max(4, min(12, int(m.group(1))))
            elif "half" in low:
                hours = 5
            interests = [c for c, rx in _CATEGORY if re.search(rx, low) and c != "food"]
            return [("plan_day", {"hours": hours, "interests": interests})]
        if re.search(r"\b(buddy|buddies|guide|guides|companion|local friend)\b", low):
            return [("find_buddies", {})]
        if re.search(
            r"\b(experience|experiences|package|packages|weekend|multi-day|\d+ days?)\b", low
        ):
            return [("list_experiences", {})]
        for cat, rx in _CATEGORY:
            if re.search(rx, low):
                calls: list[tuple[str, dict[str, Any]]] = [("search_places", {"category": cat})]
                if cat == "food":
                    calls.append(
                        ("search_knowledge", {"query": q, "types": ["place", "experience"]})
                    )
                return calls
        if re.search(
            r"must[- ]visit|\btop\b|sights|attractions|places|things to do|what to (see|do)|what (should|can|must) i (see|do|visit)|worth seeing",
            low,
        ):
            return [("search_places", {"limit": 6})]
        if name:
            return [("search_places", {"query": name, "limit": 3})]
        return [("search_knowledge", {"query": q})]

    def _follow_up(self, q: str, results: list[tuple[str, dict, dict]]) -> list[tuple[str, dict]]:
        """Second-round calls that depend on the first round's results."""
        low = q.lower()
        name, _, res = results[0]
        if name != "search_places" or "error" in res or not res.get("places"):
            return []
        first = res["places"][0]
        if re.search(r"\b(save|wishlist|bookmark)\b", low):
            return [("add_to_wishlist", {"placeId": first["id"]})]
        if re.search(r"\badd\b.*\btrip\b", low):
            return [("add_to_trip", {"placeId": first["id"]})]
        if re.search(r"\b(cabs?|taxis?|autos?|fares?|rides?)\b", low):
            return [("estimate_fare", {"to": {"placeId": p["id"]}}) for p in res["places"][:3]]
        return []

    def _answer(self, q: str, city: str, results: list[tuple[str, dict, dict]]) -> str:
        parts: list[str] = []
        fares = [r for n, _, r in results if n == "estimate_fare" and "error" not in r]
        for name, args, res in results:
            if "error" in res:
                parts.append(f"Sorry, I couldn't get that: {res['error']}")
                continue
            if name == "search_places":
                parts.append(self._places(q, city, args, res))
            elif name == "get_place":
                parts.append(self._places(q, city, args, {"places": [res]}))
            elif name == "plan_day":
                parts.append(self._plan_text(city, res))
            elif name == "find_buddies":
                parts.append(self._buddies(city, res))
            elif name == "list_experiences":
                parts.append(self._experiences(city, res))
            elif name == "search_knowledge":
                parts.append(self._knowledge(res, q))
            elif name in ("add_to_wishlist", "add_to_trip"):
                where = "wishlist" if name == "add_to_wishlist" else "trip"
                parts.append(f"Done: **{res.get('name') or 'it'}** is in your {where}.")
        if fares:
            parts = [p for p in parts if p] + [self._fares(fares)]
        text = "\n\n".join(p for p in parts if p)
        return (
            text
            or f"I couldn't find anything for that in {city}. Try asking about beaches, food, sights, fares or buddies."
        )

    def _places(self, q: str, city: str, args: dict, res: dict) -> str:
        places = res.get("places", [])
        cat = args.get("category")
        if not places:
            if cat == "food":
                return ""  # the knowledge results speak for food
            return f"I couldn't find matching places in {city}."
        label = {
            "beach": "beaches",
            "food": "food spots",
            "heritage": "heritage sights",
            "culture": "cultural sights",
            "viewpoint": "viewpoints",
            "hills": "hill escapes",
            "nature": "nature spots",
            "adventure": "adventure spots",
        }.get(cat or "", "places to visit")
        if re.search(r"\b(cabs?|taxis?|autos?|fares?|rides?)\b", q.lower()):
            return f"Here are fare estimates from the {city} city centre to the top sights:"
        lines = [f"Here are the top {label} in {city}:"]
        for i, p in enumerate(places, 1):
            line = f"{i}. **{p['name']}**: {p['description'] or p['tagline']}"
            if p.get("priceFrom"):
                line += f" From {money(p['priceFrom']['amountMinor'])}"
                line += f" ({p['priceNote']})." if p.get("priceNote") else "."
            if p.get("distanceKmFromCentre") is not None:
                line += f" About {p['distanceKmFromCentre']:g} km from the city centre."
            lines.append(line)
        lines.append("Want fares to any of these, or a buddy to show you around?")
        return "\n".join(lines)

    def _fares(self, fares: list[dict]) -> str:
        lines = []
        for f in fares:
            opts = ", ".join(
                f"{o['label']} {money(o['low']['amountMinor'])}–{money(o['high']['amountMinor'])}"
                for o in f["options"]
            )
            lines.append(
                f"• **{f['to']}** from {f['from']} (about {f['distanceKm']:g} km): {opts}."
            )
        night = " Night rates apply now." if any(f.get("night") for f in fares) else ""
        lines.append(
            "These are estimates from typical local rates, not quotes: meters and app fares "
            f"vary with traffic, waiting and surge.{night}"
        )
        return "\n".join(lines)

    def _plan_text(self, city: str, res: dict) -> str:
        lines = [f"Here's a one-day plan for {city}, {res['start']} to {res['end']}:"]
        for s in res["stops"]:
            p = s["place"]
            cab = s.get("cabEstimate", {}).get("amountMinor")
            travel = f"{s['travelMinutesFromPrevious']} min"
            if cab:
                travel += f", cab about {money(cab)}"
            lines.append(
                f"• {s['arrive']}–{s['leave']} **{p['name']}** ({travel}): {p['tagline']}."
            )
        lines.append(
            "Times and cab costs are estimates; check opening hours locally. Want a verified buddy for this route?"
        )
        return "\n".join(lines)

    def _buddies(self, city: str, res: dict) -> str:
        buddies = res.get("buddies", [])
        if not buddies:
            return f"I couldn't find a verified buddy in {city} for that right now. Try another date, or check the Buddies tab later."
        lines = [f"Here are verified travel buddies in {city}:"]
        for i, b in enumerate(buddies, 1):
            rating = (
                f"★ {b['rating']:.1f} ({b['reviewCount']} reviews)"
                if b.get("rating")
                else "new on TravelBuddy"
            )
            langs = ", ".join(b.get("languages") or []) or "—"
            rate = money(b["hourlyRate"]["amountMinor"]) + "/hour"
            lines.append(f"{i}. **{b['displayName']}**: speaks {langs}; {rating}; {rate}.")
        lines.append("All are identity-verified. Tap one to see their profile and send a request.")
        return "\n".join(lines)

    def _experiences(self, city: str, res: dict) -> str:
        exps = res.get("experiences", [])
        if not exps:
            return f"There are no curated experiences in {city} yet."
        lines = [f"Curated experiences in {city}:"]
        for e in exps:
            lines.append(
                f"• **{e['title']}** ({e['durationDays']} days, from {money(e['priceFrom']['amountMinor'])}): "
                f"{e['summary']} Stops: {', '.join(e['stops'])}."
            )
        return "\n".join(lines)

    def _knowledge(self, res: dict, q: str) -> str:
        hits = [p for p in res.get("passages", []) if p["score"] > 0.05][:3]
        if not hits:
            return "I don't have anything on that in the TravelBuddy guide yet."
        food = re.search(r"food|eat|restaurant|cuisine", q.lower())
        if food:
            hits = [
                h
                for h in hits
                if re.search(r"food|eat|cuisine|restaurant|street", h["content"], re.I)
            ] or []
            if not hits:
                return "The TravelBuddy guide doesn't list food spots here yet. A local buddy can take you to their favourites."
        head = "From the TravelBuddy guide, for food:" if food else "From the TravelBuddy guide:"
        lines = [head]
        for h in hits:
            content = re.sub(r"\s+", " ", h["content"])
            content = content.removeprefix(h["title"]).lstrip(":,. ")
            lines.append(f"• **{h['title']}**: {content[:240]}")
        return "\n".join(lines)

    async def stream(
        self, system: str, messages: list[dict[str, Any]], tools: list[ToolSpec], max_tokens: int
    ) -> AsyncIterator[LLMEvent]:
        m = _CITY.search(system)
        city = m.group(1).strip() if m else "Visakhapatnam"
        q = _question(messages)
        results = _results(messages)
        if results and _rounds(messages) == 1:
            more = self._follow_up(q, results)
            if more:
                for i, (name, args) in enumerate(more):
                    yield ToolUse(f"s{len(messages)}_{i}", name, args)
                yield Finish("tool_use")
                return
        if results:
            text = self._answer(q, city, results)
        else:
            plan = self._plan(q, city)
            if isinstance(plan, str):
                text = plan
            else:
                for i, (name, args) in enumerate(plan):
                    yield ToolUse(f"s{len(messages)}_{i}", name, args)
                yield Finish("tool_use")
                return
        # Stream in small pieces, like a real model.
        for piece in re.findall(r"\S+\s*|\s+", text):
            yield TextDelta(piece)
        yield Finish("end_turn")
