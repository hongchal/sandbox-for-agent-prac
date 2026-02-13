"""
Prompt module loader and assembler.

Ported from: backend/internal/worker/prompts.go

Loads .md files from the prompts/ directory and assembles them into
a single system prompt string. Follows Manus-style modular prompt structure:

  1. system.md       - Agent identity (common)
  2. agent prompt    - Agent-specific role (unique per agent)
  3. step_policy.md  - Behavior rules (common)
  4. tool_guide.md   - Tool usage guide (common)
  5. output_format.md - Output format rules (common)
"""

import logging
from dataclasses import dataclass
from pathlib import Path

logger = logging.getLogger("agent-worker.prompts")

# Directory containing prompt .md files (relative to this module)
PROMPTS_DIR = Path(__file__).parent / "prompts"


@dataclass
class PromptModule:
    """A named section of the system prompt."""
    name: str
    content: str


def load_module(name: str, filename: str) -> PromptModule:
    """Read a single prompt file from the prompts/ directory."""
    path = PROMPTS_DIR / filename
    try:
        content = path.read_text(encoding="utf-8").strip()
        return PromptModule(name=name, content=content)
    except Exception as e:
        logger.warning("[Prompts] Failed to load %s: %s", filename, e)
        return PromptModule(name=name, content="")


def assemble_system_prompt(modules: list[PromptModule]) -> str:
    """Combine prompt modules into a single system prompt string."""
    parts = [m.content for m in modules if m.content]
    return "\n\n".join(parts)


def build_system_prompt(agent_prompt: str = "") -> str:
    """
    Build the complete system prompt by combining common modules with
    an agent-specific prompt.

    Assembly order:
      1. system.md       - Agent identity
      2. agent_prompt    - Agent-specific role (inserted between identity and policy)
      3. step_policy.md  - Step-by-step execution rules
      4. tool_guide.md   - Tool usage guide
      5. output_format.md - Output format rules
    """
    system = load_module("system", "system.md")
    step_policy = load_module("step_policy", "step_policy.md")
    tool_guide = load_module("tool_guide", "tool_guide.md")
    output_format = load_module("output_format", "output_format.md")

    modules = [system]
    if agent_prompt:
        modules.append(PromptModule(name="agent_role", content=agent_prompt))
    modules.extend([step_policy, tool_guide, output_format])

    return assemble_system_prompt(modules)
