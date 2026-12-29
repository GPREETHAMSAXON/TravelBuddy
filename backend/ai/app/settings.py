"""Configuration from environment variables, validated at startup."""

from __future__ import annotations

from functools import lru_cache
from typing import Literal

from pydantic import model_validator
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_file=None, extra="ignore")

    app_env: Literal["local", "staging", "production"] = "local"
    log_level: Literal["debug", "info", "warning", "error"] = "info"

    # Shared secret the core API sends in X-Internal-Token, and this service
    # sends back when calling the core's tools. Never exposed publicly.
    internal_token: str = ""

    # The core API's internal listener, where the assistant's tools live.
    core_api_url: str = "http://localhost:8081"

    # --- language model (behind a gateway, so it can be swapped) ---
    # scripted: a deterministic planner for local work, tests and CI (no key).
    # anthropic: Claude through the Messages API.
    # openai: any OpenAI-compatible chat completions API (OpenAI, a
    #         self-hosted model behind vLLM or Ollama, ...).
    llm_provider: Literal["scripted", "anthropic", "openai"] = "scripted"
    llm_model: str = "claude-haiku-5-5"
    anthropic_api_key: str = ""
    anthropic_base_url: str = "https://api.anthropic.com"
    openai_api_key: str = ""
    openai_base_url: str = "https://api.openai.com/v1"
    max_output_tokens: int = 900
    max_tool_rounds: int = 5
    llm_timeout_seconds: float = 45.0
    # US dollars per million tokens, for cost tracking and limits.
    price_input_per_mtok: float = 1.0
    price_output_per_mtok: float = 5.0

    # --- embeddings for retrieval (512 dimensions, stored in pgvector) ---
    # hash: a local hashing embedder (no key; fine for tests, weak for real
    #       questions). voyage / openai: hosted embedding models.
    embed_provider: Literal["hash", "voyage", "openai"] = "hash"
    embed_model: str = ""  # default per provider
    voyage_api_key: str = ""

    @model_validator(mode="after")
    def _check(self) -> Settings:
        errors = []
        if self.app_env != "local" and len(self.internal_token) < 32:
            errors.append("INTERNAL_TOKEN must be at least 32 characters outside local")
        if self.llm_provider == "anthropic" and not self.anthropic_api_key:
            errors.append("ANTHROPIC_API_KEY is required when LLM_PROVIDER=anthropic")
        if self.llm_provider == "openai" and not self.openai_api_key:
            errors.append("OPENAI_API_KEY is required when LLM_PROVIDER=openai")
        if self.embed_provider == "voyage" and not self.voyage_api_key:
            errors.append("VOYAGE_API_KEY is required when EMBED_PROVIDER=voyage")
        if self.embed_provider == "openai" and not self.openai_api_key:
            errors.append("OPENAI_API_KEY is required when EMBED_PROVIDER=openai")
        if self.app_env == "production" and self.llm_provider == "scripted":
            errors.append("LLM_PROVIDER=scripted is not allowed in production")
        if self.app_env == "production" and self.embed_provider == "hash":
            errors.append("EMBED_PROVIDER=hash is not allowed in production")
        if not 1 <= self.max_tool_rounds <= 8:
            errors.append("MAX_TOOL_ROUNDS must be 1 to 8")
        if errors:
            raise ValueError("; ".join(errors))
        return self


@lru_cache
def get_settings() -> Settings:
    return Settings()
