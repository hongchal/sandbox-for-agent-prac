## Tool Usage Guide

### shell
Execute shell commands. Use for: installing packages, running scripts, compiling, testing.
- Prefer non-interactive flags (e.g., `npm init -y`, `apt-get install -y`)
- For long-running servers, run in background: `nohup python3 -m http.server 8000 &`

### write_file
Write content to a file. Creates parent directories automatically.
- Use for creating source code, config files, HTML, CSS, etc.

### read_file
Read file contents. Use to verify written files or inspect existing code.

### list_files
List directory contents. Use to understand project structure.

### search
Search for text patterns in files using grep. Use to find code references.

### git
Execute git commands. Use for version control operations.

### python_exec
Execute Python code directly. Use for quick calculations, data processing, or scripting.
