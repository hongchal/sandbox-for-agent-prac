"""
Agent Worker - FastAPI entry point.

Ported from: backend/cmd/agent-worker/main.go

This is the main entry point for the Python agent-worker service.
It runs as a sidecar container inside sandbox pods, exposing:
  POST /chat   - Start ReAct execution
  GET  /status - Worker state
  POST /stop   - Cancel execution
  GET  /health - Health check
"""

import logging
import os
from contextlib import asynccontextmanager

import uvicorn
from fastapi import FastAPI

from .handler import init_worker_state, get_worker_state, router

# ---------------------------------------------------------------------------
# Logging
# ---------------------------------------------------------------------------
logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s [%(name)s] %(levelname)s: %(message)s",
    datefmt="%Y-%m-%d %H:%M:%S",
)
logger = logging.getLogger("agent-worker")


# ---------------------------------------------------------------------------
# Lifespan (replaces deprecated @app.on_event("startup"))
# ---------------------------------------------------------------------------
@asynccontextmanager
async def lifespan(app: FastAPI):
    """Initialize worker state on startup, cleanup on shutdown."""
    work_dir = os.getenv("AGENT_WORKER_WORKDIR", "/workspace")
    os.makedirs(work_dir, exist_ok=True)

    init_worker_state(work_dir)
    logger.info("Agent worker initialized (work_dir=%s)", work_dir)

    yield  # App runs here

    # Graceful shutdown: cancel running task and wait for cleanup
    logger.info("Agent worker shutting down...")
    ws = get_worker_state()
    if ws:
        await ws.graceful_shutdown(timeout=10.0)
    logger.info("Agent worker shutdown complete")


# ---------------------------------------------------------------------------
# FastAPI app
# ---------------------------------------------------------------------------
app = FastAPI(
    title="Agent Worker",
    description="LangGraph-based ReAct agent running inside sandbox pods",
    version="2.0.0",  # v2 = Python rewrite
    lifespan=lifespan,
)

# Include routes
app.include_router(router)


# ---------------------------------------------------------------------------
# Direct execution (for local development)
# ---------------------------------------------------------------------------
if __name__ == "__main__":
    port = int(os.getenv("AGENT_WORKER_PORT", "9090"))
    uvicorn.run(
        "src.main:app",
        host="0.0.0.0",
        port=port,
        log_level="info",
    )
