# kamar

A self-hosted system that runs coding agents on your issues.

You talk to one orchestrator, Strange, in a chat. It reads what is going on, splits the
work and proposes it; once you approve, a factory runs several Claude Code agents in
parallel, each in its own git worktree, and every piece of work ends in a draft pull
request. You watch the agents work live and merge what you want.

**Status:** early. `kamar run` takes one task through an agent, the gates and a draft pull
request; the rest is not built yet.

## Try it

`kamar run` takes one task through an agent and the gates, in a clone and worktree of
its own, so your checkout is never touched:

```sh
go build -o ~/.local/bin/kamar ./cmd/kamar    # from a clone of this repository

kamar run --repo ~/code/myproject \
  --task "Fix the off-by-one in the pager" \
  --gate vet="go vet ./..." --gate test="go test ./..." \
  --pr
```

Each `--gate` is a command run in the worktree after the agent, as `NAME=COMMAND` or
`COMMAND`. With `--pr`, a done task's branch is pushed and gets a draft pull request.
The GitHub token goes in `~/.config/kamar/github-token`, readable only by you
(`chmod 600`): a fine-grained token with Contents and Pull requests set to read and
write. Agents never see it. `kamar run --help` has the rest.

## How it is meant to work

- **One Go program.** `kamar serve` runs the factory, the API and the MCP server on one
  SQLite database. The same binary is the client on your machines.
- **The factory is code, not a model.** Each task moves through fixed steps: admission,
  plan, reproduce, implement, gates, review, draft pull request, learn. Code decides
  what runs, in what order and within which limits: agents at once, turns per step, and
  two review rounds before a person takes over.
- **Agents are Claude Code.** Each step is `claude -p` in the task's worktree, with
  stream-json output, a session id and narrow permissions. Lint, types and tests run
  outside the agent, and the agent that implements cannot touch the tests that judge it.
  Agents commit locally; kamar pushes the branch and opens the pull request, so agents
  never hold a token that writes to GitHub.
- **Strange consults and delegates.** Each conversation is a Claude Code session with
  kamar's tools: read the memory, the log and the tasks; propose work. It never approves
  its own proposals, and it never writes code itself.
- **A board of its own.** Tasks show on a board with their state, their live agent
  sessions and the conversation that started them. Issues from Linear are mirrored, and
  progress is written back there.
- **A log between agents.** Each agent leaves what it did, what it decided and what it
  ran into. The next agents and Strange read it, and the learn step turns what lasts
  into tests, rules or notes in the memory.
- **Memory.** Notes tied to the code, commits and issues they cite, checked against
  them, from [wong](https://github.com/17tayyy/wong).

Everything goes through an API, so the desktop app is one more client.

## License

AGPL-3.0, see [LICENSE](LICENSE).
