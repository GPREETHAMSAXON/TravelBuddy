"""The tools the model may call, and the client that runs them in the core API."""

from __future__ import annotations

import time
from typing import Any, Protocol

import httpx

from app.llm.base import ToolSpec

_ENDPOINT = {
    "type": "object",
    "properties": {
        "placeId": {"type": "string", "description": "A place ID from search_places."},
        "name": {"type": "string", "description": "A place name, or 'city centre'."},
    },
}

TOOLS: list[ToolSpec] = [
    ToolSpec(
        "search_places",
        "List places in the city from the TravelBuddy catalog, best first. Use for beaches, "
        "sights, must-visit places, viewpoints, heritage, food spots. Returns names, short "
        "descriptions, 'from' prices in paise and distance from the centre.",
        {
            "type": "object",
            "properties": {
                "category": {
                    "type": "string",
                    "enum": [
                        "beach",
                        "hills",
                        "viewpoint",
                        "heritage",
                        "culture",
                        "nature",
                        "adventure",
                        "food",
                    ],
                },
                "query": {"type": "string", "description": "Words to search for, e.g. a name."},
                "limit": {"type": "integer", "minimum": 1, "maximum": 10},
            },
        },
    ),
    ToolSpec(
        "get_place",
        "Full details of one place by ID.",
        {"type": "object", "properties": {"id": {"type": "string"}}, "required": ["id"]},
    ),
    ToolSpec(
        "search_knowledge",
        "Semantic search over place descriptions, curated experiences and verified buddies' "
        "bios. Use for open questions (food, culture, what to do) the other tools don't cover.",
        {
            "type": "object",
            "properties": {
                "query": {"type": "string"},
                "types": {
                    "type": "array",
                    "items": {"type": "string", "enum": ["place", "experience", "buddy"]},
                },
            },
            "required": ["query"],
        },
    ),
    ToolSpec(
        "list_experiences",
        "Curated multi-day experiences (packages) with their stops and 'from' prices.",
        {"type": "object", "properties": {}},
    ),
    ToolSpec(
        "find_buddies",
        "Verified local buddies (guides) ranked for this traveller. Optional date (YYYY-MM-DD) "
        "and trip length narrow it to buddies free then.",
        {
            "type": "object",
            "properties": {
                "date": {"type": "string"},
                "tripDuration": {
                    "type": "string",
                    "enum": ["one_to_three_hours", "three_to_five_hours", "half_day", "full_day"],
                },
                "languages": {"type": "array", "items": {"type": "string"}},
                "interests": {"type": "array", "items": {"type": "string"}},
                "limit": {"type": "integer", "minimum": 1, "maximum": 5},
            },
        },
    ),
    ToolSpec(
        "estimate_fare",
        "Estimated bike-taxi, auto and cab fares between two points, from typical local "
        "rates. 'from' defaults to the city centre. Always present results as estimates.",
        {
            "type": "object",
            "properties": {"from": _ENDPOINT, "to": _ENDPOINT, "at": {"type": "string"}},
            "required": ["to"],
        },
    ),
    ToolSpec(
        "plan_day",
        "A one-day route through catalog places with arrival times, travel times and typical "
        "cab costs. Use for itineraries.",
        {
            "type": "object",
            "properties": {
                "hours": {"type": "integer", "minimum": 4, "maximum": 12},
                "interests": {"type": "array", "items": {"type": "string"}},
                "startAt": {"type": "string", "description": "HH:MM"},
            },
        },
    ),
    ToolSpec(
        "add_to_wishlist",
        "Save a place or experience to the traveller's wishlist. Only when they ask.",
        {
            "type": "object",
            "properties": {"placeId": {"type": "string"}, "experienceId": {"type": "string"}},
        },
    ),
    ToolSpec(
        "add_to_trip",
        "Add a place, experience or buddy to the traveller's trip cart. Only when they ask.",
        {
            "type": "object",
            "properties": {
                "placeId": {"type": "string"},
                "experienceId": {"type": "string"},
                "buddyId": {"type": "string"},
            },
        },
    ),
]

TOOL_NAMES = {t.name for t in TOOLS}

STATUS = {
    "search_places": "Looking through places…",
    "get_place": "Checking the details…",
    "search_knowledge": "Searching the guide…",
    "list_experiences": "Looking at experiences…",
    "find_buddies": "Finding verified buddies…",
    "estimate_fare": "Estimating fares…",
    "plan_day": "Planning your day…",
    "add_to_wishlist": "Saving to your wishlist…",
    "add_to_trip": "Adding to your trip…",
}


class Core(Protocol):
    async def call(self, user_id: str, name: str, args: dict[str, Any]) -> dict[str, Any]: ...


class CoreError(Exception):
    """The core API failed (not a tool-level error the model can handle)."""


class CoreClient:
    """Calls the core API's internal tool endpoints."""

    def __init__(self, base_url: str, token: str, client: httpx.AsyncClient | None = None):
        self._base = base_url.rstrip("/")
        self._headers = {"X-Internal-Token": token}
        self._client = client or httpx.AsyncClient(timeout=httpx.Timeout(15.0, connect=5.0))

    async def call(self, user_id: str, name: str, args: dict[str, Any]) -> dict[str, Any]:
        try:
            res = await self._client.post(
                f"{self._base}/internal/v1/tools/{name}",
                json=args,
                headers={**self._headers, "X-Assistant-User": user_id},
            )
        except httpx.HTTPError as err:
            raise CoreError(f"core tool {name}: {err}") from err
        if res.status_code != 200:
            raise CoreError(f"core tool {name}: HTTP {res.status_code}")
        return res.json()


class Timed:
    """Wraps a core client to record each call for the message log."""

    def __init__(self, core: Core):
        self.core = core
        self.calls: list[dict[str, Any]] = []

    async def call(self, user_id: str, name: str, args: dict[str, Any]) -> dict[str, Any]:
        start = time.perf_counter()
        ok = False
        try:
            out = await self.core.call(user_id, name, args)
            ok = "error" not in out
            return out
        finally:
            shown = {k: v for k, v in args.items() if k != "embedding"}
            self.calls.append(
                {
                    "name": name,
                    "input": shown,
                    "ok": ok,
                    "ms": round((time.perf_counter() - start) * 1000),
                }
            )
