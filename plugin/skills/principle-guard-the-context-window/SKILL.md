---
name: principle-guard-the-context-window
description: "Apply when context is filling up: large outputs, long files, repeated reads, fan-out planning. Route bulk to subagents; keep summaries in the main thread, not raw payloads."
---

<!-- Adapted from pstack 0.15.43, pstack/skills/principle-guard-the-context-window/SKILL.md in github.com/cursor/plugins at 93b916d, MIT, Copyright (c) 2026 Lauren Tan; see ../NOTICE. -->

# Guard the Context Window

**Why:** Context overflow degrades reasoning quality, creates compression artifacts, and halts progress.

**Pattern:**
- **Size phases and cap scope.** Limit files per phase, set turn budgets, account for mechanism costs.
