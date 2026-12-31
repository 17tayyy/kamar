# GitHub: a pull request followed to its automerge

With a local GitHub in place of github.com, kamar opens the pull request of a task, follows its CI and its reviews,
has the task's agent fix a CI that fails, and merges it by itself once it meets every condition. It also proves that
kamar works with a GitHub at another address, as a company's GitHub Enterprise is.

## Sub-features

- `github-address` has kamar clone, push and ask the GitHub `github.web` names in kamar.yaml, and Settings › Connections ›
  GitHub show it and keep it while kamar is connected.
- `github-publish` pushes a done task's branch and opens its draft pull request.
- `github-automerge` waits for the CI and, once it passes, marks the pull request ready and merges it, squashed.
- `github-ci-fix` has the task go on with what failed in the CI, and pushes the fix.
- `github-review` shows a review somebody left, in the Conversation of the pull request's panel.
- `github-ci-guard` has a guard see the CI of main fail.

## How to get to it (user POV)

- A task with a pull request, on a repository with `automerge: safe`: the task beside the
  board, `/?work=<id>`, and the panel of the pull request, `/tasks?pulls=all&work=<owner>/<name>/<n>`.
- Settings › Connections › GitHub, for the address.
- «Automatic», in the bar, for a guard of the CI.

## Driving it with verify-kamar

Preconditions:

- `$V launch --github`, or `$V launch --no-web --github` for the terminal alone, then `$V doctor` all `ok`, with the line
  of the local GitHub.

- **To the automerge, in one go.** `$V automerge` queues a task with a "Done when", waits for its pull request on the local
  GitHub, starts a check, sees kamar leave the draft alone for two passes, has the check pass, and waits for kamar to
  merge it. It keeps `terminal-automerge.md`: every line is `ok`, `$V github pulls` says `merged (squash)`, main is one
  commit ahead, and kamar serve says `merged verify-kamar-seed/demo#<n> by itself`.
- **In the web.** With `N` the number `$V github pulls` gives, `$V browse automerge "goto=/tasks?pulls=all&work=verify-kamar-seed/demo/$N"
  "expect=[data-panel=work] h2::double" sleep=400 shot=merged`.
- **A CI that fails.** Queue another task with `$V mcp fix-ci add_task '{"repo":"demo","task":"Write double.txt again\n\nDone when:\n1. It has a line more.","pr":true,"start":true}'`,
  then `$V github check <n> tests failure "double.txt is wrong"`: `$RUN/logs/server.log` says `demo's CI failed: task T goes on
  to fix it (1 of 2)`, the head of the pull request moves in `$V github pulls`, and `$V github check <n> tests success` on
  the new head has it merged.
- **A review.** `$V github review <n> REQUEST_CHANGES "Say why."` shows in the pull request's Conversation.
- **Somebody else's pull request.** `$V github pull ana "Say good evening"` opens it with one file on a branch of its own;
  `draft=1`, `needs_review=1` (GitHub refuses the merge until somebody approves), `path=FILE`, `words=TEXT` and `body=TEXT`
  change it. A robot's is `"dependabot[bot]"`. What the app does with them: [pulls.md](./pulls.md).
- **The CI of main.** The seed's guard `Main's CI in red` watches it. `$V github run main ci failure "boom"`: within a minute
  `$RUN/logs/server.log` says `it runs again the jobs that failed`, and `$V github requests` has `rerun-failed-jobs`. The same
  command again ends that second attempt: failed, the guard makes a task; with `success`, it calls the run flaky.
  It takes each commit of main once, and a main still red is the same breakage: for the other end, merge another pull
  request, `$V github run main ci success`, wait a minute, and fail it again.
  A push that cancels the run before it is `$V github run main ci cancelled` and, at once, `pending`: main stays as it was.
  `$V mcp guards list_guards '{}'` gives its `last` either way.
- **From a computer.** After `$V worker`, a task with `"machine":"verify-worker"` has the worker clone, push and open its pull
  request on the local GitHub, whose address only the server has in its kamar.yaml.
- **Merged by the user.** From the app or its API, at the commit they read: [pulls.md](./pulls.md).
- **A release.** The CI of main and a new tag, for the next release: [next-release.md](./next-release.md).
- **The address.** `$V browse github-address "goto=/?settings=connections/github" "click=[data-fold]" "expect=[data-row=github-web]::Address of GitHub" sleep=400 shot=address`; changing it
  answers that kamar is connected, as does `$V mcp move-github set_setting '{"key":"github.web","value":"https://github.example.com"}'`.
- **What kamar asked.** `$V github requests` lists every request, with its answer and never the token.

## Gotchas

- The pull requests the seed makes (#6 to #23) are kamar's history and the local GitHub has none of them: their panels
  fail to read their activity, and kamar serve's log says 404 of the open ones on each pass. Those it opens start at #101.
- A check belongs to a commit: after a push the new head has none, and kamar waits for them again.
- With `--github`, kamar serve looks every 5 seconds (`--watch 5s`), and the demo's source is its address on the local GitHub,
  not the folder `$RUN/src/demo`.
- The local GitHub answers what kamar uses, under `/api/v3` and `/api/graphql` as a GitHub Enterprise Server: anything
  else is a 404 in `$V github requests`. It has no branch protection, releases with files (a tag is a release to kamar), issues, artifacts or app to install, and
  its web pages do not exist: do not click Open on GitHub. Connecting through kamar's app, also after moving to another
  address, is `TestConnectingAfterMovingToAnotherGitHubRegistersAnAppThere` in `internal/api`. With no protection, a review that asks for changes does not
  keep a pull request from merging.
- `scripts/verifygithub_test.go` runs kamar's own client against it, so a call the double lacks fails there first.
