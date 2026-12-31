---
name: verify-kamar
description: "Prove a change to kamar works by running it: start a kamar built from this checkout in isolation (its own HOME, data, ports and seed data, a kamar serve with the web interface and, when needed, a kamar worker connected to it), drive the web over CDP, the terminal and the MCP tools as the user would, and keep screenshots, webm videos, terminal transcripts and log.md. Use it to try any change to kamar's server, worker, web, CLI or MCP before calling it done."
---

# verify-kamar

Kamar's checks (`go test ./...`, `pnpm run check`) say the code compiles and its units hold. This skill says whether the
change works: it builds kamar from this checkout, runs it apart from everything else on the computer, and drives it
the way the user does, leaving evidence a person can look at.

Everything goes through one helper, `.claude/skills/verify-kamar/bin/verify-kamar` (below, `V`):

```sh
V=.claude/skills/verify-kamar/bin/verify-kamar   # from the repository's root
```

**Never touch the user's own kamar.** On this computer the user's real worker runs (`~/.local/bin/kamar worker`,
configured in `~/.config/kamar/`) against their real server. The isolated kamar has its own `HOME`, XDG folders,
`KAMAR_DATA`, `WONG_BRAIN`, `TMPDIR` and ports, starts from an empty environment (`env -i`), has no real GitHub token, no
Linear key and no Claude: an agent double (`bin/claude`) stands where Claude Code would. Do not read or change
`~/.config/kamar/`, do not run `~/.local/bin/kamar`, do not connect to the user's server or its address, do not
use the user's GitHub tokens or Claude plan, and never kill a process by name. If you need to run the isolated kamar
by hand, go through `V cli`, never with your own environment.

## Launch

```sh
$V launch            # builds ui/ and kamar; about a minute the first time, seconds after
$V launch --no-web   # when ui/ did not change since the last launch: reuses internal/web/dist, or runs without the web
$V launch --linear   # also a local Linear that kamar serve takes labeled issues from; goes with --no-web too
$V launch --github   # also a local GitHub that kamar pushes to, opens pull requests on, follows and merges
```

Launch, from nothing:

1. Builds the interface (`pnpm install --frozen-lockfile && pnpm run build` in `ui/`) and then
   `go build -tags webui -ldflags "-X main.release=verify-<sha>[-dirty]"` of `./cmd/kamar` and `./cmd/kamar-seed`
   into the run's `bin/`, with the agent double beside them.
2. Makes the run's folder, `verify-kamar-<uid>/<hash of this checkout>/` in `$TMPDIR`, or in `/tmp` without one
   (`$RUN`), one per checkout, with a `server/` and a `worker/` computer, each with its own home, data folder, brain and
   temporary folder.
3. Makes the demo repository kamar works on, `$RUN/src/demo` (`greet.sh`, `test.sh`, branch `main`, origin
   `https://github.com/verify-kamar-seed/demo.git`, which is never fetched or pushed), and the server's `kamar.yaml`:
   that repository with the gate `test=sh test.sh`, `automerge: safe`, the release sections `Tested in the app` and `Steps to deploy`
   and files `scripts/**`, `learn: false`, `brain: {off: true}`.
4. With `--linear`, starts a local Linear, `bin/linear.py`, on a free port, with its issues in
   `$RUN/linear/issues.json` and the comments kamar writes in `$RUN/linear/comments.jsonl`; gives the demo repository
   the Linear team `DEMO`, kamar the label `kamar` and `every: 30s` (the least kamar takes), and a Linear key only that
   local Linear takes. kamar serve, and every command `iso` runs, reach it through `KAMAR_LINEAR_API`.
   With `--github`, starts a local GitHub, `bin/github.py`, on a free port, with the demo as a bare repository in
   `$RUN/github/repos` and its pull requests, checks and runs in `$RUN/github/state.json`; `github.web` in kamar.yaml is
   its address, the demo's source is its URL there, and kamar's `github-token` one only that local GitHub takes.
5. Seeds the server's data with `kamar-seed` (see `cmd/kamar-seed`): five tasks, three pull requests with briefs,
   a release with notes, two pull requests merged after it with a note of the brain left for the next release, and
   the device the browser signs in with, a task of two months ago (`big`) whose change is about 5000 lines in 40
   files, to try the Changes tab on a phone, and the plan's usage (12 % of five hours, 88 % of the week). `$V seed` prints what it made, ids included.
6. Starts `kamar serve --listen 127.0.0.1:<free port> --watch 0 (5s with --github) --agents 1 --claude <double> --author "Kamar Verify
   <verify@kamar.invalid>"` and a headless Chromium with `--remote-debugging-port=<free port>`, each in a process
   group of its own.

Ready means usable: launch returns once the server log says `kamar's apps reach it at`, `GET /api/status` answers with
the seeded device's token and Chromium answers CDP. On a computer without Playwright's Chromium only `--no-web` launches,
with no browser: `doctor` says so with `--` and `browse` refuses. It prints the address, the seed file and the evidence folder.
A second launch while one runs refuses; one left stopped is cleaned up first.

A journey between two computers also needs the worker:

```sh
$V worker
```

It asks the server for the command that connects a computer (`POST /api/machines/join`, as Settings, Computers does),
runs `kamar worker join http://127.0.0.1:<port> <code>` as the `worker` computer, and starts `kamar worker` there with
the agent double. Ready when the worker log says `running here, as "verify-worker"` and the server lists the machine.
Both computers are on this machine but share nothing but the server's address.

## Doctor

```sh
$V doctor
```

Read-only. Run it first, and whenever anything looks off. Every line must be `ok`:

- `kamar serve` runs, with this run's marker in its environment, and owns the port;
- the seeded device is paired (`GET /api/me`);
- it is this checkout's build: `GET /api/session/repo` says the version launch built;
- the interface is built in (`GET /` is the app);
- its `HOME` and `KAMAR_DATA` are the run's;
- Chromium is this run's and answers CDP;
- with a worker: it runs, is this run's, has its own `HOME`, and the server sees `verify-worker` online;
- with `--linear`: the local Linear is this run's and answers, and kamar serve has its address in `KAMAR_LINEAR_API`;
- with `--github`: the local GitHub is this run's and answers, and kamar serve works with its address;
- the user's own kamar is as it was at launch (see Evidence, guard).

A `FAIL` means do not drive: read `$RUN/logs/{server,worker,worker-join,chrome,linear,github}.log`, then `$V cleanup` and launch again.

## Drive

Pick the journey from [`features/README.md`](features/README.md); each feature file has the exact steps. Start from a
fresh launch unless the feature says otherwise: the seeded ids change with every launch, so read them with `$V seed`.

### The web: `V browse`

The recipe of `plugin/skills/control-ui`: a browser over CDP, driven by `bin/browse.mjs` with playwright-core
(installed once into `~/.cache/verify-kamar/node`, outside the repository). One call is one journey, recorded whole as
`<journey>.webm`; the browser signs in with the seeded device's cookie, in `en-US` at 1280×800.

```sh
$V browse <journey> <step> <step>...
```

Steps run in order and stop at the first that fails, which leaves `<journey>-failed.png`:

| step | does |
| --- | --- |
| `goto=/tasks` | opens a route of the app and waits for it to render |
| `wait=<selector>` / `gone=<selector>` | waits for an element to be there / to leave |
| `click=<selector>` | clicks the first match |
| `rclick=<selector>` | right-clicks it, to open its context menu |
| `longpress=<selector>` | touches it for 0.7 s, as a long press on a phone; needs `VK_TOUCH=1` |
| `drag=<selector>::<selector>` | drags the first onto the second, with the mouse |
| `swipe=<selector>::left` / `::right` | passes a finger across it; needs `VK_TOUCH=1` |
| `answer=<path>::<file>` | from here on, that path of the API answers the JSON of the file, such as `/board::/tmp/empty.json`; only for the looks of data the seed has not |
| `within=<CSS selector>::<ms>` | opens the page again with what the device kept, the API's answers held until then, and fails if the element takes longer to be drawn; says how long it took |
| `glide=<selector>::<ms>` | scrolls it down for 2 s and fails if a frame takes longer; says the middle and the longest |
| `fill=<selector>::<text>` | types into a field |
| `press=<key>` | presses a key, such as `Escape` or `Control+Enter` |
| `expect=<selector>::<text>[::<seconds>]` | waits up to 10 s, or the seconds given, for the element's text to contain the text, else fails |
| `url=<path>` | waits for the address to be that path |
| `scroll=<selector>` | scrolls an element into view, before a screenshot of the lower part of a page |
| `shot=<name>` | keeps a screenshot as `<journey>-<name>.png` |
| `sleep=<ms>` | waits; only before a screenshot of something animated |

Selectors are Playwright's: CSS, `text=…`, `role=button[name="Start"]`. Use the stable handles: routes (`/`, the inbox, `/board`,
`/tasks`, `/tasks/<id>`, `/tasks/<id>?tab=proofs|rounds|changes|session`, `/tasks?pulls=all`,
`/tasks?pulls=all&work=<owner>/<name>/<n>`, `/schedules`, `/guards`, `/pages/<id>`, `/brain`, `/settings/performance`, `/?settings=<section>`),
`h1`, `main`, roles with their names, visible text and the `data-*` attributes each file of [features/](features/README.md)
says, such as `[data-work="<id>"]` for a work and `[data-work-tab=proofs]` for its tab.
The classes are Tailwind's and say nothing. Assert text in English: the interface follows the browser's language.

To compare with a mockup, `VK_SIZE=1440x900`, `VK_SCHEME=dark` and `VK_LOCALE=es-ES` before `$V browse` change the
window, the color scheme and the language of that journey (a phone: `VK_SIZE=390x844`, with `VK_TOUCH=1` for a touch
screen).

### The terminal: `V cli`

The recipe of `plugin/skills/control-cli`, for commands that end on their own: the isolated environment, the output
printed and kept as `terminal-<name>.md` with the command and its exit code.

```sh
$V cli <name> -- kamar tasks
$V cli <name> -- kamar task <id>
$V cli --worker <name> -- kamar publish <id>      # as the worker computer
```

Only `kamar` runs this way. For something that keeps running, such as `kamar watch`, use a tmux session started
under the same environment (`tmux new-session -d -s vk-watch -- env -i … kamar watch`, with the variables `iso` sets in
`bin/verify-kamar`), `tmux capture-pane -pt vk-watch` into a `terminal-<name>.md`, and `tmux kill-session` before cleanup.

### The MCP tools: `V mcp`

```sh
$V mcp <name> <tool> '<json arguments>'            # kamar mcp of the server, on its own store
$V mcp --worker <name> <tool> '<json arguments>'   # kamar mcp of the worker, which bridges to the server
```

`--session <id>` calls it as that Claude Code session (its `CLAUDE_CODE_SESSION_ID`), for the tools that need one,
such as following tasks or holding a release; without it, kamar mcp knows no session.

It sends `initialize`, `notifications/initialized` and one `tools/call`, prints the tool's text and keeps
`terminal-<name>.md`; it fails when the tool answers an error. `--worker` is the path a Claude Code session on one of
the user's computers takes.

### Reading state: `V api`

`$V api GET /tasks/<id>` reads the API as the browser does, to check a side effect after an action. Use it to observe,
not to act: actions go through the web, the terminal or the MCP tools, as the user's do.

### Linear: `V linear`

With `launch --linear`, what the user does in Linear goes through the local Linear:

```sh
$V linear issue DEMO-1 "<title>" "<description>"   # an issue labeled kamar, or the same one with a new title and text
$V linear comment DEMO-1 "<body>"                  # a comment on it, as someone would write in Linear
$V linear comments                                 # what kamar wrote on its issues, oldest first
```

kamar serve looks at Linear every 30 seconds and takes each labeled issue into the backlog, telling the issue so.

### GitHub: `V github` and `V automerge`

With `launch --github`, what a CI and people do on GitHub goes through the local one (features/github.md):

```sh
$V github check 101 tests pending                  # a check on the head of #101: success, failure or pending
$V github check 101 tests failure "what failed"    # with a summary, also as an annotation
$V github review 101 APPROVE "Good."               # a review by somebody else: APPROVE, REQUEST_CHANGES or COMMENT
$V github run main ci failure "the log"            # a run of Actions on a branch: success, failure, cancelled or pending
$V github pull ana "Say good evening" draft=1      # a pull request by somebody else, also with needs_review=1
$V github pulls                                    # the pull requests it has, and how each one stands
$V github refuse issues pulls pushes               # answers 403 to new issues, pull requests or pushes; alone, to none
$V github requests                                 # every request it got, with its answer
$V automerge                                       # a task's pull request, from its opening until kamar merges it alone
```

### The agent double

`bin/claude`, copied into the run's `bin/`, answers every `claude -p` of the isolated kamar in under a second and
keeps each call's prompt and arguments in `$RUN/agent/`:

- as the implementer it leaves what `sh test.sh` printed in its round's evidence (`double-test-<n>.txt`), commits a
  line to `double.txt` and says `Verified: …`;
- trying the change, when the repository says how, it leaves `log.md` and a one-pixel `double.png` as evidence;
- if the task's text says `[ask]`, its first round in a worktree asks `Should double.txt say yes or no?` instead,
  ending with `QUESTION FOR THE USER`, so the task waits for an answer;
- asked for an evidence map, as for a task with a «Hecho cuando» or "Done when" list, it cites what it left for every
  point; if the task's text says `[skip-proof]`, its first round in a worktree leaves the last point out, so kamar
  sends that round back to it without a review;
- if the task's text says `[plan-limit]`, the plan's limit stops its first implementing run in a worktree halfway, as
  Claude Code says it (the 429 of the usage limit and a rejected rate limit event), the plan freeing in the seconds
  `$RUN/plan-frees-in` holds, 45 unless it says; the run told the plan freed finishes the round
  (features/plan-limit.md);
- as the planner of an issue it makes the task, with two points of when it is done; if the issue says `[unclear]`,
  its first reading asks `Which name should greet.sh greet…`, so the task waits, and the answer, in its session, has it
  make the task;
- as the briefer of a pull request it writes a brief with no risks;
- as the reviewer of somebody else's pull request it runs `sh test.sh`, leaves a file, a change and a branch behind, and
  finds a typo; `[blocker]`, `[fine]` and `[no-verdict]` in the pull request change that, and it waits while
  `$RUN/agent/hold` is there (features/pull-reviews.md);
- as the reviewer it approves; asked what it learned, nothing, unless the task's text says `[learn]`: then two notes
  for the project, `greet-says-hello-twice` and `test-runs-greet`, in the JSON block `learn` reads; as the reviewer of
  those notes it keeps the first and drops the second as `ya-en-docs`. If the task's text says `[notes-used]`, it also
  says a note it was given whose name has `useful` helped, one with `misleading` confused it and the rest went unused;
  with `[repeat-note]`, its first review gives a minor finding that names the `useful` note, or else the first it was
  given (features/note-utility.md);
- asked to rewrite a note the user corrected, it writes their words as the note's, or, with `[unclear]` in them, says it
  cannot tell what they mean; asked to put in order one the user taught, it gives it its first line as a title, or says
  that it is of the same as a note that has that line (features/corrected-notes.md).

- given `--mcp-config`, as the agent of a task whose repository has MCP servers, it first calls the first tool of each
  HTTP one with the config's headers, and keeps where the config was, its mode, the `--allowedTools` and the answer in
  `$RUN/agent/mcp-file-<n>` and `mcp-call-<n>` (features/mcp-servers.md).

It proves kamar's pipeline (claim, worktree, rounds, gates, review, report, between server and worker), not an agent's
work. Without `--github` nothing stands for GitHub: the isolated kamar has no token, so publishing a pull request stops at
`publishing: github: connect GitHub in kamar's settings`, before any request leaves the computer.

## Evidence

Everything goes directly into one folder, no subfolders:

- `$KAMAR_EVIDENCE` when it is set, as kamar sets it while an agent works on a change and tries it;
- otherwise `~/capturas/kamar/<branch, with / as ->/` of the user's real home.

What a run leaves there:

- `<journey>.webm`, the whole of each browser journey, and `<journey>-<name>.png` for each `shot`;
- `browse-<journey>.md`, each step and whether it passed;
- `terminal-<name>.md`, each `cli` and `mcp` call with its output and exit code;
- `log.md`: launch and cleanup append a line each; add one line per thing you did and checked with
  `$V log "<what you did and what you saw>"`;
- `guard.md`, written by cleanup: the user's kamar before and after.

Proof standards:

- Drive the real path: the page, the command, the tool. Seeded data stands for history, never for the action under test.
- Capture the action and the resulting state: a `shot` before and after, and the journey's video.
- Check side effects from a second view: after acting in the web, read it back with `$V cli … kamar task <id>` or
  `$V api GET …`; after acting on the worker, from the server.
- The doubles stand only where Claude Code, Linear and GitHub would be. What needs GitHub is proven with `launch --github`;
  say so when a proof stops at that boundary, as what the local GitHub lacks does.
- A journey that fails because the seed lacks something reports the failure and why; do not change the journey to pass.

## Cleanup

```sh
$V cleanup
```

Stops what this run started and nothing else: the worker, the server, Chromium, the local Linear and the local GitHub by the process
groups launch recorded, each only if its environment carries this run's marker (TERM, then KILL after 10 s); then any
process left with that marker or working inside `$RUN`, such as an agent. It checks that no such process is left and
that its ports are free, writes `guard.md` and a line in `log.md`, and deletes `$RUN`. The evidence folder stays. It
exits 2 when a process or a port is left (and keeps `$RUN` to look at), and 3 when it cleaned up but the user's kamar
changed. Run it after every attempt, failed ones too: launch records each pid in `$RUN/state.env` as soon as it starts
it, so a launch that died halfway is cleaned up whole, and a `$RUN` with no pids at all is still deleted. Launch itself
cleans up a run it finds left, goes on with a warning when only the guard saw a change, and stops otherwise.

The guard compares, from before launch to cleanup, the names, sizes and modification times of `~/.config/kamar/`
(no file there is opened), the size and time of `~/.local/bin/kamar`, and the pid and start time of the user's
`kamar worker` processes.

## Helpers

`.claude/skills/verify-kamar/bin/`:

- `verify-kamar launch [--no-web] [--linear] [--github]` builds and starts the isolated kamar and Chromium; with `--linear`,
  also a local Linear that kamar serve takes labeled issues from, and with `--github` a local GitHub it works with.
- `verify-kamar worker` connects and starts a kamar worker, `verify-worker`, to it; `verify-kamar worker restart` stops
  it and starts it again.
- `verify-kamar disk server|worker <size> <left>` changes the made-up disk that computer says it has, 500G with 300G left at
  launch; `verify-kamar gocache server|worker [fill]` lists its Go build cache, or makes up one with old and new pieces
  (features/settings.md).
- `verify-kamar doctor` says whether the instance is worth driving.
- `verify-kamar browse <journey> <step>...` drives the web over CDP and records it.
- `verify-kamar shots [--list] [--only <pattern>] [--as before]` takes every screen of the new app, or those of the
  pattern, and says in `shots.md` what it measured in each (features/review.md).
- `verify-kamar readme [<pattern>]` makes the README's pictures and its recording again, with no launch (features/readme-pictures.md).
- `verify-kamar cli [--worker] <name> -- kamar <args>` runs a kamar command as the server or the worker.
- `verify-kamar mcp [--worker] [--session <id>] <name> <tool> '<json>'` calls an MCP tool of kamar mcp.
- `verify-kamar api <METHOD> <path> [json]` reads the API as the browser's device.
- `verify-kamar linear issue <ID> <title> <description>` puts an issue labeled `kamar` in the local Linear,
  `verify-kamar linear comment <ID> <body>` comments on it, and `verify-kamar linear comments` prints what kamar wrote
  on its issues.
- `verify-kamar github check|run|review|pull|pulls|requests` does on the local GitHub what a CI or a person would, and says how it
  stands; `verify-kamar automerge` follows a task's pull request there until kamar merges it by itself.
- `verify-kamar mcp-server` starts a local MCP server over HTTP, `mcp-server.py`, whose token is in `$RUN/mcp/token`
  and whose log of requests, without it, goes to the evidence; `verify-kamar mcp-server check` says where the token
  shows in the run's data and takes it out of the evidence (features/mcp-servers.md).
- `verify-kamar seed` prints what kamar-seed made: the token, the task ids by kind, the repository, pulls and release.
- `verify-kamar log "<line>"` adds a line to log.md.
- `verify-kamar cleanup` stops everything the run started and keeps the evidence.
- `browse.mjs` is what `browse` runs, `shots.mjs` what `shots` runs, `claude` is the agent double, `linear.py` the local Linear, `github.py` the local GitHub and `mcp-server.py` the
  test MCP server. None is run by hand.

## Gotchas

- The run's folder is per checkout: two worktrees can each run one at once, on different ports; one checkout cannot.
- `launch --no-web` puts in `internal/web/dist` only when the last launch here built it from `ui/` as it is now;
  else kamar runs without its interface, `doctor` says so with `--` and `browse` refuses. The terminal and MCP tools
  still go.
- Every launch seeds anew, with new ids: read them with `$V seed`, never from an earlier run's evidence.
- Times on the pages are relative to the seed: "24 seconds ago", not fixed dates.
- `kamar pair` refuses to run under an agent, by design: the browser signs in with the device `kamar-seed` made, and
  the worker joins with the code the server gives, as Settings, Computers does.
- The worker runs with `slots: 1` and no memory limit, so it never touches systemd's `kamar.slice` of the user's worker.
- The run's kamar has `KAMAR_SLICE` set to a slice of its own, `kamar_verify_<run>.slice`: a memory limit given to it,
  such as the server's from Settings, Computers, goes there and never on the user's `kamar.slice`, and cleanup lifts it.
  The limit gives the slice no swap (`MemorySwapMax=0`), so a gate over it dies rather than filling this computer's swap.
- A seeded task has a report but no worktree: answered or told to go on, it is queued again where it ran and then
  fails with `the task's worktree is gone`, as any task whose worktree was removed. For a real round trip, make a
  task with `[ask]` on the worker (features/worker-end-to-end.md).
- The worker's claim for work waits on the server up to 25 seconds, and a task queued meanwhile can wait that long: after an action the worker takes, give `expect` the
  time, such as `"expect=[data-board-column=ended] [data-card=\"$T\"]::Done::90"`.
- kamar refuses a `linear.every` under 30 seconds and does not start: a labeled issue takes up to about a minute to
  show in the backlog.
