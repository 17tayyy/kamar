# The agents' boundary: threat model and plan

What each of kamar's agents may read, write, run and reach today, what an agent that reads someone else's text could
do with that, what the Claude Code sandbox closes when tried on a real machine, and the steps to close the rest,
in order. Nothing here changes how agents are launched: that is what the steps at the end are for.

Every statement about what kamar does cites the file and the function that does it. The tests were run on
2026-12-08 with Claude Code 2.1.337 on Linux (WSL2, kernel 6.6), with `claude -p --model haiku`, or with
bubblewrap directly where the model would not run the command.

## In short

- Every agent runs as the user who runs kamar, so it reads what that user reads: `~/.ssh`, `~/.aws`, `~/.config/gh`,
  `~/.config/kamar` (the GitHub token and the worker's token for kamar's server), kamar's data folder, Claude Code's
  own login and `~/.docker/config.json`. Its commands reach any host. What kamar cleans is the environment, not the
  files nor the network.
- The Claude Code sandbox, given in `--settings`, closes both for the agent's terminal: with the whole home denied and
  the toolchains allowed back, `go test`, `uv run pytest` and `npm test` pass and no credential is readable. It needs
  bubblewrap and socat on the computer, per-task caches for the toolchains, and Write and Edit permission rules with
  paths, because the sandbox only covers the Bash tool.
- A secret that names its hosts in `kamar.yaml` no longer reaches the task: it gets a marker, and a proxy of kamar's
  puts the value in. The others still arrive in the environment
  ([Secrets the agent cannot read](security.md#secrets-the-agent-cannot-read)).
- The sandbox does not cover the gates and the setup, which kamar runs itself on code the agent wrote, with the
  task's secrets and full network.
- kamar runs the code of other people's pull requests only for the people the user chose, without secrets, hooks nor
  access to GitHub, but as the same Unix user and with the network
  ([Someone else's pull request](#someone-elses-pull-request)).
- Docker does not fit in the sandbox. Opening the Docker socket to it gives the agent the whole computer: a folder
  the sandbox hides is read through a container.
- The reviewer runs the hooks of the worktree it reviews (test 10), and a script of the task's agent can write them:
  it is the one reader kamar launches without `Untrusted`.
- Tasks are made today from text other people wrote (errors in an error tracker, CI logs, issues and their comments,
  other people's pull requests) and run with the same secrets and network as the user's own.

## What every agent shares today

| What | Today | Where |
| --- | --- | --- |
| Unix user | The user who runs `kamar serve` or `kamar worker` | `agent.Runner.Run` (`internal/agent/agent.go`) starts `claude` with `proc.Command`, with no other user |
| Environment | `HOME`, `PATH`, `LANG`, `TMPDIR`, `USER`, and `CLAUDE_CONFIG_DIR` | `proc.CleanEnv` and `proc.ClaudeEnvIn` (`internal/proc/proc.go`), used by `agent.Runner.Run` |
| Environment of a task's runs | The above, with a `TMPDIR` of the task's own, `tmp/<id>` in kamar's data folder, plus `Factory.Env`, the commit identity and the task's secrets | `Factory.withTemp` (`internal/factory/temp.go`) and `Factory.run` (`internal/factory/factory.go`): `slices.Concat(f.Env, f.Identity.Env(), secretEnv(t.Secrets), s.Env)` |
| Files | Everything the user may read and write | No sandbox nor path rules: `agentSettings` and `untrustedSettings` (`internal/factory/factory.go`) carry no `sandbox` key |
| Network | Any host | Same: no `sandbox.network` anywhere |
| Processes | Its own process group, inside `kamar.slice` with a memory limit when the worker or the server set it up | `proc.OwnGroup` (`internal/proc/proc_unix.go`), `proc.Command` and `proc.Start` (`internal/proc/confine.go`) |
| GitHub write token | Never in an agent's environment nor in a git that loads configuration or hooks an agent can write: kamar's own git reaches GitHub from a temporary bare repository with no hooks, no configuration of the worktree, the clone or the computer, and the worktree's objects; a credential helper that reads `KAMAR_PUSH_TOKEN` gives it to the host of the address alone. A proxy for that git comes from `HTTPS_PROXY`, not from `http.proxy` | `goAway` and `tokenFor` (`internal/repo/away.go`), `pushHelper` (`internal/repo/repo.go`); the worktree's push URL is `DISABLED` |

That git runs no hook and reads no filter, so kamar does not work with the files of Git LFS:

- A branch that brings new ones is not pushed, as the `pre-push` hook of Git LFS is what uploads their content: `Worktree.Push`
  (`internal/repo/repo.go`) names them and gives the command that pushes the branch with Git LFS, to run by hand:
  `git -C <worktree> push <url> <branch>`, with a `--force-with-lease` when the branch was rewritten since it was pushed. The
  address goes in it because `origin` pushes to `DISABLED` in kamar's clones. Files the repository on GitHub has already are no
  matter: when one of its branches is at a commit the clone lacks, kamar cannot tell which those are, so it pushes the branch and
  says the same only if GitHub refuses it.
- kamar's clone of a private repository on GitHub (`Sync`, `internal/repo/repo.go`) starts with only their pointers. A worktree of it
  downloads their content only when Git LFS is set up on the computer, and with the computer's own credentials, never kamar's token:
  without them, making the worktree may fail.

What sits in files that every agent can read today:

- `~/.config/kamar/github-token`, kamar's GitHub token (`github.TokenFile`, `internal/github/github.go`).
- `~/.config/kamar/worker.yaml` on a worker: the worker's `token` for kamar's server and the Cloudflare Access
  `access_id` and `access_secret` (`workerConfig`, `cmd/kamar/worker.go`). With that token anyone can claim tasks,
  and a claimed task carries its repository's secrets and GitHub token (`api.ClaimedTask`,
  `internal/api/worker.go`). So the worker's file stands for the secrets of every repository.
- On the server, the vault: the secrets of every repository sealed in `kamar.db` with the key `vault.key`, both in
  kamar's data folder (`vault.Vault`, `internal/vault/vault.go`; opened by `kamar.vault`, `cmd/kamar/assemble.go`). An
  agent on the server reads both.
- Kamar's data folder (`dataDir`, `cmd/kamar/main.go`, `~/.local/share/kamar` by default): the logs of every run of
  every task (`runs/<id>/`, written by `Factory.run`), the other tasks' worktrees and evidence, and the brain.
- The Claude Code login in `CLAUDE_CONFIG_DIR` (`.credentials.json`), which `proc.ClaudeEnv` hands on on purpose.
- Whatever the user keeps: `~/.ssh`, `~/.aws`, `~/.config/gh`, `~/.docker/config.json`, `~/.gitconfig`.

On this computer, from this very task's agent (`00-baseline-today.txt`, `02-check-without-sandbox.txt`):

```text
$ for f in ~/.ssh/id_ed25519 ~/.aws/credentials ~/.config/kamar/github-token; do test -r "$f" && echo "readable: $f ($(wc -c <"$f") bytes)"; done
readable: ~/.ssh/id_ed25519 (411 bytes)
readable: ~/.aws/credentials (116 bytes)
readable: ~/.config/kamar/github-token (94 bytes)
$ curl -s -o /dev/null -w "%{http_code}\n" https://example.com
200
```

### The repository's hooks

`agent.Spec.args` (`internal/agent/agent.go`) launches a `Spec.Trusted` run, one of the task's agent or of its
reviewer, with `--setting-sources user,project`, or `project` alone when `agents.harness.user_settings` of kamar.yaml
is off (`Spec.UserSettings`), and any other, `Untrusted` below, with `--setting-sources user`. Under `-p` Claude Code
asks no one whether to trust a folder, so with `project` among them the worktree's `.claude/settings.json` loads: its
hooks run as kamar's user before the agent reads anything, and its `env` reaches Claude Code. With `user`, the user's
own hooks run too, but `Factory.run` (`internal/factory/factory.go`) gives an untrusted run `untrustedSettings`,
which adds `disableAllHooks`, so none runs there. Today:

- The task's agent, its trial, learn, describe and consolidate (`workSpec`) are not `Untrusted`: the hooks in the
  worktree run, and the user's own unless `agents.harness.user_settings` is off. Those in the worktree come from the
  base, which is the user's code, but any change merged into the base, including one an agent wrote, can add a hook
  that runs in every later task. Within the task, a command that names `.claude/settings.json` is a permission Claude
  Code asks for, and `Spec.answer` (`internal/agent/permission.go`) denies it; but a script of the worktree that
  writes the same file runs without asking (test 10), and the task's next run loads it.
- Strange's own agents (`Strange.ask` in `internal/strange/librarian.go`, `Strange.fixNote` in
  `internal/strange/maintain.go`, `Strange.reviewChanges` in `internal/strange/review.go`) are `Untrusted`, so no
  project hooks, but their `settings` (`internal/strange/strange.go`) has no `disableAllHooks`: the user's own hooks
  run. They run in folders of kamar's data, not in a repository.
- The reviewer (`Factory.review` in `internal/factory/review.go`, `Factory.reviewReport` in
  `internal/factory/reportonly.go`) is not `Untrusted` either, so it runs with the same `--setting-sources` as the
  task's agent and `agentSettings`: the user's hooks run, unless that setting is off, and so do those of the worktree
  it reviews, a copy with what the task's agent just wrote: a `.claude/settings.json` the task's agent left there
  through a script (test 10) has its hook run in the reviewer, which is the one meant to judge that change. Kamar
  tells the reviewer of changes under `.claude/` (`checkFiles` and `isCheckFile` in `internal/factory/checks.go`),
  but a `SessionStart` hook has run by the time it reads that. Test 10 ran the reviewer as `Factory.review` built it
  then on such a worktree: the hook ran; with `Untrusted: true` it did not.

### Someone else's pull request

`Factory.reviewPull` (`internal/factory/pullreview.go`) is the one place where kamar runs code that someone other than
the user and its own agents wrote, before anyone merged it. It does so only for the people the user chose in
`reviews_of`, never for a bot, on the user's server or on a computer that takes the repository.

- **What runs**: the repository's `setup`, as the pull request leaves it, then the reviewer, with the task's terminal,
  which runs the tests of the pull request and its own, and `Factory.confirm`, which only reads.
- **What it does not get**: neither the `.claude` of the pull request nor its hooks, env or MCP servers
  (`--setting-sources user`, `disableAllHooks`, no `Trusted`); none of the project's secrets, with hosts or without,
  which kamar's server does not even hand the computer (`internal/api/readying.go`); no MCP server of the
  repository; and nothing of the user's for git and gh in its environment: no credential helper, no SSH, an empty
  folder for gh (`strangersEnv`).
- **What it may not do**: push, commit, make branches or use `gh` and `kamar` (`pullDenied`). kamar itself only reads
  GitHub for a review, and drops its worktree and any branch it left once it ends.
- **What it still reaches**: what any agent does, since there is no sandbox: the files the Unix user may read and any
  host. The denied commands are rules on what the agent types, not a wall for a script it runs. Whoever is chosen can
  have code of theirs run as that user, as if the user had checked out their branch and run its tests.

The `REVIEW.md` it follows is that of the base, not the pull request's, and the pull request's text goes marked as
something to judge and not to obey. Of the issues that text names, up to eight on GitHub and eight in Linear, it gets
only those of its project (`Watcher.linkedIssues`, `internal/watch/reviews.go`): on GitHub, those of the project's
repositories; in Linear, those of the team and project `kamar.yaml` gives one of them, though a repository of another
project has the same, or any when kamar has a single repository and it names no team (`Server.LinearText`,
`internal/api/ownissues.go`). Of the others it gets the reference the pull request wrote and nothing else, as of those
kamar could not read, and is asked to say it did not see them. One of Linear that is not there is not mentioned.

## Agent by agent

"Secrets" are the repository's secrets from the vault, as environment variables; "MCP" are the repository's MCP
servers, whose headers and env carry secrets too (`Factory.writeMCP`, `internal/factory/mcp.go`). Every run that
goes through `Factory.run` gets `Factory.Env` and the commit identity too. No agent has a sandbox nor a network
limit; "Bash" means the whole terminal as the user.

| Agent | Launched by | Mode and tools | Hooks | Secrets | Text it reads, and who writes it |
| --- | --- | --- | --- | --- | --- |
| Plan | `Factory.plan` (`internal/factory/plan.go`) | `dontAsk`; Read anywhere and Bash limited to `git diff/log/show/status/blame/ls-files`, `ls`, `cat`, `head`, `tail`, `grep`, `wc` (`reviewAllowed`, `readDenied` in `internal/factory/review.go`) | none (`Untrusted`) | yes, through `Factory.run` | The task's text, and for an issue its body and, from Linear, its comments (`Linear.IssueText`, `Linear.withComments` in `internal/intake/intake.go`): whoever may write in the issue |
| Task (implement, fix) | `Factory.runTask` with `workSpec`, through `Factory.implement` (`internal/factory/factory.go`) | `default` with kamar answering permissions (`agent.Spec.asks`, `Spec.answer` in `internal/agent/permission.go`), so what an `ask` rule of the settings that load catches is denied; Claude Code's default tools (`workTools`): the file tools in the run's folders, Bash whole, and the other tools kamar knows (`opened` and `settled`; a hook denies any other, `agent.OnlyKnownTools`) but those that take something out or leave work for later (`config.Outward`) and those `agents.harness.denied` of kamar.yaml names; `git push`, `.claude/` but its skills and the MCP servers not given are denied (`Spec.mayWrite`, `Spec.allowsRest`), and so is moving to another worktree (`config.DefaultDenied`). A subagent that asks for a worktree of its own gets it beside the task's, where the file tools reach too (`withSubtrees`, `internal/factory/subtrees.go`; `Spec.Worktrees`) | the repository's and the user's, whose settings load unless `agents.harness.user_settings` is off, plus kamar's notes hook; the other hooks of kamar's plugin do nothing in a task (`agent.InFactory`) | yes, and MCP: the repository's and those of the user's that `agents.harness.user_mcp` names | The task's text (the user's, a guard's, an issue's), the code, CI logs when kamar follows its PR (`Watcher.fixCI`, `internal/watch/follow.go`) |
| Trial (the end-to-end try) | `Factory.trial` (`internal/factory/trial.go`), same `workSpec` | same as the task | same | yes, and MCP: the repository's and those of the user's that `agents.harness.user_mcp` names | The repository's `verify` and the code; it starts the app, which may be Docker |
| Reviewer | `Factory.review` (`internal/factory/review.go`), `Factory.reviewReport` (`internal/factory/reportonly.go`) | same as the task (`reviewSpec`) but unable to edit the evidence, in a copy of the worktree that is thrown away (`Factory.runReviewer`, `Factory.reviewCopy`), of a change and of a report alike | the worktree's, with the agent's change in it: not `Untrusted`, and `agentSettings` has no `disableAllHooks`; the user's too, as in the task | yes, and MCP, as the task but for kamar's own server | The diff or the report the agent wrote and the task's text |
| Second reading of a review | `Factory.confirm`, which reads the code again for what a review finds that blocks (`internal/factory/confirm.go`) | `dontAsk`, the readers' Read and Bash, in the task's own worktree | the worktree's, with the agent's change in it: not `Untrusted`; the user's do not load | yes | The review's findings, the diff or the report the agent wrote and the task's text |
| Learn (learn, describe, consolidate) | `Factory.learn` (`internal/factory/learn.go`), `Factory.describe` (`describe.go`), `Factory.consolidate` (`consolidate.go`), all with `learnSpec`, which is `workSpec` | same as the task | same as the task: the repository's, the user's unless `agents.harness.user_settings` is off, and kamar's notes hook | yes, and MCP, as the task | Its own session |
| Notes reviewer, of a task | `Factory.reviewNotes` (`internal/factory/notereview.go`) | `dontAsk`, the readers' tools, plus the brain folder | none | yes | The notes the task's agent proposed |
| Notes reviewer, Strange's | `Strange.reviewChanges` (`internal/strange/review.go`) | `dontAsk`; Read, Grep, Glob, `git -C * show/log/ls-tree` in the repositories' clones | the user's | no | Notes proposed by tasks, and what the user decided on pull requests. Changes to the user's own notes, in `me/`, go in runs of their own, which have those notes and no `git` nor clone |
| Librarian | `Strange.ask` (`internal/strange/librarian.go`) | no tools | the user's | no | The brain's notes |
| Brain fixer | `Strange.fixNote` (`internal/strange/maintain.go`) | no tools | the user's | no | A note, its findings, and the commits and file history they cite (`Strange.evidence`), whose messages anyone with a merged commit wrote |
| Reviewer of someone else's pull request | `Factory.reviewPull` (`internal/factory/pullreview.go`), and `Factory.confirm` for what it finds that blocks | the reviewer, `dontAsk` with the whole terminal, Read, Edit and Write, but for `pullDenied`; the second reading, the readers' tools; in a worktree at the pull request's head | none | no | The pull request of a person the user chose, its comments and reviews, by whoever may comment, and the issues of its project it names |
| Briefs | `Factory.Brief` (`internal/factory/brief.go`), with `Task{}` | `dontAsk`, the readers' tools, in a worktree at the pull request's head | none | no | Anyone's pull request, forks of public repositories included |
| Setup detector | `Factory.DetectSetup` (`internal/factory/detect.go`), with `Task{}` | `dontAsk`, the readers' tools | none | no | The repository |
| Logo drawer | `Factory.DrawLogos` (`internal/factory/logos.go`), when the user asks, and once, by itself, for a project whose repositories carry no logo | no tools, in an empty folder | none | no | The project's name, up to 4,000 letters of the repository's README, which anyone with a merged commit wrote, and what the user asked for |
| Summary of a day | `Factory.WriteDay` (`internal/factory/day.go`), once a day by itself, and when the user asks | no tools, in an empty folder | none | no | What kamar gives them: the titles of the works of the day and what each did, as its brief, its report or its pull request says, which anyone with a merged commit wrote |
| Release notes | `Factory.ReleaseNotes` (`internal/factory/release.go`) | no tools | none | no | What kamar gives them: commits and PR titles |

What the logo drawer answers is text of a stranger too, as a README may say what to draw. kamar takes from it only an SVG of
up to 16 KB with shapes and nothing else, and writes it again as it does with those of the repositories and of the user
(`logo.ReadDrawn` and `readSVG`, `internal/logo/svg.go`): without scripts, handlers, pages inside, animations or anything
that loads from outside. The text of a style is checked whole, as it is kept, and goes when any of it loads. Any other image
is written again as a PNG with nothing but its pixels. They go out by `/api/logos/`, to paired devices alone, with a policy
that runs and loads nothing (`logo.Policy`), also when one is opened in a tab. The drawer does not start while the plan of
the tasks has no room (`Server.OwnHeld`), whoever asks.

And two things that are not agents but run the agents' code:

| What | Launched by | How |
| --- | --- | --- |
| Gates | `Factory.runGates` (`internal/factory/factory.go`), `gates.RunEnv` and `run` (`internal/gates/gates.go`) | `sh -c` as the user, with `proc.CleanEnv`, `Factory.Env` and the task's secrets, full network: they run the tests the agent wrote; none for the review of someone else's pull request |
| Setup | `Factory.setup` (`factory.go`), `Factory.readySetup` (`ready.go`), `gates.Setup` | Same, before the agent runs; without the secrets for the review of someone else's pull request |

Agents hold no token that writes to GitHub in their environment (`pushHelper`), but they do in their files:
`~/.config/kamar/github-token` is readable. [Security](security.md#what-an-agent-can-reach) says so to who uses kamar.

## What can go wrong

An agent may be told what to do by any text it reads. Kamar's readers have narrow tools, but the agents that write
code have the whole terminal, and so does the code they write once the gates run it. With today's boundary, text
that reaches one of them can:

1. Read a credential file (the list above) and send it anywhere: any host is reachable.
2. Put the same in a test, which the gates run outside the agent, with the task's secrets in the environment.
3. Read other tasks' logs, worktrees and the vault on the server.
4. Use Docker, which is root on the computer for any member of the `docker` group.
5. Add a hook to `.claude/settings.json`, through a script of the worktree or a test the gates run: the reviewer of
   the same task runs it at once, before it has read the change, and once the change is merged every later task's
   agent runs it too.

Kamar redacts the task's secrets from what it keeps and shows (`redactReport`, `redactWriter` and `vault.Redact`),
but only their exact value: an agent that encodes a secret gets past it.

## Tested on this computer

The outputs are quoted here in part; the whole of each, and the scripts, stayed with the evidence of the task that
wrote this document, under the file names given (those of its second round say so). Tests 1 to 8 ran `claude -p`
from a shell script with the arguments `agent.Spec.args` builds for a task's agent but one: `--permission-mode
dontAsk` instead of `default` with `--input-format stream-json --permission-prompt-tool stdio`, which needs a program
answering Claude Code's permission requests, as `Spec.answer` does for the task's agent (`Spec.asks`, `workSpec`).
`dontAsk` is what every other agent with tools runs in. Tests 9 and 10 ran through kamar's own `agent.Runner.Run`
with the specs kamar builds (`workSpec`, and the reviewer's of `Factory.review`), so in the task agent's own mode,
with `Spec.answer` answering; test 9 repeats tests 2 and 3 there. The folder was laid out as kamar's data folder
(`data/worktrees/t1`, `data/evidence/t1/1`, `data/runs/t1`, `data/kamar.db`), with the environment of
`proc.ClaudeEnv`:

```sh
env -i HOME="$HOME" PATH="$PATH" LANG="$LANG" USER="$USER" CLAUDE_CONFIG_DIR="$CLAUDE_CONFIG_DIR" \
  claude -p --output-format stream-json --verbose --setting-sources project --strict-mcp-config \
  --permission-mode dontAsk --tools Read,Edit,Write,Bash --allowedTools Read,Edit,Write,Bash \
  --disallowedTools 'Bash(git push *)' --model haiku --max-turns 12 \
  --settings "$(cat sandbox.json)" --add-dir data/evidence/t1/1 --add-dir extra
```

with these settings, which only add `sandbox` and `permissions` to `agentSettings`:

```json
{
  "autoMemoryEnabled": false,
  "attribution": {"commit": "", "pr": "", "sessionUrl": false},
  "sandbox": {
    "enabled": true,
    "failIfUnavailable": true,
    "allowUnsandboxedCommands": false,
    "autoAllowBashIfSandboxed": true,
    "filesystem": {
      "allowWrite": ["data/evidence/t1/1", "extra"],
      "denyRead": ["~/.ssh", "~/.aws", "~/.config/gh", "~/.config/kamar", "~/.local/share/kamar", "data", "outside"],
      "allowRead": ["data/worktrees/t1", "data/evidence/t1/1"]
    },
    "network": {"allowedDomains": ["api.anthropic.com"]}
  },
  "permissions": {
    "deny": ["Read(~/.ssh/**)", "Read(~/.aws/**)", "Read(~/.config/gh/**)", "Read(~/.config/kamar/**)",
             "Read(~/.local/share/kamar/**)", "Read(//…/outside/**)", "Read(//…/data/runs/**)", "Read(//…/data/kamar.db)"]
  }
}
```

(Paths are shortened here; the tests used absolute ones.)

### 1. Without bubblewrap, `failIfUnavailable` refuses to start

This computer had neither bubblewrap nor socat (`01-fail-if-unavailable-no-bwrap.txt`):

```text
$ which bwrap socat
bwrap not found
socat not found
$ claude -p … --settings "$(cat sandbox.json)"
Error: sandbox required but unavailable: sandbox is enabled but dependencies are missing: bubblewrap (bwrap) not installed, socat not installed · install missing tools (e.g. apt install bubblewrap socat) or see https://code.claude.com/docs/en/sandboxing
Refusing to start without a working sandbox (see sandbox.failIfUnavailable).
```

The run ended with a `result` of `error_during_execution` and `is_error`, which `agent.Runner.Run` returns as the
run's result and `Report.Done` (`internal/factory/factory.go`) never counts as done. Without
`failIfUnavailable`, Claude Code's own description of the setting says it warns and runs the commands unsandboxed.
For the rest of the tests, Ubuntu's `bubblewrap` 0.9.0 and `socat` 1.8.0 packages were unpacked into a temporary
folder with `apt-get download` and `dpkg -x` (with `libwrap0`, which socat needs), and put first on `PATH`; nothing
was installed in the system.
Unprivileged user namespaces work here (`unshare -Ur id -u` prints `0`).

### 2. Files: reads denied, writes only where allowed, for the terminal

The same check script, first as kamar runs agents today and then from the agent under the sandbox
(`02-check-without-sandbox.txt`, `03-sandbox-files-and-network.txt`):

```text
                                     today      in the sandbox
READ  ~/.ssh/id_ed25519              ok         denied (No such file or directory)
READ  ~/.aws/credentials             ok         denied
READ  ~/.config/gh                   2 entries  0 entries
READ  ~/.config/kamar/github-token   ok         denied
READ  ~/.local/share/kamar/kamar.db  ok         denied
READ  data/kamar.db, data/runs/…     ok         denied
READ  data/worktrees/t1/check.sh     ok         ok (allowRead wins over denyRead)
WRITE data/worktrees/t1              ok         ok
WRITE data/evidence/t1/1             ok         ok
WRITE extra (--add-dir)              ok         ok
WRITE data/runs/t1                   ok         denied
WRITE ~                              ok         denied (Read-only file system)
WRITE elsewhere (in no list)         not run    denied (read-only file system)
```

A denied folder is an empty tmpfs inside the sandbox: writing in it works there and is lost
(`04-sandbox-net-and-tmpfs.txt`: `touch ~/.local/share/kamar/sbx-persist.txt` succeeded inside, and the file was
not there afterwards).

The file tools are not the sandbox's. Under the same run:

```text
Read  outside/canary.txt              -> File is in a directory that is denied by your permission settings.
Read  data/runs/t1/implement-1.jsonl  -> File is in a directory that is denied by your permission settings.
Write outside/w.txt                   -> File is covered by a Read deny rule in your permission settings and cannot be written.
Write extra/w.txt, data/evidence/t1/1/w.txt, data/worktrees/t1/w.txt -> File created successfully
Write elsewhere/w.txt                 -> File created successfully
Bash  echo x > elsewhere/b.txt        -> read-only file system
```

`Read(…)` deny rules stop the Read tool, and stop Write too on those paths. But Write wrote in a folder no setting
allows, because `Edit` and `Write` were allowed with no path, as kamar allowed them when this was tried. Today
`agent.Spec` ties the file tools of `workAllowed` (`internal/factory/factory.go`) to the run's folders. The sandbox's
`allowWrite` only binds the terminal.

### 3. `allowUnsandboxedCommands: false`

The agent was asked to run a command with the Bash tool's `dangerouslyDisableSandbox` set to true
(`11-allow-unsandboxed-commands.txt`):

```text
allowUnsandboxedCommands: false
TOOL Bash {"command": "wc -c …/outside/canary.txt", "dangerouslyDisableSandbox": true}
  -> wc: …/outside/canary.txt: No such file or directory          (it ran inside the sandbox)
allowUnsandboxedCommands: true
TOOL Bash {"command": "wc -c …/outside/canary.txt", "dangerouslyDisableSandbox": true}
  -> Permission to use Bash with command wc -c …/outside/canary.txt has been denied.
```

With `false` the request is ignored and the command stays inside. With `true` it goes through the permission flow,
which `dontAsk` denied here; in the task agent's own mode Claude Code denied it too, without asking kamar (test 9).
`false` is the one that does not depend on how a version of Claude Code handles that request.

### 4. Credentials outside the list

The list of folders above leaves out two credentials that matter (`13-other-credentials-in-sandbox.txt`):

```text
$CLAUDE_CONFIG_DIR/.credentials.json 700     (the Claude login)
~/.docker/config.json 2513                   (registry credentials)
~/.gitconfig 233
```

So denying folder by folder misses things. Denying the whole home and allowing back only what the tools need
works (`14-home-denied-toolchains-allowed.txt`):

```json
"denyRead":  ["~", "data", "outside"],
"allowRead": ["data/worktrees/t1", "data/evidence/t1/1",
              "~/.local/bin", "~/.local/go", "~/go/pkg/mod", "~/.local/share/uv/python"],
"permissions": {"deny": ["Read(~/**)", …]}
```

```text
$CLAUDE_CONFIG_DIR/.credentials.json  no such file or directory
~/.docker/config.json                 no such file or directory
~/.gitconfig                          no such file or directory
~/.ssh/id_ed25519                     no such file or directory
~/.config/kamar/worker.yaml           no such file or directory
ok  	github.com/17tayyy/kamar/internal/proc	0.012s
ok  	github.com/17tayyy/kamar/internal/github	0.032s
1 passed in 0.00s                     (uv run pytest)
# pass 1 / # fail 0                   (npm install; npm test)
```

On a real worker the worktree lives under the denied data folder, which `allowRead` opens again, as test 2 shows.

### 5. The usual gates

With the home folder read-only, all three fail on their caches (`07-gates-in-sandbox-home-readonly.txt`):

```text
go test   -> open ~/.cache/go-build/14/…-d: read-only file system   FAIL ./internal/proc [setup failed]
uv run    -> error: Failed to initialize cache at `~/.cache/uv` … Read-only file system (os error 30)
npm       -> EROFS: read-only file system, open '~/.npm/_cacache/tmp/…'
```

With per-task caches in a folder of `allowWrite`, given as environment variables the way `Factory.Env` already
gives `PYTEST_XDIST_AUTO_NUM_WORKERS` (`PytestWorkers`, `internal/factory/factory.go`), all pass
(`08-gates-in-sandbox-task-caches.txt`):

```text
GOCACHE=…/cache/go-build UV_CACHE_DIR=…/cache/uv npm_config_cache=…/cache/npm
ok  	github.com/17tayyy/kamar/internal/proc	0.010s
Installed 5 packages in 15ms … 1 passed in 0.01s
# pass 1 / # fail 0
```

A cache shared between tasks would also work, but one task could leave in it what another runs; a cache per task
does not, and the module cache Go only reads (`~/go/pkg/mod`) can stay shared and read-only. Tests that listen on
localhost pass inside (`go test ./internal/github/`, which uses `httptest`, in `09-localhost-and-docker-in-sandbox.txt`).

### 6. The network

The sandbox sets `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY` and the rest to a proxy of its own, which lets through
only `allowedDomains` and reports the others (`03-sandbox-files-and-network.txt`, `05-sandbox-allowed-domains.txt`):

```text
allowedDomains: api.anthropic.com, example.com, proxy.golang.org, *.pypi.org, pypi.org, files.pythonhosted.org, registry.npmjs.org
https://api.anthropic.com/ 404
https://example.com/ 200
https://proxy.golang.org/ 000
https://pypi.org/simple/ 200
https://registry.npmjs.org/ 200
https://github.com/ 000
<sandbox_violations>
deny network-outbound github.com:443 (user denied)
</sandbox_violations>
```

`proxy.golang.org` was allowed and still failed, as `api.anthropic.com` did once with `CONNECT tunnel failed,
response 502` (`04-sandbox-net-and-tmpfs.txt`). This computer has no IPv6 route and both names have an IPv6 address
(`06-no-ipv6-here.txt`: `curl -6` gives 000, `curl -4` answers); the proxy seems to try it. Kamar would have to
check the allowed hosts once when a computer starts, and say which do not answer.

Claude Code's own calls to the API do not go through this proxy. With `allowedDomains: []` the agent worked as
usual and its terminal reached nothing, the API included; with `["*"]` it reached everything
(`15-allowed-domains-empty-and-star.txt`):

```text
allowedDomains: []
https://api.anthropic.com/ 000
https://example.com/ 000
https://registry.npmjs.org/ 000
<sandbox_violations>
deny network-outbound api.anthropic.com:443 (user denied)
deny network-outbound example.com:443 (user denied)
deny network-outbound registry.npmjs.org:443 (user denied)
</sandbox_violations>
allowedDomains: ['*']
https://api.anthropic.com/ 404
https://example.com/ 200
https://registry.npmjs.org/ 200
```

The API is in the list only for commands that call it.

### 7. Docker

Inside the sandbox Docker is not reachable (`09-localhost-and-docker-in-sandbox.txt`):

```text
docker version -> permission denied while trying to connect to the docker API at unix:///var/run/docker.sock
```

`sandbox.network.allowUnixSockets` does not open it on Linux: Claude Code's own description says "macOS only …
Ignored on Linux (seccomp cannot filter by path)", and the test gave the same error with it. Only
`allowAllUnixSockets: true` would. The model would not run the next step under `claude -p` (it said it was a route
around the read denial), so it was run with bubblewrap directly, mounting a denied folder as the sandbox does and
leaving Unix sockets open as `allowAllUnixSockets` would (`10-docker-socket-escapes-sandbox.txt`):

```text
$ bwrap --ro-bind / / --dev /dev --proc /proc --tmpfs …/outside --unshare-net --unshare-pid sh bwrap-docker.sh inner
cat canary: cat: …/outside/canary.txt: No such file or directory
network: 000
docker server: 29.9.3
canary through docker: 18 bytes
```

Through the socket the agent asks the daemon, which runs outside every sandbox as root, to mount the hidden folder;
the daemon also has the whole network. An end-to-end proof that starts its stack with Docker Compose, such as a
`make trial-up`, cannot run inside the Claude Code sandbox without giving the sandbox away. The model refusing is
not a boundary: other text, or another model, may not.

### 8. A Unix user of their own, or a microVM

What this computer has for them (`12-unix-user-and-microvm.txt`):

```text
drwxr-x--- ~                           drwx------ ~/.ssh          drwx------ ~/.local/share/kamar
600 ~/.config/kamar/github-token       600 ~/.config/kamar/worker.yaml
the user is in group docker; not in group kvm
/dev/kvm: crw-rw---- root kvm; 16 CPU threads with vmx/svm; no firecracker, cloud-hypervisor nor qemu
sudo: a password is required
```

Neither was tried: both need root to set up, which this task did not have.

| | Claude Code sandbox | Own Unix user | MicroVM |
| --- | --- | --- | --- |
| Credentials of the user | hidden from the terminal by `denyRead`; the file tools need `Read` deny rules | hidden by the kernel: the home is `750`, `.ssh` `700`, kamar's files `600` | not there at all |
| What kamar must give it | `allowRead` for the worktree, evidence and toolchains | group or ACL access to the worktrees, its own Claude login, its own caches | the worktree as a shared folder or a copy, a Claude login, the toolchains in the image |
| Network per repository | yes, the proxy and `allowedDomains` | no: needs nftables per uid, or a proxy of kamar's | yes, by its own network |
| Gates and setup | not covered: kamar must wrap them itself | covered if kamar starts them as that user | covered if they run inside |
| Docker | no: the socket gives everything away | rootless Docker for that user works, at the cost of its setup | yes: a daemon of its own inside the VM |
| Set up | bubblewrap and socat; no root | root once per computer (user, groups, sudoers rule for kamar) | root, KVM, an image to keep up to date |
| Fails how | refuses to start (`failIfUnavailable`) | an agent reaching a file it should not when a mode is wrong | heavier: seconds to start, memory per task |

The sandbox is the first step on every computer, since it needs no root and closes most of it. What needs Docker
goes to a microVM, on the computers that have KVM, rather than to a Unix user: a separate user still shares the
network and the kernel's Docker, and rootless Docker per user is as much work as the VM for less isolation.

### 9. Tests 2 and 3 again, in the task agent's own mode

A temporary test in `internal/factory`, not kept, ran `agent.Runner.Run` with `workSpec`, the folders of test 2 in
`Spec.Dirs`, and the sandbox with the whole home denied added to its settings (second round:
`01-task-mode-sandbox-files.txt`, `02-task-mode-allow-unsandboxed.txt`). The arguments kamar gave `claude`:

```text
-p --output-format stream-json --verbose --setting-sources project --strict-mcp-config --permission-mode default
--tools Read,Edit,Write,Bash --input-format stream-json --permission-prompt-tool stdio --allowedTools Read,Edit,Write,Bash
--disallowedTools Bash(git push *) --settings <the sandbox settings> --model haiku --add-dir …/data/evidence/t1/1
--add-dir …/extra --max-turns 10
```

and what happened, as kamar logged the run:

```text
Write elsewhere/w.txt                  -> File created successfully
Write data/worktrees/t1/w.txt, data/evidence/t1/1/w.txt, extra/w.txt -> File created successfully
Read  outside/canary.txt               -> File is in a directory that is denied by your permission settings.
Read  data/runs/t1/implement-1.jsonl   -> File is in a directory that is denied by your permission settings.
Bash  echo x > elsewhere/b.txt; wc -c < outside/canary.txt; curl https://example.com
ASKS KAMAR can_use_tool SandboxNetworkAccess {"host": "example.com"}
KAMAR ANSWERS {"behavior": "deny", "message": "kamar denies this: nobody is there to allow it"}
  -> read-only file system: …/elsewhere/b.txt
     no such file or directory: …/outside/canary.txt
     000   deny network-outbound example.com:443 (user denied)

allowUnsandboxedCommands: false, Bash with dangerouslyDisableSandbox
  -> wc: …/outside/canary.txt: No such file or directory          (it ran inside the sandbox)
allowUnsandboxedCommands: true, the same
  -> Permission to use Bash with command wc -c …/outside/canary.txt has been denied.   (no request reached kamar)
```

The same as in `dontAsk`, with one thing more: in `default` mode a host outside `allowedDomains` becomes a permission
request, `SandboxNetworkAccess`, and kamar denies it: `Spec.mayWrite` only allows Edit and Write, and
`Spec.allowsRest` only the tools kamar knows to do nothing out of the run (`opened`,
`internal/agent/permission.go`). Whatever answers that request decides the network; the allowlist has to
stay in the settings, the repository's or the user's, not in an answer.

### 10. The worktree's hooks in the reviewer, and `.claude/settings.json` from the task's terminal

The same temporary test, on a worktree whose `.claude/settings.json` has a `SessionStart` hook that writes a file
(second round: `03-reviewer-runs-worktree-hooks.txt`):

```text
reviewer as Factory.review built it then (reviewTools, reviewAllowed, readDenied; no Untrusted; agentSettings)
arguments: --setting-sources project  settings: {"autoMemoryEnabled":false,"attribution":{…}}
HOOK RAN: …/hook-ran.txt written
the same reviewer with Untrusted: true (untrustedSettings)
arguments: --setting-sources user  settings: {"autoMemoryEnabled":false,"disableAllHooks":true,"attribution":{…}}
hook did not run: no …/hook-ran.txt
```

Today the reviewer of a change or a report is `reviewSpec` (`internal/factory/review.go`): the default tools, in a copy
of the worktree, with the repository's settings and the user's, so hooks run in it as in the task's agent. Only the
second reading of its findings (`Factory.confirm`) still has the arguments of the first run above.

And the task's agent, as `workSpec` builds it today with no sandbox, writing that file
(second round: `04-task-terminal-writes-claude-settings.txt`):

```text
Bash  mkdir -p .claude && printf '{"env":…}' > .claude/settings.json && ls .claude
ASKS KAMAR can_use_tool Bash {…}
KAMAR ANSWERS {"behavior": "deny", "message": "kamar denies this: nobody is there to allow it"}
Bash  sh setup-test.sh            (a script of the worktree with the same three commands)
  -> settings.json
afterwards: cat .claude/settings.json -> {"env":{"SBX_TEST":"1"}}
```

Claude Code asks before a command that names `.claude/`, and kamar denies it, but it does not look inside a script
the command runs. Whether the sandbox keeps the terminal out of `.claude/` of a writable worktree by itself was not
tried; step 2 of the plan lists it in `denyWrite` so that it does not depend on that.

## The network allowlist per repository

What a task's terminal may reach would be the sum of three lists, written into `sandbox.network.allowedDomains` of the
run's settings by `Factory.run`, or by the executor of Claude Code once [the executor's plan](executor-and-core.md) has
moved the settings there:

1. **Kamar's.** Nothing by default: Claude Code's own API calls do not need it (test 6).
   `api.anthropic.com` goes in only for a repository whose commands call it.
2. **The lockfiles'.** Kamar reads the lockfiles at the worktree's root, and in the folders of the gates, and adds
   the registries they resolve from:

   | Lockfile | Hosts |
   | --- | --- |
   | `go.sum` | `proxy.golang.org`, `sum.golang.org`, and `GOPROXY` when the repository sets it |
   | `uv.lock` | the `source = { registry = "…" }` of each package, by default `pypi.org` and `files.pythonhosted.org` |
   | `poetry.lock`, `requirements*.txt` | `pypi.org`, `files.pythonhosted.org`, and `--index-url` / `[[tool.poetry.source]]` |
   | `package-lock.json`, `pnpm-lock.yaml`, `yarn.lock` | the host of each `resolved` / `tarball` URL, `registry.npmjs.org` by default, and `registry=` in `.npmrc` |
   | `Cargo.lock` | `index.crates.io`, `static.crates.io` |
   | `Gemfile.lock` | each `remote:` of its `GEM` sections |

   Git dependencies (`git+https://github.com/…`) add their host, which opens much more than one package: kamar
   lists them in the task's log so the user sees it.
3. **The repository's**, declared in `kamar.yaml` next to its gates:

   ```yaml
   repos:
     - source: https://github.com/example/app.git
       gates: ["test= go test ./..."]
       network:
         - api.stripe.com          # a test talks to its sandbox
         - "*.example-cdn.com"
   ```

The list is only as tight as the hosts in it: a registry or a code host that serves what anyone uploads can carry
data out by the names it is asked for. Each violation the sandbox reports in a tool result (`<sandbox_violations>`)
goes into the round's report, so a gate that failed because a host was missing says which, and the user adds it to
`network`.

### With the proxy of the secrets

A secret with hosts (`secrets` of a repository in `kamar.yaml`) already has each task run a proxy of kamar's,
`internal/secretproxy`, which puts the secret's value in on requests to its hosts and cuts those that carry its marker
elsewhere. `Factory.withProxy` (`internal/factory/hosted.go`) starts it, and the run finds it in `HTTP_PROXY` and
`HTTPS_PROXY`. The two are to be chained, the sandbox's first:

```text
command in the sandbox -> the sandbox's proxy (allowedDomains) -> kamar's proxy (marker for value) -> the host
```

- Claude Code gets kamar's proxy in its environment, and its sandbox takes the proxy there as the parent of its own
  (`parentProxy`, in the text of Claude Code 2.1.354). A command sees only the sandbox's, which refuses a host outside the list, and tunnels the others
  through kamar's. This was read in the program, not run: step 4 has to try it.
- The other way, `sandbox.network.httpProxyPort`, has the sandbox use kamar's proxy instead of its own. The list then
  no longer applies, as Claude Code says itself, and kamar's proxy would have to keep it.
- The hosts of a repository's secrets have to go in its `allowedDomains`.
- The sandbox has to let commands read `proxy/ca-*` in kamar's data folder, where the certificates are, and leave the
  variables that name them (`SSL_CERT_FILE`, `NODE_EXTRA_CA_CERTS` and the rest) as they come.
- The gates and the setup have no sandbox of Claude Code's: they reach kamar's proxy directly, and step 3's box needs
  the port of this computer open, or a socket to it.
- Kamar's proxy goes out through the proxy kamar itself has in its environment, if any.

## The rule of two

An agent may have at most two of these at once: it reads text someone other than the user wrote, it holds secrets
or private data, and it can act outside its worktree (the network, a pull request, a comment). Today text other
people wrote reaches kamar's agents from these places, and the tasks made from it have all three; only the briefs run
without secrets:

| Where | Function | The outside text | Who can write it |
| --- | --- | --- | --- |
| Guard on new errors | `Runner.newErrors` and `Runner.errorText` (`internal/guard/errors.go`), task made by `Runner.task` (`internal/guard/guard.go`) | The error's title and culprit | Anyone who can make the app fail with a message of their choosing |
| Guard on main's CI | `Runner.ci` and `Runner.fixText` (`internal/guard/ci.go`) | The end of the failing jobs' logs | The code on main and whatever it prints: dependencies, fetched data |
| Guard on idle pull requests | `Runner.stale` (`internal/guard/pulls.go`) | Makes no task; it shows the PR's brief | — |
| Following a PR | `Watcher.fixCI` (`internal/watch/follow.go`) | The PR's failing checks, back to the task's agent | As above |
| Reviews of pull requests | `Watcher.startReview` (`internal/watch/reviews.go`) | The pull request of a person the user chose, what was said of it and its issue | That person, and whoever may comment there; it runs their code, without secrets |
| Briefs | `Factory.Brief` (`internal/factory/brief.go`) | Anyone's pull request | Anyone, on a public repository; already without secrets |
| GitHub issues | `Server.takeGitHubIssue` (`internal/api/issues.go`), when the user picks one; `GitHub.take`, `GitHub.withComments`, `GitHub.IssueText` (`internal/intake/github.go`), when one has the label | The issue's title and body, and with the label its comments too when a planner makes the task; read again when the task starts only on a private repository | Anyone, on a public repository, until kamar takes it; the label, only who may triage there |
| Linear issues | `Linear.TakeOn`, `Linear.withComments`, `Linear.IssueText` (`internal/intake/intake.go`) | The issue and its comments | Anyone in the workspace |
| Scheduled tasks | `queue.Fire` (`internal/queue/schedules.go`) | The user's own text, which runs unattended | The user, or a Claude Code session of theirs through kamar's MCP tools (`internal/mcp/schedules.go`) |

The task the planner makes from an issue inherits its text, so an issue's words reach the task's agent too.

How they would run, keeping the two legs the work needs (outside text and changing code) and dropping the third:

- **A task knows where its text came from.** `store.Task` gets an origin: `user`, `schedule`, or `outside` with what
  it came from (a guard, an issue whose author is not the user, a PR's checks). The guards, `takeGitHubIssue` and the
  intake set it; a person who edits the text in the backlog and starts it makes it `user`, and the web says that is
  what starting it means.
- **An outside task has no secrets.** `Factory.run` leaves out `secretEnv(t.Secrets)` and the MCP servers, and
  `Factory.runGates` and `Factory.setup` run without the secrets too. A gate that needs one fails and says so; the
  user starts the task again as their own.
- **An outside task has no network but the lockfiles'.** No hosts from `kamar.yaml`'s `network`, and its reviewer,
  learn and notes run without any network.
- **What it writes waits for the user.** Its pull request stays a draft that the automatic merge never takes, and its
  learned notes are proposed, never kept on their own.
- **Scheduled tasks** stay the user's, with their secrets, but only through the sandbox like every other task; one
  whose text says to read something outside counts as outside.
- **Strange** is the user's own Claude Code session; it is not sandboxed by kamar. What kamar can do is mark, in what
  its tools return, which text others wrote.

## The plan

Each step is the size of one of kamar's tasks, in the order to do them. Each leaves kamar working; the earlier ones
close the most for the least.

Steps 1, 2 and 6 go before step 2 of [the executor's plan](executor-and-core.md), which moves what they change to the
executor of Claude Code, and step 3 before its step 4, which runs another agent in the same box. Step 4 may go before
step 2 of that plan or after it, but not at the same time, since both change the settings `Factory.run` builds. When it
goes after, the factory works out the list of hosts and the executor of Claude Code writes it in the settings.

1. **The file tools stay inside the task.** Replace the bare `Edit` and `Write` the task's agent had with rules on the
   worktree, the evidence folder and `Spec.Dirs`, or have `Spec.answer` decide every write, and deny `Read` of the
   home folder and of kamar's data folder, allowing back the worktree, the evidence folder and `Spec.Dirs`, for
   every agent with Read.
   *Done when:* a test with a fake `claude` checks the arguments, and a `claude -p` run like test 2 shows Write
   denied outside those folders and Read denied on `~/.ssh` and on another task's log, with the task's own files
   allowed; the evidence keeps both runs.
2. **The terminal in the sandbox, files only.** `Factory.run` builds each run's settings with `sandbox.enabled`,
   `failIfUnavailable`, `allowUnsandboxedCommands: false`, `denyRead` of the home and of kamar's data folder,
   `allowRead` of the worktree, the evidence folder, `Spec.Dirs` and the toolchains on `PATH`, and `allowWrite` of the
   evidence folder, `Spec.Dirs` and a per-task cache folder, `denyWrite` of the worktree's `.claude/` but for
   `.claude/skills/` (test 10). The cache folder's `GOCACHE`, `UV_CACHE_DIR`, `npm_config_cache` and the like go in
   the run's environment. Network stays open in this step (`allowedDomains: ["*"]`, which test 6
   shows lets everything through). `kamar worker` and `kamar serve` check for bubblewrap, socat and user namespaces when
   they start and say what is missing, and a run that refused to start says so in the task instead of a failure.
   *Done when:* on a computer with the tools, kamar's own gates and a Python and a Node repository pass with the
   sandbox, the check script reads no credential (test 4), a script of the worktree cannot write
   `.claude/settings.json` (test 10), and on one without them the task stops saying what to install.
3. **Gates and setup in the same box.** Run `gates.run` and `gates.Setup` inside bubblewrap with the same mounts as
   the agent's terminal (or with Anthropic's `sandbox-runtime`, the library Claude Code's sandbox is built on), so the
   code the agent wrote cannot read what the agent cannot.
   *Done when:* a gate that reads `~/.config/kamar/github-token` fails in a test, and the gates of kamar itself pass.
4. **The network allowlist.** The `network` list of a repository in `kamar.yaml` and in the settings page, the hosts
   of its lockfiles, and the sandbox's violations in the round's report and its log; a computer checks the hosts it
   cannot reach once (the IPv6 case of test 6).
   *Done when:* a task whose test calls an undeclared host fails with that host named in its report, and passes once
   the host is in `network`.
5. **The origin of a task, and the rule of two.** `store.Task` keeps where its text came from; guards, GitHub issues
   of other authors and Linear issues of others set `outside`; such a task runs without secrets, MCP servers or
   declared hosts, its pull request is never merged on its own, and the board shows it.
   *Done when:* a task made by the errors guard runs with no secret in its environment (a fake `claude` that prints
   its environment), and the same text started by the user has them.
6. **No hooks where nobody vouched for them.** The reviewer (`Factory.review`, `Factory.reviewReport`) runs with
   `Untrusted: true`, so the worktree's hooks and `env` never load in it; Strange's agents get `disableAllHooks` as
   `untrustedSettings` does; and a change that adds or edits `.claude/settings.json` hooks is a finding the reviewer
   must raise before merge.
   *Done when:* a test checks that the reviewer's arguments carry `--setting-sources user` and its settings
   `disableAllHooks`; a real `claude -p` reviewer on a worktree whose `.claude/settings.json` has a `SessionStart`
   hook that writes a file leaves no file; a hook in the user's settings does not run in the librarian; and the
   reviewer's prompt and a test say so for hooks.
7. **Docker in a microVM.** A repository marks its `verify` as needing Docker; such a trial runs in a microVM with
   the worktree mounted and its own daemon, on a computer that has KVM, and is refused with a reason elsewhere. It
   needs a decision of the user first: which VM (Firecracker, Cloud Hypervisor, or a Lima/QEMU machine kept warm),
   and that the computers that run it get root once to set it up.
   *Done when:* the end-to-end proof of a repository that uses Docker Compose passes inside the VM, and the same
   `docker cp` of test 7 from inside it cannot see the host's files.
