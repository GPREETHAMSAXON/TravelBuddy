"""Cards shown with a reply, built from tool results (never from model text)."""

from __future__ import annotations

from typing import Any

from app.safety import Guard


def money(paise: int | None) -> str:
    """₹1,234 in Indian digit grouping."""
    if paise is None:
        return ""
    rupees = round(paise / 100)
    s = str(abs(rupees))
    if len(s) > 3:
        head, tail = s[:-3], s[-3:]
        groups = []
        while len(head) > 2:
            groups.insert(0, head[-2:])
            head = head[:-2]
        if head:
            groups.insert(0, head)
        s = ",".join(groups) + "," + tail
    return ("-₹" if rupees < 0 else "₹") + s


def _amounts(value: Any, guard: Guard) -> None:
    """Allow every amount in a tool result (any {"amountMinor": n} object)."""
    if isinstance(value, dict):
        if isinstance(value.get("amountMinor"), int):
            guard.allow_paise(value["amountMinor"])
        for v in value.values():
            _amounts(v, guard)
    elif isinstance(value, list):
        for v in value:
            _amounts(v, guard)


def _place(p: dict[str, Any]) -> dict[str, Any]:
    return {
        "type": "place",
        "id": p["id"],
        "name": p["name"],
        "category": p.get("category", ""),
        "tagline": p.get("tagline", ""),
        "priceFrom": p.get("priceFrom"),
        "priceNote": p.get("priceNote", ""),
        "distanceKm": p.get("distanceKmFromCentre"),
        "imageUrl": p.get("imageUrl"),
        "imageAsset": p.get("imageAsset"),
        "actions": ["add_to_trip", "add_to_wishlist"],
    }


def build(tool: str, result: dict[str, Any], guard: Guard) -> list[dict[str, Any]]:
    """Cards for one tool result; also teaches the guard its amounts."""
    _amounts(result, guard)
    if "error" in result:
        return []
    if tool == "search_places":
        return [_place(p) for p in result.get("places", [])[:5]]
    if tool == "get_place":
        return [_place(result)]
    if tool == "find_buddies":
        return [
            {
                "type": "buddy",
                "id": b["id"],
                "displayName": b["displayName"],
                "languages": b.get("languages", []),
                "interests": b.get("interests", []),
                "rating": b.get("rating"),
                "reviewCount": b.get("reviewCount", 0),
                "hourlyRate": b.get("hourlyRate"),
                "matchScore": b.get("matchScore"),
                "verified": b.get("verified", True),
                "actions": ["view_profile", "add_to_trip"],
            }
            for b in result.get("buddies", [])
        ]
    if tool == "estimate_fare":
        return [
            {
                "type": "fare",
                "from": result["from"],
                "to": result["to"],
                "distanceKm": result["distanceKm"],
                "night": result.get("night", False),
                "options": result["options"],
                "note": "Estimate from typical local rates, not a quote.",
            }
        ]
    if tool == "plan_day":
        return [
            {
                "type": "itinerary",
                "start": result["start"],
                "end": result["end"],
                "stops": [
                    {
                        "arrive": s["arrive"],
                        "leave": s["leave"],
                        "placeId": s["place"]["id"],
                        "name": s["place"]["name"],
                        "travelMinutes": s["travelMinutesFromPrevious"],
                        "cabEstimate": s.get("cabEstimate"),
                    }
                    for s in result["stops"]
                ],
                "note": "Times and cab costs are estimates.",
            }
        ]
    if tool == "list_experiences":
        return [
            {
                "type": "experience",
                "id": e["id"],
                "title": e["title"],
                "summary": e["summary"],
                "durationDays": e["durationDays"],
                "priceFrom": e["priceFrom"],
                "stops": e["stops"],
            }
            for e in result.get("experiences", [])
        ]
    if tool in ("add_to_wishlist", "add_to_trip"):
        return [
            {
                "type": "action",
                "kind": "wishlist" if tool == "add_to_wishlist" else "trip",
                "target": result.get("kind"),
                "id": result.get("id"),
                "name": result.get("name", ""),
                "ok": bool(result.get("saved") or result.get("added")),
            }
        ]
    return []
