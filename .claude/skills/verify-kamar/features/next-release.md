# The next release

A repository's next release has a page of its own: the pull requests merged into its main branch since its latest
release, with their briefs and risks, the sections of their descriptions and the files they touch that the
repository's `release.sections` and `release.files` in `kamar.yaml` pick, the brain's notes with `pending: release`,
and a checklist that records who checked each item and when. One Claude Code session, or the user from the app, holds
the release while preparing it; another that tries gets told who holds it and since when.

## Sub-features

- `next-release-page` shows what the next release carries: how many pull requests wait, a sentence of what they are,
  a warning when the CI of the main branch fails (the deploy is stuck), What to watch (each risk with its pull
  request, issue and what to look at), On deploying (the steps to check, each with where it comes from), What it
  carries (the pull requests by the prefix of their titles: fixes, new features, other, minor) and, on the right, who
  prepares it with Take it and Copy the notes, its facts (in production, PRs, what it touches, errors, CI; errors says `Not available yet`, because kamar
  reads no source of production errors: a source to connect, such as the repository's error tracker, is missing) and How it will be
  deployed, in four steps. It proposes the next version from the prefixes (`feat` a minor, `!` a major).
- `next-release-link` links it from Releases: the section's sidebar lists each repository kamar follows on GitHub
  with its version in production and how much waits, and below the earlier releases of the one open; on the phone,
  the same list heads `/releases`.
- `next-release-hold` takes and lets go of the release from the page; the holder shows on the page and in Releases.
- `next-release-check` checks and unchecks an item, with who and when.
- `next-release-mcp`: `get_next_release`, `take_release`, `drop_release` and `check_release_item`, refused with the
  holder for a session that does not hold it; `status` (`releases_held`) and `list_releases`
  (`next_release_held_by`) name the holder.
- `next-release-on-merge`: a repository with `release.on_merge` (Settings › the repository › General, `Ships on
  merge`), on by default for the one kamar updates itself from (`update.repo`, `17tayyy/kamar` unless set), has no
  next release. `/api/next` and `get_next_release` list no pull requests and say `on_merge`, `running` (the commit,
  since when, `from` `update` or `ci`, and the computers on another version of kamar) and `says`; the sidebar, the
  card Next of Releases and the page say `Ships on merge · <short sha> since <hour>`; `take_release` answers that
  there is no release to prepare; the Inbox makes no release wait nor notice for it. kamar's repository takes the
  version kamar runs (`main.release`, so the launch's `VERSION`), since its update installed it or since kamar serve
  started; another repository takes the newest commit of its main branch whose CI passed (`ci.green`, which only
  `kamar sync` reads from GitHub: unit tests cover it, `TestLastGreenCommitOfTheMainBranch`).

## How to get to it (user POV)

- The rail's Releases, at `/releases`, then the repository in the sidebar (`a.rn-repo`), or `what it carries and
  what is left ›` in the card Next.
- `/releases/next/<owner>/<name>`.
- From Claude Code, the four tools above, as a session (`CLAUDE_CODE_SESSION_ID`).

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. The seed has, after `v0.2.0` of `verify-kamar-seed/demo`, the merged pull
  requests #9 (`feat: Fill the greetings table`, with the sections `Tested in the app`, `Steps to deploy` and `Review`,
  the file `scripts/fill-greetings.sh`, a high risk and a thing to check) and #10 (`fix: Greet louder`, with a low
  risk and neither), a CI of `main` failing since a day ago (workflow `deploy`), and the note
  `projects/demo/greetings-on-production.md` with `pending: release` (`$V seed`: `next` and `note`). Launch's
  `kamar.yaml` asks for `Tested in the app`, `Steps to deploy` and `scripts/**`.

- **The page.** `$V browse next-release goto=/releases "expect=.scroll::what it carries and what is left" shot=production "click=a.tl-repo[href=\"/releases/next/verify-kamar-seed/demo\"]" url=/releases/next/verify-kamar-seed/demo "expect=.scroll::Steps to deploy" "expect=.scroll::scripts/fill-greetings.sh" "expect=.scroll::greetings-on-production" "expect=.scroll::Nobody is preparing it" "expect=.scroll::0 of 4 done" "expect=h1::2 PRs wait" "expect=.scroll::Proposed v0.3.0" "expect=.scroll::The deploy is stuck" shot=page`.
  Proves it: #10 and #9, #9's two sections without `Review`, its script, the note, four items. For the sidebar,
  `goto=/releases "click=a.rn-repo[href=\"/releases/next/verify-kamar-seed/demo\"]" "expect=.side::v0.2.0"`.
- **Take it in the web, and a session is refused.** `$V browse take-in-web goto=/releases/next/verify-kamar-seed/demo "click=role=button[name=\"Take it\"]" "expect=.scroll::Prepared by you" shot=taken`,
  then `$V mcp --session s-second refused take_release '{"repo":"demo"}'`, which fails with `held by the user, from
  kamar's app on verify-kamar browser since …`.
- **Check and uncheck in the web.** With `F='label.nr-step:has-text("New file")'`:
  `$V browse check-in-web goto=/releases/next/verify-kamar-seed/demo "click=$F input.check" "expect=.scroll::1 of 4 done" "expect=$F::you, " shot=checked`;
  read it back with `$V mcp --session s-second read get_next_release '{"repo":"demo"}'` (the file item `done` by
  `user: true`, machine `verify-kamar browser`); then `"click=$F input.check" "expect=.scroll::0 of 4 done"
  "click=role=button[name=\"Let it go\"]" "expect=.scroll::Nobody is preparing it"`.
- **Between two sessions, by MCP.** `$V mcp --session s-first take take_release '{"repo":"demo"}'`; `--session
  s-second` gets `held by Claude Code session s-first since …` from `take_release`, `check_release_item` and
  `drop_release`; `--session s-first check check_release_item '{"repo":"demo","item":"section:9:Steps to deploy"}'`
  answers `by: s-first` and `at`; `status` has `releases_held` and `list_releases` `next_release_held_by` with
  s-first; the page says `Prepared by session s-first` and the item `session s-first, …`; `"done":false` unchecks
  it and `drop_release` as s-first answers `let_go: true`.

## Gotchas

- `$V mcp` without `--session` is no Claude Code session: taking, letting go and checking are refused, by design.
- `label.nr-step:has-text("scripts/fill-greetings.sh")` also matches `Steps to deploy`, whose text names the script: pick
  the file's row by `New file`.
- The hold let go on its own by a new tag cannot be driven: tags arrive only through `kamar sync` from GitHub. Unit
  tests cover it (`TestANewTagLetsTheReleaseGo`).
- The checks belong to the latest release: a new seed starts with none checked.
- The CI of the main branch comes from `kamar sync`, which reads GitHub: the seed sets it (`store.SetBranchCI`), and
  unit tests cover the reading (`TestSyncKeepsHowTheCIOfTheMainBranchGoes`).
