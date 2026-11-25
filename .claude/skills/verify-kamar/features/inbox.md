# The inbox

The home page, `/`, is the inbox: what only the user can decide (Waiting for you: pull requests to merge, a task's
question, a task that needs a person, Strange's proposals, a repository's setup to accept and the next release once
something merged after the latest one), the notices that ask nothing (tasks running, queued and ended, a release in
production) and the pull requests kamar merged by itself this week. The one picked opens beside the list: a pull
request with how far it is from merging by itself (`automerge.missing`, in words), what it does, its task's evidence
and its top risk, and Merge and Ask for changes below; a question with the box to answer it. On a phone each is a card
with two buttons, and the quick view opens over the page.

## Sub-features

- `inbox-groups` lists the three groups, with how many each holds in the sidebar and in the phone's tabs.
- `inbox-quick` opens the picked one beside the list; J and K move, E takes one off (kept per browser), Enter opens its
  page.
- `inbox-merge` merges the pull request picked, from its quick view or with M, at a second press.
- `inbox-answer` answers a task's question from its quick view.
- `inbox-phone` shows the cards with their buttons, and the quick view as a sheet.

## How to get to it (user POV)

- The rail's Inbox, or `G N`, at `/`.
- On a phone, the tab bar's Inbox.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. The seed has #17 (`Greet in Galician`, every condition met in a repository
  with `automerge: safe`), #7 (a draft that misses several), #8 (a teammate's), the task `asks` and the merged #11 that
  kamar merged by itself. Launch's `kamar.yaml` has `automerge: safe`, so #17's row says it merges by itself as soon
  as GitHub lets it, and the seed's plan usage (88 % of the week) shows under the title on a phone. `A` holds the id of
  `asks` (`$V seed`).
- **The plan's pause.** `$V api POST /worker/usage` with the week at `0.95` and its `ResetsAt` days ahead puts the
  queue on hold: the notices say until when, the time of that usage and of the next reading, 15 minutes later, and so
  does the Claude plan card on Agents. The agent double answers that reading, kamar's `/usage`, with what
  `$RUN/usage.txt` holds (lines as Claude Code writes them), or 5 % and 10 % without it.
- For the mockups, `VK_SIZE=1440x900` or `VK_SIZE=390x844`, `VK_SCHEME=light|dark` and `VK_LOCALE=es-ES`.

- **The groups and a pull request's quick view.** `$V browse inbox goto=/ "expect=.ib-head::Waiting for you" "click=[data-ib^=\"pull:verify-kamar-seed/demo#17:\"]" "expect=.ib-alone::To merge by itself" "expect=.ib-alone::9 of 9" sleep=400 shot=pull`.
  The quick view says what #17 meets; #7's says what it lacks.
- **Merge from the quick view.** Continue with `"click=.ib-quick-foot button.primary" "expect=.ib-quick-foot::Sure?" "click=.ib-quick-foot button.primary" sleep=1500 shot=merged`.
  The isolated kamar has no GitHub: the request reaches the server, which asks GitHub to merge #17 and shows GitHub's
  refusal in a toast. That the server merges through GitHub, at the commit the quick view read, is `TestMergingAPullRequestFromTheApp` in
  `internal/api`.
- **Answer a question.** `$V browse inbox-answer goto=/ "click=[data-ib^=\"ask:$A:\"]" "fill=.ib-quick .go-on textarea::adiós" "click=.ib-quick .go-on button.primary" "expect=.toast::Answer sent" shot=answered`;
  read it back with `$V cli after-answer -- kamar task $A`, which says `queued` (then `failed` with `the task's worktree
  is gone`, see answer-and-go-on.md).
- **On a phone.** `VK_SIZE=390x844 $V browse inbox-phone goto=/ "expect=.ib-tabs::Waiting for you" sleep=400 shot=cards`.

## Gotchas

- Rows are `div.ib-row` with `data-ib` set to their key (`pull:<owner/name#n>:…`, `ask:<id>:…`, `alone:<pull>`), not
  `a.row`: the shell's J and K leave them to the page.
- What E takes off stays off in that browser (`localStorage`, `kamar:inbox-hidden`) until the item changes or the user
  puts them back.
- Merging needs GitHub, which the isolated kamar has not: the journey stops at GitHub's answer.
- Merge stays disabled until kamar knows the pull request's head (`head_sha`): it merges only the commit the user saw.
- The line «It only lacks your OK: …» needs a pull request that misses exactly one condition; the seed has none.
