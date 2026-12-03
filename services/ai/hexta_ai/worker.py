"""AI run worker process (agent conversation migration P10): executes durable runs without serving gRPC or HTTP.

Run with ``python -m hexta_ai.worker`` and AI_ROLE=worker next to an ``ai`` container started with AI_ROLE=api. It
claims queued runs from the shared run store (FOR UPDATE SKIP LOCKED), so several workers may run; it notifies Go on
completion when AI_RUN_CALLBACK_ADDRESS is set. SIGINT/SIGTERM stop it gracefully (in-flight runs are released).
"""

import asyncio
import logging
import os
import signal

from hexta_ai.app import build_runtime, internal_token_from_env
from hexta_ai.callback import run_callback_from_env
from hexta_ai.durable import DurableAIService, worker_concurrency_from_env
from hexta_ai.store import RunStore

log = logging.getLogger(__name__)


async def serve(stop: asyncio.Event) -> None:
    token = internal_token_from_env()
    dsn = os.getenv("AI_DATABASE_URL")
    if not dsn:
        raise RuntimeError("AI_DATABASE_URL is required for the AI run worker")
    runtime = build_runtime()
    concurrency = worker_concurrency_from_env()
    service = DurableAIService(token, RunStore(dsn, max_size=max(4, concurrency + 2)), runner=runtime.run,
                               provider=runtime.profile, knowledge=runtime.knowledge, concurrency=concurrency,
                               callback=run_callback_from_env(token))
    try:
        await service.start()
        log.warning("AI run worker started with %d loops", concurrency)
        await stop.wait()
    finally:
        await service.close()
        await runtime.close()


def main() -> None:
    logging.basicConfig(level=logging.INFO)

    async def run() -> None:
        stop = asyncio.Event()
        loop = asyncio.get_running_loop()
        for sig in (signal.SIGINT, signal.SIGTERM):
            loop.add_signal_handler(sig, stop.set)
        await serve(stop)

    asyncio.run(run())


if __name__ == "__main__":
    main()
