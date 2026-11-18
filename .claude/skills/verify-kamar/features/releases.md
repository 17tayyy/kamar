# Releases

Production shows what reached production, repository by repository: each release with the pull requests it was the
first to carry and why each was made, and a release's page with kamar's notes on it as a whole.

## Sub-features

- `releases-current` shows what is in production now per repository and since when.
- `releases-timeline` lists the releases, newest first, with their pull requests and why.
- `release-notes` shows a release's notes: headline, summary and groups.
- `releases-cli` lists them with `kamar releases`.

## How to get to it (user POV)

- The sidebar's Production, at `/releases`, then a release.
- `/releases/<owner>/<name>/<tag>`.
- `kamar releases`; `list_releases` from Claude Code.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. The seed has `v0.2.0` of `verify-kamar-seed/demo`, a day old, with #6
  and notes headed `The greeting gets checked`.

- **Production.** `$V browse releases goto=/releases "expect=.scroll::v0.2.0" "expect=.scroll::In production since" "expect=.scroll::Add the test script" shot=list`.
- **A release.** Continue with `"click=a[href=\"/releases/verify-kamar-seed/demo/v0.2.0\"]" url=/releases/verify-kamar-seed/demo/v0.2.0 "expect=.scroll::The greeting gets checked" "expect=.scroll::A test script for the greeting" shot=release`.
- **Terminal.** `$V cli releases -- kamar releases` prints `verify-kamar-seed/demo v0.2.0` with `#6 Add the test
  script (teammate)` and its why.
- **MCP.** `$V mcp releases list_releases '{"repo":"demo"}'` returns v0.2.0 with pull request 6.

## Gotchas

- Writing a release's notes runs an agent: the double gives an empty answer, so asking for notes from the page proves
  the request, not the notes. The seed's notes are already written.
- A release only gets new pull requests from `kamar sync`, which reads GitHub: not available here.
