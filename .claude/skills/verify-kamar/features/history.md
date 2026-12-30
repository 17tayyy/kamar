# The history

The page at `/tasks`: what ended since the user was last there, or the day chosen, with what it adds up to and its works by
project, and under it the days before; at its right, the days of the month, what waits for a release and what did not work out. It
is drawn from one answer, `GET /api/history`, and the month from `GET /api/history/calendar?from=…&to=…`, which nothing waits for. The days before
come from `GET /api/history?before=…` on going down, or as a day they do not reach is chosen, and `GET /api/history?day=…` is
asked for a day before the last two weeks that the filter leaves with nothing. «To release» asks with
`filter=to_release&by=repo` and is by repository.

## Sub-features

- `history-new`: on coming in, what ended since the last visit, «17 pieces of work since last night», and under a line what
  the user had seen. The first time it is what ended today, and after more than a week away, that of a week.
- `history-days`: each day with its heading and its rows by project, what did not work out first; the releases before them, and
  after them the checks that passed when run again and the brain put in order. The robots' go in one row for each project, which
  unfolds, and so do those a project has over 20, or over 8 in a day before.
- `history-calendar`: each day of the month is darker the more ended in it, with a red dot when something did not work out. One
  pressed is chosen, with the filter as it is; one with nothing says so. The heading of a day before chooses it too. On a phone
  the last seven days go over the list, and a button at the top puts the month there.
- `history-sum`: how many of each kind, how many did not work out, how many went in alone and what they cost, and of how many
  that is not known.
- `history-rows`: each work says what it did, and one that did not work out why, and whether it was done again and went in.
- `history-aside`: what waits for a release in each repository, which is a filter too, and the last five that did not work out,
  each of which opens wherever its day is.
- `history-filters`: in production, to release, did not work out, reports and cancelled, each only with something in it. A
  filter, the words and the repository keep the day chosen, and leave out what is new.
- `history-open`: a row opens at the right; `J` and `K` pass by the whole list, bringing the days before near its end. A
  release has its notes, its pull requests and «Write the notes» when it has none; a page has its versions and comments, and
  opens whole. `F` gives a work all the width, and what `J` and `K` pass to keeps it.
- `history-to-release`: after which version, since when they wait, its pull requests and what is left to do, which
  is marked as done.
- `history-menu`: right click or a long press on a work: open its pull request on GitHub, copy the link, duplicate it and
  delete it, which asks first.
- `history-moved`: `/tasks/<id>` opens here once it ended, in the inbox while it waits for the user and on the board until
  then; `/pages` is the reports and `/pages/<id>` the page whole; `/releases/<owner>/<name>/<tag>` opens the release here
  and `/releases/next/…` «To release».

## How to get to it (user POV)

- «History» in the bar, or its tab on a phone.
- «N finished yesterday», under Finished on the board, or a link to a task, a page or a release.

## Driving it with verify-kamar

Preconditions: `$V launch`, as in [the board](./board.md);
`ON=("goto=/" "wait=[data-inbox]")` and `R=verify-kamar-seed/demo`. The seed has the release `v0.2.0`
with its notes, #9 and #10 waiting for the next one with four things left to do, a check that passed when run again, and the
tasks `first_pass` and `minors`, of yesterday, and `failed` and `needs_human`, of today. `done` is not here: its pull request is
open, so it is on the board. There is no page: publish one as a task, with
`$V mcp page publish_page '{"title":"…","task":"<minors>","files":[{"path":"index.html","text":"…"}]}'`, whose answer has its id.

- The handles: `[data-history]`; `[data-new]` for what is new to the user and `[data-chosen]` for the day chosen, which has its
  `data-day` too; in either, `[data-lead]`, its heading, and `[data-sum]`; `[data-seen]`, the line up to where it was seen;
  `[data-band=<project>]`; `[data-day-cell=<day>]`, a day as `2026-01-31`, with `[aria-pressed=true]` on the one chosen: those of the
  month are in `[data-rail]`, and over the list there are seven more that do not show with room for it; `[data-month=<month>]` and
  `[data-month-button]`, on a phone; `[data-latest]`, back from a day; `[data-wait="<owner>/<name>"]` and `[data-apart=<row>]` in the
  column at the right; `[data-more]` and `[data-fold]`, what unfolds; `[data-gist]` and `[data-why]` in a row;
  `[data-choose=<day>]`, the heading of a day before; `[data-history-filter=all|production|to_release|failed|report|cancelled]`;
  `[data-day=<day>]`, with `[data-none]` when it has nothing; `[data-row="task:<id>"]`, `[data-row="pull:<owner>/<name>#<n>"]`,
  `[data-row="page:<id>"]`, `[data-row="release:<owner>/<name>@<tag>"]`, `[data-row="guard:<n>"]` and `[data-row="brain:<time>"]`;
  `[data-panel=work]` and `[data-work="<id>"]` for what is open; `[data-release-pull=<n>]`, `[data-notes]` and `[data-deed=write]`
  in a release; `[data-release="<owner>/<name>"]` and `[data-todo]` in «To release»; `[data-filter]` in the header, and on a phone
  `[data-filter-button]` and `[data-unfilter]`; `[data-does=github|link|duplicate|delete]` in a menu, and `[data-confirm]` with `[data-deed=sure]`.
- **One request.** `$V browse history "${ON[@]}" "click=[data-page=history]" "wait=[data-history] [data-row]"`: of the page,
  the server is only asked for `/api/history` and the calendar.
- **What is new.** The device keeps when the user was last there in `kamar.history.seen`, `{"since":0,"last":<ms>}`: with a `last` of
  yesterday, set with `localStorage` before the first `goto`, `"wait=[data-new]"` has what ended since then and `[data-seen]` under it.
- **A day of the month.** `"click=[data-rail] [data-day-cell=\"<yesterday>\"]" "wait=[data-chosen][data-day=\"<yesterday>\"]"
  "click=[data-latest]" "wait=[data-new]"`.
- **What waits, at the right.** `"click=[data-wait=\"$R\"]" "wait=[data-release=\"$R\"]" "click=[data-wait=\"$R\"]" "wait=[data-new]"`.
- **A day, a work and the next.** `"click=[data-rail] [data-day-cell=\"<yesterday>\"]" "click=[data-row=\"task:<first_pass>\"]"
  "wait=[data-work=\"<first_pass>\"]" press=k "wait=[data-work=\"<minors>\"]" press=j press=Escape "gone=[data-panel=work]"`.
  The header of the page, with its filter, stays in sight after a day is pressed.
- **A release and one of its pull requests.** `"click=[data-row=\"release:$R@v0.2.0\"]" "expect=[data-notes]::A test script"
  "click=[data-release-pull=\"6\"]" "wait=[data-work=\"$R/6\"]" press=Escape "wait=[data-notes]"`: closing it goes back to the
  release, and the day chosen is the same all along.
- **What did not work out.** `"click=[data-history-filter=failed]" "wait=[data-row=\"task:<failed>\"]"
  "gone=[data-row^=release]"`; a day pressed then keeps the filter, and a filter pressed keeps the day.
- **Something left to do.** `"click=[data-history-filter=to_release]" "wait=[data-release=\"$R\"]" "click=[data-todo] >> nth=0"`:
  it goes at once, and `$V api GET "/history?filter=to_release&by=repo"` has one less. `Undo`, within 5 s, brings it back.
- **A report.** With a page published, `"click=[data-history-filter=report]" "click=[data-row^=\"page:\"]"
  "wait=[data-panel=work] iframe"`, and `press=f` opens it whole at `/pages/<id>`.
- **Delete.** `"rclick=[data-row=\"task:<failed>\"]" "click=[data-does=delete]" "wait=[data-confirm]" "click=[data-deed=sure]"
  "gone=[data-row=\"task:<failed>\"]"`; `$V api GET /tasks/<failed>` answers 404.
- **The addresses of before.** `"goto=/tasks/<first_pass>"`, `"goto=/tasks/<asks>"`, which goes to the inbox,
  `"goto=/releases/$R/v0.2.0"` and `"goto=/releases/next/$R"`. `?tab=proofs`, `rounds`, `changes` or `session` after a task
  opens it there.
- **At all the width.** With a page published by `<minors>`: `"click=[data-row=\"task:<failed>\"]" press=f
  "wait=[data-wide]"`, and `press=j` until `"wait=[data-work^=\"page:\"][data-wide]"`: the page has all the width too.
- **On a phone.** `VK_SIZE=390x844 VK_TOUCH=1`, with
  `"longpress=[data-row=…]"` for the menu, `[data-phone-project]` for the chosen project and `[aria-label="Back"]` to go back.
- **Beside the mockup.** `VK_LOCALE=es-ES`, at `1440x900` and `390x844`, in `VK_SCHEME=light` and `dark`. To fill the page, to
  empty it or to have a day of 40 works, `"answer=/history::<file>"` before the first `goto` draws the JSON of a file.

## Gotchas

- On the first visit the browser gives kamar its zone, and the days move to it: wait 2 s before pressing one.
- The numbers of the filters are of the last two weeks; «To release» counts all that waits, whenever it merged.
- The days are those of the user's zone in kamar's settings, not the browser's.
- The hours of the rows are the browser's.
- Something open beside the page takes the room of the column at the right: `[data-rail]` is there and not seen.
- The heading of a day counts neither the pages, the robots' nor what only happened; with a filter, only what it leaves.
- `$V api` and the page say a task is gone at once, but a deleted one whose pull request merged leaves that in its place.
- The seed has a guard's row but none of the brain's: `ui/src/app/History.test.tsx` has it, and what the server answers is in
  `internal/api/history_test.go`.
- Take the dark screenshots one journey at a time: several at once came out light.
