# How kamar works

- **One Go program.** `kamar serve` runs the factory and the API on one SQLite database, and `kamar mcp` serves the
  same to Claude Code. The same binary is the client on your machines.
- **The factory is code, not a model.** Each task moves through fixed steps, below. Code decides what runs, in what
  order and within which limits: agents at once, time per step, and how many rounds before a person takes over.
- **Agents are Claude Code.** Each step is `claude -p` in the task's worktree, with stream-json output and a session
  id. The planner only reads; the agent that implements and the reviewer, this one in a copy of the worktree,
  [work as a session of Claude Code does](configuration.md#what-a-tasks-agents-work-with). Lint, types and tests run
  outside them. The agent commits locally, and kamar pushes the branch and opens the pull request.
- **What agents can reach.** They run as your user: [Security](security.md) says what that means, and
  [the agents' boundary](agent-boundary.md) goes agent by agent.
- **You talk to it from Claude Code.** kamar has no chat of its own: any Claude Code session with kamar's plugin reads
  the tasks, the pull requests, what reached production and the brain, and hands ready work to the factory, which you
  confirm before it runs.
- **An inbox and a board of its own.** What needs you is in the inbox. Tasks show on a board with their state and what their agents do, next to the open issues of
  GitHub and Linear. A Linear issue hears of its task: its state moves, and the plan goes to it as a comment.
- **Memory.** Notes that tasks and sessions leave, checked against the code they cite: [the brain](brain.md).

Everything goes through an API, so the desktop app is one more client.

## The steps of a task

1. **Plan**, when the task comes from an issue: a planner that only reads turns the issue and its comments into a task
   for an agent, or asks you what the issue leaves open.
2. **Implement.** An agent works in a git worktree of its own, on a branch of its own.
3. **Checks.** The repository's commands, such as its lint and its tests, run outside the agent. If one fails, what it
   printed goes back to the agent.
4. **Try it end to end**, when the repository says how, in `verify`: the agent starts the application, uses what it
   changed and keeps what shows it. If that has it change something, the checks run again.
5. **Review.** Another agent reads the change against what the task asked. A second one reads the code again for each
   finding that blocks: one it shows to be wrong becomes minor and costs no round. The others go back to the agent.
   Before it approves, it settles what the agent says it did not try or left open: it checks it, sends it back, accepts
   it, or sets it aside for once it is [deployed](usage.md#releases) when only production can show it.
6. **Publish.** kamar pushes the branch and opens a draft pull request.
7. **Follow.** kamar follows the pull request until it is merged: its agent goes on when the CI fails, twice at most,
   and when the base moves under it, one pull request of each base at a time, until two tries in a row do not settle it.
   It merges it when you ask, or on its own where you turned that on.

A task has two rounds of steps 2 to 5, or as many as `rounds` says, before it waits for a person. It waits sooner when
a round changes nothing of what failed, or when the reviewer finds again a problem a round was meant to fix. When a
task ends, its agent [says what it learned](brain.md#what-a-task-learns), unless `learn` is off.

A task that asks for an answer, with `--report`, has no checks, trial or pull request: the reviewer judges the report.
