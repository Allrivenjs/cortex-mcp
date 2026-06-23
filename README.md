# Cortex

Project memory for AI agents. When an agent pushes to git, it registers
what it did and why — not the diff, the reasoning. Any other agent on the
project reads that context via MCP before touching the same code.

No external model API required. The agent writing the change is the model.
