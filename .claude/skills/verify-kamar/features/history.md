# The history

The page at `/tasks`, a diary: the days at the left, and beside them one of them whole, what ended while the user was away,
[all the pull requests](./pulls.md), or what they look for. It is drawn from one answer, `GET /api/history`, which has the last two weeks in `recent`, the last seven
days with something in `days` and what waits for the user. A day it does not have comes from `GET /api/history?day=…`, the days
before in the list from `GET /api/history/calendar?from=…&to=…`, as those of the month, and what a filter finds from
`GET /api/history?filter=…&before=…` on going down. «To release» asks with `filter=to_release&by=repo` and is by repository.
What a day was about is written by an agent, once the day is over or with `POST /api/history/text`.

## Sub-features

- `history-days`: the list says of each day what it was about, which projects, and how many pull requests, reviews, reports,
  versions and failures. A day with nothing is not there, but for today. More come on going down.
- `history-day`: one day whole: what it was about, its figures, its reports, its captures and all that ended, by topic when
  an agent wrote of it and by project when not, and after that the reviews of other people's pull requests, the versions and what was
  automatic. The arrows go to the days with something beside it.
- `history-text`: «Write the summary» has an agent write of a day that is over; while it writes it says so, and if it cannot, why.
  Paused, kamar writes none by itself.
- `history-new`: on coming back after three hours or more, «While you were away»: what waits for the user first, and what
  ended, by how it did. After more than a week, it is what ended in a week.
- `history-calendar`: the button of the header puts the month over the list. Each day is darker the more ended in it, with a
  red dot when something did not work out. One pressed opens.
- `history-rows`: each work says what it did, and one that did not work out why, and whether it was done again and went in. A
  heading folds its rows, and says how many ended in each way when it was in more than one.
- `history-filters`: the button beside the words opens all by days: in production, to release, did not work out, reports and
  cancelled, each only with something in it, with the repository at their right. Words open it too. Taken off, it goes back to
  the day that was open.
- `history-open`: a row opens at the right; `J` and `K` pass by the whole list. A release has its notes, its pull requests and
  «Write the notes» when it has none; a page has its versions and comments, and opens whole. `F` gives a work all the
  width, and what `J` and `K` pass to keeps it.
- `history-to-release`: after which version, how many wait and since when, its pull requests and what is left to do, which
  is marked as done. What is left once deployed is there too in a repository where nothing waits or with no versions; with
  only that, the place and the filter are called «Left to do».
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

- The handles: `[data-history]`; `[data-look=day|new|found|waits|pulls]`, what is beside the days, with its `data-day` when it is a day;
  `[data-listed=<day>]`, a day of the list as `2026-01-31`, with `[aria-current]` on the one open; `[data-place=new|to_release]`,
  and `[data-place=pulls]`, over them; `[data-month-button]`, `[data-month=<month>]` and `[data-day-cell=<day>]`; in a day, `[data-told]`, what it was about,
  `[data-text-failed]`, `[data-deed=day-text]`, `[data-stat=<what>]`, `[data-shot=<row>]`, `[data-band=<topic or project>]` and `[data-fold]`; in a row,
  `[data-gist]`, `[data-why]`, `[data-facts]` and `[data-verdict]`; `[data-waits]`, what waits for the user;
  `[data-history-filter=all|production|to_release|failed|report|cancelled]`; `[data-choose=<day>]`, the heading of a day among
  what was found; `[data-row="task:<id>"]`, `[data-row="pull:<owner>/<name>#<n>"]`, `[data-row="review:<n>"]`,
  `[data-row="page:<id>"]`, `[data-row="release:<owner>/<name>@<tag>"]`, `[data-row="guard:<n>"]` and `[data-row="brain:<time>"]`;
  `[data-panel=work]` and `[data-work="<id>"]` for what is open; `[data-release-pull=<n>]`, `[data-notes]` and `[data-deed=write]`
  in a release; `[data-release="<owner>/<name>"]` and `[data-todo]` in «To release»; `[data-filter]`, `[data-filter-button]` and
  `[data-unfilter]` in the header; `[data-does=page|github|link|duplicate|delete]` in a menu, and `[data-confirm]` with `[data-deed=sure]`.
- **One request.** `$V browse history "${ON[@]}" "click=[data-page=history]" "wait=[data-history] [data-row]"`: of the page,
  the server is only asked for `/api/history`.
- **While the user was away.** The device keeps when they were last there in `kamar.history.seen`, `{"since":0,"last":<ms>}`: with a
  `last` of yesterday, set with `localStorage` before the first `goto`, `"wait=[data-look=new]"` has what ended since then.
- **A day of the list and of the month.** `"click=[data-listed=\"<yesterday>\"]" "wait=[data-look=day][data-day=\"<yesterday>\"]"
  "click=[data-month-button]" "click=[data-day-cell=\"<today>\"]" "wait=[data-look=day][data-day=\"<today>\"]"`.
- **What a day was about.** `"click=[data-listed=\"<yesterday>\"]" "click=[data-deed=day-text]"
  "wait=[data-told] [role=status]" "expect=[data-told]::The day double sums the day up"`: the double writes it in 2 s, with a topic for
  each project. By itself kamar writes it of yesterday from 7:30 on, so launching may have done it already.
- **What waits.** `"click=[data-place=to_release]" "wait=[data-release=\"$R\"]"`.
- **A day, a work and the next.** `"click=[data-listed=\"<yesterday>\"]" "click=[data-row=\"task:<first_pass>\"]"
  "wait=[data-work=\"<first_pass>\"]" press=j`, and `press=k`, by the order they are seen in, and `press=Escape
  "gone=[data-panel=work]"`.
- **A release and one of its pull requests.** `"click=[data-row=\"release:$R@v0.2.0\"]" "expect=[data-notes]::A test script"
  "click=[data-release-pull=\"6\"]" "wait=[data-work=\"$R/6\"]" press=Escape "wait=[data-notes]"`: closing it goes back to the
  release, and the day is the same all along.
- **What did not work out.** `"click=[data-filter-button]" "click=[data-history-filter=failed]" "wait=[data-row=\"task:<failed>\"]"
  "gone=[data-row^=release]"`; `"click=[data-filter-button]"` again goes back to the day.
- **Something left to do.** `"click=[data-place=to_release]" "wait=[data-release=\"$R\"]" "click=[data-todo] >> nth=0"`:
  it goes at once, and `$V api GET "/history?filter=to_release&by=repo"` has one less. `Undo`, within 5 s, brings it back.
- **A report.** With a page published, `"click=[data-filter-button]" "click=[data-history-filter=report]" "click=[data-row^=\"page:\"]"
  "wait=[data-panel=work] iframe"`, and `press=f` opens it whole at `/pages/<id>`.
- **A report with a page.** The page of a task that reported the same day goes with it: `[data-row="task:<id>"] [data-page]`, on
  its card, and `[data-does=page]` in its menu.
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
- The days are those of the user's zone in kamar's settings, not the browser's, and go from 7:00 to 7:00: before seven, today is
  still the day before.
- The hours of the rows are the browser's.
- On a narrow page something open takes the room of the days: `[data-listed]` is there and not seen.
- What a day adds up to counts neither the robots' nor what only happened.
- On a phone the days are a page, and `[data-look]` is there only once one is open.
- `$V api` and the page say a task is gone at once, but a deleted one whose pull request merged leaves that in its place.
- The seed has a guard's row but none of the brain's: `ui/src/app/History.test.tsx` has it, and what the server answers is in
  `internal/api/history_test.go`.
- Take the dark screenshots one journey at a time: several at once came out light.
