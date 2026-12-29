import pytest
from fastapi.testclient import TestClient
from pydantic import ValidationError

from app.main import create_app
from app.settings import Settings
from evals.fixture import FixtureCore
from tests.conftest import parse

TOKEN = "t" * 40
PROD = {
    "app_env": "production",
    "internal_token": TOKEN,
    "llm_provider": "anthropic",
    "anthropic_api_key": "k",
    "embed_provider": "voyage",
    "voyage_api_key": "v",
}


def client(**overrides) -> TestClient:
    app = create_app(Settings(**overrides), core=FixtureCore())

    @app.get("/private")
    async def private() -> dict[str, bool]:
        return {"ok": True}

    return TestClient(app)


def test_health_is_public_and_tagged():
    res = client(app_env="staging", internal_token=TOKEN).get("/health")
    assert res.status_code == 200
    assert res.json()["status"] == "ok"
    assert len(res.headers["X-Request-ID"]) == 32


def test_request_id_is_echoed_when_valid_and_replaced_when_not():
    c = client()
    assert c.get("/health", headers={"X-Request-ID": "abc-1"}).headers["X-Request-ID"] == "abc-1"
    replaced = c.get("/health", headers={"X-Request-ID": "bad id!"}).headers["X-Request-ID"]
    assert replaced != "bad id!" and len(replaced) == 32


def test_internal_token_required_on_private_routes():
    c = client(app_env="staging", internal_token=TOKEN)
    denied = c.get("/private")
    assert denied.status_code == 401
    assert denied.headers["content-type"] == "application/problem+json"
    assert c.get("/private", headers={"X-Internal-Token": "wrong"}).status_code == 401
    assert c.get("/private", headers={"X-Internal-Token": TOKEN}).status_code == 200


def test_token_mandatory_outside_local():
    with pytest.raises(ValidationError):
        Settings(app_env="production", internal_token="short")
    Settings(app_env="local")  # no token needed locally


def test_docs_hidden_outside_local():
    assert client(app_env="local").get("/docs").status_code == 200
    assert client(**PROD).get("/docs").status_code == 401


def test_production_needs_real_models():
    with pytest.raises(ValidationError, match="LLM_PROVIDER=scripted"):
        Settings(
            app_env="production", internal_token=TOKEN, embed_provider="voyage", voyage_api_key="v"
        )
    with pytest.raises(ValidationError, match="ANTHROPIC_API_KEY"):
        Settings(llm_provider="anthropic")
    Settings(**PROD)


def test_chat_streams_events():
    c = client(app_env="staging", internal_token=TOKEN)
    body = {
        "sessionId": "s",
        "userId": "u",
        "city": {"slug": "visakhapatnam", "name": "Visakhapatnam"},
        "message": "best beaches?",
    }
    assert c.post("/v1/chat", json=body).status_code == 401
    res = c.post("/v1/chat", json=body, headers={"X-Internal-Token": TOKEN})
    assert res.status_code == 200 and res.headers["content-type"].startswith("text/event-stream")
    events = parse([e + "\n\n" for e in res.text.strip().split("\n\n")])
    names = [n for n, _ in events]
    assert names[0] == "status" and "card" in names and names[-1] == "done"
    assert "Rushikonda Beach" in "".join(d["text"] for n, d in events if n == "delta")


def test_embed():
    c = client()
    res = c.post("/v1/embed", json={"texts": ["RK Beach street food", "temple"]}).json()
    assert res["model"] == "hash-512-v1" and res["dims"] == 512 and len(res["vectors"]) == 2
    assert len(res["vectors"][0]) == 512
    assert c.post("/v1/embed", json={"texts": []}).json()["vectors"] == []
