# The inbox

The home page, `/`, is the inbox, in three views, the tabs of a `[role=tablist]` named «Now», the view and its filter
in the address (`?view=notices|alone`, `type`, `repo`, `show`):

- Waiting for you, by type (other people's pull requests, kamar's pull requests, questions: a task's question, a task
  that needs a person, a chat's question, the decisions of a pull request, a proposal, a repository's setup) and by
  project, picked in the Filter button of the list's head, each with its count. Tags only for what needs attention
  (clashes with, high risk). A proposal that only has notes for the brain is kamar's to settle and does not wait here.
- Notices, the last 7 days by day, what repeats on a day in one row that unfolds, a dot on the unread; filters Unread,
  Asking for something, All and by type, in the same Filter. Read and taken off are kept on the server
  (`/api/inbox/marks`), the same on every device.
- Merged by itself: each pull request kamar merged with nobody, not seen until the user marks it seen (button, `V`,
  or Mark all as seen), kept on the server as `alone:<pull>` read; this week's, and older ones while not seen. The
  tab says how many are not seen.

Nothing of a repository no longer in kamar's configuration shows. The one picked opens beside the list, in the quick
view (`aside[aria-label="Quick view"]`): someone else's pull request with its CI, what it clashes with, what it touches,
what it does and why, and Review on GitHub and Merge; one of kamar's with how far it is from merging by itself
(`automerge.missing`, in words), its evidence and Merge and Ask for changes; a notice that asks for something with what
the user can do and its button; one merged by itself with its brief, what the reviewer said, its «Done when» with the
screenshots and whether it reached production or is only in main. On a phone the quick view opens over the page.

## Sub-features

- `inbox-views` the three views and the filters, each count matching what the list shows.
- `inbox-quick` opens the picked one beside the list; J and K move, E takes a notice or a wait off (kept on the
  server), Enter opens its page.
- `inbox-merge` merges the pull request picked, from its quick view or with M, at a second press.
- `inbox-answer` answers a task's question from its quick view.
- `inbox-alone` looks back at what merged by itself and marks it seen, the same on every device.
- `inbox-phone` the tabs and the filter, and the quick view as a sheet.

## How to get to it (user POV)

- The sidebar's Now, or `G N`, at `/`.
- On a phone, Open the sidebar, then Now.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. The seed has #17 (`Greet in Galician`, every condition met in a repository
  with `automerge: safe`), #7 (a draft that misses several), #8 (a teammate's), the task `asks` and the merged #11 that
  kamar merged by itself. Launch's `kamar.yaml` has `automerge: safe`, so #17's row says it merges by itself as soon
  as GitHub lets it. `A` holds the id of `asks` (`$V seed`), and `QUICK='aside[aria-label="Quick view"]'`.
- **The plan's pause.** `$V api POST /worker/usage` with the week at `0.95` and its `ResetsAt` days ahead puts the
  queue on hold: the notices say «The plan holds the queue», until when, the time of that usage and of the next reading,
  15 minutes later. The agent double answers that reading, kamar's `/usage`, with what `$RUN/usage.txt` holds (lines as
  Claude Code writes them), or 5 % and 10 % without it.
- For the mockups, `VK_SIZE=1440x900` or `VK_SIZE=390x844`, `VK_SCHEME=light|dark` and `VK_LOCALE=es-ES`.

- **The groups and a pull request's quick view.** `$V browse inbox goto=/ "expect=[role=tab][aria-selected=true]::Waiting for you" "click=[data-ib^=\"pull:verify-kamar-seed/demo#17:\"]" "expect=$QUICK::To merge by itself" "expect=$QUICK::9 of 9" sleep=400 shot=pull`.
  The quick view says what #17 meets; #7's says what it lacks.
- **Merge from the quick view.** Continue with `"click=$QUICK >> role=button[name=/^Merge/]" "expect=$QUICK::Sure? Press again" "click=$QUICK >> role=button[name=/^Sure/]" sleep=1500 shot=merged`.
  #17 is the seed's and on no GitHub, so what shows is a refusal in a toast.
- **Merge one for real.** `launch --github`, open a pull request as [github.md](./github.md) says and leave a check
  pending, so that kamar does not merge it first. It is a draft, whose quick view has only Open and which the local GitHub
  does not merge: mark it ready with `$V api POST /pulls/verify-kamar-seed/demo/<n>/act '{"action":"ready"}'`. Then, either
  way, `$V github pulls` says `merged (squash)`:
  - In the web, once its row is of an open one: `$V browse inbox-merge goto=/ "click=[data-ib^=\"pull:verify-kamar-seed/demo#<n>:\"][data-ib$=\":open\"]" "click=$QUICK >> role=button[name=/^Merge/]" "click=$QUICK >> role=button[name=/^Sure/]" sleep=1500 shot=merged`.
  - Through the API, with `H` its `head_sha`: `$V api POST /pulls/verify-kamar-seed/demo/<n>/act '{"action":"merge","method":"squash","sha":"'$H'"}'`.
    A draft, or another `sha`, is refused with 405 or 409 in `$V github requests`.
- **Answer a question.** `$V browse inbox-answer goto=/ "click=[data-ib^=\"ask:$A:\"]" "click=$QUICK >> role=button[name=/^Another answer/]" "fill=$QUICK textarea::adiós" "click=$QUICK >> role=button[name=\"Answer\"]" "wait=text=Answer sent" sleep=400 shot=answered`;
  read it back with `$V cli after-answer -- kamar task $A`, which says `queued` (then `failed` with `the task's worktree
  is gone`, see answer-and-go-on.md).
- **Notices.** `$V browse inbox-notices goto=/ "click=role=tab[name=/^Notices/]" "url=/?view=notices" "click=[data-ib^=\"notice:\"]:has-text(\"Greet by name\")" "expect=$QUICK::What you can do" press=e "wait=text=Notice taken off" "click=role=button[name=\"Mark read\"]" sleep=400 shot=read`;
  read the marks back with `$V api GET /inbox/marks`. The seed's failed task is the notice that asks for something.
- **Merged by itself.** `$V browse inbox-alone "goto=/?view=alone" "expect=role=tab[name=/^Merged by itself/]::1" "click=[data-ib=\"alone:verify-kamar-seed/demo#11\"]" "expect=$QUICK::What the reviewer said" "expect=$QUICK::Only in main" "wait=main >> [aria-label=\"Not seen\"]" sleep=400 shot=unseen press=v "gone=main >> [aria-label=\"Not seen\"]" sleep=400 shot=seen`;
  read it back with `$V api GET /inbox/marks` (`alone:verify-kamar-seed/demo#11` in `read`), then a new browse
  (another device reads the same marks) still shows it seen. #11 is `first_pass`, with a brief, a review and a «Done
  when» with `greeting.png`.
- **The filter.** `$V browse inbox-filter goto=/ "click=role=button[name=\"Filter\"]" "click=role=menuitemradio[name=/^Kamar.s PRs/]" "url=/?type=kamar" "gone=[data-ib^=\"ask:\"]" sleep=400 shot=kamar`.
- **On a phone.** `VK_SIZE=390x844 $V browse inbox-phone goto=/ "expect=[role=tab][aria-selected=true]::Waiting for you" sleep=400 shot=list "click=[data-ib^=\"pull:verify-kamar-seed/demo#17:\"]" "expect=$QUICK::To merge by itself" sleep=400 shot=sheet "click=$QUICK >> role=button[name=\"Close\"]" "wait=[data-ib]"`.

## Gotchas

- Rows have `data-ib` set to their key (`pull:<owner/name#n>:…:<open|draft>`, `ask:<id>:…`, `task:<id>:…`, `decisions:<pull>:…`,
  `chat:<id>:<request>`, `alone:<pull>`, `notice:…`, `bundle:<day>:<sort>` with `data-n` notices), and the current one
  `aria-current`. They are not links: the shell's J and K leave them to the page.
- The number beside Now in the sidebar leaves pull requests out, as they have a section of their own: it does not match
  the tab's.
- The seed has three open pull requests of `verify-kamar-seed/archived`, not in the configuration: neither the
  inbox nor `/api/pulls` may show them.
- A notice is read once the user picks it, not the first one shown; the marks of notices go after 8 days.
- Over five full reloads in one page of the run's Chromium, every request waits (also on Work and PRs): navigate in
  the app or open a new browse for each journey.
- Merging needs GitHub, which has none of the seeded pull requests: the journey stops at its answer. Merge one of the local
  GitHub instead ([github.md](./github.md)).
- Merge stays disabled until kamar knows the pull request's head (`head_sha`): it merges only the commit the user saw.
- The line «It only lacks your OK: …» needs a pull request that misses exactly one condition; the seed has none.
- A toast that says all went well goes in 2 s: `wait=text=…` right after the action, before any `sleep`.
