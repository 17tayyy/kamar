# What a task learned

When a task ends, its agent proposes notes for the user's brain with what it learned. A reviewer of the notes, in a
session of its own that only reads, judges each note of the project against the task's worktree and the brain: kamar
writes the ones it keeps in the brain on its own, and the ones it drops show their reason in the task's work, beside the
board. The user's preferences for all their projects, what they decided on pull requests and a note that takes the name of
one the brain has go on a proposal that the same reviewer settles within a minute, while the plan is under the limits that
pause the queue: none of it reaches the board, the notices, the daily summary or `status`. What it approves is a change by
`reviewer` that «What has changed», in the brain's page, undoes. With `review_notes: false` all of it stays in
`GET /proposals` until the user decides, but a note that takes the name of one the brain has: nobody judged it, so it is
not kept, with the reason `ya-en-cerebro` and the path of the one there is. What goes against a note the user corrected,
or tells again one they had forgotten, is dropped with that reason ([corrected notes](./corrected-notes.md)).

A fix comes before a note, and always waits for the user on a card, `review_notes` on or off: the task of a check for a
mistake agents repeat or for a note a finding of the reviewer repeats, and the issue for a defect of the code when the
repository has a Linear team, with the note that works around it. Approving the issue writes the note with
`linear:<ID>` in its `sources`; turning it down leaves the note to the reviewer.

A task has one proposal waiting at most, with its notes, issues and checks, those of its report included. The card has
only what is the user's to decide: the notes that go with no issue are the reviewer's, also after the user decides the
rest. `get_proposal` marks them `for_reviewer` and `kamar proposals --all` says so. The issue of a report that waits with
no note goes to the proposal of the task that learns the note of its defect, as the report says it; one approved with no
note has the note learned later kept until it closes.

## Sub-features

- The setting: Settings › Agents › What they learn, `[data-row=learn]` and, under it, the one that keeps what tasks learn
  without asking (`review_notes` in kamar.yaml, on unless false).
- The task's work, in its Summary tab: «What it has learned», with the kept notes, each a link that opens it in its place,
  and those it has not kept, folded, each with why.
- The brain: the kept note on the project's shelf, with no proposal waiting for it.
- The proposals: `GET /proposals` has those that wait for the user, and `GET /proposals?all=1` every one, with those that
  wait for the reviewer and those it settled, each item with what came of it.
- The MCP tools: `get_task`'s `notes`, `what_happened`'s `notes_learned` (with `review_notes` off those waiting for the user, or all with `whole`) and `notes_learned_by_outcome`, `get_metrics`' `notes_kept` and `notes_stale`.

## How to get to it (user POV)

Settings › Agents, under "What they learn", turn on learning; queue a task; once it ends, open it from the board and read
«What it has learned» in Summary; open the kept note from there.

## Driving it with verify-kamar

Preconditions: a fresh `$V launch` (its kamar.yaml has `learn: false`) and `$V doctor` all `ok`.

- Turn learning on: `$V browse learn-setting 'goto=/?settings=agents#opt-learn' 'wait=[data-row=learn]'
  sleep=400 shot=before 'click=[data-row=learn] [role=switch]' sleep=900 shot=after`;
  `$V api GET /settings` then says `"learn":true` and `"review_notes":true`.
- Queue a task whose agent learns: `$V mcp add-task add_task '{"repo":"verify-kamar-seed/demo","task":"Add a line to
  double.txt [learn]","start":true}'`, then `$V api GET /tasks/<id>` until its state is `done` (seconds).
- The task: `$V browse learned-notes 'goto=/tasks/<id>' 'wait=[data-learned]' 'click=[data-not-kept]' sleep=400 shot=notes
  'click=[data-learned] >> nth=0' 'wait=[data-work^="note:"]' sleep=400 shot=note-in-brain`: the kept note opens in its place, on
  the shelf `demo`, and the dropped one says why.
- The brain and the proposals: `$V api GET '/memory/note?path=projects/demo/greet-says-hello-twice.md'` answers the
  note, the dropped one's path answers 404, and `$V api GET /proposals` has none for the task.
- The MCP tools: `$V mcp mcp-get-task get_task '{"id":"<id>"}'` lists both notes with `outcome` `kept` and `dropped`
  (`reason` `ya-en-docs`), `what_happened` counts them in `notes_learned_by_outcome` (`kept` 1, `dropped` 1) and
  has them whole in `notes_learned` with `"whole":true`, and `get_metrics '{"weeks":1}'` says
  `notes_kept` 1.
- A preference: queue a task that says `[learn-preference]`. The reviewer starts two minutes after the server does and
  then looks every minute and as soon as something is proposed, so once it is done
  `$V api GET '/memory/note?path=me/answers-without-tables.md'` answers the note in a couple of minutes at most.
  Meanwhile `$V api GET /proposals` is `[]`. `$V api GET /wong/changes` has it `created` by `reviewer`, with its `seq`:
  `$V api POST /wong/changes/<seq>/undo '{}'`, or in the app `$V browse learned-undo 'goto=/settings/brain?view=history&change=<seq>' 'wait=[data-unfolded=<seq>]' 'click=[data-turn=undo]' sleep=1500 shot=undone`,
  takes it out of the brain again.
- What waits and the plan: put proposals in the server's store with `python3 -I`, rows of `proposals` with `state`
  `pending` and an `items` of one `{"kind":"note","shelf":"demo","note":"…","task":"…"}` each, on subjects that differ
  (one whose note says `[drop]` is dropped). With the plan's usage over its limits, sent as the worker does to
  `/api/worker/usage`, `GET /proposals?all=1` keeps them all `pending`; once it is under, they go 5 a run until none is.
  That is while the server has no account of its own signed in, as at launch. With one, the reviewer goes by that one's
  plan, whatever the worker's says. Sign the server in with `$V api POST /machines/accounts/login '{"name":"","do":"start"}'` and, a
  second later, the same with `{"name":"","do":"code","code":"good"}`: it goes to `~/.claude-2`, with 12 % of its plan used. Then
  `$V api POST /machines/accounts '{"name":"","tasks":"~/.claude-2"}'`, refused for a folder nobody signed in to, has the server run with
  it. Once `$V api GET /status` says that 12 %, `$V api POST /worker/usage` counts as the server's own: its `double-used` is read again only
  15 minutes later. For the worker's, write its `double-used` and `$V worker restart`.
- A reviewer that runs out of turns: the double does at the first change whose note says `[cut]`. With it third, the
  run gives the verdicts of the two before it and the next one starts with it; with nothing before it the run fails,
  `$RUN/logs/server.log` says when it tries again, 10 minutes later and then twice as long each time, and the changes of
  that run then go one in each. One that gets no verdict goes again before the next, and the third run of its own drops
  it: its proposal is `superseded` and says so, and the next change goes at the next look, within a minute. With two that say `[cut]` and no other,
  both are dropped so and no alert is left. With three or more and no other, the third dropped leaves an alert
  `notes_reviewer` in `status`, which «kamar's alerts», at the foot of the bar and in «More» on a phone, shows and "Try
  again" clears.
  To skip a wait, turn `review_notes` off with `$V api POST /settings '{"review_notes":false}'`, give the reviewer a minute to look, and
  turn it on again: the next run goes at its next look, a minute later, and the change keeps the runs it had. That also
  forgets how many were dropped in a row, so the alert only comes with the waits whole, over an hour of them, as the
  tests of `internal/strange/rest_test.go` do with a clock of their own. For its notice, put the alert in the store:

  ```sh
  python3 -I - "$RUN/server/data/kamar.db" <<'PY'
  import datetime as dt, json, sqlite3, sys
  now = dt.datetime.now(dt.timezone.utc)
  at, since = (t.strftime("%Y-%m-%dT%H:%M:%SZ") for t in (now, now - dt.timedelta(minutes=90)))
  alert = {"key": "notes_reviewer", "kind": "notes_reviewer", "name": "the reviewer of the notes", "fix": "retry",
           "why": "it could judge none of the last changes", "times": 9, "since": since, "at": at}
  db = sqlite3.connect(sys.argv[1], timeout=20)
  db.execute("INSERT OR REPLACE INTO flags (name, value, updated_at) VALUES ('alert:notes_reviewer', ?, ?)", (json.dumps(alert), at))
  db.commit()
  PY
  ```

  `$V browse reviewer-alert goto=/ 'click=button[data-alerts]' 'wait=[data-notice]' sleep=400 shot=stopped
  'click=[data-notice] [data-does=settle]' sleep=900 shot=cleared`; then
  `$V api GET /status` has no `alerts`.

## Gotchas

- The double proposes notes only for a task whose text says `[learn]` or `[learn-preference]`, and judges them the same way every time: it
  proves kamar's path from the learn run to the brain, not what a real reviewer would judge.
- The double proposes no check and no defect. To see one, edit the launch's copy of it, `$RUN/bin/claude`, to add `checks`
  to the learn answer, or `defect` with a `title` and a `body` to one of its notes.
- The shelf is the one remotes.yaml ties to the demo's GitHub name, or, when none does, one named after the
  repository's project, `demo`, which kamar then ties in remotes.yaml.
- `learn: false` in the launch's kamar.yaml leaves every task without notes: turn it on first.
- The learning settings are in Settings › Agents, `/?settings=agents`, and the notes in the brain's page, `/brain`: the
  addresses of before, `/settings/brain?view=history`, `health` or `notes`, lead to its parts ([the brain](./brain.md)).
  How many notes kamar kept on its own is only in `get_metrics`: the app has no figure for it.
