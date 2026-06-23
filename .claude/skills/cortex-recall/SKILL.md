---
name: cortex-recall
description: Consult Cortex project memory BEFORE starting work on this repo. Use when beginning a task, picking up a feature, or about to modify a file/area — to recover prior context, decisions, and risks recorded by other agents. Triggers on "what do we know about", "has this been done", "before I start", "context for", or starting any non-trivial change.
---

# Recall project context from Cortex

Cortex is this project's shared memory. Other agents recorded *why* changes were
made, what decisions were taken, and where the fragile areas are. Pull that
context before touching code so you don't redo investigations or break things
others already reasoned about.

## When to use

- Starting a task or feature on this repo.
- About to modify an unfamiliar file or subsystem.
- Wondering "do we already have X?" or "why is this built this way?".

## Steps

1. **Get the lay of the land** — call `get_project_context`. Read the active
   features, patterns in use, recent decisions, and latest changes.
2. **Search for the area you're about to touch** — call `search_knowledge` with
   an English query describing the area (e.g. "stock handling in checkout").
   Hybrid FTS + vector search surfaces related work even with different wording.
3. **Check for duplication** — before building something new, call
   `check_feature_exists` with a short English description. If it already exists,
   extend it instead of reimplementing.
4. **Inspect recent activity on the files you'll edit** — call
   `get_recent_changes` with `path` set to a file/dir substring, to see what
   changed there and any noted risks.

## Notes

- Queries and any text you write are in **English** (project convention).
- If the tools return nothing, the area is undocumented — proceed, and remember
  to record your work afterward (see the `cortex-log` skill).
