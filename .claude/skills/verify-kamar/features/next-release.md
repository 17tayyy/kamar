# The next release

A repository's next release has a page of its own: the pull requests merged into its main branch since its latest
release, with their briefs and risks, the sections of their descriptions and the files they touch that the
repository's `release.sections` and `release.files` in `kamar.yaml` pick, the brain's notes with `pending: release`,
and a checklist that records who checked each item and when. One Claude Code session, or the user from the app, holds
the release while preparing it; another that tries gets told who holds it and since when.

## Sub-features

- `next-release-page` shows what the next release carries and how much is left to do.
- `next-release-link` links it from Production, for every repository kamar follows on GitHub.
- `next-release-hold` takes and lets go of the release from the page; the holder shows on the page and in Production.
- `next-release-check` checks and unchecks an item, with who and when.
- `next-release-mcp`: `get_next_release`, `take_release`, `drop_release` and `check_release_item`, refused with the
  holder for a session that does not hold it; `status` (`releases_held`) and `list_releases`
  (`next_release_held_by`) name the holder.

## How to get to it (user POV)

- The sidebar's Production, at `/releases`, then `what it carries and what is left ›` in the card Next.
- `/releases/next/<owner>/<name>`.
- From Claude Code, the four tools above, as a session (`CLAUDE_CODE_SESSION_ID`).

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. The seed has, after `v0.2.0` of `verify-kamar-seed/demo`, the merged pull
  requests #9 (`Fill the greetings table`, with the sections `Tested in the app`, `Steps to deploy` and `Review`, the
  file `scripts/fill-greetings.sh` and a high risk) and #10 (`Greet louder`, with neither), and the note
  `projects/demo/greetings-on-production.md` with `pending: release` (`$V seed`: `next` and `note`). Launch's
  `kamar.yaml` asks for `Tested in the app`, `Steps to deploy` and `scripts/**`.

- **The page.** `$V browse next-release goto=/releases "expect=.scroll::what it carries and what is left" shot=production "click=a.tl-repo[href=\"/releases/next/verify-kamar-seed/demo\"]" url=/releases/next/verify-kamar-seed/demo "expect=.scroll::Steps to deploy" "expect=.scroll::scripts/fill-greetings.sh" "expect=.scroll::greetings-on-production" "expect=.scroll::Nobody is preparing it" "expect=.scroll::4 of 4 left to do" shot=page`.
  Proves it: #10 and #9, #9's two sections without `Review`, its script, the note, four items.
- **Take it in the web, and a session is refused.** `$V browse take-in-web goto=/releases/next/verify-kamar-seed/demo "click=role=button[name=\"Take it\"]" "expect=.scroll::Prepared by you" shot=taken`,
  then `$V mcp --session s-second refused take_release '{"repo":"demo"}'`, which fails with `held by the user, from
  kamar's app on verify-kamar browser since …`.
- **Check and uncheck in the web.** With `F='label.row:has-text("New file")'`:
  `$V browse check-in-web goto=/releases/next/verify-kamar-seed/demo "click=$F input.check" "expect=.scroll::3 of 4 left to do" "expect=$F::you, " shot=checked`;
  read it back with `$V mcp --session s-second read get_next_release '{"repo":"demo"}'` (the file item `done` by
  `user: true`, machine `verify-kamar browser`); then `"click=$F input.check" "expect=.scroll::4 of 4 left to do"
  "click=role=button[name=\"Let it go\"]" "expect=.scroll::Nobody is preparing it"`.
- **Between two sessions, by MCP.** `$V mcp --session s-first take take_release '{"repo":"demo"}'`; `--session
  s-second` gets `held by Claude Code session s-first since …` from `take_release`, `check_release_item` and
  `drop_release`; `--session s-first check check_release_item '{"repo":"demo","item":"section:9:Steps to deploy"}'`
  answers `by: s-first` and `at`; `status` has `releases_held` and `list_releases` `next_release_held_by` with
  s-first; the page says `Prepared by session s-first` and the item `session s-first, …`; `"done":false` unchecks
  it and `drop_release` as s-first answers `let_go: true`.

## Gotchas

- `$V mcp` without `--session` is no Claude Code session: taking, letting go and checking are refused, by design.
- `label.row:has-text("scripts/fill-greetings.sh")` also matches `Steps to deploy`, whose text names the script: pick
  the file's row by `New file`.
- The hold let go on its own by a new tag cannot be driven: tags arrive only through `kamar sync` from GitHub. Unit
  tests cover it (`TestANewTagLetsTheReleaseGo`).
- The checks belong to the latest release: a new seed starts with none checked.
