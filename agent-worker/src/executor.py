"""
LangGraph StateGraph-based ReAct executor with Invisible Restart.

This is the core of the agent-worker. It implements a custom StateGraph
with dedicated nodes for clear separation of concerns:

  1. init_context        - Restore previous turn context (runs once)
  2. context_manager     - Compact messages, inject todo reminders (every loop)
  3. agent_node          - LLM reasoning (pure inference)
  4. action_node         - Tool execution
  5. observe_node        - Process tool results, spill-to-file
  6. todo_tracker        - Track todo.md changes, detect active TODOs
  7. context_checkpoint  - Save state & trigger restart when context is too long
  8. turn_summary        - Persist work details for cross-turn continuity
  + finish_node          - Normal completion
  + max_steps_node       - Max steps reached (only when no active TODOs)

Key behaviors:
  - TODO-driven execution: when TODOs exist, agent keeps running past max_steps
  - Invisible Restart: when context exceeds token limit, agent checkpoints and
    restarts with fresh context — invisible to the user
  - max_steps: only enforced when no active TODOs exist (prevents aimless loops)
"""

import asyncio
import json
import logging
import os
import re
import time
from datetime import datetime
from typing import Annotated, Any, Optional, TypedDict

from langchain_core.messages import (
    AIMessage,
    BaseMessage,
    HumanMessage,
    SystemMessage,
    ToolMessage,
)
from langgraph.graph import END, StateGraph
from langgraph.graph.message import add_messages
from pydantic import BaseModel

from .callback import CallbackClient, CompleteReport, StepReport

logger = logging.getLogger("agent-worker.executor")

# ---------------------------------------------------------------------------
# Constants
# ---------------------------------------------------------------------------
CONTEXT_DIR_NAME = ".agent_context"
TURN_HISTORY_FILE = "turn_history.md"
AGENT_OUTPUT_DIR = ".agent_output"
SKILLS_DIR_NAME = ".skills"  # Skills are installed here by the backend
VALID_SKILL_NAME_RE = re.compile(r"^[a-z0-9][a-z0-9_-]*$")
COMPACTION_INTERVAL = 5  # Compact messages every N steps
TODO_REMINDER_INTERVAL = 3  # Inject todo.md reminder every N steps
TODO_FORCE_REMINDER_THRESHOLD = 3  # Force reminder if not updated for N steps
SPILL_THRESHOLD = 8000  # Characters before spilling to file
KEEP_RECENT_MESSAGES = 6  # Keep last N messages during compaction
MAX_RECENT_DETAIL_TURNS = 1  # Keep last N turns as detailed logs
MAX_HISTORY_CHARS = 3000  # Max chars for entire turn_history injection
MAX_HISTORY_TURNS_KEPT = 5  # Max total turns kept in the file before compaction

# --- Invisible Restart (Context Checkpoint) ---
CONTEXT_TOKEN_LIMIT = 80_000  # Trigger restart when estimated tokens exceed this
CHARS_PER_TOKEN = 4  # Average chars per token (conservative estimate)
MAX_RESTARTS = 10  # Prevent infinite restart loops
CHECKPOINT_FILE = "checkpoint.md"  # Saved in CONTEXT_DIR_NAME


# ---------------------------------------------------------------------------
# Custom reducers
# ---------------------------------------------------------------------------

def _append_list(existing: list, new: list) -> list:
    """Append reducer for list fields (like tool_actions_log)."""
    if existing is None:
        return new or []
    if new is None:
        return existing
    return existing + new


# ---------------------------------------------------------------------------
# State definition (TypedDict with annotated reducers)
# ---------------------------------------------------------------------------
class AgentState(TypedDict):
    """
    State for the ReAct StateGraph.

    - messages: uses LangGraph's add_messages reducer (appends, deduplicates by ID)
    - tool_actions_log: uses append reducer (accumulates across nodes)
    - All other fields: last-write-wins (default TypedDict behavior in LangGraph)
    """
    messages: Annotated[list[BaseMessage], add_messages]
    step_count: int
    max_steps: int
    status: str  # running, completed, max_steps_reached, needs_restart, interrupted
    # Context management
    last_compaction_step: int
    last_todo_inject_step: int
    # Todo tracking
    todo_last_modified: float
    steps_since_todo_update: int
    has_active_todos: bool  # True when todo.md has unchecked items (- [ ])
    # Turn summary tracking
    tool_actions_log: Annotated[list[dict], _append_list]
    # Usage tracking (accumulated across all LLM calls)
    total_input_tokens: int
    total_output_tokens: int


# ---------------------------------------------------------------------------
# Utility functions
# ---------------------------------------------------------------------------

def read_todo_reminder(work_dir: str) -> str:
    """Read /workspace/todo.md and format as a context reminder."""
    todo_path = os.path.join(work_dir, "todo.md")
    try:
        with open(todo_path, "r", encoding="utf-8") as f:
            content = f.read().strip()
        if not content:
            return "[PLAN_STATUS] WARNING: /workspace/todo.md is empty. Update it with your current task plan."
        return (
            f"[PLAN_STATUS] Current todo.md:\n{content}\n\n"
            "Update todo.md to reflect progress, then continue with the next uncompleted step."
        )
    except FileNotFoundError:
        return (
            "[PLAN_STATUS] WARNING: /workspace/todo.md does not exist. "
            "You MUST create it now with a checklist of remaining steps."
        )


def spill_to_file(work_dir: str, tool_name: str, step: int, result: str) -> str:
    """Save large tool output to file, return summary + path for LLM context."""
    out_dir = os.path.join(work_dir, AGENT_OUTPUT_DIR)
    os.makedirs(out_dir, exist_ok=True)

    filename = f"step_{step}_{tool_name}.txt"
    out_path = os.path.join(out_dir, filename)

    try:
        with open(out_path, "w", encoding="utf-8") as f:
            f.write(result)
    except Exception as e:
        logger.warning("Failed to write spill file: %s", e)
        return result

    preview = result[:2000] if len(result) > 2000 else result
    logger.info("Spilled %d chars to %s", len(result), out_path)

    return (
        f"{preview}\n\n"
        f"... ({len(result)} chars total, truncated above) ...\n"
        f"[Full output saved to {out_path}. Use read_file with offset/limit to read specific sections.]"
    )


def get_workspace_tree(work_dir: str, max_depth: int = 3) -> str:
    """Get a simple file tree of the workspace (for init_context)."""
    lines = []
    try:
        for root, dirs, files in os.walk(work_dir):
            # Skip hidden directories and common noise
            dirs[:] = [
                d for d in dirs
                if not d.startswith(".") and d not in ("node_modules", "__pycache__", ".git", "venv")
            ]
            depth = root.replace(work_dir, "").count(os.sep)
            if depth >= max_depth:
                dirs.clear()
                continue
            indent = "  " * depth
            dirname = os.path.basename(root) or work_dir
            lines.append(f"{indent}{dirname}/")
            file_indent = "  " * (depth + 1)
            for f in sorted(files)[:20]:  # Max 20 files per dir
                lines.append(f"{file_indent}{f}")
            if len(files) > 20:
                lines.append(f"{file_indent}... and {len(files) - 20} more files")
    except Exception as e:
        return f"(failed to scan workspace: {e})"

    return "\n".join(lines[:100])  # Cap total lines


def build_max_steps_summary(work_dir: str) -> str:
    """Build a summary message when max_steps is reached."""
    parts = ["⚠️ **최대 실행 단계에 도달했습니다.**\n"]

    todo_path = os.path.join(work_dir, "todo.md")
    try:
        with open(todo_path, "r", encoding="utf-8") as f:
            todo_content = f.read().strip()
        if todo_content:
            parts.append("### 현재 작업 진행 상황")
            parts.append(f"```\n{todo_content}\n```\n")
    except FileNotFoundError:
        pass

    parts.append("남은 작업을 계속 진행할까요?")
    return "\n".join(parts)


def summarize_old_turns(turn_blocks: list[str]) -> str:
    """
    Compress multiple turn blocks into a compact summary.

    Extracts only:
      - Files written/modified (deduplicated)
      - Failed shell commands (kept for context)
      - Successful shell commands grouped as categories

    Input: list of raw turn block strings (each starting with "## Turn ...")
    Output: compact multi-line summary string
    """
    written_files: list[str] = []
    failed_cmds: list[str] = []
    success_categories: set[str] = set()
    total_steps = 0

    for block in turn_blocks:
        for line in block.split("\n"):
            line = line.strip()
            if not line.startswith("- "):
                # Extract step count from header
                if "steps:" in line:
                    try:
                        steps_str = line.split("steps:")[1].split(",")[0].strip().rstrip(")")
                        total_steps += int(steps_str)
                    except (ValueError, IndexError):
                        pass
                continue

            if line.startswith("- write_file:"):
                path = line.replace("- write_file:", "").strip().strip("`")
                if path and path not in written_files:
                    written_files.append(path)
            elif line.startswith("- shell:"):
                if "오류" in line or "실패" in line:
                    # Keep failed commands
                    cmd_part = line.replace("- shell:", "").strip()[:80]
                    failed_cmds.append(cmd_part)
                else:
                    # Categorize successful commands
                    cmd_part = line.replace("- shell:", "").strip().strip("`")
                    if "pip" in cmd_part or "npm" in cmd_part or "install" in cmd_part:
                        success_categories.add("패키지 설치")
                    elif "test" in cmd_part or "pytest" in cmd_part:
                        success_categories.add("테스트 실행")
                    elif "git" in cmd_part:
                        success_categories.add("Git 작업")
                    elif "mkdir" in cmd_part or "cp " in cmd_part or "mv " in cmd_part:
                        success_categories.add("파일/디렉토리 관리")
                    else:
                        success_categories.add("명령어 실행")
            # read_file, list_files, search → skip (read-only, no lasting effect)

    parts = []
    parts.append(f"이전 턴 요약 ({total_steps}스텝 완료):")
    if success_categories:
        parts.append(f"  수행 작업: {', '.join(sorted(success_categories))}")
    if written_files:
        # Show up to 15 files, then truncate
        shown = written_files[:15]
        parts.append(f"  생성/수정 파일: {', '.join(shown)}")
        if len(written_files) > 15:
            parts.append(f"    ... 외 {len(written_files) - 15}개")
    if failed_cmds:
        parts.append("  실패한 명령:")
        for cmd in failed_cmds[:5]:
            parts.append(f"    - {cmd}")

    return "\n".join(parts)


def compact_history_file(history_path: str) -> None:
    """
    Rewrite turn_history.md to keep it bounded:
      - Last MAX_RECENT_DETAIL_TURNS turns: keep full detail
      - Older turns: replace with compact summary
      - If total turns <= MAX_RECENT_DETAIL_TURNS + 1: do nothing

    This prevents the file from growing indefinitely on disk.
    """
    try:
        with open(history_path, "r", encoding="utf-8") as f:
            content = f.read().strip()
    except (FileNotFoundError, OSError):
        return

    if not content:
        return

    # Split into turns: first element may be a header before any "## Turn"
    parts = content.split("\n## Turn ")
    header = parts[0] if not parts[0].strip().startswith("## Turn") else ""
    turn_blocks = []
    for i, part in enumerate(parts):
        if i == 0 and header:
            continue  # Skip non-turn header
        turn_blocks.append("## Turn " + part if not part.startswith("## Turn") else part)

    # Not enough turns to compact
    if len(turn_blocks) <= MAX_RECENT_DETAIL_TURNS + 1:
        return

    # Split into old + recent
    old_blocks = turn_blocks[:-MAX_RECENT_DETAIL_TURNS]
    recent_blocks = turn_blocks[-MAX_RECENT_DETAIL_TURNS:]

    # Build compacted file
    summary = summarize_old_turns(old_blocks)
    compacted = f"## 이전 작업 요약\n{summary}\n\n" + "\n".join(recent_blocks)

    try:
        with open(history_path, "w", encoding="utf-8") as f:
            f.write(compacted)
        logger.info("Compacted history file: %d old turns → summary, %d recent kept",
                     len(old_blocks), len(recent_blocks))
    except OSError as e:
        logger.warning("Failed to compact history file: %s", e)


# ---------------------------------------------------------------------------
# Executor class - builds and runs the StateGraph
# ---------------------------------------------------------------------------

class ExecutionResult(BaseModel):
    status: str  # completed, max_steps_reached, needs_restart, failed, interrupted
    output: str = ""
    steps: int = 0
    error: str = ""


class ReActExecutor:
    """
    Builds a LangGraph StateGraph for the ReAct loop and executes it.

    Graph flow:
      start → init_context → context_manager → agent_node
        agent_node → (tool_calls) → action_node → observe_node → todo_tracker
        agent_node → (no tool_calls) → turn_summary → finish_node → END
        todo_tracker → (context_too_long) → context_checkpoint → END (auto-restart)
        todo_tracker → (has_active_todos) → context_manager (loop, ignores max_steps)
        todo_tracker → (no_todos + max_steps) → turn_summary → max_steps_node → END
        todo_tracker → (continue) → context_manager (loop)

    The outer run() method wraps graph execution in an auto-restart loop:
    when the graph exits with "needs_restart", a fresh context is built from
    checkpoint files and the graph is re-invoked — invisible to the user.
    """

    def __init__(
        self,
        model: Any,  # LangChain ChatModel
        tools: list,  # LangChain BaseTool list
        callback: CallbackClient,
        task_id: str,
        session_id: str,
        work_dir: str = "/workspace",
        max_steps: int = 30,
        max_tokens: int = 8192,
        provider: str = "",
        model_name: str = "",
    ):
        self.model = model
        self.tools = tools
        self.tools_by_name = {t.name: t for t in tools}
        self.callback = callback
        self.task_id = task_id
        self.session_id = session_id
        self.work_dir = work_dir
        self.max_steps = max_steps
        self.max_tokens = max_tokens

        # Model info for usage reporting — prefer explicit args from ChatConfig
        self._provider = provider or getattr(model, "_llm_type", "unknown")
        self._model_name = model_name or getattr(model, "model_name", "") or getattr(model, "model", "unknown")

        # Step counter for callback reporting (separate from graph step_count)
        self._report_step_num = 0

        # Bind tools to model so LLM knows available tools
        try:
            self.model_with_tools = model.bind_tools(tools)
        except NotImplementedError:
            # Fallback for models that don't support bind_tools
            logger.warning("Model does not support bind_tools, using raw model")
            self.model_with_tools = model

    # -------------------------------------------------------------------
    # Token estimation & TODO helpers
    # -------------------------------------------------------------------

    def _estimate_context_tokens(self, messages: list[BaseMessage]) -> int:
        """Estimate total tokens in the message list (chars / CHARS_PER_TOKEN)."""
        total_chars = 0
        for m in messages:
            content = m.content or ""
            if isinstance(content, str):
                total_chars += len(content)
            elif isinstance(content, list):
                # Multi-part content (e.g. images + text)
                for part in content:
                    if isinstance(part, dict):
                        total_chars += len(str(part.get("text", "")))
                    else:
                        total_chars += len(str(part))
            # Count tool_calls in AIMessages
            if isinstance(m, AIMessage) and m.tool_calls:
                for tc in m.tool_calls:
                    total_chars += len(json.dumps(tc.get("args", {}), ensure_ascii=False))
        return total_chars // CHARS_PER_TOKEN

    @staticmethod
    def _check_active_todos(content: str) -> bool:
        """Check if todo.md has unchecked items.

        Supports multiple common formats:
          - [ ] standard markdown checkbox (unchecked)
          - [x] / - [X] checked (ignored)
          - [ ] with extra spaces: -  [ ], -[ ]
        """
        if not content:
            return False
        # Match various unchecked checkbox patterns
        return bool(re.search(r"-\s*\[\s\]", content))

    def _save_checkpoint(self, state: dict) -> None:
        """Save current execution state to checkpoint.md for restart recovery."""
        context_dir = os.path.join(self.work_dir, CONTEXT_DIR_NAME)
        os.makedirs(context_dir, exist_ok=True)
        checkpoint_path = os.path.join(context_dir, CHECKPOINT_FILE)

        # Collect key info from recent messages
        recent_decisions = []
        recent_errors = []
        for msg in state.get("messages", [])[-20:]:
            if isinstance(msg, AIMessage) and msg.content:
                # Include both pure reasoning and thinking-with-tool-calls
                text = str(msg.content)[:300]
                recent_decisions.append(text)
            elif isinstance(msg, ToolMessage) and msg.content:
                content_str = str(msg.content)
                if content_str.startswith("Error"):
                    recent_errors.append(f"- {msg.name}: {content_str[:150]}")

        now = datetime.now().strftime("%Y-%m-%d %H:%M")
        sections = [
            f"## Checkpoint (time: {now}, steps: {state.get('step_count', 0)})",
            "",
            "### 최근 결정사항/발견:",
        ]
        for d in recent_decisions[-3:]:
            sections.append(f"- {d}")
        if recent_errors:
            sections.append("\n### 최근 오류:")
            sections.extend(recent_errors[-5:])

        try:
            with open(checkpoint_path, "w", encoding="utf-8") as f:
                f.write("\n".join(sections))
            logger.info("Saved checkpoint at step %d", state.get("step_count", 0))
        except Exception as e:
            logger.warning("Failed to save checkpoint: %s", e)

    def _build_restart_context(self) -> str:
        """Build a fresh user message for auto-restart after checkpoint.

        NOTE: turn_history, todo.md, and workspace tree are injected separately
        by _build_context_injections() in the run() loop. This method only adds
        checkpoint-specific info to avoid duplication.
        """
        parts = ["[CONTEXT_RESTART] 이전 컨텍스트가 길어져서 자동 재시작합니다.\n"]

        # Checkpoint-specific summary (decisions, errors from the previous graph run)
        checkpoint_path = os.path.join(self.work_dir, CONTEXT_DIR_NAME, CHECKPOINT_FILE)
        try:
            with open(checkpoint_path, "r", encoding="utf-8") as f:
                checkpoint = f.read().strip()
            if checkpoint:
                parts.append("## 이전 실행 체크포인트")
                parts.append(checkpoint)
                parts.append("")
        except FileNotFoundError:
            pass

        parts.append("위의 체크포인트와 [PLAN_STATUS], [WORK_HISTORY] 컨텍스트를 참고하여 "
                      "남은 TODO를 이어서 진행하세요. 이미 완료된 작업을 반복하지 마세요.")

        return "\n".join(parts)

    # -------------------------------------------------------------------
    # Callback helpers
    # -------------------------------------------------------------------

    @staticmethod
    def _to_str(value: Any) -> Optional[str]:
        """Ensure value is a plain string (not list/dict) for JSON serialization.

        LangChain content can be a list of content blocks (e.g. Anthropic multi-part):
          [{"type":"text","text":"..."}, {"type":"tool_use","id":"...","name":"...","input":{}}]
        We only extract "text" blocks and skip "tool_use" blocks.
        Go backend expects *string, so we must convert.
        """
        if value is None:
            return None
        if isinstance(value, str):
            return value
        if isinstance(value, list):
            parts = []
            for item in value:
                if isinstance(item, dict):
                    # Skip tool_use blocks — only keep text content
                    if item.get("type") == "tool_use":
                        continue
                    text = item.get("text", "")
                    if text:
                        parts.append(text)
                elif isinstance(item, str):
                    parts.append(item)
                # else: skip non-text items
            return "\n".join(parts) if parts else None
        return str(value)

    async def _report_step(
        self,
        step_type: str,
        tool_name: Optional[str] = None,
        tool_input: Optional[str] = None,
        tool_output: Optional[str] = None,
        content: Optional[str] = None,
        duration_ms: Optional[int] = None,
    ):
        """Report a step to the backend via callback."""
        step = StepReport(
            task_id=self.task_id,
            session_id=self.session_id,
            step_number=self._report_step_num,
            step_type=step_type,
            tool_name=tool_name,
            tool_input=self._to_str(tool_input),
            tool_output=self._to_str(tool_output),
            content=self._to_str(content),
            duration_ms=duration_ms,
        )
        await self.callback.report_step(step)
        self._report_step_num += 1

    async def _report_complete(
        self,
        status: str,
        response: str,
        total_steps: int,
        error: str = "",
        input_tokens: int = 0,
        output_tokens: int = 0,
    ):
        """Report task completion to the backend, including accumulated token usage."""
        report = CompleteReport(
            task_id=self.task_id,
            session_id=self.session_id,
            status=status,
            response=response,
            total_steps=total_steps,
            error=error,
            input_tokens=input_tokens,
            output_tokens=output_tokens,
            provider=self._provider,
            model=self._model_name,
        )
        await self.callback.report_complete(report)

    # -------------------------------------------------------------------
    # Graph nodes
    # -------------------------------------------------------------------

    async def init_context(self, state: dict) -> dict:
        """
        (Runs once at start) Initialize tracking state for todo.md monitoring.

        Note: Context injection (turn_history, todo.md, workspace tree) is handled
        in run() at message construction time, so messages are in the correct order:
          [SystemPrompt, ContextInjections..., History..., UserTask]

        This node only sets the initial tracking values for todo_tracker.
        """
        # Get initial todo.md mtime and check for active items
        todo_path = os.path.join(self.work_dir, "todo.md")
        todo_mtime = 0
        has_active = False
        if os.path.exists(todo_path):
            todo_mtime = os.path.getmtime(todo_path)
            try:
                with open(todo_path, "r", encoding="utf-8") as f:
                    has_active = self._check_active_todos(f.read())
            except Exception:
                pass

        return {
            "todo_last_modified": todo_mtime,
            "steps_since_todo_update": 0,
            "last_compaction_step": 0,
            "last_todo_inject_step": 0,
            "has_active_todos": has_active,
        }

    async def context_manager(self, state: dict) -> dict:
        """
        (Runs every loop) Manage context window:
        - Compact old messages (every 5 steps) via same-ID in-place updates
        - Inject todo.md reminder (every 3 steps) via add_messages
        """
        messages = list(state["messages"])
        step = state["step_count"]
        updates: dict = {}
        message_updates: list[BaseMessage] = []

        # 1. Compact old messages by updating tool results in-place (same ID)
        if step > 0 and step - state["last_compaction_step"] >= COMPACTION_INTERVAL:
            compaction_updates = self._build_compaction_ops(messages)
            message_updates.extend(compaction_updates)
            updates["last_compaction_step"] = step
            logger.info("Compacted context at step %d (%d msgs updated in-place)", step, len(compaction_updates))

        # 2. Todo reminder injection
        if step > 0 and step - state["last_todo_inject_step"] >= TODO_REMINDER_INTERVAL:
            reminder = read_todo_reminder(self.work_dir)
            if reminder:
                message_updates.append(HumanMessage(content=reminder))
                updates["last_todo_inject_step"] = step
                logger.info("Injected todo.md reminder at step %d", step)

        if message_updates:
            updates["messages"] = message_updates
        return updates

    def _build_compaction_ops(
        self, messages: list[BaseMessage]
    ) -> list[BaseMessage]:
        """
        Build in-place update operations for old ToolMessages that should be compacted.

        Returns ToolMessages with the SAME id as originals. The add_messages reducer
        will update them in-place (preserving their position in the list), which
        prevents message reordering that would break Anthropic's strict
        tool_use → tool_result pairing requirement.

        IMPORTANT: We do NOT use RemoveMessage here. RemoveMessage + new message
        would remove the original from its position and append the replacement at
        the end, breaking the AIMessage(tool_calls) → ToolMessage ordering.

        Compaction strategies (Restorable Compression):
        - read_file → keep only path reference (agent can re-read)
        - shell → keep only command + exit status
        - Other tools → generic size-based compaction

        Keeps recent KEEP_RECENT_MESSAGES messages intact.
        """
        updates: list[BaseMessage] = []

        if len(messages) <= KEEP_RECENT_MESSAGES:
            return updates

        cutoff = len(messages) - KEEP_RECENT_MESSAGES

        for i, msg in enumerate(messages):
            if i >= cutoff:
                break  # Recent messages: keep as-is

            if isinstance(msg, ToolMessage):
                content = msg.content or ""
                if content.startswith("Error"):
                    continue  # Keep errors intact for learning

                tool_name = msg.name or "tool"
                summary = None

                # Tool-specific compaction (Restorable Compression)
                if tool_name == "read_file" and len(content) > 200:
                    # Agent can re-read the file if needed
                    summary = f"[Compacted: read_file result, {len(content)} chars — re-read if needed]"
                elif tool_name == "shell" and len(content) > 300:
                    # Keep first line (usually the command echo) + last 100 chars
                    first_line = content.split("\n")[0][:100]
                    summary = f"[Compacted: shell → {first_line}... ({len(content)} chars)]"
                elif tool_name in ("list_files", "search") and len(content) > 200:
                    # Listing/search results can be re-run
                    summary = f"[Compacted: {tool_name} result, {len(content)} chars — re-run if needed]"
                elif len(content) > 200:
                    # Generic compaction for other tools
                    summary = f"[Compacted: {tool_name} result, {len(content)} chars]"

                if summary:
                    updates.append(ToolMessage(
                        content=summary,
                        tool_call_id=msg.tool_call_id,
                        name=msg.name,
                        id=msg.id,
                    ))

        return updates

    @staticmethod
    def _ensure_tool_results_follow_calls(messages: list[BaseMessage]) -> list[BaseMessage]:
        """
        Reorder messages to ensure ToolMessages immediately follow their
        corresponding AIMessage with tool_calls.

        Anthropic API requires: every tool_use block must have a corresponding
        tool_result block in the immediately following message(s). Violating
        this results in HTTP 400.

        This acts as a safety net against message ordering issues caused by
        LangGraph reducer operations (compaction, injection, etc.).
        """
        # Build map: tool_call_id → ToolMessage
        tool_msg_map: dict[str, ToolMessage] = {}
        for msg in messages:
            if isinstance(msg, ToolMessage) and msg.tool_call_id:
                tool_msg_map[msg.tool_call_id] = msg

        result: list[BaseMessage] = []
        consumed_tool_ids: set[str] = set()

        for msg in messages:
            # Skip ToolMessages during iteration — they will be placed
            # immediately after their corresponding AIMessage below
            if isinstance(msg, ToolMessage):
                continue

            result.append(msg)

            # After an AIMessage with tool_calls, immediately add matching ToolMessages
            if isinstance(msg, AIMessage) and msg.tool_calls:
                for tc in msg.tool_calls:
                    tc_id = tc["id"]
                    if tc_id in tool_msg_map:
                        result.append(tool_msg_map[tc_id])
                        consumed_tool_ids.add(tc_id)
                    else:
                        # Missing tool result — add placeholder to avoid API error
                        logger.warning("Missing tool_result for tool_call %s, adding placeholder", tc_id)
                        result.append(ToolMessage(
                            content="[Result not available]",
                            tool_call_id=tc_id,
                        ))
                        consumed_tool_ids.add(tc_id)

        # Append any orphaned ToolMessages at the end (no matching AIMessage found)
        for msg in messages:
            if isinstance(msg, ToolMessage) and msg.tool_call_id not in consumed_tool_ids:
                logger.warning("Orphaned ToolMessage (tool_call_id=%s), appending at end", msg.tool_call_id)
                result.append(msg)

        return result

    async def agent_node(self, state: dict) -> dict:
        """
        (Pure LLM reasoning) Call the model with current messages.
        Reports 'thinking' step if the model includes text alongside tool calls.
        """
        messages = state["messages"]

        # Safety net: ensure tool_use → tool_result ordering for API compliance
        messages = self._ensure_tool_results_follow_calls(messages)

        try:
            response: AIMessage = await self.model_with_tools.ainvoke(messages)
        except Exception as e:
            error_msg = str(e)
            await self._report_step("error", content=error_msg)
            return {
                "messages": [AIMessage(content=f"Error: {error_msg}")],
                "status": "failed",
            }

        # Report thinking if there's text content alongside tool calls
        if response.content and response.tool_calls:
            await self._report_step("thinking", content=response.content)

        # Extract token usage from response metadata (LangChain populates this)
        usage_update = {}
        usage_meta = getattr(response, "usage_metadata", None)
        if usage_meta and isinstance(usage_meta, dict):
            input_tok = usage_meta.get("input_tokens", 0)
            output_tok = usage_meta.get("output_tokens", 0)
            usage_update["total_input_tokens"] = state.get("total_input_tokens", 0) + input_tok
            usage_update["total_output_tokens"] = state.get("total_output_tokens", 0) + output_tok
            logger.debug("LLM usage: +%d input, +%d output tokens", input_tok, output_tok)

        return {"messages": [response], **usage_update}

    async def action_node(self, state: dict) -> dict:
        """
        (Tool execution) Execute all tool calls from the last AI message.
        Reports 'action' and 'observation' steps.
        """
        messages = state["messages"]
        ai_msg = messages[-1]

        if not isinstance(ai_msg, AIMessage) or not ai_msg.tool_calls:
            return {}

        tool_messages = []
        new_action_logs = []  # Only new entries; append reducer will accumulate

        for tc in ai_msg.tool_calls:
            tool_name = tc["name"]
            tool_args = tc["args"]
            tool_input_str = json.dumps(tool_args, ensure_ascii=False)

            # Report action step
            await self._report_step("action", tool_name=tool_name, tool_input=tool_input_str)

            # Execute tool
            start_time = time.time()
            tool = self.tools_by_name.get(tool_name)

            if tool is None:
                result = (
                    f"Error: tool '{tool_name}' not found. "
                    f"Available tools: [{', '.join(self.tools_by_name.keys())}]"
                )
            else:
                try:
                    # Use ainvoke to run sync _run() in thread pool (non-blocking)
                    raw_result = await tool.ainvoke(tool_args)
                    result = str(raw_result) if raw_result is not None else ""
                except Exception as e:
                    error_str = str(e)
                    # Provide specific guidance for common validation errors
                    if "Field required" in error_str and tool_name == "write_file":
                        path = tool_args.get("path", "/workspace/file.py")
                        result = (
                            f"Error: write_file failed — 'content' field is missing. "
                            f"The file content was too long to include in one call.\n"
                            f"BUILD INCREMENTALLY instead:\n"
                            f"1. write_file with a SHORT skeleton (imports + markers + save logic only)\n"
                            f"2. insert_after to add content block by block (one section at a time)\n"
                            f"3. Repeat insert_after for each remaining section\n"
                            f"Each tool call should have SHORT content (under 30 lines)."
                        )
                    elif "Field required" in error_str and tool_name == "shell":
                        result = (
                            f"Error: shell requires a 'command' field. "
                            f"You provided: {list(tool_args.keys())}. "
                            f"Correct format: {{\"command\": \"echo hello\"}}"
                        )
                    else:
                        result = f"Error: {error_str}\nPlease analyze this error and try a different approach."
                    logger.warning("Tool %s error (kept in context): %s", tool_name, e)

            duration_ms = int((time.time() - start_time) * 1000)

            # Report observation (full result to frontend)
            await self._report_step(
                "observation",
                tool_name=tool_name,
                tool_output=result,
                duration_ms=duration_ms,
            )

            # Spill-to-file for large results — but don't spill if agent is
            # reading a previously spilled file (avoids infinite spill loop)
            context_result = result
            is_reading_spill = (
                tool_name == "read_file"
                and AGENT_OUTPUT_DIR in tool_args.get("path", "")
            )
            if (
                len(result) > SPILL_THRESHOLD
                and not result.startswith("Error")
                and not is_reading_spill
            ):
                context_result = spill_to_file(
                    self.work_dir, tool_name, state["step_count"], result
                )

            tool_messages.append(ToolMessage(
                content=context_result,
                tool_call_id=tc["id"],
                name=tool_name,
            ))

            # Log for turn summary (only new entries, append reducer accumulates)
            new_action_logs.append({
                "tool_name": tool_name,
                "path": tool_args.get("path", ""),
                "command": tool_args.get("command", tool_args.get("code", ""))[:100],
                "description": result[:100] if len(result) < 200 else result[:100] + "...",
                "result_summary": "성공" if not result.startswith("Error") else "오류",
            })

        return {
            "messages": tool_messages,
            "tool_actions_log": new_action_logs,
        }

    async def observe_node(self, state: dict) -> dict:
        """(Post-action) Increment step count."""
        return {"step_count": state["step_count"] + 1}

    async def todo_tracker(self, state: dict) -> dict:
        """
        (Progress tracking) Check if todo.md was updated and detect active TODOs.
        Inject forced reminder if agent hasn't updated it for too long.
        """
        todo_path = os.path.join(self.work_dir, "todo.md")
        current_mtime = os.path.getmtime(todo_path) if os.path.exists(todo_path) else 0
        updates: dict = {}

        # Read todo content to detect active (unchecked) items
        todo_content = ""
        try:
            if os.path.exists(todo_path):
                with open(todo_path, "r", encoding="utf-8") as f:
                    todo_content = f.read()
        except Exception:
            pass

        updates["has_active_todos"] = self._check_active_todos(todo_content)

        if current_mtime > state["todo_last_modified"]:
            # todo.md was updated
            updates["todo_last_modified"] = current_mtime
            updates["steps_since_todo_update"] = 0
        else:
            # todo.md not updated
            new_count = state["steps_since_todo_update"] + 1
            updates["steps_since_todo_update"] = new_count

            if new_count >= TODO_FORCE_REMINDER_THRESHOLD:
                updates["messages"] = [HumanMessage(content=(
                    "[TODO_REMINDER] You have not updated todo.md for "
                    f"{new_count} steps. Update it NOW to reflect your progress "
                    "before continuing."
                ))]
                logger.info("Forced todo.md reminder at step %d", state["step_count"])

        return updates

    async def turn_summary(self, state: dict) -> dict:
        """
        (End of turn) Persist detailed work log to turn_history.md.
        This enables cross-turn context preservation.
        """
        context_dir = os.path.join(self.work_dir, CONTEXT_DIR_NAME)
        os.makedirs(context_dir, exist_ok=True)
        history_path = os.path.join(context_dir, TURN_HISTORY_FILE)

        action_logs = state.get("tool_actions_log", [])
        if not action_logs:
            return {}

        # Build summary lines from action logs
        summary_lines = []
        for action in action_logs:
            tool = action.get("tool_name", "unknown")
            if tool == "write_file":
                path = action.get("path", "")
                summary_lines.append(f"- write_file: `{path}`")
            elif tool == "shell":
                cmd = action.get("command", "")[:80]
                status = action.get("result_summary", "")
                summary_lines.append(f"- shell: `{cmd}` → {status}")
            elif tool == "read_file":
                path = action.get("path", "")
                summary_lines.append(f"- read_file: `{path}`")
            else:
                desc = action.get("description", "")[:80]
                summary_lines.append(f"- {tool}: {desc}")

        # Build entry
        now = datetime.now().strftime("%Y-%m-%d %H:%M")
        entry = (
            f"\n## Turn (task_id: {self.task_id}, steps: {state['step_count']}, time: {now})\n"
            f"### 수행한 작업:\n"
            + "\n".join(summary_lines) + "\n"
        )

        # Append to history file
        try:
            with open(history_path, "a", encoding="utf-8") as f:
                f.write(entry)
            logger.info("Saved turn summary (%d actions) to %s", len(action_logs), history_path)
        except Exception as e:
            logger.warning("Failed to save turn summary: %s", e)

        return {}

    def _get_usage(self, state: dict) -> tuple[int, int]:
        """Extract accumulated token usage from state."""
        return (
            state.get("total_input_tokens", 0),
            state.get("total_output_tokens", 0),
        )

    async def finish_node(self, state: dict) -> dict:
        """(Normal completion or failure) Report finish and complete."""
        messages = state["messages"]
        content = ""
        for msg in reversed(messages):
            if isinstance(msg, AIMessage) and msg.content and not msg.tool_calls:
                content = self._to_str(msg.content) or ""
                break

        input_tok, output_tok = self._get_usage(state)

        # Propagate failed status if set by agent_node (LLM error)
        current_status = state.get("status", "completed")
        if current_status == "failed":
            error = content if content.startswith("Error") else ""
            await self._report_step("error", content=content)
            await self._report_complete(
                "failed", content, state["step_count"], error=error,
                input_tokens=input_tok, output_tokens=output_tok,
            )
            return {"status": "failed"}

        await self._report_step("finish", content=content)
        await self._report_complete(
            "completed", content, state["step_count"],
            input_tokens=input_tok, output_tokens=output_tok,
        )
        return {"status": "completed"}

    async def max_steps_node(self, state: dict) -> dict:
        """(Max steps reached) Build summary and report."""
        input_tok, output_tok = self._get_usage(state)
        summary = build_max_steps_summary(self.work_dir)
        await self._report_step("finish", content=summary)
        await self._report_complete(
            "max_steps_reached", summary, state["step_count"],
            input_tokens=input_tok, output_tokens=output_tok,
        )
        return {"status": "max_steps_reached"}

    async def context_checkpoint(self, state: dict) -> dict:
        """
        (Context limit reached) Save state to disk and signal restart.

        This node is triggered when estimated context tokens exceed
        CONTEXT_TOKEN_LIMIT. It:
        1. Persists turn_summary (same as turn_summary node)
        2. Saves a checkpoint with recent decisions/errors
        3. Sets status="needs_restart" so run() will auto-restart with fresh context
        """
        # 1. Persist turn summary to disk (reuse turn_summary logic)
        await self.turn_summary(state)

        # 2. Save checkpoint for restart context
        self._save_checkpoint(state)

        logger.info(
            "Context checkpoint at step %d (estimated tokens: %d). Will restart.",
            state.get("step_count", 0),
            self._estimate_context_tokens(state.get("messages", [])),
        )

        return {"status": "needs_restart"}

    # -------------------------------------------------------------------
    # Routing functions
    # -------------------------------------------------------------------

    def route_after_agent(self, state: dict) -> str:
        """Route after agent_node: tool calls → action, no tool calls → turn_summary_finish."""
        messages = state["messages"]
        if state.get("status") == "failed":
            return "turn_summary_finish"

        last_msg = messages[-1] if messages else None
        if isinstance(last_msg, AIMessage) and last_msg.tool_calls:
            return "action_node"
        return "turn_summary_finish"

    def route_after_todo(self, state: dict) -> str:
        """
        Route after todo_tracker with three priorities:
        1. Context too long → checkpoint and restart (preserves progress)
        2. Active TODOs exist → keep going (ignore max_steps)
        3. No TODOs + max_steps → stop
        4. Otherwise → continue
        """
        # 1. Token limit check: if context is too long, trigger checkpoint/restart
        estimated_tokens = self._estimate_context_tokens(state.get("messages", []))
        if estimated_tokens >= CONTEXT_TOKEN_LIMIT:
            logger.info(
                "Context token limit reached (%d >= %d), triggering checkpoint",
                estimated_tokens, CONTEXT_TOKEN_LIMIT,
            )
            return "context_checkpoint"

        has_todos = state.get("has_active_todos", False)

        # 2. Active TODOs → keep going regardless of max_steps
        if has_todos:
            return "context_manager"

        # 3. No active TODOs + max_steps exceeded → stop
        if state["step_count"] >= state["max_steps"]:
            return "turn_summary_max"

        # 4. No active TODOs but under max_steps → continue (agent may create TODOs)
        return "context_manager"

    # -------------------------------------------------------------------
    # Build and run the graph
    # -------------------------------------------------------------------

    def build_graph(self) -> StateGraph:
        """
        Construct the StateGraph with all nodes and edges.

        Graph flow:
          start → init_context → context_manager → agent_node
            agent_node → (tool_calls) → action_node → observe_node → todo_tracker
            agent_node → (no tool_calls) → turn_summary → finish_node → END
            todo_tracker → (context_too_long) → context_checkpoint → END (restart)
            todo_tracker → (has_active_todos) → context_manager (loop, ignores max_steps)
            todo_tracker → (no_todos + max_steps) → turn_summary → max_steps_node → END
            todo_tracker → (continue) → context_manager (loop)
        """
        workflow = StateGraph(AgentState)

        # Add nodes
        workflow.add_node("init_context", self.init_context)
        workflow.add_node("context_manager", self.context_manager)
        workflow.add_node("agent_node", self.agent_node)
        workflow.add_node("action_node", self.action_node)
        workflow.add_node("observe_node", self.observe_node)
        workflow.add_node("todo_tracker", self.todo_tracker)
        workflow.add_node("context_checkpoint", self.context_checkpoint)
        workflow.add_node("turn_summary_finish", self.turn_summary)
        workflow.add_node("turn_summary_max", self.turn_summary)
        workflow.add_node("finish_node", self.finish_node)
        workflow.add_node("max_steps_node", self.max_steps_node)

        # Set entry point
        workflow.set_entry_point("init_context")

        # Define edges
        workflow.add_edge("init_context", "context_manager")
        workflow.add_edge("context_manager", "agent_node")

        # After agent: route to action or finish
        workflow.add_conditional_edges(
            "agent_node",
            self.route_after_agent,
            {
                "action_node": "action_node",
                "turn_summary_finish": "turn_summary_finish",
            },
        )

        # Action → observe → todo_tracker
        workflow.add_edge("action_node", "observe_node")
        workflow.add_edge("observe_node", "todo_tracker")

        # After todo_tracker: loop, checkpoint (restart), or max_steps
        workflow.add_conditional_edges(
            "todo_tracker",
            self.route_after_todo,
            {
                "context_manager": "context_manager",
                "context_checkpoint": "context_checkpoint",
                "turn_summary_max": "turn_summary_max",
            },
        )

        # context_checkpoint → END (run() will auto-restart)
        workflow.add_edge("context_checkpoint", END)

        # Turn summary → finish/max_steps → END
        workflow.add_edge("turn_summary_finish", "finish_node")
        workflow.add_edge("turn_summary_max", "max_steps_node")
        workflow.add_edge("finish_node", END)
        workflow.add_edge("max_steps_node", END)

        return workflow

    def _discover_skills(self) -> list[dict[str, str]]:
        """
        Scan /workspace/.skills/ for installed skills.

        Each skill is a directory containing a SKILL.md file with YAML frontmatter.
        Returns a list of dicts with 'name' and 'description' extracted from frontmatter.

        The agent uses this list to decide whether to read the full SKILL.md for
        detailed instructions (lazy loading — only loads full instructions when needed).
        """
        skills_dir = os.path.join(self.work_dir, SKILLS_DIR_NAME)
        if not os.path.isdir(skills_dir):
            return []

        skills = []
        try:
            for entry in sorted(os.listdir(skills_dir)):
                # Validate name to prevent path traversal
                if not VALID_SKILL_NAME_RE.match(entry):
                    continue
                skill_md = os.path.join(skills_dir, entry, "SKILL.md")
                if not os.path.isfile(skill_md):
                    continue

                # Parse YAML frontmatter (between --- markers)
                name = entry  # fallback to directory name
                description = ""
                try:
                    with open(skill_md, "r", encoding="utf-8") as f:
                        content = f.read(2000)  # Only read frontmatter (first 2KB)

                    if content.startswith("---"):
                        end_marker = content.find("---", 3)
                        if end_marker > 0:
                            frontmatter = content[3:end_marker]
                            for line in frontmatter.strip().split("\n"):
                                line = line.strip()
                                if line.startswith("name:"):
                                    val = line.split(":", 1)[1].strip().strip('"').strip("'")
                                    if val:
                                        name = val
                                elif line.startswith("description:"):
                                    val = line.split(":", 1)[1].strip().strip('"').strip("'")
                                    description = val
                except Exception as e:
                    logger.warning("Failed to parse skill %s: %s", entry, e)
                    continue

                skills.append({"name": name, "description": description, "path": skill_md})

        except OSError as e:
            logger.warning("Failed to scan skills directory: %s", e)

        return skills

    def _build_context_injections(self) -> list[BaseMessage]:
        """
        Load persistent context from workspace files for cross-turn continuity.

        Returns SystemMessage list to inject between system prompt and user task:
          1. turn_history.md → previous turn work details
             - Recent turns: kept as detailed action logs
             - Old turns: compressed into a compact summary
             - Also compacts the on-disk file to prevent indefinite growth
          2. todo.md → current progress checklist
          3. workspace file tree → existing files awareness
          4. Installed skills → available specialized capabilities
        """
        injections: list[BaseMessage] = []

        # 1. Load turn history with smart summarization
        history_path = os.path.join(self.work_dir, CONTEXT_DIR_NAME, TURN_HISTORY_FILE)
        if os.path.exists(history_path):
            try:
                # First, compact the file on disk to prevent growth
                compact_history_file(history_path)

                with open(history_path, "r", encoding="utf-8") as f:
                    history = f.read().strip()

                if history:
                    # Truncate to MAX_HISTORY_CHARS if still too long
                    if len(history) > MAX_HISTORY_CHARS:
                        history = history[-MAX_HISTORY_CHARS:]
                        # Find the next clean boundary (start of a section)
                        boundary = history.find("\n## ")
                        if boundary > 0:
                            history = history[boundary:]

                    injections.append(SystemMessage(content=(
                        "[WORK_HISTORY] Previous turn details:\n" + history + "\n\n"
                        "IMPORTANT: Do NOT redo work listed above. "
                        "Continue from where you left off."
                    )))
            except Exception as e:
                logger.warning("Failed to load turn history: %s", e)

        # 2. Load todo.md
        reminder = read_todo_reminder(self.work_dir)
        if reminder:
            injections.append(SystemMessage(content=reminder))

        # 3. Workspace file tree
        file_tree = get_workspace_tree(self.work_dir)
        if file_tree and len(file_tree) > 10:
            injections.append(SystemMessage(content=(
                f"[WORKSPACE_STATE] Current files:\n{file_tree}"
            )))

        # 4. Installed skills (lazy loading: only names + descriptions here)
        skills = self._discover_skills()
        if skills:
            skill_lines = []
            for s in skills:
                skill_lines.append(f"- **{s['name']}**: {s['description']}")
                skill_lines.append(f"  Path: `{s['path']}`")
            injections.append(SystemMessage(content=(
                "[AVAILABLE_SKILLS] The following skills are installed in this sandbox.\n"
                "When the user's request matches a skill's description, read the full "
                "SKILL.md file using read_file to get detailed instructions, then follow them.\n\n"
                + "\n".join(skill_lines)
            )))
            logger.info("Discovered %d installed skills", len(skills))

        return injections

    async def _execute_graph(
        self,
        messages: list[BaseMessage],
        accumulated_steps: int = 0,
        accumulated_input_tokens: int = 0,
        accumulated_output_tokens: int = 0,
    ) -> dict:
        """
        Run the StateGraph once and return final state dict.

        This is the inner execution method. The outer run() loop calls this
        repeatedly when the graph exits with status="needs_restart".
        """
        graph = self.build_graph().compile()

        initial_state = {
            "messages": messages,
            "step_count": accumulated_steps,
            "max_steps": self.max_steps,
            "status": "running",
            "last_compaction_step": accumulated_steps,
            "last_todo_inject_step": accumulated_steps,
            "todo_last_modified": 0,
            "steps_since_todo_update": 0,
            "has_active_todos": False,
            "tool_actions_log": [],
            "total_input_tokens": accumulated_input_tokens,
            "total_output_tokens": accumulated_output_tokens,
        }

        # Generous recursion limit. With TODO-driven execution, the agent may
        # run far beyond max_steps. Each ReAct iteration visits ~6 nodes.
        # Use a high limit that covers both max_steps and token-limit scenarios.
        # CONTEXT_TOKEN_LIMIT / ~500 tokens per step ≈ 160 steps worst case.
        max_possible_steps = max(self.max_steps, 200)
        recursion_limit = max_possible_steps * 8 + 50
        final_state = await graph.ainvoke(
            initial_state,
            config={"recursion_limit": recursion_limit},
        )

        return final_state

    async def run(
        self,
        task: str,
        system_prompt: str,
        history: Optional[list[BaseMessage]] = None,
    ) -> ExecutionResult:
        """
        Execute the ReAct loop for a given task with auto-restart support.

        When the context becomes too long (exceeds CONTEXT_TOKEN_LIMIT), the
        graph exits with status="needs_restart". This method automatically
        rebuilds context from checkpoint/todo files and re-invokes the graph
        — invisible to the user.

        Args:
            task: The user's message/task
            system_prompt: Assembled system prompt
            history: Previous conversation messages
        """
        # Build initial messages in correct order:
        #   [SystemPrompt] → [ContextInjections...] → [History...] → [UserTask]
        messages: list[BaseMessage] = [SystemMessage(content=system_prompt)]

        # Inject cross-turn context between system prompt and conversation
        context_injections = self._build_context_injections()
        if context_injections:
            messages.extend(context_injections)
            logger.info("Injected %d context messages (history/todo/tree)", len(context_injections))

        if history:
            messages.extend(history)
            logger.info("Loaded %d history messages", len(history))
        messages.append(HumanMessage(content=task))

        # --- Auto-restart loop ---
        restart_count = 0
        total_steps = 0
        total_input_tokens = 0
        total_output_tokens = 0

        try:
            while restart_count <= MAX_RESTARTS:
                final_state = await self._execute_graph(
                    messages,
                    accumulated_steps=total_steps,
                    accumulated_input_tokens=total_input_tokens,
                    accumulated_output_tokens=total_output_tokens,
                )

                status = final_state.get("status", "completed")
                total_steps = final_state.get("step_count", total_steps)
                total_input_tokens = final_state.get("total_input_tokens", total_input_tokens)
                total_output_tokens = final_state.get("total_output_tokens", total_output_tokens)

                if status == "needs_restart":
                    restart_count += 1
                    logger.info(
                        "Auto-restart %d/%d (steps so far: %d)",
                        restart_count, MAX_RESTARTS, total_steps,
                    )

                    # Report progress to user so they know agent is still working
                    await self._report_step(
                        "thinking",
                        content=f"컨텍스트 정리 후 이어서 작업 중... (재시작 {restart_count}/{MAX_RESTARTS})",
                    )

                    # Build fresh context from checkpoint + todo + history files
                    restart_message = self._build_restart_context()
                    messages = [
                        SystemMessage(content=system_prompt),
                    ]
                    # Re-inject context (fresh read from disk)
                    fresh_injections = self._build_context_injections()
                    if fresh_injections:
                        messages.extend(fresh_injections)
                    messages.append(HumanMessage(content=restart_message))
                    continue

                # Normal exit: completed, max_steps_reached, or failed
                output = ""
                for msg in reversed(final_state.get("messages", [])):
                    if isinstance(msg, AIMessage) and msg.content and not msg.tool_calls:
                        output = self._to_str(msg.content) or ""
                        break

                if status == "max_steps_reached":
                    output = build_max_steps_summary(self.work_dir)

                return ExecutionResult(
                    status=status,
                    output=output,
                    steps=total_steps,
                )

            # Exhausted all restarts
            logger.warning("Max restarts (%d) reached", MAX_RESTARTS)
            summary = build_max_steps_summary(self.work_dir)
            await self._report_step("finish", content=summary)
            await self._report_complete(
                "max_steps_reached", summary, total_steps,
                input_tokens=total_input_tokens, output_tokens=total_output_tokens,
            )
            return ExecutionResult(
                status="max_steps_reached",
                output=summary,
                steps=total_steps,
            )

        except asyncio.CancelledError:
            logger.warning("Execution cancelled at step %d", total_steps)
            await self._report_step("interrupted", content=f"실행이 취소되었습니다 (step {total_steps})")
            await self._report_complete(
                "interrupted", "작업이 중단되었습니다.", total_steps,
                input_tokens=total_input_tokens, output_tokens=total_output_tokens,
            )
            return ExecutionResult(
                status="interrupted",
                output="작업이 중단되었습니다.",
                steps=total_steps,
            )

        except Exception as e:
            error_msg = str(e)
            logger.error("Execution failed at step %d: %s", total_steps, error_msg)
            await self._report_step("error", content=error_msg)
            await self._report_complete(
                "failed", "", total_steps, error=error_msg,
                input_tokens=total_input_tokens, output_tokens=total_output_tokens,
            )
            return ExecutionResult(status="failed", error=error_msg, steps=total_steps)

        finally:
            await self.callback.close()
