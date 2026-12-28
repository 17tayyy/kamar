# The performance page of the new app

The page at `/settings/performance` of the new app: in a week, how much of its work kamar does without the user, by project
and by repository, what slows it down and what it cost. It is drawn from one answer, `GET /api/performance`.

## Sub-features

- `perf-week`: the week of today on opening, arrows to those before and back, «This week», and the week in the address. A
  week pressed in a chart is chosen; on a phone, only in that of the cost.
- `perf-figures`: four figures with of how many they come, the week before, «On target» or their goal, and their line of
  eight weeks. With fewer than five, «3 of 4» and a hollow point; with nothing, a gap.
- `perf-slow`: up to four rows of what slows kamar down, each with how many works, why, and «See which», which unfolds them in
  its place: eight, «N more», what the row says of each and, under the pull requests, the link to the rule. The row is in the
  address (`slow`), and so is the one an open work was opened from (`in`), whose list `J` and `K` go through.
- `perf-agents`: a row for each agent, with what it did that week and its cost. «See» unfolds its figures, what it may touch, its
  model, which leads to its setting, and the last it did. It is in the address (`agent`), where `/settings/agents?agent=<agent>`
  leads. The summaries of the PRs are only in the week of today, with no cost. With nothing to measure yet they are there too.
- `perf-table`: by project, or by repository with one chosen, which stays in the address and is taken off with a press, or as
  another project, or none, is chosen.
- `perf-cost`: the bars, the total, the median, where it goes and the five that cost the most.
- `perf-open`: one of those, or of a row of `perf-slow`, opens at the right, with `J`, `K`, `F` and `Esc` as in the history.
  Right click or a long press on it has the menu of the history, without deleting.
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
  `[data-part]` and `[data-reads]`; `[data-slow=rounds|user|pulls|failed]` with `[data-n]`, `[data-why]` and `[data-unfold]`,
  unfolded `[data-slow-works] [data-row="task:<id>"]` with `[data-own]`, `[data-slow-more]` and `[data-slow-rule]`, and with
  none `[data-slow-none]`; `[data-top] [data-row="task:<id>"]`; `[data-empty]`; `[data-notes]`.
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
- **What slows it down.** `"click=[data-slow=rounds] [data-unfold]" "url=/settings/performance?slow=rounds"
  "click=[data-slow=rounds] [data-row] >> nth=0" "wait=[data-panel=work]" press=j press=Escape "gone=[data-panel=work]"
  "wait=[data-slow-works=rounds]" "click=[data-older]"`. The seed has few: for each row, and for more than eight works, write
  tasks whose reports have rounds with `Told`, `Cut`, `Minors`, failed `Gates` and findings, rows in `task_replies` and
  `task_messages`, and for the pull requests in `merge_misses`, or give the answer with `answer=/performance::<file>`.
- **The agents.** `"click=[data-agent=task] [data-unfold]" "url=/settings/performance?agent=task" "wait=[data-agent-inside=task]"
  "click=[data-agent=task] [data-row] >> nth=0" "wait=[data-panel=work]" press=j press=Escape`, with `[data-did]`, `[data-cost]`,
  `[data-figure=<what>]`, `[data-may]` and `[data-model]`. In `$V api GET /performance`, the `cost_usd` of `agents` add up to `cost.usd`.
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
  needed in `task_measures`, both as it happens: one that merged before kamar kept it is «it is not known».
- A task written by hand with no row in `task_costs` is measured from its report as `kamar serve` starts, over what was
  written for it in `task_measures`: write that once it is up.
- The unfolded row leaves the address only once kamar answers that there is none, not while the page still has the week before.
- The cases of the counts are in `internal/api/performance_test.go` and `slow_test.go`, and the looks in
  `ui/src/app/Performance.test.tsx` and `Slow.test.tsx`.
