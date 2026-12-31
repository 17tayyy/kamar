# The next release

A repository's next release is what Claude Code prepares with kamar's tools: the pull requests merged into its main branch since its latest
release, with their briefs, the risks of those kamar's reviewer did not approve, the sections of their descriptions and the files they touch that the
repository's `release.sections` and `release.files` in `kamar.yaml` pick, the brain's notes with `pending: release`,
and a checklist that records who checked each item and when. One Claude Code session holds
the release while preparing it; another that tries gets told who holds it and since when.

## Sub-features

- `next-release-mcp`: `get_next_release` says what the next release carries (the pull requests merged since the latest
  release, with their briefs, the risks of those kamar's reviewer did not approve, the sections and files picked, the notes with `pending: release` and the
  checklist); `take_release`, `drop_release` and `check_release_item` are refused with the holder for a session that
  does not hold it; `status` (`releases_held`) and `list_releases` (`next_release_held_by`) name the holder.
- `next-release-on-merge`: a repository with `release.on_merge` (Settings › Projects › the project,
  «Each merge ships», `/?settings=projects&settings-project=demo#opt-on-merge`), on by default for the one kamar
  updates itself from (`update.repo`, `17tayyy/kamar` unless set), has no next release. `/api/next` and `get_next_release` list no pull requests and say `on_merge`, `running` (the commit,
  since when, `from` `update` or `ci`, and the computers on another version of kamar) and `says`; `take_release`
  answers that there is no release to prepare. kamar's repository takes the version kamar runs (`main.release`, so
  the launch's `VERSION`), since its update installed it or since kamar serve started; another repository takes the
  newest commit of its main branch whose CI passed (`ci.green`, which kamar reads from GitHub: with `launch --github`).
- In the app, `/releases/next/<owner>/<name>` opens «To release» in [the history](./history.md), and the board makes no
  release wait nor notice.

## How to get to it (user POV)

- From Claude Code, the four tools above, as a session (`CLAUDE_CODE_SESSION_ID`).

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. The seed has, after `v0.2.0` of `verify-kamar-seed/demo`, the merged pull
  requests #9 (`feat: Fill the greetings table`, with the sections `Tested in the app`, `Steps to deploy` and `Review`,
  the file `scripts/fill-greetings.sh`, a high risk and a thing to check) and #10 (`fix: Greet louder`, with a low
  risk and neither), a CI of `main` failing since a day ago (workflow `deploy`), and the note
  `projects/demo/greetings-on-production.md` with `pending: release` (`$V seed`: `next` and `note`). Launch's
  `kamar.yaml` asks for `Tested in the app`, `Steps to deploy` and `scripts/**`.

- **What it carries.** `$V mcp --session s-first read get_next_release '{"repo":"demo"}'` lists #10 and #9, #9's two
  sections without `Review`, its script, the note and four items.
- **Between two sessions.** `$V mcp --session s-first take take_release '{"repo":"demo"}'`; `--session s-second` gets
  `held by Claude Code session s-first since …` from `take_release`, `check_release_item` and `drop_release`;
  `--session s-first check check_release_item '{"repo":"demo","item":"section:9:Steps to deploy"}'` answers
  `by: s-first` and `at`; `status` has `releases_held` and `list_releases` `next_release_held_by` with s-first;
  `"done":false` unchecks it and `drop_release` as s-first answers `let_go: true`.

With `launch --github` ([github.md](./github.md)), after `$V automerge`:

- **The CI of main.** `$V github run main ci success`, and within a few seconds `get_next_release` has `ci.state`
  `passing` and `ci.green` the commit of main; with `failure`, `failing`.
- **Ships on each merge.** Add `on_merge: true` under `release:` in `$RUN/server/home/.config/kamar/kamar.yaml`:
  `get_next_release` says `on_merge`, no pull requests and `running` that green commit, `from` `ci`; `take_release` answers
  that there is no release to prepare.
- **A new tag.** Take the release as s-first, then `git -C $RUN/github/repos/verify-kamar-seed/demo.git tag v0.3.0 main`:
  `list_releases` has `v0.3.0` with the pull requests merged on the local GitHub, `get_next_release` says `after: v0.3.0`,
  and the hold is let go.

## Gotchas

- `$V mcp` without `--session` is no Claude Code session: taking, letting go and checking are refused, by design.
- The checks belong to the latest release: a new seed starts with none checked.
- Without `--github` nothing reads the CI of main nor its tags: both stay as the seed sets them. With it, #9 and #10, the
  seed's, are in no commit of the local GitHub, so a tag takes only the ones merged there.
