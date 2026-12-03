"""P8b: a finished run notifies Go once, best effort, and never affects the run."""

import asyncio

import grpc

from hexta.ai.v1 import callback_pb2 as cb
from hexta.ai.v1 import callback_pb2_grpc as cb_grpc
from hexta.ai.v1 import service_pb2 as pb
from hexta_ai.callback import RunCallback, run_callback_from_env
from hexta_ai.durable import DurableAIService
from tests.test_paid_recovery import PaidProvider, Store, result


def stored_row(store):
    # Claimed rows carry their identity, as RunStore.claim returns them.
    return dict(store.row, tenant_id="t", run_id="r")


class Recorder:
    def __init__(self):
        self.calls = []

    def notify(self, tenant_id, run_id, status):
        self.calls.append((tenant_id, run_id, status))

    async def close(self):
        pass


def test_finished_run_notifies_go_once():
    async def scenario():
        store = Store()
        recorder = Recorder()

        async def runner(request):
            return result()

        await DurableAIService("test-token", store, runner, PaidProvider(), callback=recorder).process(stored_row(store))
        assert recorder.calls == [("t", "r", pb.RUN_STATUS_SUCCEEDED)]
    asyncio.run(scenario())


def test_lost_lease_does_not_notify():
    async def scenario():
        store = Store()
        recorder = Recorder()

        async def finish(row, result):
            return False
        store.finish = finish

        async def runner(request):
            return result()

        await DurableAIService("test-token", store, runner, PaidProvider(), callback=recorder).process(stored_row(store))
        assert recorder.calls == []
    asyncio.run(scenario())


def test_failed_run_notifies_failure():
    async def scenario():
        store = Store("LLM_CALL_STARTED")
        recorder = Recorder()

        async def runner(request):
            raise AssertionError("must not run")

        await DurableAIService("test-token", store, runner, PaidProvider(), callback=recorder).process(stored_row(store))
        assert recorder.calls == [("t", "r", pb.RUN_STATUS_FAILED)]
    asyncio.run(scenario())


class CallbackServer(cb_grpc.AIRunCallbackServiceServicer):
    def __init__(self):
        self.requests = []
        self.metadata = []

    async def NotifyRunCompleted(self, request, context):
        self.requests.append(request)
        self.metadata.append(dict(context.invocation_metadata()))
        return cb.NotifyRunCompletedResponse()


def test_callback_sends_ids_with_bearer_token_and_swallows_failures(monkeypatch):
    async def scenario():
        server = grpc.aio.server()
        servicer = CallbackServer()
        cb_grpc.add_AIRunCallbackServiceServicer_to_server(servicer, server)
        port = server.add_insecure_port("127.0.0.1:0")
        await server.start()
        try:
            callback = RunCallback(f"127.0.0.1:{port}", "secret-token")
            assert await callback._send("t", "r", pb.RUN_STATUS_SUCCEEDED)
            assert servicer.requests[0].tenant_id == "t" and servicer.requests[0].run_id == "r"
            assert servicer.metadata[0]["authorization"] == "Bearer secret-token"
            await callback.close()
        finally:
            await server.stop(None)
        # Nothing listens any more: the callback fails quietly.
        unreachable = RunCallback(f"127.0.0.1:{port}", "secret-token")
        assert not await unreachable._send("t", "r", pb.RUN_STATUS_SUCCEEDED)
        await unreachable.close()
    asyncio.run(scenario())
    monkeypatch.delenv("AI_RUN_CALLBACK_ADDRESS", raising=False)
    assert run_callback_from_env("x") is None
