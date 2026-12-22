# The inbox

The home page, `/`, is the inbox, in three views that filter the list, the view and its filter in the address
(`?view=notices|alone`, `type`, `repo`, `show`):

- Waiting for you, by type (other people's pull requests, kamar's pull requests, questions: a task's question, a task
  that needs a person, Strange's proposals, a repository's setup) and by project, picked in the filter of the list's
  head (`.select.pick`), each with its count. Rows take two lines; tags only for what needs attention (clashes with,
  high risk).
- Notices, the last 7 days by day, what repeats on a day in one row that unfolds, a dot on the unread; filters Unread,
  Asking for something, All and by type, in the same filter. Read and taken off are kept on the server (`/api/inbox/marks`), the same on
  every device.
- Merged by itself: each pull request kamar merged with nobody, not seen until the user marks it seen (button, `V`,
  or Mark all as seen), kept on the server as `alone:<pull>` read; this week's, and older ones while not seen. The
  tab says how many are not seen, and the sidebar's count (`.sb-count`) adds them to what waits.

Nothing of a repository no longer in kamar's configuration shows. The one picked opens beside the list: someone
else's pull request with its CI, what it clashes with, what it touches, what it does and why, and Review on GitHub and
Merge; one of kamar's with how far it is from merging by itself (`automerge.missing`, in words), its evidence and Merge
and Ask for changes; a notice that asks for something with what the user can do and its button; one merged by itself with its brief, what
the reviewer said, its «Done when» with the screenshots and whether it reached production or is only in main. The views are the tabs of the list's head (`.ib-views`). On a phone
they are the tabs under the title, the filters a row of chips under them, and the quick view opens over the page.

## Sub-features

- `inbox-views` the three views and the filters, each count matching what the list shows.
- `inbox-quick` opens the picked one beside the list; J and K move, E takes a notice or a wait off (kept on the
  server), Enter opens its page.
- `inbox-merge` merges the pull request picked, from its quick view or with M, at a second press.
- `inbox-answer` answers a task's question from its quick view.
- `inbox-alone` looks back at what merged by itself and marks it seen, the same on every device.
- `inbox-phone` the tabs and chips, and the quick view as a sheet.

## How to get to it (user POV)

- The sidebar's Inbox, or `G N`, at `/`.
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
  does the factory at the sidebar's foot (`.sb-now`, which opens it). The agent double answers that reading, kamar's `/usage`, with what
  `$RUN/usage.txt` holds (lines as Claude Code writes them), or 5 % and 10 % without it.
- For the mockups, `VK_SIZE=1440x900` or `VK_SIZE=390x844`, `VK_SCHEME=light|dark` and `VK_LOCALE=es-ES`.

- **A pull request's quick view.** With `Q='aside[aria-label="Quick view"]'`, `$V browse inbox goto=/ "click=[data-ib^=\"pull:verify-kamar-seed/demo#17:\"]" "expect=$Q::To merge by itself" "expect=$Q::9 of 9" sleep=400 shot=pull`.
  The quick view says what #17 meets; #7's says what it lacks.
- **Merge from the quick view.** Continue with `"click=$Q button:has-text('Merge')" "click=$Q button:has-text('Sure?')" sleep=1500 shot=merged`:
  the button asks once before it merges. #17 is the seed's and on no GitHub, so what shows is a refusal in a toast.
- **Merge one for real.** `launch --github`, open a pull request as [github.md](./github.md) says and leave a check
  pending, so that kamar does not merge it first. It is a draft, whose quick view has only Open and which the local GitHub
  does not merge: mark it ready with `$V api POST /pulls/verify-kamar-seed/demo/<n>/act '{"action":"ready"}'`. Then, either
  way, `$V github pulls` says `merged (squash)`:
  - In the web, once its row is of an open one: `$V browse inbox-merge goto=/ "click=[data-ib^=\"pull:verify-kamar-seed/demo#<n>:\"][data-ib$=\":open\"]" "click=$Q button:has-text('Merge')" "click=$Q button:has-text('Sure?')" sleep=1500 shot=merged`.
  - Through the API, with `H` its `head_sha`: `$V api POST /pulls/verify-kamar-seed/demo/<n>/act '{"action":"merge","method":"squash","sha":"'$H'"}'`.
    A draft, or another `sha`, is refused with 405 or 409 in `$V github requests`.
- **Answer a question.** `$V browse inbox-answer goto=/ "click=[data-ib^=\"ask:$A:\"]" "fill=.ib-quick .go-on textarea::adiós" "click=.ib-quick .go-on button.primary" "expect=.toast::Answer sent" shot=answered`;
  read it back with `$V cli after-answer -- kamar task $A`, which says `queued` (then `failed` with `the task's worktree
  is gone`, see answer-and-go-on.md).
- **Notices.** `$V browse inbox-notices goto=/ "click=.ib-views button:has-text('Notices')" "click=.ib-notice.asks" "expect=.ib-quick::What you can do" press=e "expect=.toast::Notice taken off" "click=text=Mark all as read" shot=read`;
  read the marks back with `$V api GET /inbox/marks`. The seed's failed task is the notice that asks for something.
- **Merged by itself.** `$V browse inbox-alone goto=/?view=alone "expect=.ib-views button:has-text('Merged by itself') .wb-n::1" "expect=.sb-count::11" "click=[data-ib=\"alone:verify-kamar-seed/demo#11\"]" "expect=.ib-quick::What the reviewer said" "expect=.ib-quick::Only in main" sleep=400 shot=unseen press=v "gone=.ib-views button:has-text('Merged by itself') .wb-n" sleep=400 shot=seen`;
  read it back with `$V api GET /inbox/marks` (`alone:verify-kamar-seed/demo#11` in `read`), then a new browse
  (another device reads the same marks) still shows it seen. The sidebar's 11 is the seed's 10 waits (#21 to #23 and the proposal of a note among them, for the review of the inbox) and #11. #11 is `first_pass`, with a brief, a review and a «Done
  when» with `greeting.png`.
- **On a phone.** `VK_SIZE=390x844 $V browse inbox-phone goto=/ "expect=.ib-tabs::Waiting for you" "click=.ib-chipbar button:has-text('Kamar')" "url=/?type=kamar" sleep=400 shot=cards`.

## Gotchas

- The steps of the two quick views and merges above were checked against the page rendered in a test, not yet driven in a
  browser. The other steps here still name `.ib-…` classes, which the interface no longer has: find the row by its
  `data-ib` and the quick view by its label, as those do.
- Rows are `div`s with `data-ib` set to their key (`pull:<owner/name#n>:…:<open|draft>`, `ask:<id>:…`,
  `alone:<pull>`, `notice:…`, `bundle:<day>:<sort>` with `data-n` notices), not `a.row`: the shell's J and K leave them
  to the page.
- The seed has three open pull requests of `verify-kamar-seed/archived`, not in the configuration: the inbox must not
  show them, though `/api/pulls` still lists them.
- A notice is read once the user picks it, not the first one shown; the marks of notices go after 8 days.
- Over five full reloads in one page of the run's Chromium, every request waits (also on Work and PRs): navigate in
  the app or open a new browse for each journey.
- Merging needs GitHub, which has none of the seeded pull requests: the journey stops at its answer. Merge one of the local
  GitHub instead ([github.md](./github.md)).
- Merge stays disabled until kamar knows the pull request's head (`head_sha`): it merges only the commit the user saw.
- The line «It only lacks your OK: …» needs a pull request that misses exactly one condition; the seed has none.
