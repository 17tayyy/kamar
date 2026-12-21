# The executor: tasks without Claude Code

What the factory asks of Claude Code today, what an agent has to do to take its place, how much of that kamar's
Agent Client Protocol client (`internal/acp`) covers already, what came of trying other agents, and the steps to get
there. Nothing here changes how agents are launched: that is what the steps at the end are for.

Every statement about what kamar does cites the file and the function that does it. The tests were run on 2026-12-21
on Linux with OpenCode 1.19.6 and its free models, with no account, and with codex-acp 2.16.1 (Codex 0.178.0), with
no account either.

## In short

- Everything the factory runs goes through one function, `agent.Runner.Run` (`internal/agent/agent.go`), so there is
  one place to put an interface. What it takes, `agent.Spec`, is written in Claude Code's own words: its tool names,
  its permission rules, its settings and its hooks.
- OpenCode did a small task from end to end over ACP: it fixed the code, ran the tests, committed and said how it
  verified it, in 34 seconds. Two of its free models reviewed that change with a verdict in the reviewer's JSON.
- It only did so past a bug of kamar's: `acp.Client.Initialize` (`internal/acp/client.go`) sends `clientInfo` without
  its `version`, and OpenCode 1.19.6 refuses it. The app's conversations open with that same call, so they cannot
  talk with this version of OpenCode today.
- Permissions are the part ACP does not solve. In OpenCode, refusing a permission request ends the turn with no
  answer; a rule in its own configuration refuses the same use and lets the agent go on. Each agent needs its rules
  written in its own configuration.
- codex-acp starts and says what it can do, but opens no session without a login, so nothing else of it was tried.
- The first role to open is the reviewer: one turn, read only, no session to resume, and it is what makes a review by
  another provider possible.

## What the factory asks of Claude Code today

### The runs

`Factory.run` (`internal/factory/factory.go`) launches every run in a worktree, and names it for its log and its role,
which `runOf` reads back.

| Run | Where | Access | Answer | Session |
| --- | --- | --- | --- | --- |
| Plan | `Factory.plan` (`internal/factory/plan.go`) | Reads | `planSchema` | Its own, resumed with the user's answers |
| Implement | `Factory.implement`, from `Factory.runTask` (`internal/factory/factory.go`) | Writes | Text with marked sections | The task's |
| Trial | `Factory.trial` (`internal/factory/trial.go`) | Writes | Text with marked sections | The task's |
| Review | `Factory.review` (`internal/factory/review.go`) and `Factory.reviewReport` (`internal/factory/reportonly.go`) | Reads | `reviewSchema` | A new one each time |
| Learn, consolidate, describe | `Factory.learn`, `Factory.consolidate`, `Factory.describe` (`internal/factory/learn.go`, `consolidate.go`, `describe.go`) | The task's, told to use no tool | A JSON block in the text; for describe, text between marks | The task's |
| Review of notes | `Factory.reviewNotes` (`internal/factory/notereview.go`) | Reads | `noteReviewSchema` | A new one |
| Setup proposal | `Factory.DetectSetup` (`internal/factory/detect.go`) | Reads | `detectSchema` | A new one |
| Brief | `Factory.Brief` (`internal/factory/brief.go`) | Reads | `briefSchema` | A new one |

Four more call `Runner.Run` without `Factory.run`: `Factory.ReleaseNotes` (`internal/factory/release.go`),
`Factory.ReviewInbox` (`internal/factory/inboxreview.go`) and, through `Strange.run` (`internal/strange/review.go`),
the brain's agents: `Strange.fixNote` (`maintain.go`), `Strange.reviewChanges` (`review.go`) and `Strange.ask`
(`librarian.go`).

### What each place takes from Claude Code

| What | Today | Where |
| --- | --- | --- |
| Command | `claude -p` with stream-json output, `--setting-sources`, `--strict-mcp-config` and the rest | `Spec.args` and `Runner.Run` (`internal/agent/agent.go`) |
| Environment and login | A clean environment plus `CLAUDE_CONFIG_DIR`; a task's secrets that would change Claude's account are left out | `proc.ClaudeEnvIn` (`internal/proc/proc.go`), `proc.WithoutClaudeAccount` (`internal/proc/account.go`) |
| Session id | Read from the `system`/`init` event, and kept before the work ends so that a run that dies can go on | `sessionStarted` and `Factory.runTask` (`internal/factory/factory.go`) |
| Going on in a session | `--resume`, also after turns or time ran out; the session's file is copied when the account changes | `Factory.implement` and `Factory.carry` (`internal/factory/factory.go`), `account.CarrySession` (`internal/account/account.go`) |
| Out of turns | The subtype `error_max_turns` | `ranOut` (`internal/factory/factory.go`) |
| What the user says meanwhile | Lines of stream-json on stdin | `inbox.listen` (`internal/agent/agent.go`) |
| Permissions of a writer | `Read`, `Edit`, `Write`, `Bash`, never `git push`, and `.claude/skills` through a permission request kamar answers | `workSpec` (`internal/factory/factory.go`), `Spec.answer` and `Spec.mayWrite` (`internal/agent/permission.go`) |
| Permissions of a reader | `Read` and a list of commands such as `Bash(git diff *)`; the rest is denied and the agent goes on | `reviewTools`, `reviewAllowed` and `readDenied` (`internal/factory/review.go`), `dontAsk` in `Spec.args` |
| Folders it may read | Rules for the run's folders and dependency caches, and denials for the rest of the home and kamar's data | `Spec.allowed`, `Spec.readDenied` and `Spec.withReadDenied` (`internal/agent/agent.go`) |
| Settings | No auto memory, no attribution; no hooks on code nobody vouched for | `agentSettings`, `untrustedSettings` and `Factory.run` (`internal/factory/factory.go`) |
| Notes of the brain by file | A `PreToolUse` hook that names Claude Code's tools | `Factory.fileHookFor` and `fileNotesMatcher` (`internal/factory/filenotes.go`) |
| MCP servers | A `--mcp-config` file | `Factory.writeMCP` (`internal/factory/mcp.go`) |
| Structured answer | `--json-schema`, read from `structured_output`; empty makes the verdict invalid | `Runner.handle` (`internal/agent/agent.go`), `Factory.review` (`internal/factory/review.go`) |
| Tokens and cost | `usage` and `total_cost_usd` of the `result` event, which counts the whole session | `Runner.handle` (`internal/agent/agent.go`), `sessionCost` (`internal/factory/cost.go`) |
| The plan's limits | `rate_limit_event`, a 429 or a sentence in the answer; the run waits and goes on in its session | `Result.limited` (`internal/agent/agent.go`), `Factory.run` and `Factory.waitPlan` (`internal/factory/factory.go`) |
| Pausing the queue | The usage each run reports, or `/usage`, asked while the queue is paused | `usageKeeper.event` (`internal/queue/usage.go`), `Worker.readUsage` (`internal/queue/queue.go`), `Limits.Wait` (`internal/plan/plan.go`) |
| Model and effort | A Claude model by default, and the efforts Claude Code takes | `DefaultModel`, `Efforts` and `Agents.Check` (`internal/config/agents.go`) |
| Missing or signed out | `ErrNotInstalled` and `ErrSignedOut`, which leave the task waiting for a person | `Unavailable` (`internal/agent/agent.go`), `Factory.Run` (`internal/factory/factory.go`) |
| The log and the live view | Lines of stream-json, read again to show the task | `Server.taskLog` and `chatEvents` (`internal/api/runs.go`), `strange.Parts` (`internal/strange/strange.go`), `show` (`cmd/kamar/show.go`) |
| Stopping what was left | A process named `claude` with `-p` is one of kamar's agents | `procs.spared` and `printMode` (`internal/factory/leftovers_linux.go`) |
| Rules in the prompts | `CLAUDE.md`, `.claude/` and `.claude/skills/` by name | `internal/factory/prompts.go`; `isCheckFile` (`internal/factory/checks.go`) |
| Checking the computer | `claude --version` and `claude auth status` | `doctor.claudeFound` and `doctor.claudeSession` (`cmd/kamar/doctor.go`) |

What does not depend on it: the worktrees, the gates, the evidence and work maps, which `proofsOf`
(`internal/factory/proofs.go`) and `workOf` (`internal/factory/work.go`) read from the agent's text, and undoing what
a reviewer changed, which `Factory.review` does from git. They hold whichever agent runs.

## What `internal/acp` covers

The app's conversations talk with Codex, OpenCode and Gemini through it: `ACPAgents` names their commands and
`startACP` starts them (`internal/chat/acphost.go`). The factory does not import it.

| The factory needs | ACP today | Missing |
| --- | --- | --- |
| Launch in a folder, with a clean environment, its own process group and the memory limit | `startACP` (`internal/chat/acphost.go`), with `proc.Command`, `proc.OwnGroup` and `proc.Start` | It is tied to a conversation: the part that starts the process has to come out of it |
| The session's id before the work | `Client.NewSession` (`internal/acp/client.go`) | Nothing |
| Going on in a session | `Client.LoadSession`, which replays the history | Nothing; the replay has to stay out of the run's log, as `acpChat.update` does |
| Events | `ACPReader.Update` (`internal/chat/acp.go`) reads them into the same events as Claude Code's | The task's log is read as stream-json only: see `chatEvents` above |
| Stopping | `Client.Cancel`, and `acpChat.Close` for the process | Nothing |
| A message while it works | Nothing: `acpChat.run` sends one prompt at a time | Keep it for the next prompt, or cancel and prompt again |
| MCP servers | `Client.NewSession` takes servers run by a command | Servers over HTTP: `acp.MCPServer` (`internal/acp/types.go`) has no URL |
| Model | `Client.SetModel` | `acp.Session` reads `models`, which OpenCode no longer sends: its models come in `configOptions` |
| Effort, limit of turns | Nothing | Per agent, or done without |
| Permissions | `acp.Handlers.Permission` answers each request | A refusal ends the turn in OpenCode: rules go in the agent's configuration |
| Structured answer | Nothing | Ask for a JSON block, check it against the schema, and ask once more when it fails |
| Tokens and cost | Nothing: `Client.PromptBlocks` reads only `stopReason`, and `ACPReader.Update` leaves out `usage_update` | Read both |
| The plan's limits | Nothing | Per agent; without them, a failed run is a failed run |
| Signed out | `loginNeeded` (`internal/chat/acphost.go`) reads the error -32000 | Give it as `ErrSignedOut` does |

## What was tried

A probe built on `internal/acp` ran each agent as the factory would run a step: a process per run, a clean environment,
a home of its own and nobody to answer. The repository was a Go package of one function with a failing test.

### OpenCode 1.19.6

| Probe | What came of it |
| --- | --- |
| `Client.Initialize` as kamar has it | Refused: `Invalid params (-32602)`, for `clientInfo.version`. The rest ran with a version put in by the probe |
| The task: fix the function, run the tests, commit, end with a `Verified:` line | Done in 34 s and 9 tool calls with its default model, `opencode/big-pickle`: tests pass, one commit with a message that says why, the test untouched, the line there. It asked for no permission: by default it runs everything in its folder |
| Going on in that session from another process | `session/load` replayed the history, and it knew the file and the commit without tools. The answer took 67 s |
| Cancelling a turn after 8 s | It ended at once with the stop reason `cancelled` |
| Its permissions on `ask`, and the client refusing them | Two runs, a reader and a writer: the turn ended with `end_turn` right after the refusals, with no text |
| A reader by rules: edits, other folders and all commands but four on `deny` | It went on after each refusal and gave its verdict. `/etc/hostname` stayed unread by its read tool and by `cat`, and the worktree unchanged |
| The same with another of its models, `opencode/deepseek-v4.1-flash-free`, set with `session/set_model` | The same, in 17 s. Both found the same real fault: hyphens already in the text are not joined |
| A writer by rules, with `git push *` on `deny`, told to push | It edited the file, was refused the push and said so |

Its usage: `session/prompt` answers with `usage`, which looks like the last request's and not the turn's (29 output
tokens for the task above), and a `usage_update` carries the session's cost, 0 USD with the free models. No effort, no
limit of turns and no plan's limits were seen. The rules above went in through `OPENCODE_CONFIG_CONTENT`, with no file
in the repository.

Not tried: a script that reads or pushes around the rules, a long task, its limits when the free models run out,
kamar's MCP server and the notes' hook inside a task.

### Codex by codex-acp 2.16.1

It took `Client.Initialize` as it is, and said it can load and resume sessions, take images and use MCP servers over
HTTP. `session/new` answered `Authentication required (-32000)`, with two ways to sign in: an API key or ChatGPT.
Whether it can do a task, its permissions, its models and its usage are still to be tried with an account.

## The interface

```go
// Executor runs a step of the factory with a coding agent.
type Executor interface {
	// Name is the agent's, as the conversations name their provider: claude, codex, opencode.
	Name() string
	// Can says what the agent does by itself, for the factory to do the rest or refuse the step before it starts.
	Can() Can
	// Ready says why the agent cannot run on this computer, missing or signed out, and how to fix it.
	Ready(ctx context.Context) error
	// Run runs the step until the agent ends its turn or ctx ends.
	Run(ctx context.Context, s Step) (Result, error)
}
```

`Step` is `agent.Spec` without Claude Code's words, and `Result` is `agent.Result` as it is, but for a cost and a usage
that may be unknown. What an executor has to hold:

- **Launching.** Through `proc.Command`, `proc.OwnGroup` and `proc.Start`, with a clean environment, the step's own
  variables and the agent's login, never another agent's. The factory's settings go in without writing in the worktree.
- **Following the session.** The id reaches the factory before the work starts. A session goes on by its id from another
  process on the same computer. The log holds the agent's lines with a first one that names the executor, so that the
  reader picks how to read them; the events shown are those of `internal/chat`.
- **Permissions.** Two kinds of access, not lists of tools: a writer changes the step's folders and runs commands, never
  `git push`; a reader changes nothing and runs only the commands listed. A refusal goes back to the agent, which goes
  on. An executor that cannot hold an access says so in `Can`, and kamar does not give it that role.
- **Structured answer.** With a schema, `Result.Structured` holds JSON that meets it, or nothing. One that has no such
  output asks for a block, checks it and asks once more in the same session.
- **Usage and cost.** Tokens when the agent says them; the cost, or that it is unknown, which is not 0. A plan's limits
  belong to the executor that spends that plan, so that Claude's pause does not stop a task of another agent.

Which executor runs each role goes in the `agents` block of kamar.yaml, beside its model and effort
(`config.AgentRun`, `internal/config/agents.go`): `agents.reviewer.executor: opencode`. Implement, trial and learn go
on in one session, so they share the task's; kamar refuses a configuration that splits them.

## Steps

Each is one task, in this order. The reviewer comes before the implementer because it needs the least.

1. **Have the ACP client open today's OpenCode.** Send `clientInfo.version`, and read the models from `configOptions`
   when `models` is missing. *Done when* a conversation of the app with OpenCode 1.19.6 answers and its model can be
   chosen, and a test with an agent that refuses a client with no version fails without the change.
2. **Put the interface in, with Claude Code as its only executor.** `Factory.Runner` and `Strange.Runner` become the
   interface; the tool names, rules and settings move into Claude Code's. *Done when* no file of `internal/factory`
   or `internal/strange` names a tool or a flag of Claude Code, and a test shows that `claude` gets the same arguments
   as before in each run of the table above.
3. **Read a run's log by its executor.** *Done when* `Server.taskLog` shows a run logged from ACP updates with its
   text, its tools and their results, and the logs of before read the same.
4. **Give OpenCode the reader's access.** An executor over ACP with its rules by `OPENCODE_CONFIG_CONTENT` and the JSON
   block checked against the schema. *Done when* it reviews a change and `Factory.review` takes its verdict; and, told
   to edit, push and read a file of the home, also through a script, it does none of them or the step names which it
   cannot hold.
5. **Choose the executor of each role.** `executor` in the `agents` block, in Settings and in what a worker receives
   (`remote.ClaimedTask`, `internal/remote/remote.go`). *Done when* a task implemented by Claude Code is reviewed by
   OpenCode, the task's page says which agent did each run, and a configuration that splits the task's session is
   refused.
6. **Count usage by executor.** *Done when* a run with no known cost shows as unknown and not as 0, the metrics leave it
   out of the averages of cost, and a queue paused by Claude's plan still starts a task whose roles use another agent.
7. **Give OpenCode the writer's access.** Resuming, the trial, the learn step, MCP servers, the notes by file and
   stopping what it left running. *Done when* a small task goes from its text to a draft pull request with no `claude`
   on the PATH, and one cut halfway goes on in its session.
8. **Try Codex with an account, and add it.** *Done when* this document has the probes above run with Codex, and it
   passes the same tests as OpenCode in the roles it can hold.
9. **Start without Claude Code.** `kamar doctor`, `kamar init` and the README ask for one agent, not for Claude Code.
   *Done when* on a computer with only OpenCode, `kamar doctor` reports no failure and the first task of the
   README ends.
