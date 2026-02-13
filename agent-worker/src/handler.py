"""
FastAPI HTTP handler for the agent-worker.

Ported from: backend/internal/worker/handler.go

Endpoints:
  POST /chat   - Start ReAct loop (returns 202 Accepted immediately)
  GET  /status - Current worker state ("idle" or "processing")
  POST /stop   - Cancel current execution
  GET  /health - Readiness/liveness probe
"""

import asyncio
import logging
import os
from datetime import datetime, timezone
from typing import Optional

from fastapi import APIRouter, HTTPException
from langchain_anthropic import ChatAnthropic
from langchain_core.messages import AIMessage, BaseMessage, HumanMessage, SystemMessage
from langchain_openai import ChatOpenAI
from pydantic import BaseModel, Field

from .callback import CallbackClient
from .executor import ReActExecutor
from .prompts import build_system_prompt
from .tools import create_tools

logger = logging.getLogger("agent-worker.handler")

router = APIRouter()


# ---------------------------------------------------------------------------
# Request / Response models (matches Go structs exactly)
# ---------------------------------------------------------------------------

class HistoryMessage(BaseModel):
    role: str  # "human", "assistant", "system"
    content: str


class ChatConfig(BaseModel):
    provider: str  # "anthropic", "openai"
    model: str  # e.g. "claude-sonnet-4-20250514"
    api_key: str
    system_prompt: str = ""  # Agent-specific prompt (from agent's prompt.md)
    max_steps: int = 30
    max_tokens: int = 8192
    tool_names: Optional[list[str]] = None


class ChatRequest(BaseModel):
    task_id: str
    session_id: str
    message: str
    history: list[HistoryMessage] = Field(default_factory=list)
    config: ChatConfig
    callback_url: str  # e.g. "http://backend:8080/internal"


class StatusResponse(BaseModel):
    status: str


class HealthResponse(BaseModel):
    status: str
    time: str


class AcceptedResponse(BaseModel):
    status: str
    task_id: str


# ---------------------------------------------------------------------------
# Worker state (module-level, equivalent to Go's WorkerHandler struct)
# ---------------------------------------------------------------------------

class WorkerState:
    def __init__(self, work_dir: str):
        self.work_dir = work_dir
        self.status: str = "idle"
        self.current_task: Optional[asyncio.Task] = None
        self._lock = asyncio.Lock()

    async def try_start_processing(self, task: asyncio.Task) -> bool:
        """Atomically check idle + set processing. Returns False if already busy."""
        async with self._lock:
            if self.status == "processing":
                return False
            self.status = "processing"
            self.current_task = task
            return True

    async def set_idle(self):
        async with self._lock:
            self.status = "idle"
            self.current_task = None

    async def cancel(self):
        async with self._lock:
            if self.current_task and not self.current_task.done():
                self.current_task.cancel()

    async def graceful_shutdown(self, timeout: float = 10.0):
        """Cancel running task and wait for it to finish (up to timeout seconds)."""
        task_to_wait: Optional[asyncio.Task] = None
        async with self._lock:
            if self.current_task and not self.current_task.done():
                self.current_task.cancel()
                task_to_wait = self.current_task

        if task_to_wait:
            try:
                await asyncio.wait_for(asyncio.shield(task_to_wait), timeout=timeout)
            except (asyncio.TimeoutError, asyncio.CancelledError):
                pass  # Task didn't finish in time or was cancelled
            finally:
                async with self._lock:
                    self.status = "idle"
                    self.current_task = None


# Global state (initialized in main.py)
worker_state: Optional[WorkerState] = None


def init_worker_state(work_dir: str):
    global worker_state
    worker_state = WorkerState(work_dir)


def get_worker_state() -> Optional[WorkerState]:
    """Get the current worker state (used by main.py for graceful shutdown)."""
    return worker_state


# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------

def create_model(config: ChatConfig):
    """Create a LangChain ChatModel based on provider config."""
    if config.provider == "anthropic":
        return ChatAnthropic(
            model=config.model,
            api_key=config.api_key,
            max_tokens=config.max_tokens,
        )
    elif config.provider == "openai":
        return ChatOpenAI(
            model=config.model,
            api_key=config.api_key,
            max_tokens=config.max_tokens,
        )
    else:
        raise ValueError(f"Unsupported provider: {config.provider}")


def convert_history(messages: list[HistoryMessage]) -> list[BaseMessage]:
    """Convert HistoryMessage list to LangChain BaseMessage list."""
    result = []
    for m in messages:
        if m.role in ("human", "user"):
            result.append(HumanMessage(content=m.content))
        elif m.role in ("assistant", "ai"):
            result.append(AIMessage(content=m.content))
        elif m.role == "system":
            result.append(SystemMessage(content=m.content))
        else:
            result.append(HumanMessage(content=m.content))
    return result


# ---------------------------------------------------------------------------
# Endpoints
# ---------------------------------------------------------------------------

@router.post("/chat", response_model=AcceptedResponse, status_code=202)
async def handle_chat(req: ChatRequest):
    """Start the ReAct loop in the background. Returns 202 Accepted immediately."""
    if worker_state is None:
        raise HTTPException(status_code=500, detail="Worker not initialized")

    if not req.message:
        raise HTTPException(status_code=400, detail="message is required")

    if not req.config.api_key:
        raise HTTPException(status_code=400, detail="config.api_key is required")

    # Create LLM model
    try:
        llm_model = create_model(req.config)
    except Exception as e:
        raise HTTPException(status_code=500, detail=f"failed to create LLM: {e}")

    # Set up tools
    tools = create_tools(worker_state.work_dir, req.config.tool_names)

    # Set up callback
    sandbox_id = os.getenv("SANDBOX_ID", "")
    callback_token = os.getenv("CALLBACK_TOKEN", "")
    callback = CallbackClient(req.callback_url, sandbox_id, callback_token)

    # Convert history
    history = convert_history(req.history)

    # Build system prompt: common modules + agent-specific prompt
    system_prompt = build_system_prompt(req.config.system_prompt)

    # Create executor
    executor = ReActExecutor(
        model=llm_model,
        tools=tools,
        callback=callback,
        task_id=req.task_id,
        session_id=req.session_id,
        work_dir=worker_state.work_dir,
        max_steps=req.config.max_steps,
        max_tokens=req.config.max_tokens,
        provider=req.config.provider,
        model_name=req.config.model,
    )

    # Background task
    async def run_task():
        try:
            logger.info("Starting ReAct loop for task %s", req.task_id)
            result = await executor.run(
                task=req.message,
                system_prompt=system_prompt,
                history=history,
            )
            logger.info(
                "Task %s completed: status=%s, steps=%d",
                req.task_id, result.status, result.steps,
            )
        except Exception as e:
            logger.error("Task %s failed: %s", req.task_id, e)
        finally:
            await worker_state.set_idle()

    # Atomically check idle + set processing (prevents race conditions)
    task = asyncio.create_task(run_task())
    if not await worker_state.try_start_processing(task):
        task.cancel()
        raise HTTPException(status_code=409, detail="agent is already processing a task")

    return AcceptedResponse(status="accepted", task_id=req.task_id)


@router.get("/status", response_model=StatusResponse)
async def handle_status():
    """Return the current worker state."""
    if worker_state is None:
        return StatusResponse(status="idle")
    return StatusResponse(status=worker_state.status)


@router.post("/stop", response_model=StatusResponse)
async def handle_stop():
    """Cancel the current execution."""
    if worker_state:
        await worker_state.cancel()
    return StatusResponse(status="stop_requested")


@router.get("/health", response_model=HealthResponse)
async def handle_health():
    """Readiness/liveness probe."""
    return HealthResponse(
        status="ok",
        time=datetime.now(timezone.utc).isoformat(),
    )
