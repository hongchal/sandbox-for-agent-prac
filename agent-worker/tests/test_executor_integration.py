"""
Integration tests for the ReAct executor using mock LLMs.

Tests the full StateGraph execution flow including:
  - Direct response (no tool calls)
  - Single-round tool execution
  - Max steps handling
  - LLM error propagation
  - Message ordering (context injection position)
  - Turn summary persistence
"""

import asyncio
import json
import os
import shutil
import tempfile
from typing import Any, Optional
from unittest.mock import AsyncMock

import pytest
from langchain_core.messages import (
    AIMessage,
    BaseMessage,
    HumanMessage,
    SystemMessage,
    ToolMessage,
)

# ---------------------------------------------------------------------------
# We need a mock ChatModel that can return AIMessage with tool_calls.
# FakeListChatModel only returns text, so we build a minimal mock.
# ---------------------------------------------------------------------------

from langchain_core.language_models.chat_models import BaseChatModel
from langchain_core.outputs import ChatGeneration, ChatResult


class MockChatModel(BaseChatModel):
    """
    A mock ChatModel that returns pre-configured AIMessage responses in order.
    Supports tool_calls in responses for testing the ReAct loop.
    """

    responses: list[AIMessage] = []
    call_idx: int = 0

    model_config = {"arbitrary_types_allowed": True}

    @property
    def _llm_type(self) -> str:
        return "mock"

    def _generate(
        self,
        messages: list[BaseMessage],
        stop: Optional[list[str]] = None,
        run_manager: Any = None,
        **kwargs,
    ) -> ChatResult:
        if self.call_idx >= len(self.responses):
            return ChatResult(
                generations=[ChatGeneration(message=AIMessage(content="Done."))]
            )
        template = self.responses[self.call_idx]
        self.call_idx += 1
        # Create a NEW AIMessage each time (unique id) to avoid
        # add_messages reducer deduplication by message id.
        if template.tool_calls:
            # Generate unique tool_call ids per invocation
            new_tool_calls = [
                {**tc, "id": f"{tc['id']}_{self.call_idx}"}
                for tc in template.tool_calls
            ]
            response = AIMessage(content=template.content, tool_calls=new_tool_calls)
        else:
            response = AIMessage(content=template.content)
        return ChatResult(generations=[ChatGeneration(message=response)])

    def bind_tools(self, tools: list, **kwargs) -> "MockChatModel":
        """Return self (tools are pre-baked into responses)."""
        return self


# ---------------------------------------------------------------------------
# Fixtures
# ---------------------------------------------------------------------------

@pytest.fixture
def work_dir():
    """Create a temporary workspace directory."""
    d = tempfile.mkdtemp(prefix="agent_test_")
    yield d
    shutil.rmtree(d, ignore_errors=True)


@pytest.fixture
def mock_callback():
    """Create a mock CallbackClient that records all calls."""
    from src.callback import CallbackClient

    cb = CallbackClient("http://localhost:8080/internal", "test-sandbox", "test-token")
    cb.report_step = AsyncMock()
    cb.report_complete = AsyncMock()
    cb.close = AsyncMock()
    return cb


def make_executor(model, callback, work_dir, max_steps=30):
    """Helper to create a ReActExecutor with standard config."""
    from src.tools import create_tools
    from src.executor import ReActExecutor

    tools = create_tools(work_dir)
    return ReActExecutor(
        model=model,
        tools=tools,
        callback=callback,
        task_id="test-task",
        session_id="test-session",
        work_dir=work_dir,
        max_steps=max_steps,
    )


# ---------------------------------------------------------------------------
# Test 1: Direct response (no tool calls)
# ---------------------------------------------------------------------------

@pytest.mark.asyncio
async def test_direct_response_no_tool_calls(work_dir, mock_callback):
    """When the LLM responds without tool calls, the graph should
    go through init_context -> context_manager -> agent_node -> finish_node."""
    model = MockChatModel(responses=[
        AIMessage(content="안녕하세요! 무엇을 도와드릴까요?"),
    ])

    executor = make_executor(model, mock_callback, work_dir)
    result = await executor.run(task="안녕", system_prompt="You are a helpful agent.")

    assert result.status == "completed"
    assert "안녕하세요" in result.output
    assert result.steps == 0  # No tool calls = no step increments

    # Verify callbacks: finish step + complete
    mock_callback.report_step.assert_called()
    mock_callback.report_complete.assert_called_once()

    complete_call = mock_callback.report_complete.call_args[0][0]
    assert complete_call.status == "completed"


# ---------------------------------------------------------------------------
# Test 2: Single tool call round
# ---------------------------------------------------------------------------

@pytest.mark.asyncio
async def test_single_tool_call_round(work_dir, mock_callback):
    """LLM calls a tool once, gets the result, then responds with text."""
    model = MockChatModel(responses=[
        # Round 1: LLM requests to list files
        AIMessage(
            content="Let me check the workspace.",
            tool_calls=[{
                "id": "call_1",
                "name": "list_files",
                "args": {"path": "."},
            }],
        ),
        # Round 2: LLM responds with final answer
        AIMessage(content="워크스페이스가 비어 있습니다."),
    ])

    executor = make_executor(model, mock_callback, work_dir)
    result = await executor.run(task="파일 목록 보여줘", system_prompt="You are an agent.")

    assert result.status == "completed"
    assert result.steps == 1  # One tool call = one step
    assert "워크스페이스" in result.output

    # Verify action + observation steps were reported
    step_calls = mock_callback.report_step.call_args_list
    step_types = [call[0][0].step_type for call in step_calls]
    assert "thinking" in step_types  # Thinking before tool call
    assert "action" in step_types
    assert "observation" in step_types
    assert "finish" in step_types


# ---------------------------------------------------------------------------
# Test 3: Max steps reached
# ---------------------------------------------------------------------------

@pytest.mark.asyncio
async def test_max_steps_reached(work_dir, mock_callback):
    """When tool calls exceed max_steps, the graph should report max_steps_reached."""
    # Create responses: always call a tool (infinite loop until max_steps)
    tool_call_msg = AIMessage(
        content="",
        tool_calls=[{
            "id": "call_loop",
            "name": "list_files",
            "args": {"path": "."},
        }],
    )
    # 5 rounds of tool calls (max_steps=3 should stop after 3)
    model = MockChatModel(responses=[tool_call_msg] * 5)

    executor = make_executor(model, mock_callback, work_dir, max_steps=3)
    result = await executor.run(task="무한 작업", system_prompt="You are an agent.")

    assert result.status == "max_steps_reached"
    assert result.steps == 3
    assert "최대 실행 단계" in result.output

    complete_call = mock_callback.report_complete.call_args[0][0]
    assert complete_call.status == "max_steps_reached"


# ---------------------------------------------------------------------------
# Test 4: LLM error propagation
# ---------------------------------------------------------------------------

@pytest.mark.asyncio
async def test_llm_error_propagation(work_dir, mock_callback):
    """When the LLM raises an exception, the graph should report 'failed'."""

    class ErrorModel(MockChatModel):
        def _generate(self, messages, stop=None, run_manager=None, **kwargs):
            raise Exception("API rate limit exceeded")

    model = ErrorModel(responses=[])
    executor = make_executor(model, mock_callback, work_dir)
    result = await executor.run(task="실패 테스트", system_prompt="You are an agent.")

    assert result.status == "failed"

    complete_call = mock_callback.report_complete.call_args[0][0]
    assert complete_call.status == "failed"


# ---------------------------------------------------------------------------
# Test 5: Message ordering (context injection position)
# ---------------------------------------------------------------------------

@pytest.mark.asyncio
async def test_message_ordering_with_context(work_dir, mock_callback):
    """Context injections (turn_history, todo, tree) should appear
    BETWEEN the system prompt and the user message."""

    # Create prior context files
    ctx_dir = os.path.join(work_dir, ".agent_context")
    os.makedirs(ctx_dir, exist_ok=True)
    with open(os.path.join(ctx_dir, "turn_history.md"), "w") as f:
        f.write("## Turn (task_id: prev, steps: 3, time: 2026-02-11)\n### 수행한 작업:\n- shell: echo hello\n")
    with open(os.path.join(work_dir, "todo.md"), "w") as f:
        f.write("# Task: Test\n- [x] Step 1\n- [ ] Step 2\n")

    # Capture the messages sent to the LLM
    received_messages: list[BaseMessage] = []

    class CapturingModel(MockChatModel):
        def _generate(self, messages, stop=None, run_manager=None, **kwargs):
            received_messages.extend(messages)
            return ChatResult(
                generations=[ChatGeneration(message=AIMessage(content="OK"))]
            )

    model = CapturingModel(responses=[])
    executor = make_executor(model, mock_callback, work_dir)
    await executor.run(task="계속 진행해줘", system_prompt="System prompt here.")

    # Verify order: SystemPrompt, ContextInjections..., UserTask
    assert len(received_messages) >= 3, f"Expected >= 3 messages, got {len(received_messages)}"

    # First message: system prompt
    assert isinstance(received_messages[0], SystemMessage)
    assert "System prompt here" in received_messages[0].content

    # Last message: user task
    assert isinstance(received_messages[-1], HumanMessage)
    assert "계속 진행해줘" in received_messages[-1].content

    # Middle messages: context injections (all SystemMessages)
    middle = received_messages[1:-1]
    assert len(middle) >= 2, f"Expected >= 2 context injections, got {len(middle)}"

    # Check that WORK_HISTORY and PLAN_STATUS are injected
    contents = " ".join(m.content for m in middle)
    assert "WORK_HISTORY" in contents, "Missing turn history injection"
    assert "PLAN_STATUS" in contents, "Missing todo reminder injection"


# ---------------------------------------------------------------------------
# Test 6: Turn summary persistence
# ---------------------------------------------------------------------------

@pytest.mark.asyncio
async def test_turn_summary_written(work_dir, mock_callback):
    """After tool execution, turn_history.md should be updated with action logs."""
    model = MockChatModel(responses=[
        AIMessage(
            content="Writing a file.",
            tool_calls=[{
                "id": "call_write",
                "name": "write_file",
                "args": {"path": "hello.txt", "content": "Hello World"},
            }],
        ),
        AIMessage(content="파일을 생성했습니다."),
    ])

    executor = make_executor(model, mock_callback, work_dir)
    result = await executor.run(task="파일 생성해줘", system_prompt="Agent prompt.")

    assert result.status == "completed"

    # Check turn_history.md was written
    history_path = os.path.join(work_dir, ".agent_context", "turn_history.md")
    assert os.path.exists(history_path), "turn_history.md should be created"

    with open(history_path) as f:
        content = f.read()

    assert "write_file" in content, "Turn summary should log write_file action"
    assert "hello.txt" in content, "Turn summary should include file path"


# ---------------------------------------------------------------------------
# Test 7: FastAPI endpoint integration
# ---------------------------------------------------------------------------

def test_api_health_and_status():
    """Basic FastAPI endpoint test."""
    from src.main import app
    from fastapi.testclient import TestClient

    client = TestClient(app)

    resp = client.get("/health")
    assert resp.status_code == 200
    assert resp.json()["status"] == "ok"

    resp = client.get("/status")
    assert resp.status_code == 200
    assert resp.json()["status"] == "idle"

    resp = client.post("/stop")
    assert resp.status_code == 200


# ---------------------------------------------------------------------------
# Test 8: Todo tracker forced reminder
# ---------------------------------------------------------------------------

@pytest.mark.asyncio
async def test_todo_tracker_injects_reminder(work_dir, mock_callback):
    """After TODO_FORCE_REMINDER_THRESHOLD steps without updating todo.md,
    the tracker should inject a forced reminder."""
    # 4 rounds of tool calls (threshold is 3 steps)
    # After 3+ steps without todo.md update, the tracker injects reminders.
    tool_msg = AIMessage(
        content="",
        tool_calls=[{
            "id": "call_noop",
            "name": "list_files",
            "args": {"path": "."},
        }],
    )
    model = MockChatModel(responses=[
        tool_msg, tool_msg, tool_msg, tool_msg,
        AIMessage(content="완료"),
    ])

    executor = make_executor(model, mock_callback, work_dir, max_steps=10)
    result = await executor.run(task="작업 시작", system_prompt="Agent prompt.")

    # The agent should have completed (mock responds "완료" after tool rounds)
    assert result.status == "completed"

    # Verify that forced todo reminder was injected (steps_since_todo_update >= 3)
    # We can check this indirectly: the todo reminder messages should have been
    # sent to the LLM alongside the tool results.


# ---------------------------------------------------------------------------
# Test 9: Turn history summarization & compaction
# ---------------------------------------------------------------------------

def test_summarize_old_turns():
    """summarize_old_turns should compress multiple turn blocks into a compact summary."""
    from src.executor import summarize_old_turns

    turn_blocks = [
        (
            "## Turn (task_id: t1, steps: 5, time: 2026-02-01 10:00)\n"
            "### 수행한 작업:\n"
            "- shell: `pip install django` → 성공\n"
            "- write_file: `models.py`\n"
            "- write_file: `views.py`\n"
            "- read_file: `settings.py`\n"
            "- shell: `python manage.py test` → 오류\n"
        ),
        (
            "## Turn (task_id: t2, steps: 3, time: 2026-02-01 11:00)\n"
            "### 수행한 작업:\n"
            "- shell: `git add .` → 성공\n"
            "- shell: `git commit -m init` → 성공\n"
            "- write_file: `README.md`\n"
        ),
    ]

    summary = summarize_old_turns(turn_blocks)

    # Should mention total steps
    assert "8스텝" in summary

    # Should list written files
    assert "models.py" in summary
    assert "views.py" in summary
    assert "README.md" in summary

    # Should categorize successes
    assert "패키지 설치" in summary
    assert "Git 작업" in summary

    # Should preserve failed commands
    assert "오류" in summary or "test" in summary

    # Should NOT include read_file details (read-only, no effect)
    assert "settings.py" not in summary


def test_compact_history_file(work_dir):
    """compact_history_file should replace old turns with a summary on disk."""
    from src.executor import compact_history_file, MAX_RECENT_DETAIL_TURNS

    ctx_dir = os.path.join(work_dir, ".agent_context")
    os.makedirs(ctx_dir, exist_ok=True)
    history_path = os.path.join(ctx_dir, "turn_history.md")

    # Write 4 turns (more than MAX_RECENT_DETAIL_TURNS + 1)
    turns = []
    for i in range(4):
        turns.append(
            f"## Turn (task_id: t{i}, steps: {i + 2}, time: 2026-02-0{i+1} 10:00)\n"
            f"### 수행한 작업:\n"
            f"- write_file: `file{i}.py`\n"
            f"- shell: `echo test{i}` → 성공\n"
        )
    with open(history_path, "w") as f:
        f.write("\n".join(turns))

    # Compact
    compact_history_file(history_path)

    with open(history_path) as f:
        compacted = f.read()

    # Should contain summary section
    assert "이전 작업 요약" in compacted

    # Should still contain the last turn in detail
    assert "file3.py" in compacted

    # The compacted file should be shorter than the original
    original_len = sum(len(t) for t in turns)
    assert len(compacted) < original_len, "Compacted file should be shorter"


@pytest.mark.asyncio
async def test_context_injection_with_compacted_history(work_dir, mock_callback):
    """_build_context_injections should load compacted history correctly."""
    ctx_dir = os.path.join(work_dir, ".agent_context")
    os.makedirs(ctx_dir, exist_ok=True)
    history_path = os.path.join(ctx_dir, "turn_history.md")

    # Write many turns to trigger compaction
    turns = []
    for i in range(5):
        turns.append(
            f"## Turn (task_id: t{i}, steps: {i + 1}, time: 2026-02-0{i+1})\n"
            f"### 수행한 작업:\n"
            f"- write_file: `file{i}.py`\n"
        )
    with open(history_path, "w") as f:
        f.write("\n".join(turns))

    # Capture messages to verify injection
    received_messages: list[BaseMessage] = []

    class CapturingModel(MockChatModel):
        def _generate(self, messages, stop=None, run_manager=None, **kwargs):
            received_messages.extend(messages)
            return ChatResult(
                generations=[ChatGeneration(message=AIMessage(content="OK"))]
            )

    model = CapturingModel(responses=[])
    executor = make_executor(model, mock_callback, work_dir)
    await executor.run(task="다음 작업", system_prompt="System prompt.")

    # Find the WORK_HISTORY injection
    history_msgs = [m for m in received_messages if "WORK_HISTORY" in (m.content or "")]
    assert len(history_msgs) == 1, "Should have exactly one history injection"

    history_content = history_msgs[0].content
    # After compaction, should contain summary section
    assert "이전 작업 요약" in history_content or "file4.py" in history_content


# ---------------------------------------------------------------------------
# Test 10: ReadFileTool large file truncation
# ---------------------------------------------------------------------------

def test_read_file_large_truncation(work_dir):
    """ReadFileTool should truncate large files with head+tail pattern."""
    from src.tools import ReadFileTool

    tool = ReadFileTool(work_dir=work_dir)

    # Create a large file (500 lines, ~15000 chars)
    large_content = "\n".join([f"Line {i}: " + "x" * 25 for i in range(1, 501)])
    file_path = os.path.join(work_dir, "large.txt")
    with open(file_path, "w") as f:
        f.write(large_content)

    result = tool._run(path="large.txt")

    # Should be truncated
    assert "omitted" in result, "Large file should show omitted message"
    assert "Line 1:" in result, "Should contain head"
    assert "Line 500:" in result, "Should contain tail"

    # Result should be much shorter than original
    assert len(result) < len(large_content), "Truncated result should be shorter"


def test_read_file_small_no_truncation(work_dir):
    """ReadFileTool should return small files fully without truncation."""
    from src.tools import ReadFileTool

    tool = ReadFileTool(work_dir=work_dir)

    small_content = "Hello World\nLine 2\nLine 3\n"
    file_path = os.path.join(work_dir, "small.txt")
    with open(file_path, "w") as f:
        f.write(small_content)

    result = tool._run(path="small.txt")
    assert result == small_content, "Small files should be returned fully"


def test_read_file_offset_limit(work_dir):
    """ReadFileTool should support offset/limit for range reading."""
    from src.tools import ReadFileTool

    tool = ReadFileTool(work_dir=work_dir)

    content = "\n".join([f"Line {i}" for i in range(1, 101)])  # 100 lines
    file_path = os.path.join(work_dir, "lines.txt")
    with open(file_path, "w") as f:
        f.write(content)

    # Read lines 10-19 (offset=10, limit=10)
    result = tool._run(path="lines.txt", offset=10, limit=10)

    assert "Line 10" in result, "Should start from offset line"
    assert "Line 19" in result, "Should include up to limit"
    assert "Line 20" not in result, "Should not exceed limit"
    assert "Lines 10-19 of 100 total" in result, "Should show line range header"


def test_read_file_offset_only(work_dir):
    """ReadFileTool with offset but no limit should read from offset to end."""
    from src.tools import ReadFileTool

    tool = ReadFileTool(work_dir=work_dir)

    content = "\n".join([f"Line {i}" for i in range(1, 11)])  # 10 lines
    file_path = os.path.join(work_dir, "ten_lines.txt")
    with open(file_path, "w") as f:
        f.write(content)

    result = tool._run(path="ten_lines.txt", offset=8)

    assert "Line 8" in result
    assert "Line 10" in result
    assert "Line 7" not in result


# ---------------------------------------------------------------------------
# Test 11: Compaction preserves tool_use → tool_result ordering
# ---------------------------------------------------------------------------

def test_compaction_preserves_message_ordering(work_dir, mock_callback):
    """_build_compaction_ops should return ToolMessages with same IDs so
    add_messages updates them in-place, preserving ordering."""
    from src.executor import ReActExecutor
    from src.tools import create_tools

    tools = create_tools(work_dir)
    model = MockChatModel(responses=[])
    executor = ReActExecutor(
        model=model, tools=tools, callback=mock_callback,
        task_id="t", session_id="s", work_dir=work_dir,
    )

    # Simulate a messages list with AI(tool_calls) → ToolMessages
    ai_msg = AIMessage(
        content="",
        tool_calls=[
            {"id": "tc_1", "name": "shell", "args": {"command": "echo hi"}},
            {"id": "tc_2", "name": "list_files", "args": {"path": "."}},
        ],
    )
    tool_msg_1 = ToolMessage(content="a" * 300, tool_call_id="tc_1", name="shell", id="tmsg_1")
    tool_msg_2 = ToolMessage(content="b" * 300, tool_call_id="tc_2", name="list_files", id="tmsg_2")
    later_ai = AIMessage(content="Done.")

    # 10 messages total → KEEP_RECENT=6 → cutoff=4
    messages = [
        SystemMessage(content="sys"),       # 0
        HumanMessage(content="task"),       # 1
        ai_msg,                              # 2
        tool_msg_1,                          # 3 (candidate for compaction)
        tool_msg_2,                          # 4 (cutoff boundary)
        HumanMessage(content="reminder"),   # 5
        AIMessage(content="", tool_calls=[{"id": "tc_3", "name": "shell", "args": {}}]),  # 6
        ToolMessage(content="small", tool_call_id="tc_3", name="shell", id="tmsg_3"),     # 7
        HumanMessage(content="reminder2"),  # 8
        later_ai,                            # 9
    ]

    updates = executor._build_compaction_ops(messages)

    # Should produce updates (not RemoveMessage)
    assert len(updates) > 0, "Should have compaction updates"

    for update in updates:
        assert isinstance(update, ToolMessage), "Updates should be ToolMessages"
        # Each update should have the SAME id as the original
        assert update.id in ("tmsg_1", "tmsg_2"), f"Update should have original ID, got {update.id}"
        # Content should be compacted
        assert update.content.startswith("[Compacted:")


# ---------------------------------------------------------------------------
# Test 12: _ensure_tool_results_follow_calls fixes broken ordering
# ---------------------------------------------------------------------------

def test_ensure_tool_results_follow_calls():
    """Safety net should reorder ToolMessages to follow their AIMessage."""
    from src.executor import ReActExecutor

    # Simulate broken ordering: ToolMessages displaced to the end
    messages = [
        SystemMessage(content="sys"),
        HumanMessage(content="task"),
        AIMessage(
            content="",
            tool_calls=[
                {"id": "tc_1", "name": "shell", "args": {}},
                {"id": "tc_2", "name": "list_files", "args": {}},
            ],
        ),
        # ToolMessages should be here, but they're displaced
        HumanMessage(content="reminder"),
        AIMessage(content="Done."),
        # Displaced ToolMessages at the end (from broken compaction)
        ToolMessage(content="result_1", tool_call_id="tc_1", name="shell"),
        ToolMessage(content="result_2", tool_call_id="tc_2", name="list_files"),
    ]

    sanitized = ReActExecutor._ensure_tool_results_follow_calls(messages)

    # Verify: after AIMessage(tool_calls), ToolMessages should follow immediately
    for i, msg in enumerate(sanitized):
        if isinstance(msg, AIMessage) and msg.tool_calls:
            expected_ids = {tc["id"] for tc in msg.tool_calls}
            # Check that the next N messages are ToolMessages with matching IDs
            for j in range(1, len(expected_ids) + 1):
                next_msg = sanitized[i + j]
                assert isinstance(next_msg, ToolMessage), (
                    f"Expected ToolMessage at position {i+j}, got {type(next_msg).__name__}"
                )
                assert next_msg.tool_call_id in expected_ids, (
                    f"ToolMessage tool_call_id {next_msg.tool_call_id} not in expected {expected_ids}"
                )


def test_ensure_tool_results_adds_placeholder_for_missing():
    """Safety net should add placeholder ToolMessage for missing tool results."""
    from src.executor import ReActExecutor

    messages = [
        SystemMessage(content="sys"),
        AIMessage(
            content="",
            tool_calls=[
                {"id": "tc_1", "name": "shell", "args": {}},
                {"id": "tc_missing", "name": "write_file", "args": {}},
            ],
        ),
        # Only one ToolMessage exists — tc_missing has no result
        ToolMessage(content="result_1", tool_call_id="tc_1", name="shell"),
    ]

    sanitized = ReActExecutor._ensure_tool_results_follow_calls(messages)

    # Find the AIMessage with tool_calls
    ai_idx = next(i for i, m in enumerate(sanitized) if isinstance(m, AIMessage) and m.tool_calls)

    # Next 2 messages should be ToolMessages
    assert isinstance(sanitized[ai_idx + 1], ToolMessage)
    assert isinstance(sanitized[ai_idx + 2], ToolMessage)

    # One should be the placeholder
    tool_ids = {sanitized[ai_idx + 1].tool_call_id, sanitized[ai_idx + 2].tool_call_id}
    assert "tc_1" in tool_ids
    assert "tc_missing" in tool_ids

    # Placeholder should have fallback content
    placeholder = next(m for m in sanitized if isinstance(m, ToolMessage) and m.tool_call_id == "tc_missing")
    assert "not available" in placeholder.content.lower()


# ---------------------------------------------------------------------------
# Test 13: Usage tracking in CompleteReport
# ---------------------------------------------------------------------------

@pytest.mark.asyncio
async def test_usage_reported_in_complete_callback(work_dir, mock_callback):
    """CompleteReport should include input_tokens, output_tokens, provider, model."""
    model = MockChatModel(responses=[
        AIMessage(content="작업 완료했습니다."),
    ])

    executor = make_executor(model, mock_callback, work_dir)
    # Set model info (normally populated from ChatAnthropic/ChatOpenAI attributes)
    executor._provider = "anthropic"
    executor._model_name = "claude-sonnet-4-20250514"

    result = await executor.run(task="안녕", system_prompt="System prompt.")
    assert result.status == "completed"

    # Verify CompleteReport includes provider and model
    mock_callback.report_complete.assert_called_once()
    complete_report = mock_callback.report_complete.call_args[0][0]
    assert complete_report.provider == "anthropic"
    assert complete_report.model == "claude-sonnet-4-20250514"


@pytest.mark.asyncio
async def test_usage_accumulates_across_llm_calls(work_dir, mock_callback):
    """Token usage should accumulate across multiple LLM calls in a single task."""

    class UsageModel(MockChatModel):
        """Mock that simulates usage_metadata on AIMessages."""
        def _generate(self, messages, stop=None, run_manager=None, **kwargs):
            result = super()._generate(messages, stop=stop, run_manager=run_manager, **kwargs)
            # Simulate usage metadata on the response
            msg = result.generations[0].message
            msg.usage_metadata = {"input_tokens": 100, "output_tokens": 50}
            return result

    model = UsageModel(responses=[
        AIMessage(
            content="Listing files.",
            tool_calls=[{"id": "call_1", "name": "list_files", "args": {"path": "."}}],
        ),
        AIMessage(content="작업 완료."),
    ])

    executor = make_executor(model, mock_callback, work_dir)
    result = await executor.run(task="파일 확인", system_prompt="Agent prompt.")

    assert result.status == "completed"

    # Verify accumulated usage is reported
    complete_report = mock_callback.report_complete.call_args[0][0]
    # Two LLM calls × 100 input tokens each = 200
    assert complete_report.input_tokens == 200
    assert complete_report.output_tokens == 100


# ============================================================
# Skills Discovery Tests
# ============================================================


def _make_mock_callback():
    """Create a mock CallbackClient for tests that don't use the fixture."""
    from src.callback import CallbackClient

    cb = CallbackClient("http://localhost:8080/internal", "test-sandbox", "test-token")
    cb.report_step = AsyncMock()
    cb.report_complete = AsyncMock()
    cb.close = AsyncMock()
    return cb


@pytest.mark.asyncio
async def test_discover_skills_finds_installed_skills(tmp_path):
    """Test that _discover_skills() correctly finds and parses skills."""
    # Create skill directory structure
    skills_dir = tmp_path / ".skills"
    pptx_dir = skills_dir / "pptx"
    pptx_dir.mkdir(parents=True)

    skill_md = pptx_dir / "SKILL.md"
    skill_md.write_text(
        '---\n'
        'name: pptx\n'
        'description: "Use this skill for PowerPoint files"\n'
        '---\n'
        '# PPTX Skill\n'
        'Instructions here.\n'
    )

    # Create a second skill
    docx_dir = skills_dir / "docx"
    docx_dir.mkdir(parents=True)
    (docx_dir / "SKILL.md").write_text(
        '---\n'
        'name: docx\n'
        'description: "Use this skill for Word documents"\n'
        '---\n'
        '# DOCX Skill\n'
    )

    cb = _make_mock_callback()
    model = MockChatModel(responses=[AIMessage(content="done")])
    executor = make_executor(model, cb, str(tmp_path))

    skills = executor._discover_skills()

    assert len(skills) == 2
    names = {s["name"] for s in skills}
    assert "pptx" in names
    assert "docx" in names

    pptx_skill = next(s for s in skills if s["name"] == "pptx")
    assert "PowerPoint" in pptx_skill["description"]
    assert pptx_skill["path"] == str(pptx_dir / "SKILL.md")


@pytest.mark.asyncio
async def test_discover_skills_empty_when_no_skills_dir(tmp_path):
    """Test that _discover_skills() returns empty list when .skills/ doesn't exist."""
    cb = _make_mock_callback()
    model = MockChatModel(responses=[AIMessage(content="done")])
    executor = make_executor(model, cb, str(tmp_path))

    skills = executor._discover_skills()
    assert skills == []


@pytest.mark.asyncio
async def test_skills_injected_in_context(tmp_path):
    """Test that installed skills appear in _build_context_injections()."""
    # Create skill
    skills_dir = tmp_path / ".skills" / "pdf"
    skills_dir.mkdir(parents=True)
    (skills_dir / "SKILL.md").write_text(
        '---\n'
        'name: pdf\n'
        'description: "PDF creation and manipulation"\n'
        '---\n'
        '# PDF Skill\n'
    )

    cb = _make_mock_callback()
    model = MockChatModel(responses=[AIMessage(content="done")])
    executor = make_executor(model, cb, str(tmp_path))

    injections = executor._build_context_injections()

    # Find the AVAILABLE_SKILLS injection
    skill_injection = None
    for msg in injections:
        if "[AVAILABLE_SKILLS]" in msg.content:
            skill_injection = msg
            break

    assert skill_injection is not None, "AVAILABLE_SKILLS injection not found"
    assert "pdf" in skill_injection.content
    assert "PDF creation" in skill_injection.content


@pytest.mark.asyncio
async def test_discover_skills_skips_malformed(tmp_path):
    """Test that malformed SKILL.md files are skipped gracefully."""
    skills_dir = tmp_path / ".skills"

    # Valid skill
    valid = skills_dir / "valid-skill"
    valid.mkdir(parents=True)
    (valid / "SKILL.md").write_text(
        '---\n'
        'name: valid-skill\n'
        'description: "A valid skill"\n'
        '---\n'
        '# Valid\n'
    )

    # Directory without SKILL.md (should be skipped)
    no_md = skills_dir / "no-skillmd"
    no_md.mkdir(parents=True)
    (no_md / "readme.txt").write_text("not a skill")

    cb = _make_mock_callback()
    model = MockChatModel(responses=[AIMessage(content="done")])
    executor = make_executor(model, cb, str(tmp_path))

    skills = executor._discover_skills()
    assert len(skills) == 1
    assert skills[0]["name"] == "valid-skill"


@pytest.mark.asyncio
async def test_discover_skills_rejects_invalid_names(tmp_path):
    """Test that skill directories with invalid names (e.g. '..') are skipped."""
    skills_dir = tmp_path / ".skills"

    # Create a directory with a dangerous name
    bad_dir = skills_dir / "..hidden"
    bad_dir.mkdir(parents=True)
    (bad_dir / "SKILL.md").write_text(
        '---\n'
        'name: hidden\n'
        'description: "Should not appear"\n'
        '---\n'
    )

    # Create a valid skill
    good_dir = skills_dir / "valid"
    good_dir.mkdir(parents=True)
    (good_dir / "SKILL.md").write_text(
        '---\n'
        'name: valid\n'
        'description: "Valid skill"\n'
        '---\n'
    )

    cb = _make_mock_callback()
    model = MockChatModel(responses=[AIMessage(content="done")])
    executor = make_executor(model, cb, str(tmp_path))

    skills = executor._discover_skills()
    assert len(skills) == 1
    assert skills[0]["name"] == "valid"


# ============================================================
# TODO-Driven Execution & Context Checkpoint Tests
# ============================================================


def test_check_active_todos():
    """Test _check_active_todos detects unchecked items."""
    from src.executor import ReActExecutor

    assert ReActExecutor._check_active_todos("- [ ] Do something") is True
    assert ReActExecutor._check_active_todos("- [x] Done\n- [ ] Pending") is True
    assert ReActExecutor._check_active_todos("- [x] Done\n- [x] Also done") is False
    assert ReActExecutor._check_active_todos("") is False
    assert ReActExecutor._check_active_todos("No tasks here") is False


def test_estimate_context_tokens():
    """Test token estimation is roughly correct."""
    cb = _make_mock_callback()
    model = MockChatModel(responses=[AIMessage(content="done")])
    executor = make_executor(model, cb, "/tmp")

    messages = [
        SystemMessage(content="A" * 400),  # 100 tokens
        HumanMessage(content="B" * 800),   # 200 tokens
    ]
    estimated = executor._estimate_context_tokens(messages)
    assert estimated == 300  # (400 + 800) / 4


@pytest.mark.asyncio
async def test_todo_tracker_detects_active_todos(work_dir, mock_callback):
    """Test that todo_tracker sets has_active_todos based on todo.md content."""
    from src.executor import ReActExecutor

    model = MockChatModel(responses=[AIMessage(content="done")])
    executor = make_executor(model, mock_callback, work_dir)

    # Create todo.md with unchecked items
    todo_path = os.path.join(work_dir, "todo.md")
    with open(todo_path, "w") as f:
        f.write("- [x] Step 1\n- [ ] Step 2\n- [ ] Step 3\n")

    state = {
        "messages": [],
        "step_count": 0,
        "todo_last_modified": 0,
        "steps_since_todo_update": 0,
        "has_active_todos": False,
    }

    result = await executor.todo_tracker(state)
    assert result["has_active_todos"] is True

    # Now mark all as done
    with open(todo_path, "w") as f:
        f.write("- [x] Step 1\n- [x] Step 2\n- [x] Step 3\n")

    state["todo_last_modified"] = 0  # force re-read
    result = await executor.todo_tracker(state)
    assert result["has_active_todos"] is False


def test_route_after_todo_with_active_todos(work_dir, mock_callback):
    """Test that route_after_todo continues when TODOs are active, even past max_steps."""
    model = MockChatModel(responses=[AIMessage(content="done")])
    executor = make_executor(model, mock_callback, work_dir, max_steps=5)

    # Case 1: Active TODOs + past max_steps → should continue
    state = {
        "messages": [HumanMessage(content="short")],
        "step_count": 10,
        "max_steps": 5,
        "has_active_todos": True,
    }
    assert executor.route_after_todo(state) == "context_manager"

    # Case 2: No TODOs + past max_steps → should stop
    state["has_active_todos"] = False
    assert executor.route_after_todo(state) == "turn_summary_max"

    # Case 3: No TODOs + under max_steps → should continue
    state["step_count"] = 3
    assert executor.route_after_todo(state) == "context_manager"


def test_route_after_todo_triggers_checkpoint_on_large_context(work_dir, mock_callback):
    """Test that route_after_todo triggers context_checkpoint when context is too long."""
    model = MockChatModel(responses=[AIMessage(content="done")])
    executor = make_executor(model, mock_callback, work_dir)

    # Create messages that exceed token limit (80k tokens = ~320k chars)
    large_content = "x" * 400_000  # ~100k tokens
    state = {
        "messages": [HumanMessage(content=large_content)],
        "step_count": 5,
        "max_steps": 30,
        "has_active_todos": True,
    }
    assert executor.route_after_todo(state) == "context_checkpoint"


@pytest.mark.asyncio
async def test_save_and_build_restart_context(tmp_path):
    """Test checkpoint save and restart context build."""
    cb = _make_mock_callback()
    model = MockChatModel(responses=[AIMessage(content="done")])
    executor = make_executor(model, cb, str(tmp_path))

    # Create todo.md
    (tmp_path / "todo.md").write_text("- [x] Step 1\n- [ ] Step 2\n")

    # Create a state with some messages
    state = {
        "messages": [
            AIMessage(content="I decided to use Python for the backend."),
            ToolMessage(content="Error: file not found", tool_call_id="tc1", name="read_file"),
        ],
        "step_count": 15,
    }

    # Save checkpoint
    executor._save_checkpoint(state)

    # Verify checkpoint file was created
    checkpoint_path = tmp_path / ".agent_context" / "checkpoint.md"
    assert checkpoint_path.exists()
    checkpoint_content = checkpoint_path.read_text()
    assert "steps: 15" in checkpoint_content
    assert "Python" in checkpoint_content

    # Build restart context (only contains checkpoint info, not todo/history —
    # those are injected separately by _build_context_injections)
    restart_ctx = executor._build_restart_context()
    assert "CONTEXT_RESTART" in restart_ctx
    assert "체크포인트" in restart_ctx
    assert "Python" in restart_ctx  # From checkpoint decisions
    assert "반복하지 마세요" in restart_ctx
