---
name: cortex-log
description: Record what you did and why in Cortex AFTER committing a change to this repo, so future agents inherit the context. Use right after a git commit, when finishing a unit of work, when making an architecture decision, or when learning a non-obvious fact worth keeping. Triggers on "I just committed", "record this", "log this change", "we decided", "good to remember".
---

# Record work in Cortex

The diff says *what* changed; Cortex captures *why*, the trade-offs, and the
risks — context no future agent can recover from git alone. You are the model
that did the work, so you write it directly. No external model involved.

## When to use

- Immediately after `git commit` for a meaningful change.
- After choosing between approaches (record an ADR).
- When you discover a gotcha or convention worth keeping.

## Steps

1. **Register the change** — call `register_change` after committing. Write the
   semantic fields; the tool reads git for sha/branch/files/diff automatically:
   - `what`: one-line summary of the change.
   - `why`: the reason the diff can't show (the bug, the request, the trigger).
   - `decisions`: trade-offs taken and alternatives rejected.
   - `risks`: what could break, fragile areas, pending load/edge cases.
   - `features` / `patterns`: English tags for the areas and patterns touched.
   - `status`: `done` | `in_progress` | `needs_review`; `breaking` if it breaks
     an API/schema contract.
2. **Record a decision** (when applicable) — call `add_decision` for an
   ADR-style entry: `title`, `context`, `decision`, `consequences`.
3. **Update feature state** — call `upsert_feature` when a feature's status
   changed (e.g. `active` → `done`).
4. **Capture loose knowledge** — call `add_knowledge` for a gotcha or reference
   not tied to a single commit.

## Rules

- Write **all** fields in **English** (project convention; the search index is
  English). The tool schemas restate this.
- Register *after* committing but it's independent of `git push` — the knowledge
  is saved even if the push fails.
- Keep `what` terse and `why` rich — the `why` is what searches hit later.
