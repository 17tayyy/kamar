# All the pull requests

«All pull requests», in [the history](./history.md), at `/tasks?pulls=all`: the open ones first, with where each is, and then
those that merged or closed, by days. It is drawn from one answer, `GET /api/prs`, which takes the filter in `state`, `q`,
`project`, `repo` and `author`; going down asks for it again with more `rows` of those that ended.

## Sub-features

- `pulls-open`: the open ones, of anybody, by when they were opened, those of robots last and in a line that unfolds when they
  are several. Each says under its title what kamar does with it, what it lacks to go in on its own or what it does, and
  first, in red, what went wrong.
- `pulls-days`: the merged and the closed by days, with their rounds, their time, their lines and their hour; more come on
  going down. A heading folds its rows.
- `pulls-beside`: a row opens its work beside the list, as [a work beside the board](./work.md); `J` and `K` go through
  the whole list as it is seen.
- `pulls-moved`: `/pulls` opens here with its filter and what was open, and `/pulls/<owner>/<name>/<n>` opens that one here.
- `pulls-merge`: one button, «Merge». A draft goes in with one press; one whose checks run is left to go in once they
  pass, and that can be taken off.
- `pulls-talk`: the Conversation tab: read it, comment, approve and ask for changes.
- `pulls-filter`: all, open, merged or closed, each with its number, words, project, repository and author, in all that
  kamar keeps.
- `pulls-terminal`: the open ones with their briefs in `kamar prs`, and one whole in `kamar pr <owner/name#n>`.
- `pulls-mcp`: the same from a session, with `list_pulls` and `get_pull`.
- `pulls-menu`: right click or a long press: merge, or keep out one that goes in on its own, open on GitHub and copy the
  link. Close and reopen are in the menu of the panel.

## How to get to it (user POV)

- «History» in the bar, or its tab on a phone, and «All pull requests» over the days.
- A link to a pull request, from a notification or the board.

## Driving it with verify-kamar

Preconditions: `$V launch --github`, as in [the board](./board.md);
`ON=("goto=/" "wait=[data-inbox]")` and `R=verify-kamar-seed/demo`. The seed fills the page, but its
pull requests are not on the local GitHub: open there the ones to act on, and they are on the page at once.

```sh
$V github pull ana "Say good evening" body="It greets by the hour."      # somebody else's
$V github pull luis "Greet in French" draft=1                            # a draft
$V github pull "dependabot[bot]" "Bump the checkout action"              # a robot's
$V github pull ana "Change the greeting" needs_review=1                  # GitHub refuses to merge it without a review
$V github pull luis "Rewrite the greeting" path=greet.sh words="echo hi" # two on the same file end in a conflict
$V mcp add-draft add_task '{"repo":"demo","task":"Say good night","pr":true,"start":true}'   # kamar's own draft, in some 10 s
```

- The handles: `[data-place=pulls]` in the history; `[data-look=pulls]`; `[data-pulls=open|<day>]`, a group, with
  `[data-fold]` in its heading; `[data-row="pull:<owner>/<name>#<n>"]`, with `[data-why]` for its second line, whose `[data-line]` is where
  it is, after what went wrong, and `[data-repo]` for its repository, only where its project has several
  ([the inbox](./inbox.md) says how to have them); `[data-fold="pulls:robots"]`; `[data-history-filter=all|open|merged|closed]`; `[data-look=pulls] [data-older]`;
  `[data-filter] input[type=search]` in the header, after `[data-filter-button]` on a phone, where `[data-unfilter]` takes it off;
  `[data-does=merge|hold|github|link]` in a menu;
  `[data-panel=work] header [aria-haspopup=menu]` for the menu of the panel, with `[data-does=close|reopen]`;
  `[data-work-tab=talk]` and `[data-talk-does=comment|approve|changes]`; `[data-deed=merge|hold|sure]`; `[data-confirm]`;
  `[data-github]` once the panel has read GitHub, only for one with checks or a conflict there.
- **Open one and pass.** `VK_SIZE=1440x900 $V browse pulls "${ON[@]}" "click=[data-page=history]" "click=[data-place=pulls]"
  "click=[data-row=\"pull:$R#101\"]" "wait=[data-work=\"$R/101\"]" press=j press=k press=Escape "gone=[data-panel=work]"`.
- **Merge a draft.** `"click=[data-row=\"pull:$R#<n>\"]" "click=[data-deed=merge]" "wait=[data-pulls=\"<today>\"] [data-row=\"pull:$R#<n>\"]"`:
  the row goes at once to the head of those of today, and `$V github pulls` says `merged (squash)`.
- **Leave one for when its checks end.** `$V github check 101 tests pending`, then `"click=[data-deed=merge]"
  "wait=[data-deed=hold]"`. With `$V github check 101 tests success`, within ten seconds kamar merges it by itself and its
  log says `as asked, now that it was ready`.
- **Another commit while it waits.** Leave #101 so, give its branch another commit and look within ten seconds: the row and
  the foot say `Another commit came since you asked to merge it`, with «Merge» again, and the log `is not merged as asked`.
  With a check that fails instead, the row says it in red and both say `It did not go in: a check failed`.

  ```sh
  G=$RUN/github/repos/$R.git; git -C $G update-ref refs/heads/theirs-101 "$(git -C $G -c user.name=ana -c user.email=verify@kamar.invalid \
    commit-tree 'theirs-101^{tree}' -p theirs-101 -m "One more")"; $V github check 101 tests pending
  ```
- **A conflict while it waits.** Open two with `path=greet.sh`, leave the first waiting for its check, merge the second and
  have the check pass: within ten seconds its row and its foot say `It did not go in: it
  had conflicts with its base`. That merge also leaves the seed's #17 to be checked on its base: it stays where it was, with
  `it has no check on GitHub`. A draft so stays a draft. The two need different
  `words`, or there is no conflict.
- **A review while it waits.** Approve the one with `needs_review`, leave it waiting, then `$V github review <n>
  REQUEST_CHANGES "why"` and have its check pass: `It did not go in: GitHub asked for a review that approves it`. Approved
  again, «Merge» merges it. Its base or anything else that keeps one out is in
  `TestWhatCannotGoInAsTheUserAskedStaysOutWithWhy`.
- **One that still goes in on its own.** With a mark that is not of the button, `$V api POST /pulls/$R/<n>/act
  '{"action":"automerge"}'` on the one with `needs_review` and a check that passes: within ten seconds its row and its foot say
  `Goes in on its own once a review approves it, as GitHub asks`, with «Merge» and «Do not merge it yet», which takes it off.
- **A draft again.** Leave a draft waiting for its check, have it pass and, as soon as `$V github pulls` no longer says it is
  a draft, put the check back to `pending`: «Do not merge it yet», or another commit, makes it `a draft` there again.
- **Before GitHub is read again.** `$V api POST /pulls/$R/101/act '{"action":"close"}' && kill -STOP $GITHUB_PID` keeps kamar
  from reading it: `/pulls/$R/101` still says open, and `/prs?state=closed`, `/work/$R/101`, `/board` and `/frame` have it closed.
  `kill -CONT $GITHUB_PID` lets it go on; the pid is in `$RUN/state.env`.
- **The numbers.** `"expect=[data-history-filter=open]::<n>"` after each press: merging or closing one takes it from the open
  ones and puts it with the others at once.
- **What GitHub refuses.** Merge the one with `needs_review`, or the second of two on the same file: the row comes back to
  its place and a notice says why. With `$V github check <n> tests failure "why"`, merging asks first.
- **Talk.** `"click=[data-work-tab=talk]" "fill=[data-talk] textarea::Hello" "click=[data-talk-does=comment]"
  "expect=[data-talk]::Hello" "click=[data-talk-does=approve]"`; `$V github requests` lists both.
- **The filter.** `"goto=/tasks?pulls=all" "click=[data-history-filter=closed]" "url=/tasks?pulls=closed"
  "fill=[data-filter] input[type=search]::rewrite" "url=/tasks?pulls=closed&q=rewrite"`: the numbers of the others are those
  that pass the words too.
- **Undo.** `$V automerge` has one task go in on its own. In the menu of its panel, `"click=[data-does=revert]"` opens the
  pull request that undoes it, at the head of `[data-pulls=open]`, whose panel says `PR to review` here and from the board,
  as one the user opened does, and the row of the one it undoes says `PR <n> undoes it`; meanwhile that row and
  `[data-undone]` say `kamar is undoing it`, and the menu no longer offers it. Close that one, with
  `$V api POST /pulls/$R/<n>/act '{"action":"close"}'`: the row no longer says it, and the menu has «Undo» again. One of
  the days before does the same: give the merged one an older `merged_at` in `$RUN/github/state.json` and go down to its day.
- **Released.** `git -C $RUN/github/repos/$R.git tag v0.3.0 main`: once `$V mcp releases list_releases '{"repo":"demo"}'` has
  it, the icon of the merged rows says `In production`. That of one merged after it says `To release`, as the board and `GET /api/history` do.
- **The brief.** The seeded #7 has one: `"goto=/tasks?pulls=all&work=$R/7" "expect=[data-work-body]::Greets in Spanish"
  "expect=[data-work-body]::Touches the same files as PR 8"`. One kamar has not read says `Not read yet` under Risk.
  #7 has its risks, as the commit it is at is not the one its reviewer read. #17, whose commit was approved, has none: no Risk in
  `[data-facts]` of `work=$R/17`, no `Before merging`, no `[data-risk]` in its row and its card, and `no_risks` in `get_pull`.
- **In the terminal and from a session.** `$V cli prs -- kamar prs` lists #7 with its summary and `touches the same files as #8`;
  `$V cli pr-7 -- kamar pr $R#7` has its brief whole, with why, the changes, the risks and what to look at; and
  `$V mcp get-pull get_pull '{"repo":"demo","number":7}'` the same with the id of its task, as `list_pulls` has it among the open ones.
- **The addresses of before.** `"goto=/pulls/$R/106?tab=changes" "url=/tasks?pulls=all&work=$R/106&tab=changes"
  "wait=[data-work-tab=changes][aria-selected=true]" "wait=[data-code]"`, and `"goto=/pulls?q=greet" "url=/tasks?pulls=all&q=greet"`.
- **On a phone.** `VK_SIZE=390x844 VK_TOUCH=1`, with
  `"longpress=[data-row=…]"` for the menu, and `[aria-label="Back"]` in the panel's header to go back to the list.
- **Beside the mockup.** `VK_LOCALE=es-ES`, at `1440x900` and `390x844`, in `VK_SCHEME=light` and `dark`. To fill the list
  or to empty it, `"answer=/prs::<file>"` before the first `goto` has the page draw the JSON of a file.

## Gotchas

- `kamar` holds a merge, one of its own too, a close or a reopening for ten minutes until it reads GitHub again: `GET /api/prs`, `GET /api/work`
  and the board say it before `GET /api/pulls` does. The local GitHub answers at once, so it is only seen here with it
  stopped, as above; `TestWhatTheUserDidStandsBeforeGitHubIsReadAgain` has it too.
- A menu closes as the page scrolls: `"scroll=[data-card*=…]" sleep=500` goes before its `rclick`, and before a `longpress`.
- A task started by the walk before opens its pull request some seconds later, and the number of the open ones goes up with it.
- The changes and the conversation of a pull request of the seed answer 404: only those of `$V github pull` and of a task
  run there are on the local GitHub.
- The brief of a pull request needs an agent that writes it: it is in `ui/src/app/HistoryPulls.test.tsx`, with the high risk that
  asks first; what the server answers is in `internal/api/prs_test.go`.
