"""Internal candidate preview and durable gRPC runtime. No customer channel access."""

import logging
import os
import secrets
from contextlib import asynccontextmanager
from typing import Annotated, Literal

from fastapi import Depends, FastAPI, Header, HTTPException
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from langsmith import tracing_context
from pydantic import BaseModel, ConfigDict, Field

from hexta_ai.rpc import ai_role_from_env, start_server
from hexta_ai.graph import PreviewRequest, PreviewResult, build_graph
from hexta_ai.knowledge.service import knowledge_from_env
from hexta_ai.providers import BaseAIProvider, ProviderError, is_real, provider_from_env
from hexta_ai.routing import router_from_env
from hexta_ai.tools import tools_from_env
from hexta_ai.schemas.consultant import ConsultantRequest, ConsultantResponse
from hexta_ai.graph_consultant import consultant_graph, create_consultant_graph

log = logging.getLogger(__name__)


_FROM_ENV = object()


class CaptionRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    brief: str = Field(default="", max_length=2000)
    draft: str = Field(default="", max_length=4000)
    tone: str = Field(default="", max_length=100)
    language: Literal["vi", "en"] = "vi"


class CaptionResult(BaseModel):
    text: str
    simulated: bool


def sessions_from_env(provider):
    """Session context builder with the durable L1 summary cache when AI_DATABASE_URL is set. A misconfigured
    context setting falls back to the defaults with an error log; a missing database disables the cache only."""
    from hexta_ai.context import ContextConfig, SessionContextBuilder, SummaryStore, context_config_from_env
    from hexta_ai.store import PostgresPool

    try:
        config = context_config_from_env()
    except RuntimeError as error:
        log.error("Session context uses its defaults: %s (misconfiguration)", error)
        config = ContextConfig()
    dsn = os.getenv("AI_DATABASE_URL", "").strip()
    pool = PostgresPool(dsn, min_size=1, max_size=4) if dsn else None
    return SessionContextBuilder(provider, SummaryStore(pool) if pool else None, config), pool


class RuntimeProfile:
    """Identity checked by durable recovery: paid when the answer model, Jev or embeddings are real. An offline
    router (AI_FAKE_ROUTER) is simulated and keeps the profile simulated."""

    def __init__(self, provider, router, knowledge):
        self.name = provider.name
        self.model = provider.model
        self.simulated = (provider.simulated and (router is None or getattr(router, "simulated", False))
                          and (knowledge is None or knowledge.simulated))


class Runtime:
    """The AI runtime shared by the API role and the worker role (P10): the answer graph and what it holds."""

    def __init__(self, selected, router, knowledge, profile, run, consultant, summaries_pool, enabled):
        self.selected, self.router, self.knowledge, self.profile = selected, router, knowledge, profile
        self.run, self.consultant, self.summaries_pool, self.enabled = run, consultant, summaries_pool, enabled
        self.tools = None

    async def close(self):
        await self.selected.close()
        if self.router is not None:
            await self.router.close()
        if self.knowledge is not None:
            await self.knowledge.close()
        if self.summaries_pool is not None:
            await self.summaries_pool.close()
        if self.tools is not None:
            await self.tools.close()


def build_runtime(provider: BaseAIProvider | None = None, *, router=_FROM_ENV, knowledge=_FROM_ENV,
                  tools=_FROM_ENV) -> Runtime:
    # Fail-safe (owner decision 2026-11-26): missing or partial AI settings disable AI with a logged reason instead
    # of failing startup. Only a real (paid) answer model may turn on Jev or paid embeddings: disabled AI and the
    # offline fake provider never bill anything, whatever keys are present, so a fake answer can only come from
    # the explicit offline demo router (AI_FAKE_ROUTER) and stays labelled simulated.
    selected = provider if provider is not None else provider_from_env()
    enabled = selected.name != "disabled"
    real = is_real(selected)
    router = router_from_env(ai_enabled=enabled, paid_allowed=real) if router is _FROM_ENV else router
    knowledge = knowledge_from_env(paid_embeddings=real) if knowledge is _FROM_ENV else knowledge
    profile = RuntimeProfile(selected, router, knowledge)
    full = getattr(getattr(knowledge, "config", None), "full_catalog_max_tokens", 0)
    if real and full and full + 40000 > selected.max_input_tokens:
        log.error("AI_KNOWLEDGE_FULL_MAX_TOKENS leaves less than 40000 of AI_MAX_INPUT_TOKENS for instructions and the "
                  "conversation; catalogs near the limit fall back to search")
    sessions, summaries_pool = sessions_from_env(selected)
    # Live tools only serve a real or offline answer model; disabled AI never reaches the answer route.
    tools = (tools_from_env() if enabled else None) if tools is _FROM_ENV else tools
    graph = build_graph(selected, router=router, knowledge=knowledge, simulated=profile.simulated, sessions=sessions,
                        tools=tools)
    consultant = consultant_graph if enabled else create_consultant_graph(provider="disabled")
    state = ("enabled" if real else "SIMULATED (offline fake provider, no paid call)" if enabled
             else "DISABLED (exact scripts only, everything else to staff)")
    log.warning("AI runtime %s: provider=%s model=%s router=%s tools=%s embeddings=%s", state,
                selected.name, selected.model, getattr(router, "name", "jev" if router else "none"),
                "on" if tools else "off", getattr(getattr(knowledge, "embeddings", None), "model", "none"))

    async def run(request: PreviewRequest) -> PreviewResult:
        # Never inherit hosted tracing settings for prompts, PII or credentials.
        with tracing_context(enabled=False):
            result = await graph.ainvoke({"request": request}, {"recursion_limit": 12})
        return result["result"]

    runtime = Runtime(selected, router, knowledge, profile, run, consultant, summaries_pool, enabled)
    runtime.tools = tools
    return runtime


def internal_token_from_env(internal_token: str | None = None) -> str:
    token = internal_token if internal_token is not None else os.getenv("AI_INTERNAL_TOKEN", "")
    if len(token) < 24:
        raise RuntimeError("AI_INTERNAL_TOKEN must contain at least 24 characters")
    return token


def create_app(internal_token: str | None = None, provider: BaseAIProvider | None = None, *,
               router=_FROM_ENV, knowledge=_FROM_ENV) -> FastAPI:
    token = internal_token_from_env(internal_token)
    rt = build_runtime(provider, router=router, knowledge=knowledge)
    selected, profile, run, consultant, knowledge = rt.selected, rt.profile, rt.run, rt.consultant, rt.knowledge
    runtime = {}

    @asynccontextmanager
    async def lifespan(app):
        server = service = None
        try:
            if os.getenv("AI_GRPC_ENABLED", "true").lower() == "true":
                # AI_ROLE=api serves gRPC without run workers (they run in the ai-worker container, P10).
                server, service = await start_server(
                    token, os.getenv("AI_GRPC_ADDRESS", "0.0.0.0:50051"), runner=run, provider=profile,
                    knowledge=knowledge, workers=ai_role_from_env() != "api",
                )
            runtime["service"] = service
            yield
        finally:
            if server:
                await server.stop(grace=2)
            if service:
                await service.close()
            await rt.close()

    app = FastAPI(lifespan=lifespan, title="Hexta AI Service", version="0.2.0",
                  docs_url=None, redoc_url=None)

    @app.exception_handler(RequestValidationError)
    async def invalid_input(request, error):
        return JSONResponse(status_code=422, content={"detail": "Invalid preview input"})

    def authenticate(authorization: Annotated[str | None, Header()] = None) -> None:
        if not secrets.compare_digest((authorization or "").encode(), f"Bearer {token}".encode()):
            raise HTTPException(status_code=401, detail="Invalid service credentials")

    @app.get("/health/live")
    def live() -> dict:
        return {"status": "ok", "provider": selected.name, "simulated": profile.simulated}

    @app.get("/health/ready")
    async def ready() -> dict:
        service = runtime.get("service")
        if service and hasattr(service, "ready"):
            try:
                await service.ready()
            except Exception:
                raise HTTPException(status_code=503, detail="AI runtime unavailable") from None
        return {"status": "ready", "provider": selected.name, "simulated": profile.simulated}

    @app.post("/internal/v1/preview", response_model=PreviewResult,
              dependencies=[Depends(authenticate)])
    async def preview(request: PreviewRequest) -> PreviewResult:
        try:
            return await run(request)
        except ProviderError as error:
            status = 429 if error.code == "QUOTA_EXCEEDED" else 422 if error.code == "INPUT_BUDGET_EXCEEDED" else 503
            raise HTTPException(status_code=status, detail=error.code) from None
        except Exception:
            raise HTTPException(status_code=503, detail="LLM_PROVIDER_ERROR") from None

    @app.post("/internal/v1/caption", response_model=CaptionResult, dependencies=[Depends(authenticate)])
    async def caption(request: CaptionRequest) -> CaptionResult:
        if not rt.enabled:
            raise HTTPException(status_code=503, detail="AI_DISABLED")
        if not (request.brief.strip() or request.draft.strip()):
            raise HTTPException(status_code=422, detail="Invalid preview input")
        try:
            # One call, no retry; never inherit hosted tracing settings for what staff wrote.
            with tracing_context(enabled=False):
                result, _ = await selected.caption(request.model_dump())
        except ProviderError as error:
            status = 429 if error.code == "QUOTA_EXCEEDED" else 422 if error.code == "INPUT_BUDGET_EXCEEDED" else 503
            raise HTTPException(status_code=status, detail=error.code) from None
        except Exception:
            raise HTTPException(status_code=503, detail="LLM_PROVIDER_ERROR") from None
        return CaptionResult(text=result.text.strip(), simulated=profile.simulated)

    @app.post("/internal/v1/consult", response_model=ConsultantResponse,
              dependencies=[Depends(authenticate)])
    async def consult(request: ConsultantRequest) -> ConsultantResponse:
        with tracing_context(enabled=False):
            result = await consultant.ainvoke({"request": request}, {"recursion_limit": 10})
        return result["final_response"]

    return app
