# The performance page of the new app

The page at `/settings/performance` of the new app: in a week, how much of its work kamar does without the user, by project
and by repository, and what it cost. It is drawn from one answer, `GET /api/performance`.

## Sub-features

- `perf-week`: the week of today on opening, arrows to those before and back, «This week», and the week in the address. A
  week pressed in a chart is chosen; on a phone, only in that of the cost.
- `perf-figures`: four figures with of how many they come, the week before, «On target» or their goal, and their line of
  eight weeks. With fewer than five, «3 of 4» and a hollow point; with nothing, a gap.
- `perf-table`: by project, or by repository with one chosen, which stays in the address and is taken off with a press, or as
  another project, or none, is chosen.
- `perf-cost`: the bars, the total, the median, where it goes and the five that cost the most.
- `perf-open`: one of those opens at the right, with `J`, `K`, `F` and `Esc` as in the history. Right click or a long press
  on it has the menu of the history, without deleting.
- `perf-moved`: `/metrics` and `?tab=summary|weeks|tasks` open here. `?tab=notes`, where the line at the
  foot leads, opens the most useful notes in [the brain](./new-brain.md).

## How to get to it (user POV)

- With the new app on, «Performance» in the bar, or in «More» on a phone.

## Driving it with verify-kamar

Preconditions: `$V launch` and the new app on, as in [the board](./new-board.md);
`ON=("goto=/" "click=[role=switch]" "wait=[data-board]")`. The seed has few tasks that ended this week: for figures over five,
other weeks and other projects, write tasks and their pull requests in `$RUN/server/data/kamar.db` with `python3 -I` and
start `kamar serve` again, which keeps the measure of those that have none.

- The handles: `[data-performance=<Monday shown>]`; `[data-shown]`, `[data-older]`, `[data-newer]` and `[data-this-week]`;
  `[data-tile=untouched|first|alone|lead]` with `[data-value]`, `[data-met]`, `[data-of]`, `[data-stretch]` and
  `[data-before]`; `[data-line=<figure>] [data-week=<Monday>]` with `[data-point=full|hollow]`; `[data-table=project|repo]`
  and `[data-of-row=<name>|gone]`; `[data-repo]`, which takes the repository off; `[data-bar=<Monday>]`, `[data-sum]`,
  `[data-part]` and `[data-reads]`; `[data-top] [data-row="task:<id>"]`; `[data-empty]`; `[data-notes]`.
- **One request.** `$V browse performance "${ON[@]}" "click=[data-page=performance]" "wait=[data-performance] [data-tile]"`: of
  the page, the server is only asked for `/api/performance`.
- **Another week and back.** `"click=[data-older]" "wait=[data-this-week]" "click=[data-this-week]" "gone=[data-this-week]"`,
  and `"click=[data-bar] >> nth=6"` for one of the chart.
- **A project and out.** `"click=[data-of-row=demo] button" "wait=header button[aria-label^=demo]"
  "click=header button[aria-label^=demo]" "wait=[data-table=project]"`. With a project of two repositories, leave it also with
  one of them on: `"wait=button[data-repo]"`, the same press, and `"gone=button[data-repo]" "url=/settings/performance"`.
- **Its works.** `"click=[data-top] [data-row] >> nth=0" "wait=[data-panel=work]" press=j press=k press=f press=f press=Escape
  "gone=[data-panel=work]"`, and `"scroll=[data-notes]" sleep=300 "rclick=[data-top] [data-row] >> nth=0"
  "wait=[data-does=link]"` for its menu, which closes as the page scrolls.
- **The addresses of before.** `"goto=/settings/performance?tab=weeks" "wait=[data-performance]"`, and
  `"goto=/settings/performance?tab=notes" "wait=[data-list=useful]" "url=/brain?by=useful"`. The line at the foot, `"click=[data-notes]"`, too.
- **On a phone.** `VK_SIZE=390x844 VK_TOUCH=1`, with `'click=[aria-label="Open the sidebar"]'` before the switch and
  `"click=[data-pop-opens=more]" "click=[data-pop] [data-page=performance]"` to get there. A project is left from the menu its
  name opens: `"click=[data-phone-project]" "click=[data-pop] button:has-text(\"All\")"`.
- **Beside the mockup.** `VK_LOCALE=es-ES`, at `1440x900` and `390x844`, in `VK_SCHEME=light` and `dark`. The empty page and
  others the seed has not come with `answer=/performance::<file>`.

## Gotchas

- A week starts on Monday in the zone of kamar's settings. A task counts in the week it ended, or its pull request went in,
  not in the one it was created: `get_metrics` and the page of before go by the latter and do not say the same.
- A done task whose pull request is open counts nowhere yet, and a cancelled one only in the cost.
- The page asks again at most every 20 s, unless the user does something.
- What a pull request lacked to go in on its own as it merged is kept in the table `merge_misses`, and why each round was
  needed in `task_measures`: no page shows them yet.
- The cases of the counts are in `internal/api/performance_test.go`, and the looks in `ui/src/app/Performance.test.tsx`.
