import json

import httpx
import pytest

from app.llm.anthropic import AnthropicLLM
from app.llm.base import Finish, LLMError, TextDelta, ToolSpec, ToolUse
from app.llm.openai_compat import OpenAICompatLLM, to_openai

pytestmark = pytest.mark.anyio

TOOLS = [ToolSpec("search_places", "find", {"type": "object", "properties": {}})]


def sse(events):
    return "".join(f"event: {name}\ndata: {json.dumps(data)}\n\n" for name, data in events)


async def collect(llm):
    return [e async for e in llm.stream("sys", [{"role": "user", "content": "hi"}], TOOLS, 100)]


async def test_anthropic_stream():
    seen = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["headers"] = request.headers
        seen["body"] = json.loads(request.content)
        body = sse(
            [
                (
                    "message_start",
                    {
                        "type": "message_start",
                        "message": {"usage": {"input_tokens": 25, "output_tokens": 1}},
                    },
                ),
                (
                    "content_block_start",
                    {
                        "type": "content_block_start",
                        "index": 0,
                        "content_block": {"type": "text", "text": ""},
                    },
                ),
                ("ping", {"type": "ping"}),
                (
                    "content_block_delta",
                    {
                        "type": "content_block_delta",
                        "index": 0,
                        "delta": {"type": "text_delta", "text": "Let me "},
                    },
                ),
                (
                    "content_block_delta",
                    {
                        "type": "content_block_delta",
                        "index": 0,
                        "delta": {"type": "text_delta", "text": "look."},
                    },
                ),
                ("content_block_stop", {"type": "content_block_stop", "index": 0}),
                (
                    "content_block_start",
                    {
                        "type": "content_block_start",
                        "index": 1,
                        "content_block": {
                            "type": "tool_use",
                            "id": "toolu_1",
                            "name": "search_places",
                            "input": {},
                        },
                    },
                ),
                (
                    "content_block_delta",
                    {
                        "type": "content_block_delta",
                        "index": 1,
                        "delta": {"type": "input_json_delta", "partial_json": '{"categ'},
                    },
                ),
                (
                    "content_block_delta",
                    {
                        "type": "content_block_delta",
                        "index": 1,
                        "delta": {"type": "input_json_delta", "partial_json": 'ory": "beach"}'},
                    },
                ),
                ("content_block_stop", {"type": "content_block_stop", "index": 1}),
                (
                    "message_delta",
                    {
                        "type": "message_delta",
                        "delta": {"stop_reason": "tool_use"},
                        "usage": {"output_tokens": 30},
                    },
                ),
                ("message_stop", {"type": "message_stop"}),
            ]
        )
        return httpx.Response(200, text=body, headers={"content-type": "text/event-stream"})

    llm = AnthropicLLM(
        "sk-test",
        "claude-haiku-5-5",
        client=httpx.AsyncClient(transport=httpx.MockTransport(handler)),
    )
    events = await collect(llm)
    assert events == [
        TextDelta("Let me "),
        TextDelta("look."),
        ToolUse("toolu_1", "search_places", {"category": "beach"}),
        Finish("tool_use", 25, 30),
    ]
    assert (
        seen["headers"]["x-api-key"] == "sk-test"
        and seen["headers"]["anthropic-version"] == "2023-06-01"
    )
    assert seen["body"]["stream"] is True and seen["body"]["tools"][0]["input_schema"] == {
        "type": "object",
        "properties": {},
    }
    assert seen["body"]["system"] == "sys" and seen["body"]["model"] == "claude-haiku-5-5"


async def test_anthropic_errors():
    def handler(request):
        return httpx.Response(
            529,
            json={"type": "error", "error": {"type": "overloaded_error", "message": "Overloaded"}},
        )

    llm = AnthropicLLM("k", "m", client=httpx.AsyncClient(transport=httpx.MockTransport(handler)))
    with pytest.raises(LLMError, match="529"):
        await collect(llm)

    def midstream(request):
        return httpx.Response(
            200, text=sse([("error", {"type": "error", "error": {"message": "Overloaded"}})])
        )

    llm = AnthropicLLM("k", "m", client=httpx.AsyncClient(transport=httpx.MockTransport(midstream)))
    with pytest.raises(LLMError, match="Overloaded"):
        await collect(llm)


async def test_openai_stream():
    seen = {}

    def handler(request):
        seen["body"] = json.loads(request.content)
        chunks = [
            {"choices": [{"index": 0, "delta": {"role": "assistant", "content": "Sure. "}}]},
            {
                "choices": [
                    {
                        "index": 0,
                        "delta": {
                            "tool_calls": [
                                {
                                    "index": 0,
                                    "id": "call_a",
                                    "type": "function",
                                    "function": {"name": "search_places", "arguments": ""},
                                }
                            ]
                        },
                    }
                ]
            },
            {
                "choices": [
                    {
                        "index": 0,
                        "delta": {
                            "tool_calls": [
                                {"index": 0, "function": {"arguments": '{"category":"beach"}'}}
                            ]
                        },
                    }
                ]
            },
            {"choices": [{"index": 0, "delta": {}, "finish_reason": "tool_calls"}]},
            {"choices": [], "usage": {"prompt_tokens": 50, "completion_tokens": 12}},
        ]
        body = "".join(f"data: {json.dumps(c)}\n\n" for c in chunks) + "data: [DONE]\n\n"
        return httpx.Response(200, text=body)

    llm = OpenAICompatLLM(
        "k", "gpt-x", client=httpx.AsyncClient(transport=httpx.MockTransport(handler))
    )
    events = await collect(llm)
    assert events == [
        TextDelta("Sure. "),
        ToolUse("call_a", "search_places", {"category": "beach"}),
        Finish("tool_use", 50, 12),
    ]
    assert seen["body"]["messages"][0] == {"role": "system", "content": "sys"}
    assert seen["body"]["tools"][0]["function"]["name"] == "search_places"


def test_to_openai_translates_tool_turns():
    msgs = to_openai(
        "sys",
        [
            {"role": "user", "content": "beaches"},
            {
                "role": "assistant",
                "content": [
                    {"type": "text", "text": "Looking."},
                    {
                        "type": "tool_use",
                        "id": "t1",
                        "name": "search_places",
                        "input": {"category": "beach"},
                    },
                ],
            },
            {
                "role": "user",
                "content": [{"type": "tool_result", "tool_use_id": "t1", "content": "{}"}],
            },
        ],
    )
    assert msgs[2] == {
        "role": "assistant",
        "content": "Looking.",
        "tool_calls": [
            {
                "id": "t1",
                "type": "function",
                "function": {"name": "search_places", "arguments": '{"category": "beach"}'},
            }
        ],
    }
    assert msgs[3] == {"role": "tool", "tool_call_id": "t1", "content": "{}"}
