# Releases

What reached production, repository by repository: each release with the pull requests it was the first to carry and
why each was made, and kamar's notes on a release as a whole. The app has no page for it: it is read from the terminal
and from Claude Code, and `/releases` and its pages lead to Pull requests.

## Sub-features

- `releases-cli` lists them with `kamar releases`.
- `releases-mcp` lists them with `list_releases`, with each release's pull requests and notes.
- `releases-gone-from-app`: `/releases`, `/releases/<owner>/<name>/<tag>` and `/releases/next/<owner>/<name>` open
  `/pulls`. With the new app on they open in [its history](./new-history.md).

## How to get to it (user POV)

- `kamar releases`; `list_releases` from Claude Code.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. The seed has `v0.2.0` of `verify-kamar-seed/demo`, a day old, with #6
  and notes headed `The greeting gets checked`.

- **Terminal.** `$V cli releases -- kamar releases` prints `verify-kamar-seed/demo v0.2.0` with `#6 Add the test
  script (teammate)` and its why.
- **MCP.** `$V mcp releases list_releases '{"repo":"demo"}'` returns v0.2.0 with pull request 6.
- **Gone from the app.** `$V browse releases-gone goto=/releases url=/pulls "wait=section[aria-label=\"Waiting for your merge\"]" "goto=/releases/verify-kamar-seed/demo/v0.2.0" url=/pulls sleep=400 shot=redirect`.

## Gotchas

- Writing a release's notes runs an agent: the double gives an empty answer. The seed's notes are already written.
- A new release comes from a tag on GitHub: with `launch --github`, tag main as [next-release.md](./next-release.md) says,
  and it has the pull requests merged there. Without it there is none but the seed's.
