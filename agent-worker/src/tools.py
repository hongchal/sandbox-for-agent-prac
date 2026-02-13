"""
Local tools for the agent worker. Executes commands inside the sandbox pod.

Ported from: backend/internal/worker/tools.go

Each tool is a LangChain BaseTool subclass with Pydantic input schema.
All tools resolve relative paths against work_dir.
"""

import base64
import logging
import os
import stat
import subprocess
from datetime import datetime
from typing import Optional, Type

from langchain_core.tools import BaseTool
from pydantic import BaseModel, Field

logger = logging.getLogger("agent-worker.tools")

# Default timeout for commands (seconds)
COMMAND_TIMEOUT = 60


# ---------------------------------------------------------------------------
# Pydantic input schemas
# ---------------------------------------------------------------------------

class ShellInput(BaseModel):
    command: str = Field(description="Shell command to execute")


class ReadFileInput(BaseModel):
    path: str = Field(description="File path to read")
    offset: Optional[int] = Field(
        default=None,
        description="Start line (1-based). Use with limit for range reading.",
    )
    limit: Optional[int] = Field(
        default=None,
        description="Max number of lines to read from offset.",
    )


class WriteFileInput(BaseModel):
    path: str = Field(description="File path to write")
    content: str = Field(description="File content (text or base64 for binary)")


class ListFilesInput(BaseModel):
    path: str = Field(default=".", description="Directory path to list")


class SearchInput(BaseModel):
    pattern: str = Field(description="Search pattern (grep regex)")
    path: str = Field(default="", description="Directory to search in")


class GitInput(BaseModel):
    command: str = Field(description="Git sub-command (e.g. 'status', 'add .', 'commit -m msg')")


class WebBrowseInput(BaseModel):
    url: str = Field(description="URL to fetch")


class PythonExecInput(BaseModel):
    code: str = Field(description="Python code to execute")


class SearchReplaceInput(BaseModel):
    path: str = Field(description="File path to modify")
    old_text: str = Field(description="Exact text to find (must be unique in the file)")
    new_text: str = Field(description="Replacement text")


class InsertAfterInput(BaseModel):
    path: str = Field(description="File path to modify")
    anchor_text: str = Field(description="Text to find (insertion point — new text goes AFTER this)")
    new_text: str = Field(description="Text to insert after the anchor")


# ---------------------------------------------------------------------------
# Helper functions
# ---------------------------------------------------------------------------

def resolve_path(work_dir: str, p: str) -> str:
    """Resolve a path relative to work_dir if not absolute.

    Security: The resolved path must stay within work_dir to prevent
    path traversal (e.g. ../../../etc/passwd). Absolute paths are
    also validated to be under work_dir.
    """
    if os.path.isabs(p):
        resolved = os.path.realpath(p)
    else:
        resolved = os.path.realpath(os.path.join(work_dir, p))

    real_work_dir = os.path.realpath(work_dir)
    if not resolved.startswith(real_work_dir + os.sep) and resolved != real_work_dir:
        raise ValueError(f"Path escapes work directory: {p}")
    return resolved


def run_command(work_dir: str, *args: str, timeout: int = COMMAND_TIMEOUT) -> str:
    """Run a command synchronously with timeout. Returns combined stdout+stderr."""
    try:
        result = subprocess.run(
            args,
            cwd=work_dir,
            capture_output=True,
            text=True,
            timeout=timeout,
        )
        output = result.stdout + result.stderr
        if result.returncode != 0 and not output.strip():
            return f"Error: command exited with code {result.returncode}"
        return output
    except subprocess.TimeoutExpired:
        return f"Error: command timed out after {timeout}s"
    except Exception as e:
        return f"Error: {e}"


def is_printable(s: str) -> bool:
    """Check if a string contains only printable characters."""
    return all(c >= ' ' or c in '\n\r\t' for c in s)


# ---------------------------------------------------------------------------
# Tool implementations
# ---------------------------------------------------------------------------

class ShellTool(BaseTool):
    name: str = "shell"
    description: str = "Execute a shell command. Input: {\"command\": \"<shell command>\"}"
    args_schema: Type[BaseModel] = ShellInput
    work_dir: str = "/workspace"

    def _run(self, command: str) -> str:
        return run_command(self.work_dir, "sh", "-c", command)


# Max characters returned by read_file before head+tail truncation
READ_FILE_CHAR_LIMIT = 10_000
READ_FILE_HEAD_LINES = 80
READ_FILE_TAIL_LINES = 40


class ReadFileTool(BaseTool):
    name: str = "read_file"
    description: str = (
        "Read file contents. Input: {\"path\": \"<file path>\"}. "
        "For large files, use offset/limit for range reading: "
        "{\"path\": \"file\", \"offset\": 10, \"limit\": 50} reads lines 10-59."
    )
    args_schema: Type[BaseModel] = ReadFileInput
    work_dir: str = "/workspace"

    def _run(
        self,
        path: str,
        offset: Optional[int] = None,
        limit: Optional[int] = None,
    ) -> str:
        try:
            resolved = resolve_path(self.work_dir, path)
        except ValueError as e:
            return f"Error: {e}"
        try:
            with open(resolved, "r", encoding="utf-8", errors="replace") as f:
                lines = f.readlines()
        except Exception as e:
            return f"Error: failed to read file: {e}"

        total_lines = len(lines)

        # Range reading mode: offset + limit
        if offset is not None:
            start = max(0, offset - 1)  # Convert 1-based to 0-based
            end = start + (limit or total_lines)
            selected = lines[start:end]
            header = f"[Lines {start + 1}-{min(end, total_lines)} of {total_lines} total]\n"
            return header + "".join(selected)

        # Full read: apply smart truncation for large files
        content = "".join(lines)
        if len(content) <= READ_FILE_CHAR_LIMIT:
            return content

        # Head + Tail pattern for large files
        head = "".join(lines[:READ_FILE_HEAD_LINES])
        tail = "".join(lines[-READ_FILE_TAIL_LINES:])
        omitted_lines = total_lines - READ_FILE_HEAD_LINES - READ_FILE_TAIL_LINES
        omitted_chars = len(content) - len(head) - len(tail)

        return (
            f"[File: {total_lines} lines, {len(content)} chars — showing head+tail]\n"
            + head
            + f"\n\n[... {omitted_lines} lines, {omitted_chars} chars omitted. "
            f"Use read_file with offset/limit to view specific ranges. ...]\n\n"
            + tail
        )


class WriteFileTool(BaseTool):
    name: str = "write_file"
    description: str = (
        "Write content to a file. BOTH 'path' and 'content' are REQUIRED in a SINGLE call. "
        "Example: {\"path\": \"/workspace/app.py\", \"content\": \"print('hello')\"}"
    )
    args_schema: Type[BaseModel] = WriteFileInput
    work_dir: str = "/workspace"

    def _run(self, path: str, content: str) -> str:
        try:
            resolved = resolve_path(self.work_dir, path)
        except ValueError as e:
            return f"Error: {e}"
        try:
            # Ensure parent directory exists
            os.makedirs(os.path.dirname(resolved) or ".", exist_ok=True)

            # Handle base64-encoded content (for binary files)
            if not is_printable(content):
                try:
                    decoded = base64.b64decode(content)
                    with open(resolved, "wb") as f:
                        f.write(decoded)
                    return f"File written: {path} ({len(decoded)} bytes, binary)"
                except Exception:
                    pass  # Fall through to text write

            with open(resolved, "w", encoding="utf-8") as f:
                f.write(content)
            return f"File written: {path} ({len(content)} bytes)"
        except Exception as e:
            return f"Error: failed to write file: {e}"


class ListFilesTool(BaseTool):
    name: str = "list_files"
    description: str = "List files in a directory. Input: {\"path\": \"<directory path>\"}"
    args_schema: Type[BaseModel] = ListFilesInput
    work_dir: str = "/workspace"

    def _run(self, path: str = ".") -> str:
        try:
            resolved = resolve_path(self.work_dir, path)
        except ValueError as e:
            return f"Error: {e}"
        try:
            entries = []
            for entry in sorted(os.scandir(resolved), key=lambda e: e.name):
                try:
                    st = entry.stat()
                    mode = stat.filemode(st.st_mode)
                    size = st.st_size
                    mtime = datetime.fromtimestamp(st.st_mtime).strftime("%b %d %H:%M")
                    entries.append(f"{mode} {size:>8} {mtime} {entry.name}")
                except OSError:
                    entries.append(entry.name)
            return "\n".join(entries) if entries else "(empty directory)"
        except Exception as e:
            return f"Error: failed to list directory: {e}"


class SearchTool(BaseTool):
    name: str = "search"
    description: str = "Search for text patterns in files using grep. Input: {\"pattern\": \"<regex>\", \"path\": \"<optional dir>\"}"
    args_schema: Type[BaseModel] = SearchInput
    work_dir: str = "/workspace"

    def _run(self, pattern: str, path: str = "") -> str:
        try:
            search_path = resolve_path(self.work_dir, path) if path else self.work_dir
        except ValueError as e:
            return f"Error: {e}"
        return run_command(self.work_dir, "grep", "-rn", pattern, search_path)


class GitTool(BaseTool):
    name: str = "git"
    description: str = "Execute git commands. Input: {\"command\": \"<git sub-command>\"}"
    args_schema: Type[BaseModel] = GitInput
    work_dir: str = "/workspace"

    def _run(self, command: str) -> str:
        return run_command(self.work_dir, "sh", "-c", f"git {command}")


class WebBrowseTool(BaseTool):
    name: str = "web_browse"
    description: str = "Fetch content from a URL using curl. Input: {\"url\": \"<url>\"}"
    args_schema: Type[BaseModel] = WebBrowseInput
    work_dir: str = "/workspace"

    def _run(self, url: str) -> str:
        return run_command(self.work_dir, "curl", "-sL", "--max-time", "30", url, timeout=35)


class PythonExecTool(BaseTool):
    name: str = "python_exec"
    description: str = "Execute Python code. Input: {\"code\": \"<python code>\"}"
    args_schema: Type[BaseModel] = PythonExecInput
    work_dir: str = "/workspace"

    def _run(self, code: str) -> str:
        return run_command(self.work_dir, "python3", "-c", code)


class SearchReplaceTool(BaseTool):
    name: str = "search_replace"
    description: str = (
        "Replace text in a file. Finds old_text and replaces with new_text. "
        "MUCH more efficient than write_file for small edits to existing files. "
        "old_text must be an exact, unique substring. "
        "Input: {\"path\": \"<file>\", \"old_text\": \"<find>\", \"new_text\": \"<replace>\"}"
    )
    args_schema: Type[BaseModel] = SearchReplaceInput
    work_dir: str = "/workspace"

    def _run(self, path: str, old_text: str, new_text: str) -> str:
        try:
            resolved = resolve_path(self.work_dir, path)
        except ValueError as e:
            return f"Error: {e}"

        if not old_text:
            return "Error: old_text must not be empty."

        try:
            with open(resolved, "r", encoding="utf-8") as f:
                content = f.read()
        except FileNotFoundError:
            return f"Error: file not found: {path}"
        except Exception as e:
            return f"Error: failed to read file: {e}"

        count = content.count(old_text)
        if count == 0:
            # Show a snippet of the file to help the agent find the right text
            return (
                f"Error: old_text not found in {path}. "
                f"Make sure old_text is an exact substring (including whitespace/indentation). "
                f"File has {len(content)} chars, {content.count(chr(10))} lines."
            )
        if count > 1:
            return (
                f"Error: old_text found {count} times in {path}. "
                f"Provide a longer, unique substring to avoid ambiguity."
            )

        new_content = content.replace(old_text, new_text, 1)
        try:
            with open(resolved, "w", encoding="utf-8") as f:
                f.write(new_content)
        except Exception as e:
            return f"Error: failed to write file: {e}"

        return f"Replaced in {path}: {len(old_text)} chars → {len(new_text)} chars"


class InsertAfterTool(BaseTool):
    name: str = "insert_after"
    description: str = (
        "Insert text after a specific anchor in a file. "
        "Finds anchor_text and inserts new_text immediately after it. "
        "Use this to add new code/content without replacing existing content. "
        "Input: {\"path\": \"<file>\", \"anchor_text\": \"<find>\", \"new_text\": \"<insert>\"}"
    )
    args_schema: Type[BaseModel] = InsertAfterInput
    work_dir: str = "/workspace"

    def _run(self, path: str, anchor_text: str, new_text: str) -> str:
        try:
            resolved = resolve_path(self.work_dir, path)
        except ValueError as e:
            return f"Error: {e}"

        if not anchor_text:
            return "Error: anchor_text must not be empty."

        try:
            with open(resolved, "r", encoding="utf-8") as f:
                content = f.read()
        except FileNotFoundError:
            return f"Error: file not found: {path}"
        except Exception as e:
            return f"Error: failed to read file: {e}"

        count = content.count(anchor_text)
        if count == 0:
            return (
                f"Error: anchor_text not found in {path}. "
                f"Make sure it is an exact substring."
            )
        if count > 1:
            return (
                f"Error: anchor_text found {count} times in {path}. "
                f"Provide a longer, unique substring."
            )

        idx = content.index(anchor_text)
        insert_pos = idx + len(anchor_text)
        new_content = content[:insert_pos] + new_text + content[insert_pos:]

        try:
            with open(resolved, "w", encoding="utf-8") as f:
                f.write(new_content)
        except Exception as e:
            return f"Error: failed to write file: {e}"

        return f"Inserted {len(new_text)} chars after anchor in {path}"


# ---------------------------------------------------------------------------
# Tool registry
# ---------------------------------------------------------------------------

TOOL_CLASSES = {
    "shell": ShellTool,
    "read_file": ReadFileTool,
    "write_file": WriteFileTool,
    "search_replace": SearchReplaceTool,
    "insert_after": InsertAfterTool,
    "list_files": ListFilesTool,
    "search": SearchTool,
    "git": GitTool,
    "web_browse": WebBrowseTool,
    "python_exec": PythonExecTool,
}

DEFAULT_TOOL_NAMES = [
    "shell", "read_file", "write_file", "search_replace", "insert_after",
    "list_files", "search", "git", "python_exec",
]


def create_tools(work_dir: str, tool_names: Optional[list[str]] = None) -> list[BaseTool]:
    """Create tool instances for the specified tool names."""
    if tool_names is None:
        tool_names = DEFAULT_TOOL_NAMES

    tools = []
    for name in tool_names:
        cls = TOOL_CLASSES.get(name)
        if cls:
            tools.append(cls(work_dir=work_dir))
        else:
            logger.warning("Unknown tool: %s", name)
    return tools
