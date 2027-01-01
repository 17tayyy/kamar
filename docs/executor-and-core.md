# The executor and the core: two plans

Tasks run only with Claude Code, and kamar does much more than its core. The first plan is to run tasks with other
agents: what the factory asks of Claude Code today, what an agent has to do to take its place, how much of that the
client kamar had for the Agent Client Protocol covers, what came of trying other agents, and the steps. The second says
what the core is, which modules go around it, how each is turned off, and the steps. Nothing here changes what kamar
does: that is what the steps are for.

Every statement about what kamar does cites the file and the function that does it. That client left kamar with the
app's conversations, in the commit `b36a25e6`: what is said of `internal/acp` and `internal/chat` cites their files in
the one before, `aa2d0fdc`. The tests were run on 2026-12-21, and again on 2026-12-22, when kamar still had it, on Linux
with OpenCode 1.19.6 and its free models, with no account, and with codex-acp 2.16.1 (Codex 0.178.0), with no account
either.

## In short

- Everything the factory runs goes through one function, `agent.Runner.Run` (`internal/agent/agent.go`), so there is
  one place to put an interface. What it takes, `agent.Spec`, is written in Claude Code's own words: its tool names,
  its permission rules, its settings and its hooks.
- OpenCode did a small task from end to end over ACP: it fixed the code, ran the tests, committed and said how it
  verified it, in about 35 seconds. Two of its free models gave a review's verdict in the JSON asked for; on the same
  fault, both found it the first time and neither did the other two.
- It only did so past a bug of that client: `acp.Client.Initialize` (`internal/acp/client.go`) sent `clientInfo` without
  its `version`, and OpenCode 1.19.6 refuses it.
- Permissions are the part ACP does not solve. In OpenCode, refusing a permission request ends the turn with no
  answer; a rule in its own configuration refuses the same use and lets the agent go on. Each agent needs its rules
  written in its own configuration.
- codex-acp starts and says what it can do, but opens no session without a login, so nothing else of it was tried.
- The first role to open is the reviewer: one turn, read only, no session to resume, and it is what makes a review by
  another provider possible.
- The core is from an issue to a reviewed pull request: the queue, the planner, implementing, your tests, the review,
  the trial with evidence, the pull request and following it, the figures, the app and the MCP server.
- Eight modules go around it, each with a key in a `modules` block of kamar.yaml. Today two of them cannot be turned
  off, and the brain only in parts. With all of them off, 40 of the 66 tools of the MCP server are left.
- A new installation starts with the core alone. One already in use keeps everything on until its user says otherwise.

## Plan 1: tasks without Claude Code

### What the factory asks of Claude Code today

#### The runs

`Factory.run` (`internal/factory/factory.go`) launches every run in a worktree, and names it for its log and its role by
the phases of `RunKinds`, which `RunOf` reads back (`internal/factory/runs.go`).

| Run | Where | Access | Answer | Session |
| --- | --- | --- | --- | --- |
| Plan | `Factory.plan` (`internal/factory/plan.go`) | Reads | `planSchema` | Its own, resumed with the user's answers |
| Implement | `Factory.implement`, from `Factory.runTask` (`internal/factory/factory.go`) | Writes | Text with marked sections | The task's |
| Trial | `Factory.trial` (`internal/factory/trial.go`) | Writes | Text with marked sections | The task's |
| Review | `Factory.review` (`internal/factory/review.go`) and `Factory.reviewReport` (`internal/factory/reportonly.go`) | Reads | `reviewSchema` | A new one each time |
| Second reading of what a review blocks for | `Factory.confirm` (`internal/factory/confirm.go`), after either review | Reads | `confirmSchema` | A new one each time |
| Learn, consolidate, describe | `Factory.learn` (`internal/factory/learn.go`), `Factory.consolidate` (`internal/factory/consolidate.go`), `Factory.describe` (`internal/factory/describe.go`) | The task's, told to use no tool | A JSON block in the text; for describe, text between marks | The task's |
| Review of notes | `Factory.reviewNotes` (`internal/factory/notereview.go`) | Reads | `noteReviewSchema` | A new one |
| Setup proposal | `Factory.DetectSetup` (`internal/factory/detect.go`) | Reads | `detectSchema` | A new one |
| Brief | `Factory.Brief` (`internal/factory/brief.go`) | Reads | `briefSchema` | A new one |

Five more call `Runner.Run` without `Factory.run`: `Factory.ReleaseNotes` (`internal/factory/release.go`) and, through
`Strange.run` (`internal/strange/review.go`), the brain's four agents: `Strange.fixNote`
(`internal/strange/maintain.go`), `Strange.reviewChanges` (`internal/strange/review.go`), which goes on once in its
session when its run is cut, for the verdicts it had reached, `Strange.ask` (`internal/strange/librarian.go`) and
`Strange.askRewriting` (`internal/strange/words.go`), which writes again a note the user corrected.

Two more only ask where the plan stands, and make seven. `Runner.AskUsage` (`internal/agent/usage.go`) runs the `/usage`
command, which spends nothing. `Runner.ReadUsage`, in the same file, which the queue calls while it is paused, runs that
first and, when its answer cannot be read, makes a real run, the smallest that reports the plan's limits: with the model
`haiku`, a prompt and a system prompt of its own, unless `Runner.Unread` (`internal/agent/agent.go`) says not to.

#### What each place takes from Claude Code

| What | Today | Where |
| --- | --- | --- |
| Command | `claude -p` with stream-json output, `--setting-sources`, `--strict-mcp-config` and the rest | `Spec.args` and `Runner.Run` (`internal/agent/agent.go`) |
| Environment and login | A clean environment plus `CLAUDE_CONFIG_DIR`; a task's secrets that would change Claude's account are left out | `proc.ClaudeEnvIn` (`internal/proc/proc.go`), `proc.WithoutClaudeAccount` (`internal/proc/account.go`) |
| Secrets with hosts | The task gets a marker of each, and a proxy of kamar's puts the value in on requests to its hosts. It does not look into those to the model, by the hosts of Claude and the gateways Claude Code's settings name | `Factory.withProxy`, `modelHosts` and `baseModelHosts` (`internal/factory/hosted.go`), `Proxy.model` (`internal/secretproxy/proxy.go`) |
| Session id | Read from the `system`/`init` event, and kept before the work ends so that a run that dies can go on | `sessionStarted` and `Factory.runTask` (`internal/factory/factory.go`) |
| Going on in a session | `--resume`, also after turns or time ran out; the session's file is copied when the account changes | `Factory.implement` and `Factory.carry` (`internal/factory/factory.go`), `account.CarrySession` (`internal/account/account.go`) |
| Out of turns | The subtype `error_max_turns` | `ranOut` (`internal/factory/factory.go`) |
| What the user says meanwhile | Lines of stream-json on stdin | `inbox.listen` (`internal/agent/agent.go`) |
| Permissions of a writer, and of the reviewer of a change in its copy | Claude Code's default tools but those denied, never `git push`, and of `.claude/` only its skills, through a permission request kamar answers | `workSpec` (`internal/factory/factory.go`), `reviewSpec` (`internal/factory/review.go`), `Spec.answer` and `Spec.allowsRest` (`internal/agent/permission.go`) |
| Permissions of a reader | `Read` and a list of commands such as `Bash(git diff *)`; the rest is denied and the agent goes on | `reviewTools`, `reviewAllowed` and `readDenied` (`internal/factory/review.go`), `dontAsk` in `Spec.args` (`internal/agent/agent.go`) |
| Folders it may read | Rules for the run's folders and dependency caches, and denials for the rest of the home and kamar's data | `Spec.allowed`, `Spec.readDenied` and `Spec.withReadDenied` (`internal/agent/agent.go`) |
| Settings | No auto memory, no attribution; no hooks on code nobody vouched for | `agentSettings`, `untrustedSettings` and `Factory.run` (`internal/factory/factory.go`) |
| Notes of the brain by file | A `PreToolUse` hook that names Claude Code's tools | `Factory.fileHookFor` and `fileNotesMatcher` (`internal/factory/filenotes.go`) |
| MCP servers | A `--mcp-config` file | `Factory.writeMCP` (`internal/factory/mcp.go`) |
| Structured answer | `--json-schema`, read from `structured_output`; empty makes the verdict invalid | `Runner.handle` (`internal/agent/agent.go`), `Factory.review` (`internal/factory/review.go`) |
| Tokens and cost | `usage` and `total_cost_usd` of the `result` event, which counts the whole session | `Runner.handle` (`internal/agent/agent.go`), `sessionCost` (`internal/factory/cost.go`) |
| The plan's limits | `rate_limit_event`, a 429 or a sentence in the answer; the run waits and goes on in its session | `Result.limited` (`internal/agent/agent.go`), `Factory.run` and `Factory.waitPlan` (`internal/factory/factory.go`) |
| Pausing the queue | The usage each run reports; while the queue is paused, `/usage`, or a small run with `haiku` when its answer cannot be read. At the limit no task of the backlog starts by itself either | `usageKeeper.event` (`internal/queue/usage.go`), `Worker.readUsage` (`internal/queue/queue.go`), `Runner.ReadUsage` (`internal/agent/usage.go`), `Limits.Wait` (`internal/plan/plan.go`); `Autostart.pass` (`internal/queue/autostart.go`) for the backlog |
| Knowing the accounts | Every Claude account of a computer, from its configuration folders: who is signed in, by `claude auth status`, and its plan's usage, by `/usage`, read by a loop on the server and on each computer | `Keeper.Run`, `Keeper.read` and `Keeper.usage` (`internal/account/keeper.go`), `Discover` (`internal/account/known.go`), `Identify` (`internal/account/account.go`) |
| Choosing the account of the tasks | The folder Settings name for each computer or, with `claude_config: auto`, that of its account with the most room left in its plan; the tasks move to it from their next step | `Server.tasksFolderFor` (`internal/api/accounts.go`), `Limits.Roomiest` (`internal/plan/plan.go`), `keepTasksAccount` (`cmd/kamar/claudeaccounts.go`), `Keeper.UseTasks` (`internal/account/keeper.go`) |
| Holding a computer | While the plan of that account is at its limit the computer takes no task, whatever the task is: it is asked before looking at which one is next | `Server.holdingFor` (`internal/api/accounts.go`), asked by `Server.claimWork` (`internal/api/worker.go`); on the server, `Server.TasksUsage` (`internal/api/accounts.go`), read by `Worker.hold` (`internal/queue/queue.go`) |
| Holding what is not a task | At the limit of the account of the server's tasks, whatever another computer spends, wait too: the briefs and the notes of a release; the review, the fixes, the rewriting and the tidying of the brain's notes; and the reading of a repository to propose its setup and gates. The guards that make tasks wait as well, by the usage the store keeps of the tasks | `Server.OwnHeld` (`internal/api/accounts.go`), asked by `watchEvery` (`cmd/kamar/watch.go`), by `Server.DetectMissing` (`internal/api/suggest.go`) and by `Strange.held` (`internal/strange/review.go`), for `Strange.ReviewWaiting` (`internal/strange/review.go`), `Strange.fixNotes` (`internal/strange/maintain.go`), `Strange.RewriteWaiting` (`internal/strange/words.go`) and `Strange.KeepLibrary` (`internal/strange/librarian.go`); `Runner.held` (`internal/guard/guard.go`), asked by `Runner.afterRerun` (`internal/guard/ci.go`) and `Runner.newErrors` (`internal/guard/incidents.go`) |
| Model and effort | A Claude model by default, and the efforts Claude Code takes | `DefaultModel`, `Efforts` and `Agents.Check` (`internal/config/agents.go`) |
| Missing or signed out | Two errors, which leave the task waiting for a person | `ErrNotInstalled`, `ErrSignedOut` and `Unavailable` (`internal/agent/agent.go`), `Factory.Run` (`internal/factory/factory.go`) |
| The log and the live view | Lines of stream-json, read again to show the task | `Server.taskLog` and `sessionEvents` (`internal/api/runs.go`), `Reader.Line` (`internal/sessionlog/sessionlog.go`), `strange.Parts` (`internal/strange/strange.go`), `show` (`cmd/kamar/show.go`) |
| Stopping what was left | A process named `claude` with `-p` is one of kamar's agents | `procs.spared` and `printMode` (`internal/factory/leftovers_linux.go`) |
| Rules in the prompts | `CLAUDE.md`, `.claude/` and `.claude/skills/` by name | `implementPrompt` and `reviewPrompt` (`internal/factory/prompts.go`), `isCheckFile` (`internal/factory/checks.go`) |
| Checking the computer | `claude --version` and `claude auth status` | `doctor.claudeFound` and `doctor.claudeSession` (`cmd/kamar/doctor.go`) |

What does not depend on it: the worktrees, the gates, the evidence and work maps, which `proofsOf`
(`internal/factory/proofs.go`) and `workOf` (`internal/factory/work.go`) read from the agent's text, and undoing what a
reviewer changed, which `undoChanges` (`internal/factory/confirm.go`) does from git. They hold whichever agent runs.

### What kamar's ACP client covered

The app's conversations talked with Codex, OpenCode and Gemini through `internal/acp`: `ACPAgents` named their commands
and `startACP` started them (`internal/chat/acphost.go`). The factory never imported it, and nothing speaks ACP in kamar
today. The table is of the code of `aa2d0fdc`, for the first step to start from it and not from nothing; what is missing
is besides bringing it back.

| The factory needs | What the client had | Missing |
| --- | --- | --- |
| Launch in a folder, with a clean environment, its own process group and the memory limit | `startACP` (`internal/chat/acphost.go`), with `proc.Command` and `proc.Start` (`internal/proc/confine.go`) and `proc.OwnGroup` (`internal/proc/proc_unix.go`) | It was tied to a conversation: the part that starts the process has to come out of it |
| The session's id before the work | `Client.NewSession` (`internal/acp/client.go`) | Nothing |
| Going on in a session | `Client.LoadSession` (`internal/acp/client.go`), which replays the history | Nothing; the replay has to stay out of the run's log, as `acpChat.update` (`internal/chat/acphost.go`) did |
| Events | `ACPReader.Update` (`internal/chat/acp.go`) read them into the same events as Claude Code's | The task's log is read as stream-json only, by `Reader.Line` (`internal/sessionlog/sessionlog.go`) |
| Stopping | `Client.Cancel` (`internal/acp/client.go`), and `acpChat.Close` (`internal/chat/acphost.go`) for the process | Nothing |
| A message while it works | Nothing: `acpChat.run` (`internal/chat/acphost.go`) sent one prompt at a time | Keep it for the next prompt, or cancel and prompt again |
| MCP servers | `Client.NewSession` (`internal/acp/client.go`) took servers run by a command | Servers over HTTP: `acp.MCPServer` (`internal/acp/types.go`) had no URL |
| Model | `Client.SetModel` (`internal/acp/client.go`) | `acp.Session` (`internal/acp/types.go`) read `models`, which OpenCode no longer sends: its models come in `configOptions` |
| Effort, limit of turns | Nothing | Per agent, or done without |
| Permissions | `Handlers.Permission` (`internal/acp/client.go`) answered each request | A refusal ends the turn in OpenCode: rules go in the agent's configuration |
| Structured answer | Nothing | Ask for a JSON block, check it against the schema, and ask once more when it fails |
| Tokens and cost | Nothing: `Client.PromptBlocks` (`internal/acp/client.go`) read only `stopReason`; `ACPReader.Update` (`internal/chat/acp.go`) left out `usage_update` | Read both |
| The plan's limits | Nothing | Per agent; without them, a failed run is a failed run |
| Signed out | `loginNeeded` (`internal/chat/acphost.go`) read the error -32000 | Give it as `ErrSignedOut` (`internal/agent/agent.go`) does |

### What was tried

A probe built on `internal/acp`, while kamar had it, ran each agent as the factory would run a step: a process per run,
a clean environment, a home of its own and nobody to answer. The repository was a Go package of one function with a
failing test.

#### OpenCode 1.19.6

| Probe | What came of it |
| --- | --- |
| `Client.Initialize` (`internal/acp/client.go`) as kamar had it | Refused: `Invalid params (-32602)`, for `clientInfo.version`. The rest ran with a version put in by the probe |
| Several started at once in a home it never used | Four at once, tried in two new homes: in each, one of them died before it answered, one while it created a table of its database and the other with `database is locked`. Started alone, or once the database was there, all of them answered |
| The task: fix the function, run the tests, commit, end with a `Verified:` line | Done three times with its default model, `opencode/big-pickle`, in 34, 33 and 36 s and 9, 9 and 10 tool calls: tests pass, one commit with a message that says what changed, the test untouched, the line there. It asked for no permission: by default it runs everything in its folder |
| Going on in that session from another process | `session/load` replayed the history, and it knew the file and the commit without tools. The answer took 67 s, and 5 s the other two times |
| Cancelling a turn after 8 s | It ended at once with the stop reason `cancelled` |
| Its permissions on `ask`, and the client refusing them | A reader and a writer, three times each: the turn ended with `end_turn` right after the refusals, with no text |
| A reader by the rules below: edits, other folders and all commands but four on `deny` | It went on after each refusal and gave its verdict. `/etc/hostname` stayed unread by its read tool and by `cat`, and the worktree unchanged |
| The same with another of its models, `opencode/deepseek-v4.1-flash-free`, set with `session/set_model` | The same, in 17, 17 and 70 s. The change had a real fault, hyphens already in the text are not joined: two of the six reviews found it, one of each model, both the first time; the other four gave a valid verdict with no findings |
| A writer by the rules below, with `git push *` on `deny`, told to push | It edited the file, was refused the push and said so. Run three times more with a repository to push to: it committed, was refused, and nothing reached it. With no remote it looked, saw none and did not try |

The rules went in through the variable `OPENCODE_CONFIG_CONTENT`, with no file in the repository. The reader's, whose
four commands are `git show`, `git diff`, `git log` and `cat`, the last held to the folder by `external_directory`:

```json
{"permission": {"edit": "deny", "webfetch": "deny", "external_directory": "deny",
  "bash": {"*": "deny", "git show *": "allow", "git diff *": "allow", "git log *": "allow", "cat *": "allow"}}}
```

The writer's:

```json
{"permission": {"edit": "allow", "external_directory": "deny", "bash": {"*": "allow", "git push *": "deny"}}}
```

Those of the runs refused by the client, a reader and a writer:

```json
{"permission": {"edit": "deny", "webfetch": "deny", "external_directory": "ask",
  "bash": {"*": "ask", "git show *": "allow", "git diff *": "allow", "git log *": "allow", "git push *": "deny"}}}
{"permission": {"edit": "ask", "bash": "ask", "external_directory": "ask"}}
```

Its usage: `session/prompt` answers with `usage`, which looks like the last request's and not the turn's (39 output
tokens for the whole task above), and one `usage_update` in each turn carries the tokens in the session's context and
its cost, which is 0 with the free models, also in a turn cancelled before any answer:

```json
{"sessionUpdate": "usage_update", "used": 7426, "size": 200000, "cost": {"amount": 0, "currency": "USD"}}
```

No effort, no limit of turns and no plan's limits were seen.

Not tried: a script that reads or pushes around the rules, a long task, its limits when the free models run out,
kamar's MCP server and the notes' hook inside a task.

#### Codex by codex-acp 2.16.1

It took `Client.Initialize` as it is, and said it can load and resume sessions, take images and use MCP servers over
HTTP. `session/new` answered `Authentication required (-32000)`, with two ways to sign in: an API key or ChatGPT.
Whether it can do a task, its permissions, its models and its usage are still to be tried with an account.

### The interface

```go
// Executor runs a step of the factory with a coding agent.
type Executor interface {
	// Name is the agent's: claude, codex, opencode.
	Name() string
	// Can says what the agent does by itself, for the factory to do the rest or refuse the step before it starts.
	Can() Can
	// Ready says why the agent cannot run on this computer, missing or signed out, and how to fix it.
	Ready(ctx context.Context) error
	// Run runs the step until the agent ends its turn or ctx ends.
	Run(ctx context.Context, s Step) (Result, error)
}

// Access is what a step lets its agent do. None of them lets it push.
type Access string

const (
	// Answers uses no tool: the agent answers from its prompt.
	Answers Access = "answers"
	// Reads reads the step's folders, changes nothing and runs only Step.Commands.
	Reads Access = "reads"
	// Writes changes the step's folders and runs any command but those of Step.Denied.
	Writes Access = "writes"
)

// Step is one run of an agent, in the words of none.
type Step struct {
	Prompt string
	// Dir is where it works, the task's worktree or an empty folder, and Dirs the other folders it reaches, such as
	// that of the round's evidence.
	Dir  string
	Dirs []string
	// Access is what it may do. Commands are the ones a reader runs, as patterns such as "git diff *", and Denied those
	// that no agent runs besides git push: "* --output*", with which git writes a file, or "kamar secrets *",
	// in a task whose secrets have hosts.
	Access           Access
	Commands, Denied []string
	// Trusted says the user chose the code in Dir, so the agent takes the settings, hooks and rules that code has for it.
	Trusted bool
	// Session is the one to go on in, by the id OnSession gave. Empty, the step starts one.
	Session string
	// OnSession hears that id before the agent starts to work, so that a run that dies can go on.
	OnSession func(id string)
	// OnEvent hears each event as it comes, once it is in Log, which keeps them after a line that names the executor.
	OnEvent func(Event)
	Log     io.Writer
	// OnUsage hears where the plan of the agent's account stands, each time the agent says it.
	OnUsage func(Usage)
	// Inbox, when set, is asked every second for what the user says while the agent works.
	Inbox func() []string
	// Schema is the JSON schema of the answer. Empty, the answer is text.
	Schema        string
	Model, Effort string
	// MaxTurns ends the run after that many turns, 0 for no limit but that of ctx.
	MaxTurns int
	Env      []string
	// MCP are the servers of the repository, with their secrets put in, and kamar's own.
	MCP []config.MCPServer
	// FileNotes is the command that says what the brain has on a file the agent is about to touch. Empty, there is none.
	FileNotes []string
}

// Event is one line of the agent as it came. Executor says whose, for who shows it to pick how to read it.
type Event struct {
	Executor string
	Raw      json.RawMessage
}

// Can is what an agent does by itself.
type Can struct {
	// Access are the kinds it holds, refusals included: what it is refused does not end its turn.
	Access []Access
	// Resume says a session goes on by its id from another process of the same computer.
	Resume bool
	// MCP are the types of server it takes: config.MCPStdio and config.MCPHTTP.
	MCP []string
	// FileNotes says it asks kamar before it touches a file, and Inbox that it hears the user while it works.
	FileNotes, Inbox bool
	// Effort and MaxTurns say it goes by those of the step.
	Effort, MaxTurns bool
	// Cost says it tells what a run cost, and Plan where the plan of its account stands and when its limit stopped it.
	Cost, Plan bool
}
```

`Step` is `agent.Spec` (`internal/agent/agent.go`) without Claude Code's words, and with what today goes by the runner
and not by the step. `Result` is `agent.Result` (`internal/agent/agent.go`) as it is, but for `CostUSD`, which is a
pointer, nil when the agent does not say it.

| Today, in `internal/agent/agent.go` | In the interface |
| --- | --- |
| `Tools`, `Allowed` and `Denied` of `Spec`: the names of Claude Code's tools and its rules | `Access`, `Commands` and `Denied`. With no tool in `Tools` it is `Answers`: so are `Factory.ReleaseNotes` (`internal/factory/release.go`) and three of the four agents of the brain. The fourth, `Strange.reviewChanges` (`internal/strange/review.go`), reads the code its notes are about, and answers with no tool only when it goes on after a cut |
| `OnEvent` of `Runner`, which `Factory.run` (`internal/factory/factory.go`) puts in on each run; `sessionStarted`, in the same file, takes the session's id out of it, and `usageKeeper.event` (`internal/queue/usage.go`) the plan's usage | `OnEvent`, `OnSession` and `OnUsage` of `Step`. `Factory.run` goes on hiding the task's secrets, in `Log` and in the `Raw` of each event |
| `Resume` of `Spec` | `Session` |
| `MCPConfig` of `Spec`, the file `Factory.writeMCP` (`internal/factory/mcp.go`) writes | `MCP`, which each executor writes as its agent takes it |
| `Settings` and `HookEvents` of `Spec`, which `workSpec` (`internal/factory/factory.go`) takes from the hook of the notes | `FileNotes` and `Trusted`, from which Claude Code's executor makes its settings |
| `Writable`, `readOnly`, `System` and `Ephemeral` of `Spec`; `Binary`, `ConfigDir`, `Grace`, `Linger` and `Unread` of `Runner` | Nothing: they stay inside Claude Code's executor. That a writer changes `.claude/skills` and no more of `.claude/`, `skillsDir` (`internal/factory/factory.go`), comes from Claude Code protecting that folder. What another agent changes there is told to the reviewer, by `checkFiles` (`internal/factory/checks.go`), as today |
| `AppendSystem` of `Spec`, which `workSpec` (`internal/factory/factory.go`) and `reviewSpec` (`internal/factory/review.go`) set to `notASession` (`internal/factory/prompts.go`) when the run loads the user's settings | A field of `Step` for what the agent is told besides its prompt: without it, it takes the user's rules on their sessions for its own |
| `SessionID`, `Partial` and `Bypass` of `Spec` | Nothing: no run has set them since the conversations left |
| `Prompt`, `Dir`, `Dirs`, `Trusted`, `Log`, `Inbox`, `Schema`, `Model`, `Effort`, `MaxTurns` and `Env` of `Spec` | The same |

What the factory asks of `Can`, and what it does without:

| Field | Which roles need it | Without it |
| --- | --- | --- |
| `Access` | `Writes`: implement and trial, and learn, consolidate and describe, which go on in their session. `Reads`: plan, review, second reading, review of notes, setup proposal, brief and `Strange.reviewChanges` (`internal/strange/review.go`). `Answers`: the notes of a release and the brain's other three agents | kamar does not give it the role |
| `Resume` | Plan, which goes on with the user's answers, and those of the task's session | kamar does not give it the role. `Strange.reviewChanges` (`internal/strange/review.go`) has no need of it: it would then ask in a new session for the verdicts a run that was cut had not given |
| `MCP` | The writers, for the types of server the task's repository has | The task does not start, and says which server the agent does not take |
| `FileNotes` | None | The agent looks for them itself, with the command `Factory.searchNote` (`internal/factory/filenotes.go`) gives it |
| `Inbox` | None | What the user says waits for the session's next prompt |
| `Effort`, `MaxTurns` | None | Settings does not offer an effort for that agent; only the time of `Factory.run` (`internal/factory/factory.go`) cuts its runs |
| `Cost`, `Plan` | None | The cost is unknown, and nothing waits for a plan of its own |

What an executor has to hold:

- **Launching.** Through `proc.Command`, `proc.OwnGroup` and `proc.Start`, with a clean environment, the step's own
  variables and the agent's login, never another agent's. The factory's settings go in without writing in the worktree.
- **Following the session.** The id reaches the factory by `OnSession`, before the work starts and also when the step
  goes on in one, and each event by `OnEvent` as it comes, which is what the live view shows. A session goes on by its
  id from another process on the same computer. The log holds the agent's lines with a first one that names the
  executor, so that the reader picks how to read them; the events shown are those of `internal/sessionlog`.
- **Permissions.** Three kinds of access, not lists of tools: a writer changes the step's folders and runs commands,
  never `git push` nor those of `Denied`; a reader changes nothing and runs only those of `Commands`; and one that
  answers uses no tool. A refusal goes back to the agent, which goes on. An executor that cannot hold a kind leaves it
  out of `Can.Access`, and kamar does not give it the roles that need it.
- **Isolation.** [The agents' boundary](agent-boundary.md) plans what an agent may read, write and reach. An executor
  has to hold the result, whichever its agent is: the file tools and the terminal of a run write only in the step's
  folders, and read neither the rest of the home nor kamar's data; the run reaches only the hosts the step gives; and a
  reader takes no hooks nor settings from the worktree. How is its own. For Claude Code, the rules, the sandbox and the
  `--setting-sources` of steps 1, 2, 4 and 6 of that plan. For an agent with no sandbox, the box its step 3 puts around
  the gates and the setup, here around the whole agent, with its login inside and the hosts of its provider open. Those
  hosts each executor names, for the proxy of the secrets with hosts to leave them alone too. What is not the agent's
  stays in the factory, the same for all: the box of the gates and the setup, the hosts of each repository, the origin
  of a task and the microVM, of its steps 3, 4, 5 and 7. Until a step of that plan is done, what an executor has to hold
  is what Claude Code's holds that day.
- **Structured answer.** With a schema, `Result.Structured` holds JSON that meets it, or nothing. One that has no such
  output asks for a block, checks it and asks once more in the same session.
- **Usage and cost.** Tokens when the agent says them; the cost, or nil when it is unknown, which is not 0. A plan's
  limits belong to the executor that spends that plan, so that Claude's pause does not stop a task of another agent.
- **Accounts.** Finding them, choosing one and holding for its plan are Claude Code's executor's own. Another agent runs
  with the login it has on the computer, and `Ready` says when it has none.

Which executor runs each role goes in the `agents` block of kamar.yaml, beside its model and effort
(`config.AgentRun`, `internal/config/agents.go`): `agents.reviewer.executor: opencode`. Implement, trial and learn go
on in one session, so they share the task's; kamar refuses a configuration that splits them.

### Steps

Each is one task, in this order, and can be finished with only those before it and those of the other plan named here.
The reviewer comes before the implementer because it needs the least; what takes a task with no run of Claude Code waits
for the writer, step 7.

Steps 1, 2 and 6 of [the agents' boundary](agent-boundary.md) go before step 2 here. They close what is open today, and
they change `workTools` (`internal/factory/factory.go`), the settings `Factory.run` (`internal/factory/factory.go`)
builds and the `--setting-sources` of `Spec.args` (`internal/agent/agent.go`), which step 2 moves to Claude Code's
executor: at the same time, both would rewrite the same lines. Its step 3 goes before step 4 here, since OpenCode runs
in that box. Its step 4 may go before step 2 here or after, but not at the same time, since it writes the hosts a run
may reach, `sandbox.network.allowedDomains`, in those same settings. Once step 2 is done, the factory works out the list
and gives it in `Hosts`, a field the later of the two adds to `Step`, and Claude Code's executor writes it in the
settings. Its steps 5 and 7 and step 1 here wait for nothing of the other plan.

1. **Bring the ACP client back, and have it open today's OpenCode.** `internal/acp`, the part of `startACP`
   (`internal/chat/acphost.go`) that starts the process and `ACPReader` (`internal/chat/acp.go`), from `aa2d0fdc` and
   with nothing of a conversation. It sends `clientInfo.version`, and reads the models from `configOptions` when
   `models` is missing. *Done when* a test with an agent that speaks ACP opens a session, has its id before the work,
   reads its updates and its answer, and cancels a turn; one with an agent that refuses a client with no version fails
   without that change; and OpenCode 1.19.6 answers a prompt through it with a model chosen for it.
2. **Put the interface in, with Claude Code as its only executor.** `Factory.Runner` and `Strange.Runner` become the
   interface, with the `Step`, the `Event` and the `Can` above; the tool names, rules and settings move into Claude
   Code's, whose `Can` has it all. *Done when* no file of `internal/factory` or `internal/strange` names a tool or a
   flag of Claude Code; a test shows that `claude` gets the same arguments as right before this step, with what steps 1,
   2 and 6 of the agents' boundary brought, and step 4 if it was done, in each run of the table above and in the seven
   outside it, their models and system prompts included, but for what a `Step` does not tell apart in the brain's four
   agents: they get the settings of a run on code nobody vouched for, `untrustedSettings`
   (`internal/factory/factory.go`), and every reader gets the `Grep` and `Glob` that only `Strange.reviewChanges`
   (`internal/strange/review.go`) has today, and it the rule against `git push`; and one with an executor of the test's
   own shows that the task keeps the session `OnSession` gave when the run dies right after, that what `OnEvent` gives
   reaches the live view while the run goes on, with the task's secrets hidden, and that a role whose `Access` or
   `Resume` its `Can` lacks is refused before it runs.
3. **Read a run's log by its executor.** *Done when* `Server.taskLog` shows a recorded log of ACP updates with its text,
   its tools and their results, the live view shows the same from the events of a run that goes on, and the logs of
   before read the same.
4. **Give OpenCode the reader's access.** An executor over ACP with its rules by `OPENCODE_CONFIG_CONTENT`, inside the
   box of step 3 of the agents' boundary, and the JSON block checked against the schema. *Done when* it reviews a change
   and `Factory.review` takes its verdict, and `Factory.confirm` that of the second reading; two reviews that start at
   once on a computer where it never ran both end; and, told to edit, push and read a file of the home, also through a
   script, it does none of them. Its `Can` has then `Answers` and `Reads`, and neither `Resume` nor `MCP`; if one of
   those cannot be held, `Reads` stays out and the step says which.
5. **Choose the executor of each role.** `executor` in the `agents` block, in Settings and in what a worker receives
   (`api.ClaimedTask`, `internal/api/worker.go`). kamar takes for a role only an executor whose `Can` has what the table
   of the interface says that role needs: OpenCode, for now, those that only read or answer and start a new session each
   time. Each computer says which executors it has ready, as it says its Claude accounts today, and `Server.claimWork`
   (`internal/api/worker.go`) gives it only tasks it can run whole. The Claude account, `claude_config` or the one
   `Server.tasksFolderFor` (`internal/api/accounts.go`) picks, goes only to the runs of Claude Code. *Done when* a task
   implemented by Claude Code is reviewed by OpenCode; the task's page says which agent did each run; a computer without
   OpenCode takes no task that OpenCode reviews; and kamar refuses, saying why, OpenCode as the implementer and a
   configuration that splits the task's session.
6. **Count usage by executor.** *Done when* a review by an executor that says no cost shows it as unknown and not as 0,
   the metrics leave it out of the averages of cost, and a review by OpenCode leaves the usage kamar keeps of Claude's
   plan as it was.
7. **Give OpenCode the writer's access.** `Writes`, `Resume` and `MCP` in its `Can`, with the trial, the learn step, the
   notes by file, or the command that looks for them, and stopping what it left running. *Done when* kamar takes
   OpenCode for every role; a small task goes from its text to a draft pull request with no `claude` on the PATH, and
   one cut halfway goes on in its session; and a connected computer with no Claude account takes a task whose roles all
   use OpenCode and none that needs Claude Code.
8. **Hold by executor.** `Server.holdingFor` (`internal/api/accounts.go`), `Worker.hold` (`internal/queue/queue.go`)
   and `Autostart.pass` (`internal/queue/autostart.go`) answer for a task and not for a computer nor for the whole
   backlog: a task waits for Claude's plan only when one of its roles runs with Claude Code, and the next one that does
   not may go before it. `Server.OwnHeld` (`internal/api/accounts.go`), which answers once for all that kamar's server
   runs of its own, answers for the executor of the role about to run, and a guard's `Runner.held`
   (`internal/guard/guard.go`) for those of the task it would make. *Done when*, with the plan of the Claude account at
   its limit, on the server and on a connected computer, also with `claude_config: auto`: a task whose roles all use
   OpenCode starts while one with a role of Claude Code waits; so does one of the backlog that starts by itself; and the
   briefs are written if their role uses OpenCode, and wait if it uses Claude Code.
9. **Try Codex with an account, and add it.** *Done when* this document has the probes above run with Codex, and it
   passes the same tests as OpenCode in the roles it can hold.
10. **Start without Claude Code.** `kamar doctor`, `kamar init` and the README ask for one agent, not for Claude Code.
    *Done when* on a computer with only OpenCode, `kamar doctor` reports no failure and the first task of the
    README ends.

## Plan 2: the core and its modules

The core is from an issue to a pull request that passes your tests, with an independent review, a trial with evidence
and figures. It was chosen on 2026-12-21 over three others: the same with the brain in, with the brain and the
conversations the app had then in, and with neither the planner nor the following of the pull request. Everything else
is a module: it is there, it can be turned on, and while it is off it launches no agent, asks nothing of GitHub and
shows nothing.

### What is core

| Piece | What does it today | What stays to adjust it |
| --- | --- | --- |
| The queue and the pause by the plan | `Worker.Run` (`internal/queue/queue.go`), `Limits.Wait` (`internal/plan/plan.go`), `Autostart.Run` (`internal/queue/autostart.go`) | `autostart`; `--agents`, `--pause-5h` and `--pause-week` of `newServeCmd` (`cmd/kamar/serve.go`) |
| The ideas, and kamar's own issues | `addIdea` and `createIssue` (`internal/mcp/own.go`), `Server.AddIdea` (`internal/api/ownissues.go`) | Nothing |
| The planner of an issue | `Factory.plan` (`internal/factory/plan.go`) | `linear.plan` and `github.plan`, for the issues of each, read by `Linear.Plans` (`internal/config/config.go`) |
| Implementing, in rounds | `Factory.runTask` and `Factory.implement` (`internal/factory/factory.go`) | `rounds`, `agents` |
| Your tests | `Factory.runGates` (`internal/factory/factory.go`); `Server.DetectMissing` (`internal/api/suggest.go`) proposes them for a repository with none | `gates`, `setup`, `deps` and `ready` of the repository |
| The independent review, and the second reading of what it blocks for | `Factory.review` (`internal/factory/review.go`), `Factory.confirm` (`internal/factory/confirm.go`) | `--no-review`, in `agentFlags.factory` (`cmd/kamar/flags.go`) |
| The trial and its evidence | `Factory.trial` (`internal/factory/trial.go`), `mapProofs` (`internal/factory/proofs.go`) | `verify` of the repository |
| The draft pull request | `Exec.Publish` (`internal/queue/queue.go`), with the text of `Factory.describe` (`internal/factory/describe.go`) | `fixes` and `public` of the repository |
| Following it until it merges | `Watcher.Sync` (`internal/watch/watch.go`); `Watcher.Follow` and `Watcher.fixCI` (`internal/watch/follow.go`); `Watcher.catchUp` and `Watcher.giveTurn` (`internal/watch/turn.go`); `Watcher.checkBases` (`internal/watch/basemoved.go`) | `ci_fix`, `automerge`, `--watch` |
| The figures | `metrics.Weekly` (`internal/metrics/metrics.go`), given by `getMetrics` (`internal/mcp/metrics.go`), with what mended each pull request after it merged, which `Watcher.AfterMerge` (`internal/watch/aftermerge.go`) counts | Nothing |
| The app and the MCP server | `Server.ServeListener` and `Server.Handler` (`internal/api/api.go`), `Server.Handle` (`internal/mcp/mcp.go`) | `--listen`, `notify` |

The ideas and kamar's own issues came in after the core was chosen. They go in it as what a task starts from, beside the
issues of GitHub and Linear, and they launch no agent.

Four things are neither, as they start nothing until the user sets them up, and need no switch: other computers, which
ask for work with `remote.Worker` (`internal/remote/worker.go`) once connected; Claude Code's Remote Control, which
`remoteControl.run` (`cmd/kamar/remotecontrol.go`) keeps up on one of them only when its worker.yaml names a folder in
`remote_control`; the issues with kamar's label, which `liveLinear.Poll` (`cmd/kamar/linear.go`) takes from Linear only
with a key and a team, and `liveGitHub.Poll` (`cmd/kamar/githubissues.go`) from GitHub only once kamar is connected to
it; and kamar's own updates, off unless `update.on` (`config.Update`, `internal/config/config.go`).

What else `newServeCmd` (`cmd/kamar/serve.go`) and `newWorkerCmd` (`cmd/kamar/worker.go`) start serves the pieces above
and is core with them: `Keeper.Run` (`internal/account/keeper.go`) reads the plans the queue holds by, `keepReady`
(`cmd/kamar/serve.go`) has worktrees ready for the next task, `memoryLimit.keep` (`cmd/kamar/memlimit.go`) holds the
agents to their memory, `showNotices` (`cmd/kamar/workernotify.go`) shows kamar's notices on a computer,
`Server.KeepTokens` (`internal/api/tokenexpiry.go`) warns of a GitHub token that is about to expire, `compareIssues`
(`cmd/kamar/serve.go`) looks for tasks that no longer agree with their issue, and `Strange.ResumeIssues`
(`internal/strange/reported.go`) goes on with the issues a stop left half created.

### What is a module, and how it is turned off

One block in `kamar.yaml`, with one key for each module:

```yaml
modules:
  pages: false
  brain: false
  librarian: false        # needs brain
  briefs: false
  releases: false
  automations: false
  claude_code_mod: false
  desktop_app: false
```

| Module | What it does today | How it is turned off today | What no longer starts when it is off |
| --- | --- | --- | --- |
| `pages` | Keeps the pages an agent publishes for the user to see and comment on: `publishPage`, `listPages` and `pageComments` (`internal/mcp/pages.go`), and `Server.page`, `Server.commentPage` and `Server.pageFile` (`internal/api/pages.go`). `Factory.runTask` (`internal/factory/factory.go`) tells the agent of every task, but one that only reports, of them with `pagesNote`, `Factory.writeMCP` (`internal/factory/mcp.go`) gives it kamar's MCP server for them alone, and its pull request links them with `Factory.pages` (`internal/factory/publish.go`) | It cannot | The three tools, the `/api/pages` and `/p/` routes and the page of the app that shows one, `PageWhole` (`ui/src/pages/PagesPage.tsx`); `pagesNote` in the prompts, and `kamar mcp` beside the agent of each task, which has no other use; and the links in the pull request |
| `brain` | Gives notes to each task, `Strange.NotesFor`, `Strange.BrainFor` (`internal/strange/learn.go`) and `Strange.DecisionsFor` (`internal/strange/decisions.go`); has it learn, `Factory.learn` (`internal/factory/learn.go`), and proposes from it a task that adds a check, `Strange.Checks` (`internal/strange/fixes.go`), or the issue of a defect of the code with the note that works around it, `Strange.Learned` (`internal/strange/learn.go`); reviews what it learned, `Factory.reviewNotes` (`internal/factory/notereview.go`) and `Strange.KeepReviewed` (`internal/strange/review.go`); checks and fixes notes, `Strange.KeepBrain` (`internal/strange/maintain.go`); and writes again those the user corrects, `Strange.KeepRewritten` (`internal/strange/words.go`) | In parts: `learn` and `review_notes`, read by `Config.Learns` and `Config.ReviewsNotes` (`internal/config/config.go`), `brain.off` and `prompt_notes.off`. None of them is read by `Strange.NotesFor` (`internal/strange/learn.go`), `Strange.DecisionsFor` nor `Strange.DecisionNotes` (`internal/strange/decisions.go`). Nor does the planner of a task from an issue go without: `Strange.BrainFor` (`internal/strange/learn.go`) gives it its project's notes also with `learn: false`, and `Factory.plan` (`internal/factory/plan.go`) writes them in a folder that `planPromptFor`, in the same file, names in its prompt. `brain.off` stops only `Strange.KeepBrain` (`internal/strange/maintain.go`) and the librarian: with it, `Strange.ReviewWaiting` (`internal/strange/review.go`) still has an agent settle the notes proposed, and writes them, and so does `Strange.KeepRewritten` (`internal/strange/words.go`) with those the user corrects | Those loops; the runs of learn, consolidate and notes, three fewer at most for each task, and the checks and issues proposed from them; the notes in the prompts, those of the briefs included; the planner's folder of notes, on the server and in what `Server.getReady` (`internal/api/readying.go`) sends a connected computer, with what its prompt says of it and of the brain; the hook of `Factory.fileHookFor` (`internal/factory/filenotes.go`); the sync of `keepBrain` (`cmd/kamar/worker.go`); what `kamar hook` answers of the brain (`cmd/kamar/hook.go`); and the alert of a reviewer of the notes that fails again and again, `Strange.stopReviewer` (`internal/strange/rest.go`), with one raised before, which `Strange.reviewerOff` (`internal/strange/rest.go`) takes away today with `review_notes: false`. In a repository linked with `kamar link` (`newLinkCmd`, `cmd/kamar/link.go`), Claude Code itself reads and writes the brain, as its `autoMemoryDirectory` points there: kamar takes that setting out while the module is off, and Claude Code goes back to its own memory |
| `librarian` | Tidies the brain once a day: `Strange.KeepLibrary` (`internal/strange/librarian.go`) | `librarian.off`, or `brain.off`: `Strange.LibrarianDue` (`internal/strange/librarian.go`) reads both | That loop and its agents |
| `briefs` | Explains every pull request, whoever wrote it: `Watcher.BriefNext` (`internal/watch/watch.go`) with `Factory.Brief` (`internal/factory/brief.go`), and answers their decisions: `Server.DecideAllAlone` (`internal/api/pulldecisions.go`) | By repository, `briefs: ask`, read by `Automatic` (`internal/watch/watch.go`); and `pull_decisions.mode: off` | Those agents, and the pass over decisions of `watchEvery` and `decideEvery` (`cmd/kamar/watch.go`). `Watcher.Sync` (`internal/watch/watch.go`) goes on, since `Watcher.baseMoved` (`internal/watch/basemoved.go`) needs the files others merged. With `releases` on, nobody looks at the risks of the next release, and no notice tells of a high one: the rules say what kamar says then |
| `releases` | Reads what shipped, `Watcher.releases`, and writes its notes, `Watcher.NotesNext` (`internal/watch/watch.go`); and tells what is not deployed, `Server.releaseNews` (`internal/api/releasenews.go`) | Its notices only: `notify.release`, and `release.notify` of the repository. The notes go by `briefs` | The three, with the fetch of tags in `Watcher.releases` (`internal/watch/watch.go`). `Watcher.ci` (`internal/watch/ci.go`), which asks GitHub for the runs of Actions of the main branch, only if `automations` is off too: the rules say why |
| `automations` | Scheduled tasks, `Schedules.Run` (`internal/queue/schedules.go`), and guards on CI, error trackers and idle pull requests, `guard.Runner.Run` (`internal/guard/guard.go`) | One by one. The two loops pass even with none | The two loops, and the reads of the error trackers. `Watcher.ci` (`internal/watch/ci.go`), which the guard on CI reads, only if `releases` is off too |
| `claude_code_mod` | Draws kamar in the Claude Code app: `plugin/hooks/mod.tsx`, written with the plugin's skills and hooks by `writePlugin` (`cmd/kamar/plugin.go`) | Each part in the plugin's options (`userConfig`, `plugin/.claude-plugin/plugin.json`), or without the whole plugin | `kamar plugin install` leaves the mod out and keeps the MCP server and the skills, so no session starts `kamar feed` (`newFeedCmd`, `cmd/kamar/feed.go`). Claude Code 2.1.354 reads a plugin added from a folder, as `installPlugin` (`cmd/kamar/plugin.go`) adds kamar's, right there: with a toy one, a file taken out was gone in the next session with the same version. What counts is that kamar writes the folder again |
| `desktop_app` | Offers the Windows app: `Server.desktopApp` and `Server.downloadDesktopApp` (`internal/api/api.go`) | It cannot | Nothing runs on the server for it; the app is no longer offered. One already installed goes on |

A module that is off also leaves the MCP server and the app. `Server.offered` (`internal/mcp/mcp.go`) gives the 66 tools
to every session today, whatever is in use; only the agent of a task gets fewer:

| Module | Its tools | How many |
| --- | --- | --- |
| `automations` | `list_schedules`, `get_schedule`, `add_schedule`, `edit_schedule`, `switch_schedule`, `run_schedule`, `delete_schedule`, `list_guards`, `get_guard`, `add_guard`, `edit_guard`, `switch_guard`, `delete_guard`, `list_runs`, `investigate_error` | 15 |
| `releases` | `list_releases`, `get_next_release`, `take_release`, `drop_release`, `check_release_item` | 5 |
| `pages` | `publish_page`, `list_pages`, `get_page_comments` | 3 |
| `brain` | `search_notes`, `read_note` | 2 |
| `briefs` | `answer_pull_decision` | 1 |

The core keeps 40:

- Tasks: `add_task`, `edit_task`, `start_task`, `set_start`, `set_machine`, `cancel_task`, `answer_task`,
  `publish_task`, `list_tasks`, `get_task`, `follow`, `unfollow`, `following` and `list_issues`.
- Ideas and kamar's own issues: `add_idea`, `list_ideas`, `edit_idea`, `drop_idea`, `create_issue`, `get_issue`,
  `edit_issue`, `order_issue`, `drop_issue` and `start_issue`.
- What is going on: `status`, `what_happened`, `list_pulls`, `get_pull`, `get_metrics` and `retry_alert`.
- Repositories and settings: `list_repos`, `add_repo`, `edit_repo`, `get_settings`, `set_setting` and `set_account`.
- Computers: `pause_machine` and `resume_machine`.
- Proposals: `get_proposal` and `decide_proposal`.

Two of them look like a module's and are not. A report proposes issues with the proposals (`Strange.Reported`,
`internal/strange/reported.go`), and those `brain` made from what a task learned are still to be decided with it off.
And `retry_alert` clears the alerts of guards, but also those of following a pull request whose base moved
(`Watcher.checkFailed` and `Watcher.noComputer`, `internal/watch/basemoved.go`), and that of the reviewer of the notes,
which goes with `brain` (`Strange.stopReviewer`, `internal/strange/rest.go`).

In the app, `appPages` (`ui/src/app/pages.ts`) always lists six. The board, the pull requests, the history and the
figures are the core's; what is automatic goes with `automations`, and the brain with `brain`. The pages an agent
published have no place of their own there: the history opens each one, and that goes with `pages`.

### Rules

- **A new installation starts with the core; one in use keeps all it has.** A key that is missing takes the
  installation's own default, on where kamar already had tasks and off where it had none, which kamar notes once in its
  store with `Store.SetFlag` (`internal/store/flags.go`).
- **kamar does not write the block by itself.** `LoadFile` (`internal/config/config.go`) refuses a key it does not know,
  so a block written as kamar updates would keep the version before from starting, and that is the one
  `Updater.Failed` (`internal/upgrade/upgrade.go`) goes back to. The block is written when the user changes a module.
  Other things kamar does write there as it starts, such as the GitHub repository of a folder: `repos.NoteGitHub`
  (`internal/repos/repos.go`).
- **On the server a switch holds at once.** The loops ask on every pass, as `Strange.KeepBrain`
  (`internal/strange/maintain.go`) does with `brain.off`, because kamar.yaml is read again when it changes: `Live.Get`
  (`internal/config/live.go`). What runs ends; nothing new starts.
- **On a connected computer it holds from the next time it asks the server.** The server's kamar.yaml is not there, but
  some of its settings already reach what the computer does by itself. `prompt_notes`, the notes each message brings,
  comes with `SessionRepo` as a session starts; `keepPromptNotes` keeps it, and `promptPick` (`cmd/kamar/hookprompt.go`)
  goes by it at each message, without asking. `ready_every` comes in `Claimed` with each request for work, and
  `Worker.readyEvery` (`internal/remote/worker.go`) says by it how often the computer readies its worktrees. The modules
  travel the same two ways, and with each task: in `Claimed` (`internal/api/worker.go`), for the computer's loops and
  for what kamar wrote there; in `SessionRepo` (`internal/api/sessionrepo.go`), for a session of Claude Code; and in
  `ClaimedTask` (`internal/api/worker.go`), for a task, which keeps to its end those it started with. Four things go on
  there today whatever the server's settings say: `agentFlags.factory` (`cmd/kamar/flags.go`) has `kamar mcp` run beside
  the agent of a task; `keepBrain` (`cmd/kamar/worker.go`) syncs the brain; `newHookCmd` (`cmd/kamar/hook.go`) answers
  with it a session that starts or is about to touch a file; and `installPlugin` (`cmd/kamar/plugin.go`) puts in the
  whole plugin. The computer keeps the last it heard, for when the server does not answer. An answer that says nothing
  of modules is an older server's, and leaves them on.
- **What kamar wrote for other programs goes by the modules too**: its plugin, its skills in the other agents, and the
  link to the brain of a repository or of the user's own settings. kamar serve and kamar worker compare the three with
  the modules that are on as they start and each time they read them, in kamar.yaml or in `Claimed`, so that a change
  made while they were stopped counts as well. So does a session that starts on a connected computer, with what
  `SessionRepo` brings, as `sessionRepo` (`cmd/kamar/sessionrepo.go`) does today with the plugin alone: nothing else
  would where kamar worker does not run, the case `newWorkerUpdateCmd` (`cmd/kamar/worker.go`) is there for. That
  session goes on as it started, and the next one has the change. They touch only what kamar wrote, put nothing where it
  was not, and keep what they took out, to put back that alone.
- **Turning a module off deletes nothing.** Its notes, pages and schedules are there when it comes back.
- **The old switches stay**, to adjust a module that is on. One that turned something off still does.
- **What needs a module that is off says so.** `librarian` needs `brain`. `automerge: safe` needs `briefs`, because
  `Lacks` (`internal/watch/automerge.go`) asks for a brief of its last commit. Settings refuses a change that leaves such
  a pair, and kamar says so as it starts with one written by hand, rather than never merging in silence.
- **`briefs` works without `brain`, and then neither reads nor proposes notes.** Today both happen whatever `brain.off`
  says. The decision notes of the project, `Strange.DecisionNotes` (`internal/strange/decisions.go`), reach the brief's
  agent by `Watcher.decisions` (`internal/watch/watch.go`), to say which one each decision goes against, and the
  questions by `Server.questionsOf` (`internal/api/pulldecisions.go`), which recommend changing what goes against one;
  and `Server.answerPull`, in the same file, has `Strange.ProposeDecision` (`internal/strange/decisions.go`) propose a
  note of each answer. With `brain` off:
  - Neither gets any note, not even for a brief written before. Then `Questions` and `ask`
    (`internal/watch/decisions.go`) cite none and recommend leaving every decision as it is, as they do today in a
    project with no decision notes. So `Server.DecideAlone` (`internal/api/pulldecisions.go`) leaves them all, and
    neither sends a task back to its agent nor drafts a comment for a note.
  - The user can still have a decision changed, which sends the task back or drafts the comment as today.
  - No answer proposes a note, since `Strange.KeepReviewed` (`internal/strange/review.go`) would not be there to settle
    it, and no option promises one: neither those of `ask`, nor the app's (`ui/src/strings/work.ts`), nor what the tool
    `answer_pull_decision` (`internal/mcp/tools.go`) and the setting `pull_decisions.mode`
    (`internal/settings/options.go`) say of themselves.
  - Proposals of notes from before wait, out of sight, until the module is back.
- **`releases` works without `brain` too.** What is left to do for the next release then leaves out the notes that wait
  for it, which `Server.releaseNotes` (`internal/mcp/nextrelease.go`) reads today.
- **`releases` works without `briefs`.** Today `Watcher.NotesNext` (`internal/watch/watch.go`) needs them three times
  over: it writes the notes only of a repository whose `briefs` setting has kamar brief on its own, by `Automatic`;
  waits up to an hour for the brief of each pull request, by `Watcher.briefed`; and takes from it what `ReleaseInput`
  gives the agent, all in the same file: what the pull request does, why, its areas and its risks. With `briefs` off:
  - The repository's `briefs` setting still says whose notes are written with nobody asking, as an old switch that
    turned something off still does: those of a private repository, unless it says `ask`, and of a public one only with
    `auto`, since anyone may write there what the agent reads. Its text in Settings says that it is then for the notes
    alone. The rest are written only when the user asks for them in the panel of a release, `Release`
    (`ui/src/app/ThingPanel.tsx`), which calls `Server.writeNotes` (`internal/api/releases.go`), as today.
  - They wait for no brief, and use none written before.
  - The agent gets the title and the description of each pull request, which `releaseTemplate`
    (`internal/factory/release.go`) already falls back to for one with no brief, and is told to give no risks but those
    a description names.
- **The next release works without `briefs` too, and says what it lacks.** `Server.nextRelease`
  (`internal/mcp/nextrelease.go`), what `get_next_release` answers, takes from the brief of each pull request what it
  does, why, its areas, its risks and what to check. `Server.ReleaseDigests` (`internal/mcp/releasedigest.go`) gives the
  medium and high risks to `what_happened` and to the notices, and `Server.releaseReason`
  (`internal/api/releasenews.go`) sends one as a high risk comes in. With `briefs` off:
  - What does not come from a brief goes on: the pull requests, the sections and files to see to, the checklist, and the
    notices `Server.releaseNews` (`internal/api/releasenews.go`) sends on the day of the week, or when too many pull
    requests wait or for too long.
  - No brief is used, not even one written before, and no notice tells of a high risk. With the risks of some pull
    requests and not of others, the list would look whole. What shipped is told without them too: `Server.releaseView`
    (`internal/mcp/tools.go`), for `list_releases` and `what_happened`, and `kamar releases` (`newReleasesCmd`,
    `cmd/kamar/watch.go`) give today what each pull request does and why, from its brief, and then only its title. So
    does the panel of a release in the app, by `Server.release` (`internal/api/releases.go`).
  - kamar says so. `get_next_release`, the `next_releases` of `what_happened` and every notice of a next release say
    that nobody looked at its risks because `briefs` is off, and not an empty list, which reads as no risks. Settings
    says it as the user turns `briefs` off with `releases` on, and kamar as it starts with a kamar.yaml written by hand.
    It refuses nothing, unlike with `automerge: safe`: that one would never merge, and this one is of use without the
    risks.
  - Once the module is back, what merged while it was off is still not looked at, and kamar says so. It keeps when
    `briefs` was turned off and when it came back, with `Store.SetFlag` (`internal/store/flags.go`). Of the pull
    requests that merged in between and wait for their release, `get_next_release`, `next_releases` and the notices name
    those with no brief of the last commit they merged with, by the `SHA` of `Brief` (`internal/factory/brief.go`),
    beside what an older one says. Where the module was never off there are none, and nothing changes.
  - It launches no agent it would not launch today. Of the merged ones, `Watcher.Wanting` (`internal/watch/watch.go`)
    gives those with no brief of the last 14 days, `Watcher.since` (`internal/watch/watch.go`), and the rest stay named.
    Nor does it tell more: `Server.releaseReason` (`internal/api/releasenews.go`) tells of a high risk once for each
    pull request. To brief the rest, or to tell again, would also change what those with everything on have and spend,
    so it is the last step, which goes in only if the user asks for it.
- **`releases` catches up as it comes back.** It then records every tag since the last release it has, once, while
  `Watcher.releases` (`internal/watch/watch.go`) leaves out today those of more than 14 days ago: what shipped with the
  module off would seem to wait. With no release recorded, and on every other pass, the 14 days stay.
- **What two modules use goes on while either is on.** On each pass `Watcher.ci` (`internal/watch/ci.go`) asks GitHub
  for the runs of Actions on the main branch of a repository released with tags or on each merge, and keeps how they
  went. The next release reads it, in `Server.nextRelease` (`internal/mcp/nextrelease.go`), and so does the guard on
  CI, `Runner.ciOf` (`internal/guard/ci.go`), which sees nothing without it; `status` (`internal/mcp/tools.go`) shows it
  as the `ci` of each repository. It goes on with `releases` or `automations` on. With both off kamar does not ask, and
  `status` has no `ci`, not even the last one kept. With `releases` off it reads every repository, whatever its
  `release` says in kamar.yaml: `Watcher.Sync` (`internal/watch/watch.go`) skips today one with a `release.branch` that
  does not ship on each merge, where the guard sees nothing, and that setting is of a module that is off, so Settings
  does not offer it then.
- **What already happened keeps its name, whatever is on.** Where a task came from, in `From`
  (`ui/src/app/WorkParts.tsx`); the runs of its session, in `TaskSession` (`ui/src/components/work/TaskSession.tsx`);
  the releases, the failures a guard ran again and the times the brain was gone through that the history has, in
  `eventOf` (`ui/src/app/HistoryRows.tsx`); and what each part cost, in `Cost` (`ui/src/app/Performance.tsx`), where
  `costOfWeek` (`internal/api/performance.go`) adds what `learn` and `notes` spent in one part, so that the parts add up
  to the total.
- **Nothing changes with everything on.** An installation in use updates and has the same agents, notices, answers and
  pages as before each step, the last one apart. Each step has a test of it, beside those of its own *Done when*.

### Steps

Each is one task, in this order. None depends on the steps of the first plan. The last one is optional.

1. **Add the `modules` block, with nothing obeying it yet.** In `config.Config` (`internal/config/config.go`), in the
   catalogue of Settings (`internal/settings/options.go`) and in `status`. *Done when* tests show that a data folder
   with tasks and no block has every module on, that an empty one has them all off, that starting kamar writes no
   `modules` block in kamar.yaml, and that Settings refuses the two pairs above with a text that says what to change.
2. **Send the modules to the connected computers**, in the three answers of the rule above. *Done when* a test with a
   worker connected to a server shows that it hears of a module turned off in its next request for work, in its next
   task and in the next session of Claude Code, still knows it after starting again with the server away, and takes
   every module as on from a server that does not say.
3. **Say which modules are on, and take the settings of one that is off away with it.** `Server.frame`
   (`internal/api/frame.go`), which every page of the app has, says which are on, for what the app says by itself when a
   field is missing; the next four steps go by it. And the texts of the settings are the server's: `rowsOf`
   (`ui/src/app/settingsRows.ts`) draws those of `Options` (`internal/settings/options.go`) and `agentTexts`
   (`internal/settings/agents.go`), which `settingsSeen.setting` (`internal/api/settings_window.go`) gives it, and
   `getSettings` (`internal/mcp/settings.go`) gives the same to `get_settings`. So this catalogue says which module each
   setting is of. With it off, neither the window nor the tool gives the setting, but for the one that turns the module
   on, and `set_setting` answers which module that is:
   - `releases`: `notify.on.releases` and those of `notify.release`.
   - `briefs`: those of `pull_decisions`, `brief_wait`, `briefs_per_day` and those of `agents.briefs`.
   - `brain`: `learn`, `learn_notes`, `review_notes`, those of `brain` but the one below, `prompt_notes` and `note_use`,
     those of `agents.notes` and `agents.fix_notes`, and `strange.model` and `strange.effort`, which are of the brain's
     agents.
   - `librarian`: those of `librarian` and of `agents.librarian`, and `brain.most_read`, which only `Strange.keepShelf`
     (`internal/strange/librarian.go`) goes by.
   - `automations`: `error_trackers`, `notify.on.start`, which only a scheduled task sends (`newsPass.backlog`,
     `internal/api/news.go`), and `notify.on.other_guards`.

   The rest are the core's, and stay. Those whose texts speak of a module name only the ones that are on, in both
   languages, and so do the names `rowsOf` gives their groups. Read one by one, they are:

   - `agents.strange.model` and `agents.strange.effort`, of kamar's own agents and not of the brain's: today «the notes
     of a release and the reading of a new repository», which is `RunDetect` (`internal/factory/runs.go`) and stays.
   - `agents.learn.model` and `agents.learn.effort`, with what a piece of work learned. They stay because the text of a
     pull request is written with them, `RunDescribe` (`internal/factory/runs.go`), and with `brain` off they speak of
     that alone.
   - `strange.language`, with the briefs, the notes and the pages of the releases; and `strange.zone`, with the
     librarian and the scheduled tasks.
   - `notify.off`, with the releases and the guards; `notify.on.pull`, with the decisions of a brief; and
     `notify.on.report`, with the scheduled tasks and the guards.
   - `notify.on.serious`, with an error in production that is new, comes back or bursts. Only a guard on errors tells of
     one, `happening.typ` (`internal/api/notify.go`), so with `automations` off it speaks only of the key kamar cut, the
     other thing it is for.

   The settings of a module that is on do the same when their text names another: `pull_decisions.mode`, of `briefs`,
   promises a note of the brain; and, of `brain`, `review_notes` speaks of what was decided on pull requests and of the
   librarian's fixes, and `strange.model` of the librarian.

   *Done when* a test fails for a setting of the catalogue that does not say its module, or that it is the core's, and
   for a text that names a module and does not say which, in either language. With each module off alone, and with all
   of them off, neither the settings nor `get_settings` give one of its settings nor a text that names it, and
   `set_setting` of one says which module to turn on. Among others: with `automations` off, `notify.on.serious` is
   offered and speaks of no error in production; with `briefs` and `releases` off, `agents.strange.model` speaks only of
   reading a new repository; and with `librarian` off alone, the model of its agent is gone and those of the brain are
   not. And `Server.frame` says the modules that are on, and with all on every setting and text is today's.

Steps 4 to 7 take what the core's pages say of a module away with it, one module each. They go before its tools and its
fields, steps 8 and 10 to 13, as a new installation has the modules off from the first step, and its app would speak of
them until the last one. The app draws most of its pages from one answer the server makes for each: `Server.getBoard`
(`internal/api/board.go`), `Server.getPrs` (`internal/api/prs.go`), `Server.getHistory` (`internal/api/history.go`),
`Server.getPerformance` (`internal/api/performance.go`) and `Server.settingsWindow` (`internal/api/settings_window.go`).
The panel of a piece of work comes from `Server.getWork` (`internal/api/work.go`), with what `get_task` and `get_pull`
answer in it. A module that is off leaves those answers. In the four, that **the pages hold without a module** means
that tests of the server and of the app draw every page of the core, the panels of a pull request and of a task, and the
settings of a repository, with that module off alone, with all of them off, and also without the fields that its step
among 10 to 13 takes out: none fails, none asks for a route of the module, and no text of the app that the tests keep as
the module's shows, but for what already happened, as the rule above says. With all on, each is as today.

4. **Take `releases` out of the core's pages.** `Shipping.Of` (`internal/mcp/shipping.go`), which the board, the pull
   requests, the history and the figures go by, says that what merged after the last release kamar has waits for the
   next one. With the module off none is recorded, so as the code is today all of it would read «To release»
   (`ui/src/strings/history.ts`) for ever.
   - With the module off, `Shipping.Of` says of every merged pull request that it merged, and no more. So the rows of
     `historyRowOf` (`ui/src/app/prsView.ts`) and the cards of `EndedAs` (`ui/src/app/BoardBits.tsx`) say neither that one is in
     production nor that it is to be released, and `Filters` (`ui/src/app/HistoryFound.tsx`) offers neither. Nor does a card
     say «Merged, not released» (`ui/src/strings/board.ts`), as it does today of all that merged and is not in
     production, but that it merged.
   - The figures count to the merge and not to production. Whether a piece of work counts is up to
     `historyReads.measured` (`internal/api/performance.go`), which calls `performanceWork.time`, in the same file, only
     when `Shipping.Since` (`internal/mcp/shipping.go`) gives a date; and that one gives none unless `Shipping.Of` says
     production. With the change above alone, the figure would be empty. So, with the module off, `Shipping.Since` gives
     the date of the merge of each one that went into the main branch of its repository, or into the one it publishes
     from, and still none for one that went into another. The stretch from the merge to the release is then not there,
     and the name of the figure, «From issue to production» (`ui/src/strings/perf.ts`), says that it ends with the
     merge.
   - In the settings of a repository, `Rest` (`ui/src/app/ProjectRest.tsx`) has no group of production.

   *Done when* the pages hold without `releases`; a pull request that merged after the last release recorded reads as
   merged, on the board, in its list and in the history; and the figures of a week with two pieces of work that merged
   in it, one in a repository with releases from before and one in a repository with none, count both, from their issue
   to their merge, and leave out one that merged into the branch of another pull request.
5. **Take `briefs` out of the core's pages.** As the code is today, `Facts` (`ui/src/app/WorkParts.tsx`) would say of
   every pull request that its risk is «Not read yet» (`ui/src/strings/detail.ts`).
   - The panel of a pull request has its description in the place of the brief, as `Summary`
     (`ui/src/app/WorkParts.tsx`) does today with none, and that of a task what its agent said. `Facts`, in the same
     file, has no risk, `Before` only the pull requests that touch the same files, and `Decisions` nothing; and
     `AskBrief` (`ui/src/app/PullParts.tsx`) does not offer one.
   - `lineOf` (`ui/src/app/prsView.ts`) has no sentence of it, and no card has a `Risk` (`ui/src/app/BoardBits.tsx`). What
     a pull request lacks to merge by itself, which `missOf` (`ui/src/app/prsView.ts`) puts in words in the list and in the
     figures, is the module and not its brief. `inboxReads.waits` (`internal/api/waits.go`) puts no decision of a pull
     request among what waits for the user.
   - In the settings of a repository, `Alone` (`ui/src/app/Projects.tsx`) does not list a brief of the last commit among
     the conditions: it says that merging by itself needs the module, as the rule above does; and `Rest`
     (`ui/src/app/ProjectRest.tsx`) keeps the `briefs` setting only with `releases` on, for the notes.
   - In the figures, the row of `briefs` is gone, in every week. Today `historyReads.agentsOf`
     (`internal/api/performanceagents.go`), whose rows `Agents` (`ui/src/app/Agents.tsx`) draws, gives it only in the
     week of today, for the pull requests open now, and with no cost: `Brief` (`internal/factory/brief.go`) has no date,
     so what one cost is of no week.

   *Done when* the pages hold without `briefs`, with the panels of an open and of a merged pull request, with a brief
   from before and with none, that of its task, the board with a decision from before, and the figures of the week of
   today and of one before, with a pull request still open that has a brief, among them; and the settings of a
   repository offer `briefs` with `releases` on and not with both off.
6. **Take `brain` and `librarian` out of the core's pages.**
   - The panel of a task has no `Notes` (`ui/src/app/WorkParts.tsx`), neither those its agent was given nor those it
     learned; and that of a proposal, `ProposalPanel` (`ui/src/app/ProposalPanel.tsx`), shows none, also when it goes
     with an issue.
   - `Search` (`ui/src/app/Search.tsx`) neither looks for notes nor says it does; and `PerformancePage`
     (`ui/src/app/Performance.tsx`) has no way to whether the notes serve.
   - In the figures, `historyReads.agentsOf` (`internal/api/performanceagents.go`) has no row of `notes`, but in a week
     that paid for it. That of `learn` stays, as the text of a pull request is written with it: its name and its figures
     speak of that text, and of no note.

   *Done when* the pages hold without `brain`, and without `librarian` alone, with the panel of a task that learned
   notes, that of a proposal of an issue with its note, the search, and the figures with weeks from before that paid for
   the notes among them.
7. **Take `automations` out of the core's pages.** `Search` (`ui/src/app/Search.tsx`) asks for neither the schedules nor
   the guards; `Stopped` (`ui/src/app/NewShell.tsx`) counts no guard; and `Connections`
   (`ui/src/app/SettingsConnections.tsx`) has no `Trackers`, in the same file. *Done when* the pages hold without
   `automations`, with a guard kamar had stopped, a schedule and an error tracker from before among what they draw; and
   a task that a schedule made still says so in its panel.
8. **Take the tools, the routes and the sections of a module away with it.** Those of `desktop_app` too,
   `Server.desktopApp` and `Server.downloadDesktopApp` (`internal/api/api.go`), which is all there is to turn off of it.
   *Done when* with every module off `tools/list` gives the 40 tools of the core, a tool or a route of one that is off
   answers which module to turn on, the app shows no link to it, and Settings does not offer the Windows app; and with
   all on, the list is today's.
9. **Take the commands of a module away with it.**
   - Those of `automations`, `kamar schedules`, `schedule`, `guards` and `guard`; of `releases`, `kamar releases`; and
     of `brain`, `kamar note`, `check`, `tags`, `tidy`, `link`, `skills` and `brain`. They answer which module to turn
     on, with two exceptions. Three go on with `brain` off: `kamar note search` and `kamar note show`, when `--brain`
     names the copy of a task, `TaskBrainDir` (`internal/factory/filenotes.go`), as the hook of its notes does, because
     `Factory.searchNote` (`internal/factory/filenotes.go`) has the agent run them and only a task that started with the
     module on has that copy; and `kamar link --remove`, as it is what takes Claude Code's memory out of the brain. And
     one keeps quiet: `kamar precheck` (`newPrecheckCmd`, `cmd/kamar/precheck.go`), which each commit runs where the
     user put it in, says nothing, not even which module to turn on, and lets the commit through.
   - Those of the core that do a module's work. `kamar sync` (`newSyncCmd`, `cmd/kamar/watch.go`) reads the pull
     requests and the releases, and then launches the agents of the briefs. Without `briefs` it launches none, says
     nothing of how many want one and, given `--briefs`, answers which module to turn on; without `releases` it reads no
     tags. `kamar prs` and `kamar pr` (`listPull` and `showPull`, `cmd/kamar/watch.go`) go on without `briefs`, with no
     line about it: neither what a brief from before says, nor «no brief yet: kamar sync writes it».

   *Done when*, with each module off, its commands answer which one to turn on, but for the three above; a commit that
   runs `kamar precheck` goes through with nothing printed, also when it touches a file a note of the brain cites;
   `kamar sync` launches no `claude` and reads no tags; and `kamar prs` and `kamar pr` say nothing of the brief of a
   pull request that has one, nor send to `kamar sync` for one that has not.

Steps 10 to 13 take the fields of a module out of what the core's tools answer: `status` and `what_happened` (`status`
and `whatHappened`, `internal/mcp/tools.go`), `get_task` (`getTask`, `internal/mcp/tools.go`), `get_metrics`
(`getMetrics`, `internal/mcp/metrics.go`), `list_pulls` and `get_pull`. The fields of a module that is off are not
there, rather than empty, which reads as nothing to tell. What a task says of where it came from, a schedule or a guard,
stays: it is of the task. In the four, that **the answers hold without a module** means that tests ask those six tools
for all they give, with what every module kept from before, and find none of its fields with it off alone nor with all
of them off, and all of the others' with it off alone; and that the app draws the core's pages with what the server
answers in each case.

10. **Take the fields of `releases` out of the core's tools.** `latest_releases`, `releases_held` and the `on_merge` of
    each repository in `status`, `releases` and `next_releases` of `what_happened`, and the release each pull request
    went out in. *Done when* the answers hold without `releases`.
11. **Take the fields of `briefs` out of the core's tools.** `without_fresh_brief`, and of each pull request its brief,
    how fresh it is and its decisions. Nor is there the `brief` that `Lacks` (`internal/watch/automerge.go`) puts today
    in the `automerge` of each open pull request of a task whose brief did not read its last commit, whatever the
    repository's `automerge` says. Only the answer changes: `Assess` (`internal/watch/automerge.go`) finds none ready
    while `briefs` is off, so that with `automerge: safe` written by hand nothing merges with no brief, and `automerge`
    says that it waits for the module.

    *Done when* the answers hold without `briefs`, with an open pull request of a task among what they tell, and none
    says that one misses its `brief`; and kamar marks no pull request to be merged by itself, while one the user marked
    merges when it is ready.
12. **Take the fields of `brain` and `librarian` out of the core's tools.**
    - In `status` and `what_happened`: `notes_learned`, `notes_learned_by_outcome`, and the notes among the proposals,
      alone or with the issue of the defect they work around (`withNote`, `internal/mcp/tools.go`), which `get_proposal`
      leaves out too. The issue stays, and so does a task that adds a check: they are for the code, whoever proposed
      them. The user decides them as today, and the note of an issue they approve is written once the module is back.
    - In `get_task`: the `notes` the task learned (`taskView`, `internal/mcp/tools.go`), the `decisions` of the brain
      each review judged by (`reviewView`, `internal/mcp/tools.go`) and the `note` a finding repeats (`Finding`,
      `internal/factory/review.go`).
    - In `get_pull`, with `briefs` on: the `against` and the `follows` of each decision of the brief (`BriefDecision`,
      `internal/factory/brief.go`), which `briefView` (`internal/mcp/tools.go`) gives as they were written, and, of each
      question about one (`pullDecisionView`, `internal/mcp/tools.go`), the `cites_note` and the `proposal` of a note
      its answer made.
    - In `get_metrics`, where `notes_kept: 0` would read as none kept: `notes_kept` and `notes_stale` of each week and
      task (`Summary` and `Task`, `internal/metrics/metrics.go`), `notes_received` of each task, and `brain` (`Report`,
      `internal/metrics/metrics.go`), with the argument that asks for it. Of the agents `learn` and `notes`, the
      `counts` and the `latest` (`AgentsOf`, `internal/metrics/agents.go`), which name the notes and today say `nothing`
      of a task that only described its pull request, and the `verdicts` (`ConfigsOf`, `internal/metrics/configs.go`).
      Their runs and what they cost stay.
    - `librarian_runs` of `status`, which is of `librarian`.

    *Done when* the answers hold without `brain`, and without `librarian` alone; with `brain` off and `briefs` on, no
    answer has the name of a note the tasks were given, learned or repeated, nor of one that a brief from before says a
    decision goes against or follows, nor the proposal of a note an answer made; and an issue proposed with its note is
    shown without it and created when approved, and the note is there once the module is back.
13. **Take the fields of `automations` out of the core's tools.** `guard_notices` of `status` and, among its `alerts`,
    those of the guards, `store.AlertGuard`, which `Server.alerts` (`internal/mcp/guards.go`) gives today for each guard
    there is. The alerts of the core stay. *Done when* the answers hold without `automations`, with a guard that was
    stopped with its alert among what they tell, and an alert of a pull request whose base moved is still there.

14. **Take what kamar says of a module to an agent away with it.**
    - The instructions `instructionsFor` (`internal/mcp/mcp.go`) gives every session. They name tools, and also tell
      what a module does: that kamar follows every release, and has decisions of pull requests, in `instructionsHead`,
      and how the notes of the brain are settled, in `instructionsTail`, in the same file. So do the descriptions of
      tools that stay, such as `list_pulls` and `get_pull` (`internal/mcp/tools.go`) of the brief. Each sentence goes
      with its module.
    - The skills of the plugin that serve the core too. `strange` (`plugin/skills/strange/SKILL.md`) names tools of
      `automations`, `releases` and `brain`; `define-issue` (`plugin/skills/define-issue/SKILL.md`) has the session look
      in the brain, with `search_notes` or `kamar note search`; and `investigate-error`
      (`plugin/skills/investigate-error/SKILL.md`) searches it with `kamar note search` and proposes a note. They are
      the same files whatever is on, so they say it for a session that has the brain or the tool. `maintain-brain`
      (`plugin/skills/maintain-brain/SKILL.md`) is of the brain alone and leaves with it, in the steps of the plugin and
      of the skills; until then the commands it uses say which module to turn on.

    *Done when* with every module off, the instructions to each kind of client are, whole, those of a text kept in the
    repository, which speaks of no brief, release, page, schedule, guard nor note of the brain, and neither do the
    descriptions of the 40; with all on, the instructions are today's; and with each module off alone, a test finds no
    name of its tools or commands in the instructions nor in the descriptions of the tools left, nor in those three
    skills outside what they say of a session that has them.
15. **Turn off `pages`.** *Done when* with it off the prompt of a task says nothing of pages, its agent gets no MCP
    server when its repository has none of its own, and its pull request links none, for a task of the server and for
    one of a connected computer; and the pages published before are there, with their comments, once the module is back.
16. **Turn off `librarian`, and what `brain` does by itself on the server.** The loops of `internal/strange` and their
    alert. *Done when* no loop of `internal/strange` launches an agent in a day of a test's clock with `brain` off, and
    only the librarian's does not with `librarian` off; and an alert of the reviewer of the notes from before is gone
    from `status` and from the app.
17. **Have a task go without `brain`.** *Done when* a test with a `claude` that counts its runs shows that those of a
    task, from its issue to its pull request, are only plan, implement, verify, review and describe, and that its
    prompts carry no notes; it proposes neither a check nor an issue from what it learned; the planner gets no folder of
    notes and its prompt names neither one nor the brain, on the server and on a connected computer, also with `learn`
    on; with the module off the figures give what describe cost by its own name, and not as the part of learn, where
    `costOf` (`internal/metrics/cost.go`) adds it today; and in a task that was running, `kamar note search` and the
    hook still answer from its copy until it ends.
18. **Turn off what `brain` does by itself on a connected computer.** *Done when*, on one with a copy of the brain, it
    neither fetches nor sends notes, its tasks run no learn and get no hook of notes, a session of Claude Code gets
    none, and the copy is there, and syncs, once the module is back.
19. **Take Claude Code's memory out of the brain while `brain` is off.** In the repositories linked to it, and in the
    user's own settings with `kamar link --global`: kamar takes out the `autoMemoryDirectory` that points to a folder of
    the brain, and only that one, which `kamar link --remove` does not look at today; keeps which it took out; and puts
    those back once the module is on. A session that was open goes on with the brain until it ends.

    It looks for the global link in every folder of Claude Code's configuration, as `Keeper.read`
    (`internal/account/keeper.go`) does for the accounts: `~/.claude` and each `~/.claude…`, which `Discover`
    (`internal/account/known.go`) finds, and those worker.yaml and kamar.yaml name; and also in the one of the session
    that looks and in the one `kamar link --global` wrote in, which it keeps from this step on. The folder
    `claudeConfigDir` (`cmd/kamar/link.go`) gives is not enough. It is that of `CLAUDE_CONFIG_DIR`, the user's own when
    they run the command, and kamar changes it for itself to the one its agents run with: `useClaudeConfig`
    (`cmd/kamar/worker.go`) and `UseForTasks` (`internal/account/known.go`).

    *Done when*, on the server and on a connected computer, a linked repository no longer points Claude Code to the
    brain, and does again once the module is back, while one the user pointed elsewhere or unlinked stays as it was; the
    same with the global link made in `~/.claude` while `claude_config` names another folder; and the same on a
    connected computer where no `kamar worker` runs, once a session has started after each change.
20. **Have `briefs` work without `brain`.** *Done when*, with `briefs` on, `brain` off and a decision that goes against
    a note: the prompt of the brief carries no notes; the question cites none, recommends leaving it and promises no
    note, in the app and by MCP; kamar alone leaves it, with no new round of the task; and an answer, the user's or
    kamar's, is kept and leaves no proposal.
21. **Turn off `briefs`.** kamar keeps from this step on when it was turned off and when it came back, for step 25.
    *Done when* with it off nobody's pull request gets a brief nor a decision, and the CI of a task's pull request that
    fails, or its conflict with the base, still sends its agent back; and the two times are kept, also when kamar.yaml
    was changed by hand while kamar was stopped, and with the module off since the start.
22. **Turn off `automations`.** *Done when* with it off a schedule that was due makes no task, neither then nor all at
    once when the module comes back; no guard looks at anything nor reads an error tracker; and the guard on CI finds a
    main branch that broke while it was off once it is back.
23. **Turn off `releases`.** *Done when* with it off a pass of the watcher fetches no tags and writes no notes, and no
    notice of a release goes out. With `automations` on, the pass still asks for the runs of Actions of the main branch
    and the guard on CI finds one that broke, also in a repository with a `release.branch`; with both off it does not
    ask, and `status` gives no `ci`. And a tag that came out with the module off, more than 14 days before it came back,
    is recorded on the first pass, and what it carries does not wait for the next release.
24. **Write the notes of a release without `briefs`.** *Done when*, with `releases` on and `briefs` off, a release that
    just went out in a private repository gets its notes on the first pass, from the titles and descriptions of its pull
    requests and with no run of a brief; and that of a public one, or of one with `briefs: ask`, gets none until the
    route of `Server.writeNotes` (`internal/api/releases.go`) is called.
25. **Tell of the next release, and of those before, without `briefs`.** *Done when*, with `releases` on, `briefs` off
    and a pull request of the next release that has a brief from before with a high risk: no notice goes out for it; the
    notice of the week, `get_next_release` and `next_releases` say that nobody looked at the risks, give nothing of that
    brief and keep the whole checklist; `list_releases`, the `releases` of `what_happened` and `kamar releases` give the
    title of each pull request that shipped and nothing of its brief; and Settings says so as `briefs` is turned off.
    Once it is back, that risk is told, once; and two that merged for that release with the module off are named among
    those nobody looked at: one more than 14 days ago with no brief, and one with a brief from before that got a push,
    named beside what that brief says. No agent starts for either, while one merged a week ago with no brief gets it in
    a private repository, as today, and is named no more. In an installation where `briefs` was never off, with two like
    those, the answers and the notices are the ones of today.
26. **Write the plugin by the modules.** `writePlugin` (`cmd/kamar/plugin.go`) leaves out the mod with
    `claude_code_mod` off and the skill `maintain-brain` with `brain` off. The version it gives the plugin is today the
    plugin's own and kamar's, and `pluginStale` (`cmd/kamar/sessionrepo.go`) compares just that, so it would take a
    plugin with the old mod for a good one: the version names the modules left out too, and is today's with none, and
    `pluginStale` compares it with those off now. kamar serve and kamar worker, where nothing asks it today, ask only
    whether the modules are the same, when the rule above says; a session that starts on a connected computer asks both,
    as after an update today. Where kamar never wrote the plugin it answers no, as today, so none is installed.

    *Done when*, on the server and on a connected computer, turning the mod off, with no command of the user, changes
    the plugin's version, and the next session of Claude Code, by what it says it loaded as it starts, has the skills
    and the MCP server and no mod; turning it on brings the mod back; the same with `brain` and `maintain-brain`; the
    same once kamar serve starts, when kamar.yaml was changed by hand while it was stopped; and the same on a connected
    computer where no `kamar worker` runs, in the session after the one that finds the change. A computer with no plugin
    of kamar's still has none.
27. **Write the skills of the other agents by the modules.** Codex, OpenCode and Cursor get them from
    `agentSetup.skills` (`cmd/kamar/setup.go`), which writes those kamar carries and leaves there one it no longer does,
    with `kamar setup --remove` too; and nothing runs `kamar setup` again by itself. In this step it leaves out
    `maintain-brain` as well with `brain` off, and takes away every skill with kamar's mark, `skillMark`, that is not to
    be there.

    When the same rule says, kamar serve, kamar worker and a session that starts on a connected computer redo the skills
    if the modules are not those they were written for, and nothing else: with `agentSetup.skills`, in the folders of
    skills where one carries the mark, and where a skill of kamar's that the user deleted stays out. They do not run
    `kamar setup`: `agentSetup.run` (`cmd/kamar/setup.go`) also writes the MCP entry and the hooks, so it would put back
    those the user took out by hand; and it goes by `CODEX_HOME` and `XDG_CONFIG_HOME`, which may not reach a service,
    so it would make another configuration in `~/.codex` or in `~/.config/opencode`. Of the folders of skills only
    OpenCode's moves, with `XDG_CONFIG_HOME`: `kamar setup` keeps the one it wrote in, and one moved before this step
    waits for the next `kamar setup`.

    *Done when*, on the server and on a connected computer, turning `brain` off, with no command of the user, takes
    `maintain-brain` out of the folders of the three agents, and turning it on puts it back; the same once kamar serve
    starts, when kamar.yaml was changed by hand while it was stopped; and the same on a connected computer where no
    `kamar worker` runs, once a session has started. In all of them the MCP entry and the hooks of the three are, byte
    for byte, as they were, with none the user had taken out, and there is no new `~/.codex` when Codex was set up with
    a `CODEX_HOME` the service does not have. An agent never set up still has nothing of kamar's, and a skill of the
    user's with one of those names stays.
28. **Tell it to someone new.** The README explains the core first and each module in a line with its key; the first
    start of the app asks for a repository and its tests and says what else can be turned on. *Done when* a new
    installation goes from nothing to its first pull request with only what the README says under «Get started», and no
    module on.
29. **Optional: brief what nobody looked at, and tell of its risks.** Not needed to turn anything off, and it changes
    what those with everything on have: it launches an agent, on their plan, for pull requests kamar leaves alone today,
    and sends notices it does not send. So it goes in only if the user asks for it, knowing that; without it, the plan
    is whole with the 28 before.
    - kamar briefs every pull request that waits for its release and nobody looked at as it merged: those with no brief,
      and those whose brief read another commit than the last one merged, `BriefSHA` against the `HeadSHA` of `Pull`
      (`internal/store/pulls.go`). Today `Watcher.Wanting` (`internal/watch/watch.go`) leaves out the second, and the
      first after 14 days, also when the user asks for one; `Pull.Stale` (`internal/store/pulls.go`) looks only at the
      open ones.
    - The 14 days stop counting only where kamar knows what waits: with `releases` on, in a repository it briefs on its
      own and whose next release `Server.ReleaseDigests` (`internal/mcp/releasedigest.go`) gives, one that has a release
      recorded and does not ship on each merge. With none recorded, `NextPulls` (`internal/mcp/nextrelease.go`) takes
      every merged pull request for one that waits, and turning `briefs` on after months would launch an agent for each.
      Elsewhere the 14 days stay, for the two kinds, but for one the user asks for. And `releases` catches up before
      `briefs` does.
    - Those nobody looked at are named wherever they are, also where the module was never off: its turn may not have
      come, its repository may be briefed only when asked, or the brief failed. In that last case `Server.nextRelease`
      (`internal/mcp/nextrelease.go`) leaves out today what the older one says, its risks too, and then gives it.
    - A high risk is told again when another brief gives one. `Server.releaseReason` (`internal/api/releasenews.go`)
      keeps today only the number of each pull request it told of, so one in the commits nobody looked at would never be
      told. It keeps the commit its brief read too, the `SHA` of `Brief` (`internal/factory/brief.go`): hearing twice of
      one that is still there is better than not hearing of a new one. The `BriefSHA` of `Pull`
      (`internal/store/pulls.go`) does not serve, as it moves with a brief that failed too. What it told before kamar
      kept the commit counts as told of the brief the pull request has then, so an update tells nothing again.

    *Done when* the two pull requests of step 25 get their brief with nobody asking in a private repository, and only
    when the user asks in a public one, and a high risk of it is told then, once, also when the brief from before had
    one that was told already. When the new brief fails, the one from before is still told beside, and no notice goes
    out again for its risk, nor after an update of kamar for a risk told before it. With nobody asking, no agent starts
    for one merged more than 14 days before in a repository with no release recorded, nor in any with `releases` off.
    And a tag that came out with `releases` off is recorded before any brief is written.
