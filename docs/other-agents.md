# With Codex, OpenCode or Cursor

Claude Code takes kamar from its plugin (`kamar plugin install`). The plugin runs the kamar that installed it, or
that ran `kamar worker` last, in whatever folder it is, which kamar keeps in `~/.local/state/kamar/program`;
else the one on your `PATH`, or in `~/.local/bin`. It also puts that kamar's folder at the end of the `PATH` of
each session's commands.

For another agent, used on its own or inside an app that runs it, one command writes kamar into that agent's
user configuration:

```sh
kamar setup --agent codex      # or opencode, or cursor
```

It adds three things, and keeps every other entry of those files:

- kamar's MCP server, `kamar mcp`, with `status`, the tasks and the brain's notes;
- the brain's hooks, `kamar hook <event> --agent <agent>`: the brain's context when a session starts, the
  notes of a file before the agent reads or changes it, what a note it wrote lacks, and the brain synced when
  the session ends;
- the skills of kamar's plugin, each in a folder kamar marks as its own, so that a skill of yours with the
  same name is left alone.

| Agent | MCP server | Hooks | Skills |
| --- | --- | --- | --- |
| Codex | `~/.codex/config.toml` | `~/.codex/hooks.json` | `~/.agents/skills` |
| OpenCode | `~/.config/opencode/opencode.json` | a plugin, `~/.config/opencode/plugins/kamar.js` | `~/.config/opencode/skills` |
| Cursor | `~/.cursor/mcp.json` | `~/.cursor/hooks.json` | `~/.cursor/skills` |

`CODEX_HOME` and `XDG_CONFIG_HOME` move Codex's and OpenCode's folders as those agents do. Running it again
changes nothing; after updating kamar, run it again to bring the skills up to date.
`kamar setup --agent <agent> --remove` takes out what it added and nothing else. Codex runs a hook only once
you trust it: open `/hooks` in Codex and trust kamar's. New sessions pick kamar up; restart the ones open now.
