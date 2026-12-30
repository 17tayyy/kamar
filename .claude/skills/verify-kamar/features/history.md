# The history

The page at `/tasks`: the bars of the last two weeks, the day chosen with its figures, its drawing by the hour and its list,
and under it the days before. It is drawn from one answer, `GET /api/history`; the days before come from
`GET /api/history?before=…` on going down, or as a day they do not reach is chosen, and `GET /api/history?day=…` is asked for a
day before the bars that the filter leaves with nothing. «To release» asks with `filter=to_release&by=repo` and is by repository.

## Sub-features

- `history-days`: each day with its heading and its rows: works, pull requests with no task, pages, and in quieter rows
  the releases, the checks that passed when run again and the brain put in order. The robots' go in one row that unfolds.
- `history-bars`: a day pressed is chosen, with the filter as it is; one with nothing says so. On coming in, today. The
  heading of a day before chooses it too, and one from before the bars marks none.
- `history-figures`: how many works, how many did not work out, what they cost, of how many that is not known, and how many
  went in alone.
- `history-drawing`: a line for each project and a strip for each task of kamar's, from its first start to its end. Those at
  once go one under the other, one past midnight is cut in both days, and a filter dims those it leaves out. «To release»
  has none.
- `history-filters`: in production, to release, did not work out, reports and cancelled, each only with something in it. A
  filter, the words and the repository keep the day chosen, and a line over it goes to what they find after that day.
- `history-open`: a row opens at the right; `J` and `K` pass by the whole list, bringing the days before near its end. A
  release has its notes, its pull requests and «Write the notes» when it has none; a page has its versions and comments, and
  opens whole. `F` gives a work all the width, and what `J` and `K` pass to keeps it.
- `history-to-release`: the latest version, since when the next one waits, its pull requests and what is left to do, which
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

- The handles: `[data-history]`; `[data-bar=<day>]`, a day as `2026-01-31`, with `[aria-pressed=true]` on the one chosen;
  `[data-chosen]` for the day chosen, which has its `data-day` too, and in it `[data-figure=works|failed|cost|alone]`,
  `[data-drawing]`, `[data-drawn=<project>]`, `[data-strip=<id>]` with `[data-off]` when dimmed, and `[data-over]`, which says
  the one under the pointer; `[data-touch]` in a strip, its room for a finger on a phone; `[data-later=<day>]`, the line to what
  a filter finds after the day chosen; `[data-choose=<day>]`, the heading of a day before; `[data-history-filter=all|production|to_release|failed|report|cancelled]`;
  `[data-day=<day>]`, with `[data-none]` when it has nothing; `[data-row="task:<id>"]`, `[data-row="pull:<owner>/<name>#<n>"]`,
  `[data-row="page:<id>"]`, `[data-row="release:<owner>/<name>@<tag>"]`, `[data-row="guard:<n>"]` and `[data-row="brain:<time>"]`;
  `[data-panel=work]` and `[data-work="<id>"]` for what is open; `[data-release-pull=<n>]`, `[data-notes]` and `[data-deed=write]`
  in a release; `[data-release="<owner>/<name>"]` and `[data-todo]` in «To release»; `[data-filter-button]`, `[data-filter]` and
  `[data-unfilter]`; `[data-does=github|link|duplicate|delete]` in a menu, and `[data-confirm]` with `[data-deed=sure]`.
- **One request.** `$V browse history "${ON[@]}" "click=[data-page=history]" "wait=[data-history] [data-row]"`: of the page,
  the server is only asked for `/api/history`.
- **A day by the hour.** `"click=[data-bar=\"<yesterday>\"]" "wait=[data-chosen][data-day=\"<yesterday>\"]"
  "click=[data-strip=\"<first_pass>\"]" "wait=[data-work=\"<first_pass>\"]" press=Escape "click=[data-history-filter=failed]"
  "wait=[data-strip=\"<first_pass>\"][data-off]"`: the figures, the drawing and the list are those of the day, a strip opens its
  work, and a filter keeps the day and dims it.
- **A day, a work and the next.** `"click=[data-bar=\"<yesterday>\"]" "click=[data-row=\"task:<first_pass>\"]"
  "wait=[data-work=\"<first_pass>\"]" press=k "wait=[data-work=\"<minors>\"]" press=j press=Escape "gone=[data-panel=work]"`.
  The header of the page, with its filter, stays in sight after a day is pressed.
- **A release and one of its pull requests.** `"click=[data-row=\"release:$R@v0.2.0\"]" "expect=[data-notes]::A test script"
  "click=[data-release-pull=\"6\"]" "wait=[data-work=\"$R/6\"]" press=Escape "wait=[data-notes]"`: closing it goes back to the
  release, and the day chosen is the same all along.
- **What did not work out.** `"click=[data-history-filter=failed]" "wait=[data-row=\"task:<failed>\"]"
  "gone=[data-row^=release]"`; a bar pressed then keeps the filter, and a filter pressed keeps the day.
- **Something left to do.** `"click=[data-history-filter=to_release]" "wait=[data-release=\"$R\"]" "click=[data-todo] >> nth=0"`:
  it goes at once, and `$V api GET "/history?filter=to_release&by=repo"` has one less. `Undo`, within 5 s, brings it back.
- **A report.** With a page published, `"click=[data-history-filter=report]" "click=[data-row^=\"page:\"]"
  "wait=[data-panel=work] iframe"`, and `press=f` opens it whole at `/pages/<id>`.
- **Delete.** `"rclick=[data-row=\"task:<failed>\"]" "click=[data-does=delete]" "wait=[data-confirm]" "click=[data-deed=sure]"
  "gone=[data-row=\"task:<failed>\"]"`; `$V api GET /tasks/<failed>` answers 404.
- **The addresses of before.** `"goto=/tasks/<first_pass>"`, `"goto=/tasks/<asks>"`, which goes to the inbox,
  `"goto=/releases/$R/v0.2.0"` and `"goto=/releases/next/$R"`. `?tab=proofs`, `rounds`, `changes` or `session` after a task
  opens it there.
- **At all the width.** With a page published by `<minors>`, which is the first row: `"click=[data-row=\"task:<failed>\"]" press=f
  "wait=[data-wide]"`, and `press=k` until `"wait=[data-work^=\"page:\"][data-wide]"`: the page has all the width too.
- **On a phone.** `VK_SIZE=390x844 VK_TOUCH=1`, with
  `"longpress=[data-row=…]"` for the menu, `[data-phone-project]` for the chosen project and `[aria-label="Back"]` to go back.
- **Beside the mockup.** `VK_LOCALE=es-ES`, at `1440x900` and `390x844`, in `VK_SCHEME=light` and `dark`. To fill the page, to
  empty it, to have a day of 40 works or one with a work past midnight, `"answer=/history::<file>"` before the first `goto`
  draws the JSON of a file, with the strips of each day under `drawn`.

## Gotchas

- On the first visit the browser gives kamar its zone, and the days and the strips move to it: wait 2 s before pressing one.
- `browse` has no step to only pass over a strip: `[data-over]` is seen with a script of its own, or in the tests.
- The bars and the numbers of the filters are of the last two weeks; «To release» counts all that waits, whenever it merged.
- The days are those of the user's zone in kamar's settings, not the browser's.
- The hours of the drawing are kamar's too, and those of the rows the browser's.
- A task that merged on another day has its strip on the day it ran, which says the day it counts in, and its row on that one.
- The heading of a day counts its works whatever the filter, and neither the pages nor what only happened.
- `$V api` and the page say a task is gone at once, but a deleted one whose pull request merged leaves that in its place.
- The seed has a guard's row but none of the brain's: `ui/src/app/History.test.tsx` has it, and what the server answers is in
  `internal/api/history_test.go`.
- Take the dark screenshots one journey at a time: several at once came out light.
