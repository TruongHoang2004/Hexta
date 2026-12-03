"""Run completion callback to Go (agent conversation migration P8b, owner decision Q6).

When a durable run reaches a terminal state the AI service tells Go, so Go reads the result now instead of polling
GetRun. The callback carries identifiers only; Go still reads the authenticated result with GetRun and rechecks
everything. It is best effort: a failed or slow callback never affects the run, and Go's sparse fallback poll
covers it.
"""

import asyncio
import logging
import os

import grpc

from hexta.ai.v1 import callback_pb2 as cb
from hexta.ai.v1 import callback_pb2_grpc as cb_grpc

log = logging.getLogger(__name__)

# The callback must never hold a worker: bounded wait, then give up silently.
CALLBACK_TIMEOUT_SECONDS = 2.0


class RunCallback:
    """Notifies Go of completed runs over gRPC with the shared internal bearer token."""

    def __init__(self, address: str, token: str, channel=None):
        self.address = address
        self._metadata = (("authorization", "Bearer " + token),)
        self._channel = channel or grpc.aio.insecure_channel(address)
        self._stub = cb_grpc.AIRunCallbackServiceStub(self._channel)
        self._pending: set[asyncio.Task] = set()

    def notify(self, tenant_id: str, run_id: str, status: int) -> None:
        """Schedules the callback without waiting for it."""
        task = asyncio.create_task(self._send(tenant_id, run_id, status))
        self._pending.add(task)
        task.add_done_callback(self._pending.discard)

    async def _send(self, tenant_id: str, run_id: str, status: int) -> bool:
        try:
            await self._stub.NotifyRunCompleted(
                cb.NotifyRunCompletedRequest(tenant_id=tenant_id, run_id=run_id, status=status),
                metadata=self._metadata, timeout=CALLBACK_TIMEOUT_SECONDS)
            return True
        except Exception:  # noqa: BLE001 - best effort; never log identifiers or payloads
            log.warning("AI run completion callback failed; Go falls back to polling")
            return False

    async def close(self):
        for task in list(self._pending):
            task.cancel()
        await self._channel.close()


def run_callback_from_env(token: str) -> RunCallback | None:
    """AI_RUN_CALLBACK_ADDRESS (host:port of Go's callback server); empty disables the callback."""
    address = os.getenv("AI_RUN_CALLBACK_ADDRESS", "").strip()
    return RunCallback(address, token) if address else None
