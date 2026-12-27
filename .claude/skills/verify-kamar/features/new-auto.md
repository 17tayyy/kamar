# What is automatic, in the new app

The page at `/schedules` of the new app, which takes the place of the ones of the scheduled tasks and the guards: the next
seven days, what goes at its time and what goes when something happens. It is drawn from one answer, `GET /api/auto`.

## Sub-features

- `auto-week`: seven days from today, each with what comes due and its hour. What already went today says how; what goes
  round in less than a day is there once a day; what is off or was done by hand is not there.
- `auto-lists`: a row with its switch, its projects, when it goes or what sets it off, its last twelve times in bars, how
  the last one went in words and when the next one is.
- `auto-open`: a row opens at the right with what it says and its last thirty times; each opens its work there, and closing
  it goes back. `J`, `K`, `F` and `Esc` as with a work.
- `auto-run`: a scheduled task is done now, or leads to its task while that one has not ended.
- `auto-stopped`: a guard kamar stopped says so in its row and marks the icon of the page, «More» on a phone; it opens with
  why, what can be done and «Try again».
- `auto-menu`: turn on or off, do it now, open and delete, which is undone for some seconds.
- `auto-from`: a work that one of them made says which, and leads to it.
- `auto-change`: all that the panel says is changed where it is read, with no button to save. What kamar does not accept is as
  it was, with why; what it could not be told stays in its field, «Not saved yet».
- `auto-new`: «New» asks when it has to act, and then has the same fields with what is usual. Nothing is made until «Create
  it», and what was written is still there after closing it.
- `auto-moved`: `/schedules?open=<id>` and `/guards?open=<id>` open here, also with `&edit=1` after the id, and `?open=new`
  opens «New» with its sort chosen. Nothing in the new app leads to the editor of before.

## How to get to it (user POV)

- With the new app on, «Automatic» in the bar, or in «More» on a phone.
- A scheduled task or a guard in the search, or the link of one in a notice.

## Driving it with verify-kamar

Preconditions: `$V launch` and the new app on, as in [the board](./new-board.md);
`ON=("goto=/" "click=[role=switch]" "wait=[data-board]")`. The seed has guards but no scheduled task: make one with
`$V api POST /schedules '{"name":"Review","repo":"verify-kamar-seed/demo","task":"LIST the files","when":"week","days":["mon"],"at":"09:00","start":"ask"}'`,
whose answer has its id. `$V api GET /auto` has the ids of all.

- The handles: `[data-auto]`; `[data-week]`, `[data-day=<day>]` and `[data-due=<schedule>]`; `[data-row="schedule:<id>"]` and
  `[data-row="watch:<id>"]`, with `[data-switch]`, `[data-when]`, `[data-bars]`, `[data-last]` and `[data-more]` in it;
  `[data-panel=work]` with `[data-work="schedule:<id>"]`, `[data-stands]`, `[data-says]`, `[data-trouble=stopped|problem]`,
  `[data-place]` for where it is put right, `[data-waiting]`, `[data-time=<how it went>]`, `[data-busy]` and `[data-deed=run|retry]`; in `[data-says]`,
  `[data-shown="<label>"]` for a text that a press turns into its field, `[data-set=<value>]` for one of a few,
  `[data-weekday=mon]`, `[data-repo="<owner/name>"]` (empty for all of them), `[data-small=time|number]` by its `aria-label`,
  `[data-picks="<label>"]` with `[data-pick="<value>"]` in its menu, and `[data-unsaved]`; `[data-new-auto]`,
  `[data-sort=schedule|watch]`, `[data-half]`, `[data-new-text]`, `[data-new-name]` and `[data-deed=make]`; `[data-does=open|start|on|off|delete]` in a menu; `[data-stopped]` for the mark;
  `[data-from=schedule|watch]` in a work.
- **One request.** `$V browse auto "${ON[@]}" "click=[data-page=auto]" "wait=[data-auto] [data-row]"`: of the page, the
  server is only asked for `/api/auto`.
- **Off and on.** `"click=[data-row=\"schedule:<id>\"] [data-switch]" "gone=[data-due=\"<id>\"]"`, and again to have it back in
  the week; the address does not change.
- **Now, its work and back.** `"click=[data-row=\"schedule:<id>\"] [data-title]" "click=[data-deed=run]" "click=[data-busy]"
  "wait=[data-from=schedule]" "click=role=button[name=\"Start now\"]" sleep=600 press=Escape "wait=[data-work=\"schedule:<id>\"]"
  "wait=[data-deed=run]"`. Its task waits in the queue, as the seed's plan is at 88 % of the week, until it is started there.
- **At its hour.** With `next_at` of its row in `$RUN/server/data/kamar.db` a minute ago, kamar does it by itself within half
  a minute, and `[data-due="<id>"] [data-bar]` is there today.
- **Delete and undo.** `"rclick=[data-row=\"schedule:<id>\"]" "click=[data-does=delete]" "gone=[data-row=\"schedule:<id>\"]"
  "click=role=button[name=/^Undo/]" "wait=[data-row=\"schedule:<id>\"]"`.
- **A stopped guard.** One of the kind `errors` whose tracker does not answer is stopped after five looks. To have it at once,
  write what kamar would in the table `flags` of `$RUN/server/data/kamar.db`: `alert:guard:<id>` with the JSON of a
  `store.Alert`, and `guard-problem:<id>` with a text for one that could not look. `"click=[data-deed=retry]"
  "gone=[data-trouble=stopped]" "gone=[data-stopped]"`: kamar looks again at once, and the seed's says it has no tracker.
  Before that, `"click=[data-place]"` opens the settings where its step says, by the names of the new app: Projects or
  Connections. The `fix` of the alert, and its `source`, choose the step and the place.
- **The addresses of before.** `"goto=/guards?open=<id>" "wait=[data-work=\"watch:<id>\"]"`, and `"goto=/guards?open=new"
  "wait=[data-work=\"watch:new\"]" "wait=[data-sort=watch][aria-pressed=true]"`.
- **Change a scheduled task.** With it open, `"click=[data-weekday=wed]" "fill=[data-small=time]::18:30" press=Enter
  'click=[data-shown="What it does"]' 'fill=textarea[aria-label="What it does"]::Look at the logs' press=Control+Enter
  "expect=[data-row=\"schedule:<id>\"] [data-when]::Monday and Wednesday at 18:30"`; `$V api GET /schedules/<id>` has the three.
  `"click=[data-set=month]" "click=[data-set=every]"` changes the sort whole, and `[data-stands]` says the next time.
- **Change a guard.** `"click=[data-set=ask]" 'fill=[aria-label="At most"]::5' press=Enter`, and pressing its only
  `[data-repo]` leaves it and says why. `'fill=[aria-label="At most"]::50' press=Enter`: kamar refuses it, and it has what it had.
  The same with `0`, `2.5` and `-3`, which are not sent, and all four in a new one, where nothing is.
- **A new one, left halfway.** `"click=[data-new-auto]" "click=[data-sort=schedule]" "fill=[data-new-text]::List the files. Say how
  many." press=Escape press=Escape "gone=[data-new]" "click=[data-new-auto]" "wait=[data-half]" "click=[data-sort=schedule]"
  "expect=[data-new-text]::List the files" "click=[data-deed=make]" "expect=[data-panel=work] h2::List the files"`. The same
  with `[data-sort=watch]`, which needs nothing written.
- **On a phone.** `VK_SIZE=390x844 VK_TOUCH=1`, with `'click=[aria-label="Open the sidebar"]'` before the switch and
  `"click=[data-pop-opens=more]" "click=[data-pop] [data-page=auto]"` to get there; `"longpress=[data-row=…]"` for the menu.
- **Beside the mockup.** `VK_LOCALE=es-ES`, at `1440x900` and `390x844`, in `VK_SCHEME=light` and `dark`.

## Gotchas

- The days and the hours are those of the zone in kamar's settings, and today is its today, not the browser's. The first page
  opened sets that zone: open one before making a scheduled task, or its next time is still in the zone of before.
- `watch:<id>` is a guard here; `guard:<n>` is one time a guard did something, in [the history](./new-history.md).
- A project chosen in the bar filters the page, the week too; a guard of every repository is in all of them.
- A task that ended without changing anything is failed on the board and in the history, and here «There was nothing to
  change».
- The ways a time can end are in `internal/api/auto_test.go`, and each sort of row in `ui/src/app/Auto.test.tsx`.
