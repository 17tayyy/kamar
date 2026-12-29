# The performance page

The page at `/settings/performance`: in a week, how much of its work kamar does without the user, by project
and by repository, what slows it down and what it cost. It is drawn from one answer, `GET /api/performance`.

## Sub-features

- `perf-week`: the week of today on opening, arrows to those before and back, «This week», and the week in the address. A
  week pressed in a chart is chosen, and changes every figure, what slows it down, the steps and the cost; on a phone, only in
  the large curve and in that of the cost.
- `perf-figures`: the large curve of the work that goes out without the user, and four figures: right the first time, PRs that go
  in alone, from issue to production and the median cost, which has no goal. Each with of how many it comes, the week before, what
  it changed since, «On target» or its goal, and its line of eight weeks. With fewer than five, «3 of 4», no change and a hollow
  point; with nothing, a gap.
- `perf-slow`: beside the curve, up to four bars of what slows kamar down, each with how many works and why. One pressed shows
  them in a card under the two: eight, «N more», what the row says of each and, under the pull requests, the link to the rule.
  «Close» there gives the focus back to the bar. In a week with no work the card says «Nothing that week», and the curve is as
  wide as in the others. The row is in the address (`slow`), and so is the one an open work was opened from (`in`), whose list `J` and `K` go through.
- `perf-steps`: the minutes each step took on average in the works of the week, and of how many. A work whose report lacks how
  long something of it took does not count.
- `perf-cost-by`: the cost of the week by project, or by repository with one chosen, in bars; one pressed is chosen.
- `perf-draws`: the curves and the bars draw themselves once on opening, and are there from the start with reduced motion.
- `perf-agents`: a row for each agent, with what it did that week and its cost. «See» unfolds its figures, what it may touch, its
  model, which leads to its setting, and the last it did. It is in the address (`agent`), where `/settings/agents?agent=<agent>`
  leads. The summaries of the PRs are only in the week of today, with no cost. With nothing to measure yet they are there too.
- `perf-table`: by project, or by repository with one chosen, which stays in the address and is taken off with a press, or as
  another project, or none, is chosen.
- `perf-cost`: the bars, the total, the median, where it goes and the five that cost the most.
- `perf-open`: one of those, or of a row of `perf-slow`, opens at the right, with `J`, `K`, `F` and `Esc` as in the history.
  Right click or a long press on it has the menu of the history, without deleting.
- `perf-moved`: `/metrics` and `?tab=summary|weeks|tasks` open here. `?tab=notes`, where the line at the
  foot leads, opens the most useful notes in [the brain](./brain.md).

## How to get to it (user POV)

- «Performance» in the bar, or in «More» on a phone.

## Driving it with verify-kamar

Preconditions: `$V launch`, as in [the board](./board.md);
`ON=("goto=/" "wait=[data-inbox]")`. The seed has few tasks that ended this week: for figures over five,
other weeks and other projects, write tasks and their pull requests in `$RUN/server/data/kamar.db` with `python3 -I` and
start `kamar serve` again, which keeps the measure of those that have none.

- The handles: `[data-performance=<Monday shown>]`; `[data-shown]`, `[data-older]`, `[data-newer]` and `[data-this-week]`;
  `[data-tile=untouched|first|alone|lead|cost]` with `[data-value]`, `[data-met]`, `[data-of]`, `[data-stretch]`,
  `[data-before]` and `[data-change=better|worse|same]`; `[data-line=<figure>] [data-week=<Monday>]` with
  `[data-point=full|hollow]`; `[data-steps] [data-step=prepare|build|check|try|review] [data-minutes]`, or `[data-steps-none]`;
  `[data-cost-by=project|repo] [data-cost-of=<name>|gone]`; `[data-table=project|repo]`
  and `[data-of-row=<name>|gone]`; `[data-repo]`, which takes the repository off; `[data-bar=<Monday>]`, `[data-sum]`,
  `[data-part]` and `[data-reads]`; `[data-slow=rounds|user|pulls|failed]` with `[data-n]`, `[data-why]` and `[data-unfold]`,
  pressed `[data-slow-open=<row>]` with `[data-whole]`, `[data-fold]` and `[data-slow-works] [data-row="task:<id>"]` with `[data-own]`, `[data-slow-more]` and `[data-slow-rule]`, and with
  none, or no work that week, `[data-slow-none]`; `[data-top] [data-row="task:<id>"]`; `[data-empty]`; `[data-notes]`.
- **One request.** `$V browse performance "${ON[@]}" "click=[data-page=performance]" "wait=[data-performance] [data-tile]"`: of
  the page, the server is only asked for `/api/performance`.
- **Another week and back.** `"click=[data-older]" "wait=[data-this-week]" "click=[data-this-week]" "gone=[data-this-week]"`,
  and `"click=[data-line=untouched] [data-week] >> nth=6"` for a point of the curve, or `"click=[data-bar] >> nth=6"`.
- **The steps.** In `$V api GET /performance`, `steps` has the seconds of each and `works`, how many it comes from: those whose
  `took` in `task_measures` is there. The seed keeps how long its agents and its gates took.
- **As it draws itself.** `"click=[data-page=board]" "click=[data-page=performance]" "shot=drawing"` catches it halfway, and the
  video shows it whole. It lasts 700 ms: `sleep=900` before a picture of the page.
- **A project and out.** `"click=[data-of-row=demo] button" "wait=header button[aria-label^=demo]"
  "click=header button[aria-label^=demo]" "wait=[data-table=project]"`. With a project of two repositories, leave it also with
  one of them on: `"wait=button[data-repo]"`, the same press, and `"gone=button[data-repo]" "url=/settings/performance"`.
- **Its works.** `"click=[data-top] [data-row] >> nth=0" "wait=[data-panel=work]" press=j press=k press=f press=f press=Escape
  "gone=[data-panel=work]"`, and `"scroll=[data-notes]" sleep=300 "rclick=[data-top] [data-row] >> nth=0"
  "wait=[data-does=link]"` for its menu, which closes as the page scrolls.
- **What slows it down.** `"click=[data-slow=rounds] [data-unfold]" "url=/settings/performance?slow=rounds"
  "click=[data-slow-open=rounds] [data-row] >> nth=0" "wait=[data-panel=work]" press=j press=Escape "gone=[data-panel=work]"
  "wait=[data-slow-works=rounds]" "click=[data-older]"`. The seed has few: for each row, and for more than eight works, write
  tasks whose reports have rounds with `Told`, `Cut`, `Minors`, failed `Gates` and findings, rows in `task_replies` and
  `task_messages`, and for the pull requests in `merge_misses`, or give the answer with `answer=/performance::<file>`.
- **The agents.** `"click=[data-agent=task] [data-unfold]" "url=/settings/performance?agent=task" "wait=[data-agent-inside=task]"
  "click=[data-agent=task] [data-row] >> nth=0" "wait=[data-panel=work]" press=j press=Escape`, with `[data-did]`, `[data-cost]`,
  `[data-figure=<what>]`, `[data-may]` and `[data-model]`. In `$V api GET /performance`, the `cost_usd` of `agents` add up to `cost.usd`.
- **The addresses of before.** `"goto=/settings/performance?tab=weeks" "wait=[data-performance]"`, and
  `"goto=/settings/performance?tab=notes" "wait=[data-list=useful]" "url=/brain?by=useful"`. The line at the foot, `"click=[data-notes]"`, too.
- **On a phone.** The large curve stays where it is as each week is touched, also at 360 px, in both languages and with a
  repository chosen: look at the top of `[data-line=untouched]`, not at that of its card. `VK_SIZE=390x844 VK_TOUCH=1`, with
  `"click=[data-pop-opens=more]" "click=[data-pop] [data-page=performance]"` to get there. A project is left from the menu its
  name opens: `"click=[data-phone-project]" "click=[data-pop] button:has-text(\"All\")"`.
- **Beside the mockup.** `VK_LOCALE=es-ES`, at `1440x900` and `390x844`, in `VK_SCHEME=light` and `dark`. The empty page and
  others the seed has not come with `answer=/performance::<file>`.

## Gotchas

- A week starts on Monday in the zone of kamar's settings. A task counts in the week it ended, or its pull request went in,
  not in the one it was created: `get_metrics` goes by the latter and does not say the same.
- A done task whose pull request is open counts nowhere yet, and a cancelled one only in the cost.
- The page asks again at most every 20 s, unless the user does something.
- What a pull request lacked to go in on its own as it merged is kept in the table `merge_misses`, and why each round was
  needed in `task_measures`, both as it happens: one that merged before kamar kept it is «it is not known».
- A task written by hand with no row in `task_costs` is measured from its report as `kamar serve` starts, over what was
  written for it in `task_measures`: write that once it is up.
- How long each step took is kept in `task_measures` too, from the durations of the report and not from the hours of its rounds,
  which count what it waited.
- The unfolded row leaves the address only once kamar answers that there is none, not while the page still has the week before.
- The cases of the counts are in `internal/api/performance_test.go` and `slow_test.go`, and the looks in
  `ui/src/app/Performance.test.tsx` and `Slow.test.tsx`.
