"""Any OpenAI-compatible chat completions API, streamed."""

from __future__ import annotations

import json
from collections.abc import AsyncIterator
from typing import Any

import httpx

from app.llm.base import Finish, LLMError, LLMEvent, TextDelta, ToolSpec, ToolUse
from app.llm.sse import events

_STOP = {"stop": "end_turn", "tool_calls": "tool_use", "length": "max_tokens"}


def to_openai(system: str, messages: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """Translate neutral messages to chat-completions messages."""
    out: list[dict[str, Any]] = [{"role": "system", "content": system}]
    for m in messages:
        blocks = (
            m["content"]
            if isinstance(m["content"], list)
            else [{"type": "text", "text": m["content"]}]
        )
        text = "".join(b["text"] for b in blocks if b["type"] == "text")
        if m["role"] == "assistant":
            calls = [
                {
                    "id": b["id"],
                    "type": "function",
                    "function": {"name": b["name"], "arguments": json.dumps(b["input"])},
                }
                for b in blocks
                if b["type"] == "tool_use"
            ]
            msg: dict[str, Any] = {"role": "assistant", "content": text or None}
            if calls:
                msg["tool_calls"] = calls
            out.append(msg)
            continue
        for b in blocks:
            if b["type"] == "tool_result":
                out.append(
                    {"role": "tool", "tool_call_id": b["tool_use_id"], "content": b["content"]}
                )
        if text:
            out.append({"role": "user", "content": text})
    return out


class OpenAICompatLLM:
    def __init__(
        self,
        api_key: str,
        model: str,
        base_url: str = "https://api.openai.com/v1",
        timeout: float = 45.0,
        client: httpx.AsyncClient | None = None,
    ) -> None:
        self.model = model
        self._key = api_key
        self._url = base_url.rstrip("/") + "/chat/completions"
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
            "messages": to_openai(system, messages),
            "max_tokens": max_tokens,
            "stream": True,
            "stream_options": {"include_usage": True},
        }
        if tools:
            body["tools"] = [
                {
                    "type": "function",
                    "function": {
                        "name": t.name,
                        "description": t.description,
                        "parameters": t.parameters,
                    },
                }
                for t in tools
            ]
        calls: dict[int, dict[str, str]] = {}
        stop, input_tokens, output_tokens = "end_turn", 0, 0
        try:
            async with self._client.stream(
                "POST", self._url, json=body, headers={"Authorization": f"Bearer {self._key}"}
            ) as res:
                if res.status_code != 200:
                    detail = (await res.aread()).decode(errors="replace")[:300]
                    raise LLMError(f"openai: HTTP {res.status_code}: {detail}")
                async for _, data in events(res):
                    if data.strip() == "[DONE]":
                        break
                    chunk = json.loads(data)
                    if chunk.get("usage"):
                        input_tokens = chunk["usage"].get("prompt_tokens", 0)
                        output_tokens = chunk["usage"].get("completion_tokens", 0)
                    for choice in chunk.get("choices") or []:
                        delta = choice.get("delta") or {}
                        if delta.get("content"):
                            yield TextDelta(delta["content"])
                        for tc in delta.get("tool_calls") or []:
                            c = calls.setdefault(
                                tc.get("index", 0), {"id": "", "name": "", "args": ""}
                            )
                            c["id"] = tc.get("id") or c["id"]
                            fn = tc.get("function") or {}
                            c["name"] = fn.get("name") or c["name"]
                            c["args"] += fn.get("arguments") or ""
                        if choice.get("finish_reason"):
                            stop = _STOP.get(choice["finish_reason"], choice["finish_reason"])
        except httpx.HTTPError as err:
            raise LLMError(f"openai: {err}") from err
        for i in sorted(calls):
            c = calls[i]
            try:
                args = json.loads(c["args"] or "{}")
            except json.JSONDecodeError as err:
                raise LLMError(f"openai: bad tool arguments JSON: {err}") from err
            yield ToolUse(c["id"] or f"call_{i}", c["name"], args)
        yield Finish(stop, input_tokens, output_tokens)
