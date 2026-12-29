"""FastAPI application: the assistant's chat stream, embeddings and health."""

from __future__ import annotations

import hmac
import json
import logging
import re
import secrets
import sys
import time
from collections.abc import Awaitable, Callable
from typing import Any

from fastapi import FastAPI, Request, Response
from fastapi.responses import JSONResponse, StreamingResponse
from pydantic import BaseModel, Field

from app import agent
from app.embed import DIMS, Embedder, HashEmbedder, OpenAIEmbedder, VoyageEmbedder
from app.llm.anthropic import AnthropicLLM
from app.llm.base import LLM
from app.llm.openai_compat import OpenAICompatLLM
from app.llm.scripted import ScriptedLLM
from app.settings import Settings, get_settings
from app.tools import Core, CoreClient

VERSION = "0.8.0"
_REQUEST_ID = re.compile(r"^[A-Za-z0-9_-]{1,64}$")
_PUBLIC_PATHS = {"/health"}


class _JSONFormatter(logging.Formatter):
    def format(self, record: logging.LogRecord) -> str:
        payload = {
            "time": self.formatTime(record, "%Y-%m-%dT%H:%M:%S%z"),
            "level": record.levelname,
            "msg": record.getMessage(),
            "service": "travelbuddy-ai",
        }
        payload.update(getattr(record, "fields", {}))
        return json.dumps(payload)


def _configure_logging(settings: Settings) -> logging.Logger:
    log = logging.getLogger("travelbuddy.ai")
    log.handlers.clear()
    handler = logging.StreamHandler(sys.stdout)
    handler.setFormatter(_JSONFormatter())
    log.addHandler(handler)
    log.setLevel(settings.log_level.upper())
    log.propagate = False
    return log


def _problem(status: int, code: str, detail: str, request_id: str) -> JSONResponse:
    return JSONResponse(
        status_code=status,
        media_type="application/problem+json",
        content={
            "type": f"https://api.travelbuddy.app/problems/{code}",
            "title": code.replace("-", " ").capitalize(),
            "status": status,
            "detail": detail,
            "requestId": request_id,
        },
        headers={"X-Request-ID": request_id},
    )


def build_llm(s: Settings) -> LLM:
    if s.llm_provider == "anthropic":
        return AnthropicLLM(
            s.anthropic_api_key, s.llm_model, s.anthropic_base_url, s.llm_timeout_seconds
        )
    if s.llm_provider == "openai":
        return OpenAICompatLLM(
            s.openai_api_key, s.llm_model, s.openai_base_url, s.llm_timeout_seconds
        )
    return ScriptedLLM()


def build_embedder(s: Settings) -> Embedder:
    if s.embed_provider == "voyage":
        return VoyageEmbedder(s.voyage_api_key, s.embed_model or "voyage-4-lite")
    if s.embed_provider == "openai":
        return OpenAIEmbedder(
            s.openai_api_key, s.embed_model or "text-embedding-3-small", s.openai_base_url
        )
    return HashEmbedder()


class Turn(BaseModel):
    role: str
    content: str


class City(BaseModel):
    slug: str
    name: str


class ChatIn(BaseModel):
    sessionId: str  # noqa: N815 - the core API's JSON names
    userId: str  # noqa: N815
    city: City
    message: str = Field(min_length=1, max_length=4000)
    area: str = ""
    history: list[Turn] | None = Field(default=None, max_length=40)
    quickAction: str = ""  # noqa: N815
    now: str = ""
    userName: str = ""  # noqa: N815
    language: str = "en"  # en | hi | te


class EmbedIn(BaseModel):
    texts: list[str] = Field(max_length=64)
    kind: str = "document"


def create_app(
    settings: Settings | None = None,
    llm: LLM | None = None,
    core: Core | None = None,
    embedder: Embedder | None = None,
) -> FastAPI:
    settings = settings or get_settings()
    log = _configure_logging(settings)
    llm = llm or build_llm(settings)
    core = core or CoreClient(settings.core_api_url, settings.internal_token)
    embedder = embedder or build_embedder(settings)
    prices = agent.Prices(settings.price_input_per_mtok, settings.price_output_per_mtok)
    started = time.monotonic()

    app = FastAPI(
        title="TravelBuddy AI",
        version=VERSION,
        docs_url="/docs" if settings.app_env == "local" else None,
        redoc_url=None,
        openapi_url="/openapi.json" if settings.app_env == "local" else None,
    )

    @app.middleware("http")
    async def request_context(
        request: Request, call_next: Callable[[Request], Awaitable[Response]]
    ) -> Response:
        incoming = request.headers.get("X-Request-ID", "")
        request_id = incoming if _REQUEST_ID.match(incoming) else secrets.token_hex(16)
        start = time.perf_counter()

        if request.url.path not in _PUBLIC_PATHS and settings.internal_token:
            sent = request.headers.get("X-Internal-Token", "")
            if not hmac.compare_digest(sent, settings.internal_token):
                return _problem(
                    401, "unauthorized", "missing or invalid internal token", request_id
                )

        response = await call_next(request)
        response.headers["X-Request-ID"] = request_id
        log.info(
            "http request",
            extra={
                "fields": {
                    "request_id": request_id,
                    "method": request.method,
                    "path": request.url.path,
                    "status": response.status_code,
                    "duration_ms": round((time.perf_counter() - start) * 1000, 2),
                }
            },
        )
        return response

    @app.get("/health")
    async def health() -> dict[str, object]:
        return {
            "status": "ok",
            "version": VERSION,
            "uptimeSeconds": int(time.monotonic() - started),
            "model": llm.model,
            "embeddings": embedder.model,
        }

    @app.post("/v1/chat")
    async def chat(body: ChatIn) -> StreamingResponse:
        req = agent.ChatRequest(
            session_id=body.sessionId,
            user_id=body.userId,
            city_slug=body.city.slug,
            city_name=body.city.name,
            message=body.message,
            area=body.area,
            history=[t.model_dump() for t in body.history or []],
            quick_action=body.quickAction,
            now=body.now,
            user_name=body.userName,
            language=body.language if body.language in ("en", "hi", "te") else "en",
        )
        stream = agent.run(
            req, llm, core, embedder, prices, settings.max_tool_rounds, settings.max_output_tokens
        )
        return StreamingResponse(
            stream, media_type="text/event-stream", headers={"Cache-Control": "no-store"}
        )

    @app.post("/v1/embed", response_model=None)
    async def embed(body: EmbedIn) -> dict[str, Any] | JSONResponse:
        kind = "query" if body.kind == "query" else "document"
        vectors = await embedder.embed(body.texts, kind)
        if any(len(v) != DIMS for v in vectors):
            return _problem(500, "internal-error", "embedding size mismatch", "")
        return {"model": embedder.model, "dims": DIMS, "vectors": vectors}

    return app


app = create_app()
