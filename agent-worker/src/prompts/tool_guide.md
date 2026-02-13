## Tool Usage Guide

### Sandbox Environment (MUST READ FIRST)
You are running inside an isolated sandbox container.

**Check what's available first** before deciding your approach:
- Run `docker info 2>&1 | head -5` — if Docker works, use it freely.
- Run `pg_isready 2>/dev/null` — check if PostgreSQL sidecar is running.
- Run `systemctl --version 2>/dev/null` — check if systemd is available.

**If Docker is NOT available** (common in local/dev environments):
- **systemctl / systemd** — likely not available. Use direct process execution instead.
- **Privileged ports (< 1024)** — Use ports 3000, 8000, 8080 etc.
- Database → Install directly (`sudo apt-get install -y postgresql`) and run as process, or use **SQLite**
- Background process → `nohup ... &` or `&`
- Packages → `pip3 install --user`, `npm install`, `sudo apt-get install -y`

### Editing Strategy (IMPORTANT)

When modifying existing files, prefer targeted edits over full rewrites:

1. **search_replace** — Best for modifying specific parts of a file. Finds exact text and replaces it.
2. **insert_after** — Best for adding new code/content after a specific location.
3. **write_file** — Use ONLY for creating new files or when the entire content needs to change.

This strategy:
- Uses fewer tokens (faster execution)
- Reduces errors from accidentally changing unrelated code
- Is how professional coding tools (Cursor, etc.) work

### shell
Execute shell commands. Use for: installing packages, running scripts, compiling, testing.
- Prefer non-interactive flags (e.g., `npm init -y`, `apt-get install -y`)
- For long-running servers, run in background: `nohup python3 -m http.server 8000 &`

### read_file
Read file contents. Use to verify written files or inspect existing code.
- For large files, use `offset` and `limit` to read specific line ranges.
- Example: `{"path": "main.py", "offset": 50, "limit": 20}` reads lines 50-69.

### search_replace
Replace specific text in a file. MUCH more efficient than rewriting the whole file.
- `old_text` must be an exact, unique substring (include surrounding context if needed).
- Example: `{"path": "app.py", "old_text": "def hello():\n    return 'hi'", "new_text": "def hello():\n    return 'hello world'"}`

### insert_after
Insert new content after a specific anchor point in a file.
- Great for adding imports, new functions, new routes, etc.
- Example: `{"path": "app.py", "anchor_text": "from flask import Flask\n", "new_text": "from flask_cors import CORS\n"}`

### write_file
Write content to a file. Creates parent directories automatically.
- **CRITICAL**: Both `path` and `content` must be provided in a SINGLE tool call. Never call write_file with only `path`.
- Use for creating NEW files or when the entire content needs to change.
- For small edits to existing files, prefer search_replace or insert_after.
- Example: `{"path": "/workspace/app.py", "content": "import os\nprint('hello')"}`

### Writing Large Files (CRITICAL — read this!)
Never write a large file in a single tool call. **Always build incrementally:**
1. **write_file** — Create a small skeleton/template (imports, setup, markers, save logic)
2. **insert_after** — Add content block by block (one function, one slide, one section at a time)
3. **Repeat** — Keep adding small pieces until the file is complete

Example for a 100-line script:
- Step 1: write_file with 10-line skeleton (imports + markers + save)
- Step 2: insert_after to add first section (~15 lines)
- Step 3: insert_after to add second section (~15 lines)
- ... repeat until done

This approach is **reliable** and avoids tool call failures from large content.

### list_files
List directory contents. Use to understand project structure.

### search
Search for text patterns in files using grep. Use to find code references.

### git
Execute git commands. Use for version control operations.

### python_exec
Execute Python code directly. Use for quick calculations, data processing, or scripting.

## Skills

Skills are specialized capability packages installed in `/workspace/.skills/`. Each skill contains a `SKILL.md` file with detailed instructions, helper scripts, and references.

### How to use skills
1. At the start of each task, check the `[AVAILABLE_SKILLS]` context for installed skills.
2. If the user's request matches a skill's description, **read the full SKILL.md** using `read_file`.
3. Follow the instructions in SKILL.md step by step.
4. If the skill has a Dependencies section, install any missing packages using `shell` before proceeding.
5. Use helper scripts from the skill's `scripts/` directory as instructed.

### Important
- Always read the SKILL.md **before** attempting the task — it contains tested workflows and best practices.
- Skills may reference helper scripts (e.g., `python3 /workspace/.skills/pptx/scripts/thumbnail.py`). Use these instead of reinventing them.
- If no matching skill is available, proceed with your general knowledge and available tools.
