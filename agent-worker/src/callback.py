"""
Callback client for sending execution steps and completion events to the Backend API.

Ported from: backend/internal/worker/callback.go
"""

import asyncio
import logging
from dataclasses import dataclass, asdict
from typing import Optional

import httpx

logger = logging.getLogger("agent-worker.callback")


@dataclass
class StepReport:
    """Payload sent for each execution step."""
    task_id: str
    session_id: str
    step_number: int
    step_type: str  # thinking, action, observation, finish, error
    tool_name: Optional[str] = None
    tool_input: Optional[str] = None
    tool_output: Optional[str] = None
    content: Optional[str] = None
    duration_ms: Optional[int] = None

    def to_dict(self) -> dict:
        """Convert to JSON-serializable dict, omitting None values."""
        return {k: v for k, v in asdict(self).items() if v is not None}


@dataclass
class CompleteReport:
    """Payload sent when the task finishes."""
    task_id: str
    session_id: str
    status: str  # completed, failed, max_steps_reached, interrupted
    response: str
    total_steps: int
    error: str = ""
    # Token usage (accumulated across all LLM calls in this task)
    input_tokens: int = 0
    output_tokens: int = 0
    provider: str = ""
    model: str = ""

    def to_dict(self) -> dict:
        d = asdict(self)
        if not d["error"]:
            del d["error"]
        # Only include usage fields if there's actual usage
        if not d["input_tokens"] and not d["output_tokens"]:
            del d["input_tokens"]
            del d["output_tokens"]
        if not d["provider"]:
            del d["provider"]
        if not d["model"]:
            del d["model"]
        return d


class CallbackClient:
    """
    Sends step reports and completion events to the Backend API.

    Mirrors the Go CallbackClient with the same endpoints and headers:
      - POST {base_url}/steps     (X-Sandbox-ID, Authorization: Bearer <token>)
      - POST {base_url}/complete  (X-Sandbox-ID, Authorization: Bearer <token>)
    """

    def __init__(self, base_url: str, sandbox_id: str, callback_token: str):
        self.base_url = base_url.rstrip("/")
        self.sandbox_id = sandbox_id
        self.callback_token = callback_token
        self._client = httpx.AsyncClient(timeout=10.0)

    async def report_step(self, step: StepReport) -> None:
        """Send a single execution step to the Backend. Retries up to 3 times."""
        await self._post_with_retry("/steps", step.to_dict())

    async def report_complete(self, report: CompleteReport) -> None:
        """Send the task completion event to the Backend. Retries up to 3 times."""
        await self._post_with_retry("/complete", report.to_dict())

    async def _post_with_retry(self, path: str, payload: dict, max_retries: int = 3) -> None:
        url = f"{self.base_url}{path}"
        headers = {
            "Content-Type": "application/json",
            "X-Sandbox-ID": self.sandbox_id,
        }
        if self.callback_token:
            headers["Authorization"] = f"Bearer {self.callback_token}"

        last_error: Optional[Exception] = None

        for attempt in range(max_retries):
            try:
                resp = await self._client.post(url, json=payload, headers=headers)
                if 200 <= resp.status_code < 300:
                    return
                # Log response body for debugging 4xx/5xx errors
                body = ""
                try:
                    body = resp.text[:500]
                except Exception:
                    pass
                logger.warning(
                    "[Callback] attempt %d/%d got status %d for %s: %s",
                    attempt + 1, max_retries, resp.status_code, path, body,
                )
                last_error = Exception(f"status {resp.status_code}: {body}")
            except Exception as e:
                logger.warning(
                    "[Callback] attempt %d/%d failed for %s: %s",
                    attempt + 1, max_retries, path, e,
                )
                last_error = e

            if attempt < max_retries - 1:
                await asyncio.sleep(2 ** attempt)  # 1s, 2s

        logger.error("[Callback] failed after %d retries for %s: %s", max_retries, path, last_error)

    async def close(self):
        await self._client.aclose()
