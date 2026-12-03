"""P10: AI_ROLE splits the gRPC/HTTP API from the run workers."""

import asyncio

import pytest

from hexta_ai.durable import DurableAIService
from hexta_ai.rpc import ai_role_from_env
from tests.test_paid_recovery import Store


def test_ai_role_from_env(monkeypatch):
    for value, want in (("", "all"), ("all", "all"), ("api", "api"), ("worker", "worker")):
        monkeypatch.setenv("AI_ROLE", value)
        assert ai_role_from_env() == want
    monkeypatch.setenv("AI_ROLE", "both")
    with pytest.raises(RuntimeError):
        ai_role_from_env()


def test_api_role_service_is_ready_without_workers():
    async def scenario():
        store = Store()

        async def ping():
            return None
        store.ping = ping
        store.close = ping
        service = DurableAIService("test-token", store, concurrency=0)
        await service.start()
        assert service.workers == []
        await service.ready()
        await service.close()
    asyncio.run(scenario())
