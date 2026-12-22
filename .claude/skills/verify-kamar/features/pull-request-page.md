# A pull request's page

The user reads the pull requests waiting for a merge, kamar's and their teammates', each with kamar's brief: what it
does, why, what to look at, its risks by area, and which other open pull requests touch the same files.

## Sub-features

- `pulls-list` lists the open pull requests with their brief's summary, state and author.
- `pull-brief` shows a pull request's brief: summary, why, what to check, areas and risks.
- `pull-overlaps` names the open pull requests that share files with it.
- `pull-task` links a kamar pull request to its task, and the task back to it.
- `pull-no-brief` shows a pull request kamar has not briefed.
- `pulls-cli` lists them with `kamar prs` and shows one with `kamar pr <owner/name#n>`.

## How to get to it (user POV)

- The sidebar's Pull requests, or `G P`, at `/pulls`, then a row.
- `/pulls/<owner>/<name>/<n>`.
- The `#7` link in a task's properties.
- `kamar prs`, `kamar pr verify-kamar-seed/demo#7`; `list_pulls` and `get_pull` from Claude Code.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. The seed has #7 (kamar's, draft, briefed, task `done`), #8 (a teammate's,
  no brief, same file) and #6 (merged).

- **List.** `$V browse pr goto=/pulls "expect=.scroll::Greet in Spanish" "expect=.scroll::Greet in uppercase" shot=list`.
- **Brief.** Continue with `"click=a[href=\"/pulls/verify-kamar-seed/demo/7\"]" url=/pulls/verify-kamar-seed/demo/7 "expect=h1::Greet in Spanish" "expect=.scroll::The users speak Spanish." "expect=.scroll::scripts that read the greeting expect hello" "expect=.scroll::Greet in uppercase" shot=brief`.
  The brief shows the summary, why, one thing to check, a Medium and a Low risk, and #8 under the files it shares.
- **To the task and back.** Continue with `"click=.props a[href^=\"/tasks/\"]" "expect=h1::Greet in Spanish" "click=.tk-where a[href=\"/pulls/verify-kamar-seed/demo/7\"]" url=/pulls/verify-kamar-seed/demo/7 shot=back`.
- **No brief.** `$V browse pr-8 goto=/pulls/verify-kamar-seed/demo/8 "expect=h1::Greet in uppercase" shot=no-brief`.
- **Terminal.** `$V cli prs -- kamar prs` lists #7 with its summary and `touches the same files as #8`, and #8 with
  `no brief yet`; `$V cli pr-7 -- kamar pr verify-kamar-seed/demo#7` shows the brief whole.
- **MCP.** `$V mcp get-pull get_pull '{"repo":"demo","number":7}'` returns the brief and the task's id.

## Gotchas

- The seeded pull requests are on no GitHub: their Conversation, the diff of their Changes, asking for a brief and acting on
  them (`/act`) fail with a message saying so. Prove those on a pull request of the local GitHub ([github.md](./github.md)).
- The Open on GitHub button points at github.com, or at the local GitHub, which has no web pages: do not click it.
- `kamar sync` reads GitHub: run it only with `launch --github`. Without it the server runs with `--watch 0`.
