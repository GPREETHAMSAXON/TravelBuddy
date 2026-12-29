"""The gateway interface every model provider implements.

Messages use one neutral shape (close to Anthropic's): a list of
``{"role": "user" | "assistant", "content": [block, ...]}`` where a block is
``{"type": "text", "text": ...}``, ``{"type": "tool_use", "id", "name",
"input"}`` (assistant) or ``{"type": "tool_result", "tool_use_id", "content",
"is_error"}`` (user). Providers translate to and from their own wire format.
"""

from __future__ import annotations

from collections.abc import AsyncIterator
from dataclasses import dataclass, field
from typing import Any, Protocol


@dataclass
class ToolSpec:
    name: str
    description: str
    parameters: dict[str, Any]  # JSON Schema for the input object


@dataclass
class TextDelta:
    text: str


@dataclass
class ToolUse:
    id: str
    name: str
    input: dict[str, Any]


@dataclass
class Finish:
    stop_reason: str  # "end_turn" | "tool_use" | "max_tokens" | ...
    input_tokens: int = 0
    output_tokens: int = 0


LLMEvent = TextDelta | ToolUse | Finish


@dataclass
class Usage:
    input_tokens: int = 0
    output_tokens: int = 0
    calls: int = 0
    extra: dict[str, Any] = field(default_factory=dict)


class LLMError(Exception):
    """The provider failed (network, quota, bad response)."""


class LLM(Protocol):
    model: str

    def stream(
        self,
        system: str,
        messages: list[dict[str, Any]],
        tools: list[ToolSpec],
        max_tokens: int,
    ) -> AsyncIterator[LLMEvent]:
        """Yield text deltas and complete tool calls, then one Finish."""
        ...
