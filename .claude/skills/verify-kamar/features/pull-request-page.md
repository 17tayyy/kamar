# A pull request's page

The user reads the pull requests waiting for a merge, kamar's and their teammates', each with kamar's brief: what it
does, why, what to look at, its risks by area, and which other open pull requests touch the same files. Under the
title and «Why», the rest comes in blocks that unfold (`#fd-decisiones` Decisions, `#fd-mirar` Look at before merging,
`#fd-riesgos` Risks, `#fd-zonas` Changes by area); beside them, an `aside` with Next and the properties.

## Sub-features

- `pulls-list` lists the open pull requests with their brief's summary, state and author, in sections: Waiting for your
  merge, Worth a closer look, Agents working, Others' drafts, and Merged, last 3 days.
- `pull-brief` shows a pull request's brief: summary, why, what to check, areas and risks.
- `pull-overlaps` names the open pull requests that share files with it.
- `pull-task` links a kamar pull request to its task, and the task back to it.
- `pull-no-brief` shows a pull request kamar has not briefed.
- `pulls-cli` lists them with `kamar prs` and shows one with `kamar pr <owner/name#n>`.

## How to get to it (user POV)

- The sidebar's Pull requests, or `G P`, at `/pulls`, then a row.
- `/pulls/<owner>/<name>/<n>`.
- The `#7` link under a task's title.
- `kamar prs`, `kamar pr verify-kamar-seed/demo#7`; `list_pulls` and `get_pull` from Claude Code.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. The seed has #7 (kamar's, draft, briefed, task `done`), #8 (a teammate's,
  briefed, same file), #6 (merged) and #12 (merged, with no brief).

- **List.** `$V browse pr goto=/pulls "expect=main::Greet in Spanish" "expect=main::Greet in uppercase" sleep=400 shot=list`.
- **Brief.** Continue with `"click=main >> a[href=\"/pulls/verify-kamar-seed/demo/7\"]" url=/pulls/verify-kamar-seed/demo/7 "expect=h1::Greet in Spanish" "expect=main::The users speak Spanish." "expect=main::Greet in uppercase" "goto=/pulls/verify-kamar-seed/demo/7?part=riesgos" "expect=#fd-riesgos::scripts that read the greeting expect hello" sleep=400 shot=brief`.
  The brief shows the summary, why, #8 under the files it shares and, once Risks is open, a Medium and a Low risk.
- **Fold and unfold.** `$V browse pr-folds goto=/pulls/verify-kamar-seed/demo/7 "click=[aria-controls=fd-body-riesgos]" "expect=#fd-riesgos::scripts that read the greeting expect hello" sleep=400 shot=open "click=[aria-controls=fd-body-riesgos]" "gone=#fd-body-riesgos"`.
- **To the task and back.** `$V browse pr-task goto=/pulls/verify-kamar-seed/demo/7 "click=main aside a[href^=\"/tasks/\"]" "expect=h1::Greet in Spanish" "click=main >> a[href=\"/pulls/verify-kamar-seed/demo/7\"]" url=/pulls/verify-kamar-seed/demo/7 sleep=400 shot=back`.
- **No brief.** `$V browse pr-12 goto=/pulls/verify-kamar-seed/demo/12 "expect=main::Kamar has not briefed this pull request yet." sleep=400 shot=no-brief`.
- **Terminal.** `$V cli prs -- kamar prs` lists #7 with its summary and `touches the same files as #8`;
  `$V cli pr-7 -- kamar pr verify-kamar-seed/demo#7` shows the brief whole.
- **MCP.** `$V mcp get-pull get_pull '{"repo":"demo","number":7}'` returns the brief and the task's id.

## Gotchas

- A folded block's body is not in the page: open it (its button, or `?part=riesgos` in the address) before `expect`.
- The seeded pull requests are on no GitHub: their Conversation, the diff of their Changes, asking for a brief and acting on
  them (`/act`) fail with a message saying so. Prove those on a pull request of the local GitHub ([github.md](./github.md)).
- The Open on GitHub button points at github.com, or at the local GitHub, which has no web pages: do not click it.
- `kamar sync` reads GitHub: run it only with `launch --github`. Without it the server runs with `--watch 0`.
