"""Claude through the Anthropic Messages API, streamed."""

from __future__ import annotations

import json
from collections.abc import AsyncIterator
from typing import Any

import httpx

from app.llm.base import Finish, LLMError, LLMEvent, TextDelta, ToolSpec, ToolUse
from app.llm.sse import events


class AnthropicLLM:
    def __init__(
        self,
        api_key: str,
        model: str,
        base_url: str = "https://api.anthropic.com",
        timeout: float = 45.0,
        client: httpx.AsyncClient | None = None,
    ) -> None:
        self.model = model
        self._key = api_key
        self._url = base_url.rstrip("/") + "/v1/messages"
        self._client = client or httpx.AsyncClient(timeout=httpx.Timeout(timeout, connect=10.0))

    async def stream(
        self,
        system: str,
        messages: list[dict[str, Any]],
        tools: list[ToolSpec],
        max_tokens: int,
    ) -> AsyncIterator[LLMEvent]:
        body: dict[str, Any] = {
            "model": self.model,
            "max_tokens": max_tokens,
            "system": system,
            "messages": messages,
            "stream": True,
        }
        if tools:
            body["tools"] = [
                {"name": t.name, "description": t.description, "input_schema": t.parameters}
                for t in tools
            ]
        headers = {
            "x-api-key": self._key,
            "anthropic-version": "2023-06-01",
            "content-type": "application/json",
        }
        blocks: dict[int, dict[str, Any]] = {}
        input_tokens = output_tokens = 0
        stop = "end_turn"
        try:
            async with self._client.stream("POST", self._url, json=body, headers=headers) as res:
                if res.status_code != 200:
                    detail = (await res.aread()).decode(errors="replace")[:300]
                    raise LLMError(f"anthropic: HTTP {res.status_code}: {detail}")
                async for name, data in events(res):
                    if name == "ping":
                        continue
                    ev = json.loads(data)
                    kind = ev.get("type", name)
                    if kind == "message_start":
                        usage = ev.get("message", {}).get("usage", {})
                        input_tokens = usage.get("input_tokens", 0)
                        output_tokens = usage.get("output_tokens", 0)
                    elif kind == "content_block_start":
                        block = ev["content_block"]
                        blocks[ev["index"]] = {**block, "_json": ""}
                    elif kind == "content_block_delta":
                        delta = ev["delta"]
                        if delta.get("type") == "text_delta":
                            yield TextDelta(delta["text"])
                        elif delta.get("type") == "input_json_delta":
                            blocks[ev["index"]]["_json"] += delta.get("partial_json", "")
                    elif kind == "content_block_stop":
                        block = blocks.pop(ev["index"], None)
                        if block and block.get("type") == "tool_use":
                            raw = block["_json"] or "{}"
                            try:
                                args = json.loads(raw)
                            except json.JSONDecodeError as err:
                                raise LLMError(f"anthropic: bad tool input JSON: {err}") from err
                            yield ToolUse(block["id"], block["name"], args)
                    elif kind == "message_delta":
                        stop = ev.get("delta", {}).get("stop_reason") or stop
                        output_tokens = ev.get("usage", {}).get("output_tokens", output_tokens)
                    elif kind == "error":
                        raise LLMError(f"anthropic: {ev.get('error', {}).get('message', data)}")
        except httpx.HTTPError as err:
            raise LLMError(f"anthropic: {err}") from err
        yield Finish(stop, input_tokens, output_tokens)
