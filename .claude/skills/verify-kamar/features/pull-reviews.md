# The reviews of other people's pull requests

The user chooses, by project, the people whose open pull requests kamar reviews by itself. Each review runs as a task
does, shows among those at work while it lasts, and stays in `get_pull`. kamar writes nothing of it on GitHub.

## Sub-features

- `reviews-people`: `edit_repo` chooses them, `list_repos` shows them, and a bot is refused.
- `reviews-wait`: it waits for the commits to stop, then for the checks, and says so.
- `reviews-run`: it shows on the board and in `list_tasks` as the review of a pull request, on the server or a computer.
- `reviews-loop`: while it runs, kamar goes on following and merging the other pull requests.
- `reviews-again`: a new commit has it reviewed again, told what the last one asked for.
- `reviews-by-hand`: `review_pull` skips the waits, for a chosen person only.
- `reviews-not`: with no computer on, or after two failures, it says it is not reviewed and why.
- `reviews-stop`: merging or closing the pull request stops its review.

## How to get to it (user POV)

- From a session: `edit_repo` with `reviews_of`, `get_pull` and `review_pull`.
- `/board`, for the one that runs. The app has nothing else of them yet.

## Driving it with verify-kamar

Preconditions: `$V launch --github`, `$V worker` for a review on a computer, and `brief_wait: 1` as the first line of
`$RUN/server/home/.config/kamar/kamar.yaml`, which leaves the wait for the commits in a minute.

- **Choose somebody.** `$V github pull ana "Say good evening"`, `$V github check 101 tests pending`, and
  `$V mcp choose edit_repo '{"repo":"demo","reviews_of":["ana"]}'`. `$V mcp state get_pull '{"repo":"demo","number":101}'`
  says `waiting_for_commits` in `review`, a minute later `waiting_for_ci`; one by eve or with `draft=1` has no `review`.
- **Hold it at work.** `touch $RUN/agent/hold`, then `$V github check 101 tests success`: `reviewing`, and
  `$V browse review "goto=/board" "expect=main::Review of pull request" shot=board`. A task's pull request opened
  meanwhile is merged as in [GitHub](./github.md). `rm $RUN/agent/hold` ends it.
- **What it says.** The double finds one typo, minor, so the verdict is `change`; with `body="[fine]"` it is `merge`, with
  `[blocker]` the second reading runs too, and with `[no-verdict]` it fails.
- **Code of somebody else.** `$RUN/agent/args-<n>` of both runs have `--setting-sources user`, and `env-<n>` the names of
  the environment, without those of `$V cli secret -- kamar secrets set demo KEY`. The worktree, `review-<task>`, and
  the branch the double leaves are gone once it ends.
- **On the worker.** `$V mcp default set_setting '{"key":"machine","value":"verify-worker"}'`; `$RUN/logs/worker.log` says it.
- **What reached GitHub.** `$V github requests`: only reads of the pull requests reviewed.

## Gotchas

- With no default computer a review goes to the server, as what nobody placed does.
- The worker may take up to 25 seconds to start one, as any task.
- kamar tries again an hour after two failures: the trial ends at `not_reviewed`, `failed`.
- The double is no Claude Code: it proves what it is launched with, not that a hook of the pull request stays unrun.
