# A task on the worker, end to end

A task meant for one of the user's computers waits for it, runs there (worktree, agent, gates, review) while the
server shows how it goes, asks the user something, is answered from the web, goes on in the same worktree on that
computer and ends done; then its pull request is opened from the computer that ran it.

## Sub-features

- `worker-connect` connects a computer with the command the server gives, and the server lists it online.
- `worker-claim` has the worker take a task meant for it, and the task page say where it runs.
- `worker-ask` has the task wait for the user with the agent's question.
- `worker-resume` has the answer reach the same worktree on the worker, for a second round.
- `worker-done` ends the task done, with gates passed and the review approved, as the server records.
- `worker-publish` opens the pull request of a task done on the worker.
- `worker-drain` has the worker stop taking tasks and end once those it runs end.

## How to get to it (user POV)

- Settings, Computers, to connect a computer; then `kamar worker` on it.
- A new task, or a task's Start, with the computer chosen in the machine picker; `add_task` with `machine`.
- The task's page, to follow it and answer.
- `kamar worker drain` on the computer.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`, then `$V worker`, and `$V doctor` again with the worker lines `ok`.

- **Queue it from a session on the computer.** `$V mcp --worker add-on-worker add_task '{"repo":"demo","task":"Write double.txt [ask]\n\nThe double asks first, then writes.","machine":"verify-worker","start":true}'`
  returns the new id, `T`, `"state":"queued"`; it went through the worker's `kamar mcp` to the server.
- **It runs there and asks.** Within seconds `$RUN/logs/worker.log` says `T started` and `T ended`, and
  `$V cli t-asks -- kamar task $T` on the server says `waiting`. In the app, with
  `NEXT='section[aria-label="Next"]'` and `PANEL='[role=tabpanel]'`:
  `$V browse worker-task goto=/tasks/$T "expect=main::verify-worker" "expect=$NEXT::Should double.txt say yes or no?" sleep=400 shot=asks "goto=/tasks/$T?tab=rounds" "expect=$PANEL::gave it to an agent on verify-worker"`.
  The activity is in the Rounds tab; the band with the box to answer is only in Summary.
- **Answer and go on.** Continue that journey with `"click=role=tab[name=/^Summary/]" "fill=$NEXT textarea::Yes, write it." "click=$NEXT >> role=button[name=\"Answer\"]" "wait=text=Answer sent" "expect=$NEXT::Open its draft pull request::90" sleep=400 shot=done "click=role=tab[name=/^Rounds/]" "expect=$PANEL::You told the agent" "click=$PANEL >> text=You told the agent" "expect=$PANEL::Yes, write it." "expect=$PANEL::finished round 2" "expect=$PANEL::approved the change" sleep=400 shot=rounds`.
  The worker log says `T started` again; round 2 is in the same worktree, `$RUN/worker/data/worktrees/$T`, whose
  `git log` has the double's commit.
- **The server's record.** `$V cli t-done -- kamar task $T` shows two rounds, `ok   test`, `review: approved`, and the
  worktree on the worker's data folder.
- **Publish.** With `$V launch --github`, `$V mcp --worker publish-worker publish_task "{\"id\":\"$T\"}"` has the worker push the branch and
  open the pull request, which `$V github pulls` lists. Without it, `$V mcp --worker publish-worker publish_task "{\"id\":\"$T\"}"` and `$V cli publish-server -- kamar publish $T` both
  stop at `github: connect GitHub in kamar's settings`: report the publish as not verified there.
- **Drain.** `$V cli --worker drain -- kamar worker drain` says the worker stops once its tasks end; the worker's
  process ends and doctor's worker line fails. Run it last.

## Gotchas

- The worker's claim for work waits on the server up to 25 seconds, and a task queued meanwhile can wait that long: an `expect` right after answering needs `::90`; with
  the default 10 s the journey fails while the task goes on fine (seen 2026-11-18).
- The worker log, not the page, says the moment a round starts.
- `kamar publish` on the worker answers `no such task`: its own data folder has no tasks; the task is the server's.
- The double asks once per worktree: a duplicated task asks again, an answered one does not.
- Do not start more than one worker: they would share the name `verify-worker`.
