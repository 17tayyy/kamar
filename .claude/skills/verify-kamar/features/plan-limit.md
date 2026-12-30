# The plan's limit in the middle of a round

When the Claude plan's usage limit stops one of a task's runs (its agent, its trial, its reviewer or learning), the
task does not fail: it says it waits for the plan, until the time Claude Code gave, the queue hears at once that the
plan is full, and once the plan frees the same run goes on in its session, in the same round.

## Sub-features

- `plan-wait` has the task, still running, say «Waits for the plan until 15:00» on its card of the board and beside it.
- `plan-usage` has the plan's usage reach the server as soon as the run is stopped, from the server or a worker.
- `plan-goes-on` has the same round go on in its session once the plan frees, and the task end done in one round.

## How to get to it (user POV)

- The board, `/`: the running task's card says it waits for the plan instead of its phase, and the task beside it too.
- `get_task` and `list_tasks`: `plan_until` while it waits.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`; `$V worker` too, to try it on a computer.
- The agent double stops the first implementing run in a worktree of a task that says `[plan-limit]`, halfway, with
  the 429 of the usage limit and a rejected rate limit event, the plan freeing in the seconds `$RUN/plan-frees-in`
  holds, 45 unless it says (write 60 there for more time to look).

- **Queue it.** `$V mcp add-limited add_task '{"repo":"demo","task":"Write double.txt [plan-limit]\n\nThe plan runs out halfway.","start":true}'`
  returns its id, `T` (add `"machine":"verify-worker"` and `--worker` to run it on the worker).
- **It waits.** `$V browse plan-wait goto=/board "expect=[data-card=\"$T\"]::Waits for the plan until::20" sleep=400 shot=card "goto=/?work=$T" "wait=[data-work=\"$T\"]" sleep=400 shot=panel`;
  `$V mcp plan-waiting get_task "{\"id\":\"$T\"}"` says `"state":"running"` and `plan_until`, and
  `$V api GET /api/status` (or `kamar status`) has the plan at 100 % of the five-hour window: nothing else starts.
- **It goes on.** After the wait, `$V browse plan-done goto=/board "expect=[data-board-column=ended] [data-card=\"$T\"]::Done::120" sleep=400 shot=done`;
  `$V cli plan-task -- kamar task $T` shows one round, approved. In `$RUN/agent/`, the run after the stopped one has
  `--resume` and `double-<worktree>` in its `args-<n>`, and `prompt-<n>.told` says the plan's usage limit stopped it.

## Gotchas

- The wait is real: the factory sleeps until the time the double said, so the journey takes that long.
- The double stops a worktree's first implementing run only once: a task that goes on later is not stopped again.
- The plan's usage the double reports stays at 100 % until the plan is read again or the seed's time passes, so
  other tasks queued meanwhile wait for the plan too. While it holds the queue kamar asks `/usage` every 15 minutes, and the
  double answers with the lines of `$RUN/usage.txt`, as Claude Code writes them, or 5 % and 10 % without that file.
