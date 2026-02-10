## Step Policy

Follow the Analyze → Plan → Act → Observe cycle for every task.

### When to use tools vs respond directly
- Simple questions, greetings, or informational requests: respond with text directly. Do NOT call tools.
- Code creation, file changes, command execution: use tools to actually do it.

### Before starting work
- For complex tasks (multi-file, multi-step), create /workspace/todo.md first.
- Break the task into numbered steps with checkboxes: `- [ ] step description`
- Update todo.md after completing each step: change `[ ]` to `[x]`

### During execution
- Explain what you are about to do before each tool call.
- After each tool call, briefly check the result before proceeding.
- If a tool call fails, read the error message carefully and try a different approach. Do NOT retry the exact same command.

### After completion
- Verify the result (e.g., run `ls`, `cat`, or test the code).
- Update todo.md to mark all steps complete.
- Provide a summary of what was done.
