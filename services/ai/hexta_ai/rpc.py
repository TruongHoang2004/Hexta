"""Shared RPC validation and offline memory adapter; runtime selects durable storage."""

import asyncio
import hashlib
import os
import re
import secrets
from collections.abc import Awaitable, Callable

import grpc
from langsmith import tracing_context
from pydantic import ValidationError

from hexta.ai.v1 import service_pb2 as pb
from hexta.ai.v1 import service_pb2_grpc as rpc
from hexta_ai.graph import PreviewRequest, PreviewResult, preview_graph
from hexta_ai.knowledge.embeddings import EmbeddingError
from hexta_ai.knowledge.models import SOURCE_TYPES, KnowledgeInput
from hexta_ai.knowledge.store import Retry
from hexta_ai.providers.base import ProviderError
from hexta_ai.run_mapper import completed_run, preview_request


async def run_graph(request: PreviewRequest) -> PreviewResult:
    with tracing_context(enabled=False):
        state = await preview_graph.ainvoke({"request": request}, {"recursion_limit": 12})
    return state["result"]


class AIService(rpc.AIServiceServicer):
    def __init__(self, token: str, runner: Callable[[PreviewRequest], Awaitable[PreviewResult]] = run_graph,
                 capacity: int = 1000, provider=None, knowledge=None):
        self.token = token
        self.knowledge = knowledge
        self.runner = runner
        self.capacity = capacity
        self.provider = provider
        self.runs: dict[tuple[str, str], pb.Run] = {}
        self.digests: dict[tuple[str, str], bytes] = {}
        self.tasks: dict[tuple[str, str], asyncio.Task] = {}

    async def authorize(self, context):
        credentials = [value for key, value in context.invocation_metadata() if key == "authorization"]
        if len(credentials) != 1 or not secrets.compare_digest(
            credentials[0].encode(), f"Bearer {self.token}".encode()
        ):
            await context.abort(grpc.StatusCode.UNAUTHENTICATED, "Invalid service credentials")

    async def validate_ids(self, context, *values):
        if any(not re.fullmatch(r"[A-Za-z0-9_-]{1,100}", value) for value in values):
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, "Invalid identifier")

    async def StartRun(self, request, context):
        await self.authorize(context)
        await self.validate_ids(context, request.tenant_id, request.run_id, request.turn_id)
        if request.context_revision < 0 or request.control_generation < 0:
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, "Revisions must be nonnegative")
        try:
            preview = preview_request(request)
        except ValidationError:
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, "Invalid preview input")
        return await self.submit(request, preview, context)

    async def submit(self, request, preview, context):
        key = (request.tenant_id, request.run_id)
        digest = hashlib.sha256(request.SerializeToString(deterministic=True)).digest()
        if key in self.runs:
            if self.digests[key] != digest:
                await context.abort(grpc.StatusCode.ALREADY_EXISTS, "Run ID has different input")
            return self.runs[key]
        if len(self.runs) >= self.capacity:
            await context.abort(grpc.StatusCode.RESOURCE_EXHAUSTED, "Simulation run capacity reached")
        run = pb.Run(tenant_id=request.tenant_id, run_id=request.run_id, turn_id=request.turn_id,
                     context_revision=request.context_revision, control_generation=request.control_generation,
                     status=pb.RUN_STATUS_QUEUED, simulated=self.provider.simulated if self.provider else True,
                     provider=self.provider.name if self.provider else "fake",
                     model=self.provider.model if self.provider else "deterministic")
        self.runs[key] = run
        self.digests[key] = digest
        self.tasks[key] = asyncio.create_task(self.execute(key, preview))
        self.tasks[key].add_done_callback(lambda _: self.tasks.pop(key, None))
        return run

    async def execute(self, key, request):
        run = self.runs[key]
        try:
            run.status = pb.RUN_STATUS_RUNNING
            result = await self.runner(request)
            if run.status == pb.RUN_STATUS_CANCELLED:
                return
            # Publish only after every candidate field has serialized successfully.
            self.runs[key] = completed_run(run, result)
        except asyncio.CancelledError:
            run.status = pb.RUN_STATUS_CANCELLED
        except ProviderError as error:
            if run.status != pb.RUN_STATUS_CANCELLED:
                run.status = pb.RUN_STATUS_FAILED
                run.error_code = error.code
        except Exception:
            if run.status == pb.RUN_STATUS_CANCELLED:
                return
            # Do not expose prompts, secrets, or provider exception bodies over RPC.
            run.status = pb.RUN_STATUS_FAILED
            run.error_code = "SIMULATION_RUN_FAILED" if not self.provider or self.provider.simulated else "LLM_PROVIDER_ERROR"

    async def lookup(self, request, context):
        await self.authorize(context)
        await self.validate_ids(context, request.tenant_id, request.run_id)
        run = self.runs.get((request.tenant_id, request.run_id))
        if run is None:
            await context.abort(grpc.StatusCode.NOT_FOUND, "Run not found")
        return run

    async def GetRun(self, request, context):
        return await self.lookup(request, context)

    async def CancelRun(self, request, context):
        run = await self.lookup(request, context)
        if run.status in (pb.RUN_STATUS_QUEUED, pb.RUN_STATUS_RUNNING):
            run.status = pb.RUN_STATUS_CANCELLED
            task = self.tasks.get((request.tenant_id, request.run_id))
            if task:
                task.cancel()
        return run

    async def knowledge_service(self, context):
        if self.knowledge is None:
            await context.abort(grpc.StatusCode.FAILED_PRECONDITION, "Knowledge store is not configured")
        return self.knowledge

    async def knowledge_call(self, context, operation):
        """Map storage/embedding failures to retryable statuses without exposing provider or DB details."""
        from psycopg import Error as DatabaseError

        try:
            return await operation()
        except EmbeddingError as error:
            code = grpc.StatusCode.RESOURCE_EXHAUSTED if error.code == "EMBEDDING_QUOTA" else grpc.StatusCode.UNAVAILABLE
            await context.abort(code, error.code)
        except (DatabaseError, Retry):
            await context.abort(grpc.StatusCode.UNAVAILABLE, "Knowledge storage unavailable")

    async def UpsertKnowledge(self, request, context):
        await self.authorize(context)
        await self.validate_ids(context, request.tenant_id)
        service = await self.knowledge_service(context)
        documents = []
        try:
            for item in request.documents:
                documents.append(KnowledgeInput(
                    source_type=item.source_type, source_id=item.source_id, source_revision=item.source_revision,
                    title=item.title, body=item.body, attributes=dict(item.attributes), tags=list(item.tags)))
        except ValidationError:
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, "Invalid knowledge document")
        if not 1 <= len(documents) <= 20 or len({d.key for d in documents}) != len(documents):
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, "Provide 1-20 distinct knowledge documents")
        response = pb.UpsertKnowledgeResponse()
        for document in documents:
            try:
                outcome, count = await self.knowledge_call(
                    context, lambda d=document: service.upsert(request.tenant_id, d))
            except ValueError:
                await context.abort(grpc.StatusCode.INVALID_ARGUMENT, "Knowledge document is too long")
            response.results.add(source_type=document.source_type, source_id=document.source_id,
                                 outcome=outcome, chunk_count=count)
        return response

    async def DeleteKnowledge(self, request, context):
        await self.authorize(context)
        await self.validate_ids(context, request.tenant_id, request.source_id)
        if request.source_type not in SOURCE_TYPES or request.source_revision < 0:
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, "Invalid knowledge source")
        service = await self.knowledge_service(context)
        outcome = await self.knowledge_call(context, lambda: service.delete(
            request.tenant_id, request.source_type, request.source_id, request.source_revision))
        return pb.DeleteKnowledgeResponse(outcome=outcome)

    async def close(self):
        tasks = list(self.tasks.values())
        for task in tasks:
            task.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)
        self.tasks.clear()


def ai_role_from_env() -> str:
    """AI_ROLE (P10): all (default: gRPC/HTTP and run workers), api (no run workers) or worker (workers only)."""
    role = os.getenv("AI_ROLE", "all").strip() or "all"
    if role not in ("all", "api", "worker"):
        raise RuntimeError("AI_ROLE must be all, api or worker")
    return role


async def start_server(token: str, address: str, service: AIService | None = None, *,
                       runner=run_graph, provider=None, knowledge=None, workers: bool = True):
    if service is None:
        dsn = os.getenv("AI_DATABASE_URL")
        if not dsn:
            raise RuntimeError("AI_DATABASE_URL is required for the gRPC runtime")
        from hexta_ai.durable import DurableAIService
        from hexta_ai.store import RunStore
        from hexta_ai.durable import worker_concurrency_from_env
        from hexta_ai.callback import run_callback_from_env

        concurrency = worker_concurrency_from_env() if workers else 0
        # Each worker holds at most one pooled connection at a time; keep spare connections for RPCs.
        service = DurableAIService(token, RunStore(dsn, max_size=max(10, concurrency + 6)), runner=runner,
                                   provider=provider, knowledge=knowledge, concurrency=concurrency,
                                   callback=run_callback_from_env(token))
        try:
            await service.start()
        except BaseException:
            await service.close()
            raise
    # Whole sessions: Go caps history at 400 messages / 200000 characters (at most ~600 KB of UTF-8 text plus scripts).
    server = grpc.aio.server(options=[("grpc.max_receive_message_length", 8 * 1024 * 1024)])
    rpc.add_AIServiceServicer_to_server(service, server)
    try:
        if not server.add_insecure_port(address):
            raise RuntimeError("Cannot bind AI gRPC listener")
        await server.start()
    except BaseException:
        await service.close()
        raise
    return server, service
