"""A stand-in for the core API's tools, holding the Visakhapatnam seed data.

It mirrors the core's tool results closely enough to test the assistant's
pipeline and score answers without a database. The live smoke test checks
the real tools.
"""

from __future__ import annotations

import math
from typing import Any

from app.embed import HashEmbedder

CENTRE = (17.6868, 83.2185)

PLACES = [
    (
        "p-rushikonda",
        "Rushikonda Beach",
        "beach",
        "Where the ocean meets adventure",
        "Blue Flag certified beach known for surfing, kayaking and scenic coastal views.",
        17.7826,
        83.3851,
        49900,
        "Activity packages",
    ),
    (
        "p-araku",
        "Araku Valley",
        "hills",
        "Serenity in the Eastern Ghats",
        "Hill station with waterfalls, coffee plantations and the Borra Caves, about 115 km from the city.",
        18.3273,
        82.8775,
        129900,
        "Day trips",
    ),
    (
        "p-kailasagiri",
        "Kailasagiri",
        "viewpoint",
        "Above the clouds, overlooking the sea",
        "Hilltop park with a ropeway and panoramic views of the coastline.",
        17.7493,
        83.3424,
        15000,
        "Ropeway and entry",
    ),
    (
        "p-yarada",
        "Yarada Beach",
        "beach",
        "Untouched beauty of the Vizag coast",
        "Golden sands surrounded by green hills and calm turquoise water.",
        17.6556,
        83.2700,
        69900,
        "Beachside tours",
    ),
    (
        "p-dolphins",
        "Dolphin's Nose",
        "heritage",
        "Historic beacon by the ocean",
        "Rocky headland with a lighthouse and views over the harbour and coast.",
        17.6766,
        83.2903,
        25000,
        "Lighthouse tour",
    ),
    (
        "p-rk",
        "RK Beach",
        "beach",
        "The city's favourite promenade",
        "Ramakrishna Beach: seafront promenade, evening street food and the submarine museum nearby.",
        17.7142,
        83.3237,
        None,
        "",
    ),
    (
        "p-kursura",
        "INS Kursura Submarine Museum",
        "heritage",
        "A real submarine on the beach",
        "Decommissioned Indian Navy submarine turned museum on RK Beach Road.",
        17.7180,
        83.3297,
        None,
        "",
    ),
    (
        "p-simhachalam",
        "Simhachalam Temple",
        "culture",
        "Eleventh-century temple heritage",
        "Sri Varaha Lakshmi Narasimha temple on Simhachalam hill.",
        17.7665,
        83.2503,
        None,
        "",
    ),
]

RATES = [  # vehicle, label, base, base_km, per_km, min, night %, seats
    ("bike_taxi", "Bike taxi", 2000, 2.0, 700, 2500, 0, 1),
    ("auto", "Auto", 3000, 1.5, 1500, 3000, 50, 3),
    ("mini_cab", "Mini cab", 6000, 2.0, 1400, 9900, 25, 4),
    ("sedan", "Sedan", 8000, 2.0, 1700, 12900, 25, 4),
    ("suv", "SUV", 11000, 2.0, 2200, 17900, 25, 6),
]

EXPERIENCES = [
    (
        "e-getaway",
        "Visakhapatnam Getaway",
        "Beaches, food and culture across the city.",
        3,
        ["beach", "food", "culture"],
        699900,
        [
            "Kailasagiri",
            "Rushikonda Beach",
            "INS Kursura Submarine Museum",
            "RK Beach",
            "Simhachalam Temple",
        ],
    ),
    (
        "e-araku",
        "Araku Valley Escape",
        "Waterfalls, coffee hills and caves.",
        2,
        ["nature", "waterfalls", "hills"],
        499900,
        ["Araku Valley"],
    ),
]

BUDDIES = [
    {
        "id": "b-ravi",
        "displayName": "Ravi Kumar",
        "about": "Born in Vizag; I love beaches and street food.",
        "languages": ["en", "te", "hi"],
        "interests": ["food", "beaches"],
        "areas": ["RK Beach"],
        "hourlyRate": {"amountMinor": 30000, "currency": "INR"},
        "estimatedPrice": None,
        "rating": 4.8,
        "reviewCount": 12,
        "matchScore": 82,
        "matchReasons": ["Speaks English"],
        "verified": True,
    },
    {
        "id": "b-lakshmi",
        "displayName": "Lakshmi",
        "about": "Temple history and heritage walks.",
        "languages": ["en", "te"],
        "interests": ["culture"],
        "areas": ["Simhachalam"],
        "hourlyRate": {"amountMinor": 25000, "currency": "INR"},
        "estimatedPrice": None,
        "rating": None,
        "reviewCount": 0,
        "matchScore": 70,
        "matchReasons": [],
        "verified": True,
    },
]


def _km(a: tuple[float, float], b: tuple[float, float]) -> float:
    r = math.pi / 180
    h = (
        math.sin((b[0] - a[0]) * r / 2) ** 2
        + math.cos(a[0] * r) * math.cos(b[0] * r) * math.sin((b[1] - a[1]) * r / 2) ** 2
    )
    return 2 * 6371 * math.asin(math.sqrt(h))


def _place(p: tuple) -> dict[str, Any]:
    pid, name, cat, tag, desc, lat, lng, price, note = p
    return {
        "id": pid,
        "name": name,
        "category": cat,
        "tagline": tag,
        "description": desc,
        "priceFrom": {"amountMinor": price, "currency": "INR"} if price else None,
        "priceNote": note,
        "location": {"lat": lat, "lng": lng},
        "distanceKmFromCentre": round(_km(CENTRE, (lat, lng)), 1),
        "rating": None,
        "imageUrl": None,
        "imageAsset": None,
    }


def _money(paise: float, step: int = 1000) -> dict[str, Any]:
    return {"amountMinor": int(round(paise / step) * step), "currency": "INR"}


class FixtureCore:
    """Answers tool calls from the seed data, recording them."""

    def __init__(self) -> None:
        self.calls: list[tuple[str, dict[str, Any]]] = []
        self.wishlist: list[str] = []
        self.cart: list[str] = []
        self._emb = HashEmbedder()
        self.docs = [("place", p[0], p[1], f"{p[1]} ({p[2]}). {p[3]}. {p[4]}") for p in PLACES]
        self.docs += [
            ("experience", e[0], e[1], f"{e[1]}: {e[2]} Stops: {', '.join(e[6])}")
            for e in EXPERIENCES
        ]
        self.docs += [
            ("buddy", b["id"], b["displayName"], f"{b['displayName']}: {b['about']}")
            for b in BUDDIES
        ]
        self.vectors = [self._emb.vector(d[3]) for d in self.docs]

    def find(self, name: str) -> tuple | None:
        low = name.lower().strip()
        for p in PLACES:
            if low and (low in p[1].lower() or p[1].lower() in low):
                return p
        words = [w for w in low.split() if len(w) > 3]
        for p in PLACES:
            if any(w in p[1].lower() for w in words):
                return p
        return None

    async def call(self, user_id: str, name: str, args: dict[str, Any]) -> dict[str, Any]:
        self.calls.append((name, args))
        if args.get("city", "visakhapatnam") != "visakhapatnam":
            return {"error": "unknown city"}
        handler = getattr(self, "t_" + name, None)
        if handler is None:
            return {"error": f"there is no tool called {name!r}"}
        return handler(args)

    def t_search_places(self, a: dict[str, Any]) -> dict[str, Any]:
        places = list(PLACES)
        if a.get("query"):
            hit = self.find(a["query"])
            places = [hit] if hit else []
        if a.get("category"):
            places = [p for p in places if p[2] == a["category"]]
        return {
            "city": "Visakhapatnam",
            "places": [_place(p) for p in places[: a.get("limit") or 6]],
            "note": "paise",
        }

    def t_get_place(self, a: dict[str, Any]) -> dict[str, Any]:
        for p in PLACES:
            if p[0] == a.get("id"):
                return _place(p)
        return {"error": "no such place"}

    def t_search_knowledge(self, a: dict[str, Any]) -> dict[str, Any]:
        q = a["embedding"]
        types = a.get("types") or ["place", "experience", "buddy"]
        scored = [
            (sum(x * y for x, y in zip(q, v, strict=True)), d)
            for d, v in zip(self.docs, self.vectors, strict=True)
            if d[0] in types
        ]
        scored.sort(key=lambda s: -s[0])
        return {
            "passages": [
                {"type": d[0], "id": d[1], "title": d[2], "content": d[3], "score": round(s, 3)}
                for s, d in scored[:5]
            ]
        }

    def t_list_experiences(self, a: dict[str, Any]) -> dict[str, Any]:
        return {
            "city": "Visakhapatnam",
            "experiences": [
                {
                    "id": e[0],
                    "title": e[1],
                    "summary": e[2],
                    "durationDays": e[3],
                    "tags": e[4],
                    "priceFrom": {"amountMinor": e[5], "currency": "INR"},
                    "stops": e[6],
                }
                for e in EXPERIENCES
            ],
        }

    def t_find_buddies(self, a: dict[str, Any]) -> dict[str, Any]:
        return {
            "city": "Visakhapatnam",
            "buddies": BUDDIES[: a.get("limit") or 3],
            "note": "verified",
        }

    def _point(self, e: dict[str, Any] | None) -> tuple[tuple[float, float], str] | None:
        e = e or {}
        if e.get("placeId"):
            for p in PLACES:
                if p[0] == e["placeId"]:
                    return (p[5], p[6]), p[1]
            return None
        name = (e.get("name") or "").strip()
        if not name or "centre" in name.lower() or "center" in name.lower():
            return CENTRE, "Visakhapatnam city centre"
        p = self.find(name)
        return ((p[5], p[6]), p[1]) if p else None

    def t_estimate_fare(self, a: dict[str, Any]) -> dict[str, Any]:
        frm, to = self._point(a.get("from")), self._point(a.get("to"))
        if not frm or not to:
            return {"error": "no such place; use search_places first"}
        km = max(_km(frm[0], to[0]) * 1.35, 0.5)
        opts = []
        for v, label, base, base_km, per_km, mn, _night, seats in RATES:
            fare = max(base + max(km - base_km, 0) * per_km, mn)
            opts.append(
                {
                    "vehicle": v,
                    "label": label,
                    "seats": seats,
                    "low": _money(fare * 0.9),
                    "high": _money(fare * 1.2),
                }
            )
        return {
            "from": frm[1],
            "to": to[1],
            "distanceKm": round(km, 1),
            "night": False,
            "options": opts,
            "note": "estimates",
        }

    def t_plan_day(self, a: dict[str, Any]) -> dict[str, Any]:
        hours = a.get("hours") or 8
        visit = {"beach": 90, "viewpoint": 75, "heritage": 60, "culture": 60}
        here, clock, used, stops = CENTRE, 9 * 60, 0, []
        pool = [p for p in PLACES if _km(CENTRE, (p[5], p[6])) <= 60]
        while pool:
            p = min(pool, key=lambda p: _km(here, (p[5], p[6])))
            pool.remove(p)
            road = max(_km(here, (p[5], p[6])) * 1.35, 0.5)
            travel, stay = math.ceil(road / 25 * 60), visit.get(p[2], 60)
            if used + travel + stay > hours * 60:
                continue
            clock += travel
            arrive = f"{clock // 60:02d}:{clock % 60:02d}"
            clock += stay
            used += travel + stay
            stops.append(
                {
                    "arrive": arrive,
                    "leave": f"{clock // 60:02d}:{clock % 60:02d}",
                    "place": _place(p),
                    "travelMinutesFromPrevious": travel,
                    "travelKmFromPrevious": round(road, 1),
                    "cabEstimate": _money(max(6000 + max(road - 2, 0) * 1400, 9900)),
                }
            )
            here = (p[5], p[6])
        return {
            "city": "Visakhapatnam",
            "start": "09:00",
            "end": f"{clock // 60:02d}:{clock % 60:02d}",
            "stops": stops,
            "note": "estimates",
        }

    def t_add_to_wishlist(self, a: dict[str, Any]) -> dict[str, Any]:
        pid = a.get("placeId") or a.get("experienceId")
        p = next((p for p in PLACES if p[0] == pid), None)
        if not p:
            return {"error": "give a placeId from a search"}
        self.wishlist.append(pid)
        return {"saved": True, "kind": "place", "id": pid, "name": p[1]}

    def t_add_to_trip(self, a: dict[str, Any]) -> dict[str, Any]:
        pid = a.get("placeId")
        p = next((p for p in PLACES if p[0] == pid), None)
        if not p:
            return {"error": "give a placeId from a search"}
        self.cart.append(pid)
        return {
            "added": True,
            "kind": "place",
            "id": pid,
            "name": p[1],
            "itemsInTrip": len(self.cart),
        }
