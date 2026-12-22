# MCP servers of a repository

The agents of a repository's tasks may use the MCP servers its settings list. The user adds one in the repository's
settings, with a header that names a secret of the repository; a task waits for that secret while the repository
lacks it, and once given, its agent gets a `--mcp-config` with the secret put in, in a file only the user can read,
outside the worktree, that goes once the run ends.

## Sub-features

- `mcp-settings` adds an HTTP or stdio server in Settings, Repositories, the repository, Agents, and kamar.yaml keeps it.
- `mcp-waits` has a task whose server names a missing secret wait for it, before any agent runs.
- `mcp-call` has the agent of the task, on the server and on the worker, call a tool of the server with the secret.
- `mcp-no-leak` keeps the secret out of the runs' logs, reports, evidence and kamar.yaml, and the config out of the
  worktree, gone once the task ends.

## How to get to it (user POV)

- Settings, Repositories, the repository, Agents, MCP servers; or `mcp_servers` under the repository in kamar.yaml.
- The task's page, which asks for the secret.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`, then `$V worker` for the worker's part.
- `$V mcp-server` starts the test server, `bin/mcp-server.py`: one tool, `read_error`, behind
  `Authorization: Bearer <token>`, with the token in `$RUN/mcp/token`. It logs each request in the evidence as
  `mcp-server.log`, with whether the header was right and a hash of it, never its value. Its port is in its output.

- **Add the server.** With `MCP='section[aria-label="MCP servers"]'`: `$V browse settings-mcp goto=/settings/repos/demo/agents
  "click=$MCP >> role=button[name=\"Add\"]" "fill=$MCP >> input[aria-label=\"Name\"]::tracker"
  "fill=$MCP >> input[aria-label=\"Address\"]::http://127.0.0.1:<port>/mcp" "fill=$MCP >> textarea::Authorization: Bearer \${TRACKER_TOKEN}"
  click=h1 'wait=text="Saved"' "expect=$MCP::has no secret TRACKER_TOKEN" sleep=400 shot=saved`; the server's
  kamar.yaml, `$RUN/server/home/.config/kamar/kamar.yaml`, has it under `mcp_servers`. The row keeps itself once the focus
  leaves it, which `click=h1` does.
- **It waits for the secret.** `$V mcp add-on-server add_task '{"repo":"demo","task":"Fix the error ERR-1","start":true}'`
  gives `T`; `$V cli t-waits -- kamar task $T` says `waiting`, and `$RUN/agent/` has no call. In the app, with
  `NEXT='section[aria-label="Next"]'`:
  `$V browse mcp-secret goto=/tasks/$T "expect=$NEXT::The agent needs the secret TRACKER_TOKEN" "expect=$NEXT::The MCP server tracker of this repository needs it." sleep=400 shot=waits`.
- **Give it.** In the same journey, `"fill=$NEXT input[type=password]::$(cat $RUN/mcp/token)" "click=$NEXT >> role=button[name=\"Store and go on\"]" "expect=$NEXT::Open its draft pull request::60" sleep=400 shot=given`.
- **The call.** `mcp-server.log` has `initialize`, `tools/list` and `tools/call ... tool=read_error` with
  `authorization=ok` from `verify-kamar-double`; `$RUN/agent/mcp-file-<n>` says the config was in
  `server/data/mcp/<pid>-$T.json`, mode 600, folder 700, outside the worktree, with `mcp__tracker` in `allowed`, and
  `mcp-call-<n>` what the tool answered.
- **On the worker.** `$V mcp --worker add-on-worker add_task '{"repo":"demo","task":"Fix the error ERR-1 here","machine":"verify-worker","start":true}'`:
  the repository has the secret now, so it runs at once; the same lines, with the config under `worker/data/mcp/`.
- **No leak.** `$V mcp-server check` counts the files of the runs, evidence, worktrees, kamar.yaml and logs that hold
  the token, all 0, and the configs left in each `data/mcp`, 0; it also takes the token out of `browse-*.md`, where
  `fill` kept it.

## Gotchas

- The double, not Claude Code, calls the tool: it proves the config kamar writes and the `--allowedTools` it gives,
  not that Claude Code takes them. To see Claude Code take them, run once by hand a `claude -p` with the same flags
  as a task's agent, which `$RUN/agent/args-<n>` has (`--strict-mcp-config --mcp-config <file> --tools default
  --allowedTools <those of the run>,mcp__tracker --permission-mode default`), a cheap model and a prompt that asks for
  the tool; it spends the user's plan, so only when asked. Give it `--setting-sources project`: with `user,project`,
  what a task has unless `agents.harness.user_settings` is off, the user's own hooks run too.
- `browse` keeps in `browse-<journey>.md` what `fill` typed, the token too: run `$V mcp-server check` before ending.
- The secret goes in the vault of the repository, so a second task of it, on the worker too, does not wait.
