"""Embeddings for retrieval: 512 dimensions, so they fit assistant.embeddings."""

from __future__ import annotations

import hashlib
import math
import re
from typing import Literal, Protocol

import httpx

DIMS = 512
Kind = Literal["document", "query"]


class Embedder(Protocol):
    model: str

    async def embed(self, texts: list[str], kind: Kind) -> list[list[float]]: ...


_WORD = re.compile(r"[a-z0-9]+")
_STOP = set(
    "a an the and or of to in on at for with is are was be it this that what where which who "
    "how me my i you your we our can should do does any some best good".split()
)


class HashEmbedder:
    """Feature hashing of words, word pairs and word prefixes.

    No model and no network: good enough to retrieve by shared vocabulary in
    tests and local work, far weaker than a real model for paraphrases.
    """

    model = "hash-512-v1"

    async def embed(self, texts: list[str], kind: Kind) -> list[list[float]]:
        return [self.vector(t) for t in texts]

    def vector(self, text: str) -> list[float]:
        v = [0.0] * DIMS
        words = [w for w in _WORD.findall(text.lower()) if w not in _STOP]
        feats = words + [f"{a}_{b}" for a, b in zip(words, words[1:], strict=False)]
        feats += [w[:5] for w in words if len(w) > 5]  # crude stemming: beaches ~ beach
        for f in feats:
            h = hashlib.blake2b(f.encode(), digest_size=8).digest()
            idx = int.from_bytes(h[:4], "little") % DIMS
            sign = 1.0 if h[4] & 1 else -1.0
            v[idx] += sign
        norm = math.sqrt(sum(x * x for x in v)) or 1.0
        return [x / norm for x in v]


class VoyageEmbedder:
    def __init__(
        self, api_key: str, model: str = "voyage-4-lite", client: httpx.AsyncClient | None = None
    ):
        self.model = model
        self._key = api_key
        self._client = client or httpx.AsyncClient(timeout=30.0)

    async def embed(self, texts: list[str], kind: Kind) -> list[list[float]]:
        if not texts:
            return []
        res = await self._client.post(
            "https://api.voyageai.com/v1/embeddings",
            headers={"Authorization": f"Bearer {self._key}"},
            json={
                "input": texts,
                "model": self.model,
                "input_type": kind,
                "output_dimension": DIMS,
            },
        )
        res.raise_for_status()
        data = sorted(res.json()["data"], key=lambda d: d["index"])
        return [d["embedding"] for d in data]


class OpenAIEmbedder:
    def __init__(
        self,
        api_key: str,
        model: str = "text-embedding-3-small",
        base_url: str = "https://api.openai.com/v1",
        client: httpx.AsyncClient | None = None,
    ):
        self.model = model
        self._key = api_key
        self._url = base_url.rstrip("/") + "/embeddings"
        self._client = client or httpx.AsyncClient(timeout=30.0)

    async def embed(self, texts: list[str], kind: Kind) -> list[list[float]]:
        if not texts:
            return []
        res = await self._client.post(
            self._url,
            headers={"Authorization": f"Bearer {self._key}"},
            json={"input": texts, "model": self.model, "dimensions": DIMS},
        )
        res.raise_for_status()
        data = sorted(res.json()["data"], key=lambda d: d["index"])
        return [d["embedding"] for d in data]
