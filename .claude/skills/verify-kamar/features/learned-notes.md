# What a task learned

When a task ends, its agent proposes notes for the user's brain with what it learned. A reviewer of the notes, in a
session of its own that only reads, judges each note of the project against the task's worktree and the brain: kamar
writes the ones it keeps in the brain on its own, and the ones it drops show their reason on the task's page. The
user's preferences for all their projects, what they decided on pull requests and a note that takes the name of one the
brain has go on a proposal that the same reviewer settles within a minute, while the plan is under the limits that pause
the queue: none of it reaches the Inbox, the notices, the daily summary or `status`. What it approves is a change of the
brain's history by `reviewer` that Historial undoes. With `review_notes: false` all of it waits for the user on a card.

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

- The setting: Settings, "Learn from each task" and, under it, "Keep what tasks learn without asking you" (`review_notes` in
  kamar.yaml, on unless false).
- The task's page, in its Session tab: the block "What it learned", each note with "Kept in your brain" (a link to the note in Wong),
  "Dropped" with "Why: …", or "Waiting for approval".
- The brain: the kept note on the project's shelf, with no proposal waiting for it.
- The proposals: `GET /proposals` has those that wait for the user, and `GET /proposals?all=1` every one, with those that
  wait for the reviewer and those it settled, each item with what came of it.
- The MCP tools: `get_task`'s `notes`, `what_happened`'s `notes_learned` (with `review_notes` off those waiting for the user, or all with `whole`) and `notes_learned_by_outcome`, `get_metrics`' `notes_kept` and `notes_stale`.
- Settings › Performance: the figure "Notes kept by kamar".

## How to get to it (user POV)

Settings, turn on "Learn from each task"; queue a task; once it ends, open its page and read "What it learned" beside
the Session tab's thread; open the kept note in Wong; Settings › Performance shows how many notes kamar kept on its own.

## Driving it with verify-kamar

Preconditions: a fresh `$V launch` (its kamar.yaml has `learn: false`) and `$V doctor` all `ok`.

- Turn learning on: `$V browse learn-setting goto=/settings/brain 'wait=text=Learn from each task'
  shot=before 'click=#opt-learn input.check' 'wait=#opt-review_notes input.check:not([disabled])' shot=after`;
  `$V api GET /settings` then says `"learn":true` and `"review_notes":true`.
- Queue a task whose agent learns: `$V mcp add-task add_task '{"repo":"verify-kamar-seed/demo","task":"Add a line to
  double.txt [learn]","start":true}'`, then `$V api GET /tasks/<id>` until its state is `done` (seconds).
- The task's page: `$V browse learned-notes 'goto=/tasks/<id>' 'expect=.tk-band::Open its draft pull request::30' 'expect=.tk-sum::What it learned'
  'expect=.learned-list::Kept in your brain' 'expect=.learned-list::Why: already in the code or the docs' shot=notes
  'click=.learned-list a.link' 'wait=text=A test that counts the lines' shot=note-in-wong`: the kept note opens in
  Wong, on the shelf `demo`, created by `kamar`.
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
  `$V api POST /wong/changes/<seq>/undo '{}'`, or "Undo" in `/memory/history`, takes it out of the brain again.
- What waits and the plan: put proposals in the server's store with `python3 -I`, rows of `proposals` with `state`
  `pending` and an `items` of one `{"kind":"note","shelf":"demo","note":"…","task":"…"}` each, on subjects that differ
  (one whose note says `[drop]` is dropped). With the plan's usage over its limits, sent as the worker does to
  `/api/worker/usage`, `GET /proposals?all=1` keeps them all `pending`; once it is under, they go 5 a run until none is.
  That is while the server has no account of its own signed in, as at launch. With one (`double-account` and
  `double-used` in `$RUN/server/home/.claude`, as chat-account.md does for the worker), the reviewer goes by that one's
  plan, whatever the worker's says.
- A reviewer that runs out of turns: the double does at the first change whose note says `[cut]`. With it third, the
  run gives the verdicts of the two before it and the next one starts with it; with nothing before it the run fails,
  `$RUN/logs/server.log` says when it tries again, 10 minutes later and then twice as long each time, and the changes of
  that run then go one in each. One that gets no verdict goes again before the next, and the third run of its own drops
  it: its proposal is `superseded` and says so, and the next change goes at once. With two that say `[cut]` and no other,
  both are dropped so and no alert is left. With three or more and no other, the third dropped leaves an alert
  `notes_reviewer` in `status`, which Now shows under Notices and "Try again" clears.
- Performance: `$V browse trust goto=/settings/performance 'expect=.m-cards::Notes kept by kamar' shot=notes-kept`.

## Gotchas

- The double proposes notes only for a task whose text says `[learn]` or `[learn-preference]`, and judges them the same way every time: it
  proves kamar's path from the learn run to the brain, not what a real reviewer would judge.
- The double proposes no check and no defect. To see one, edit the launch's copy of it, `$RUN/bin/claude`, to add `checks`
  to the learn answer, or `defect` with a `title` and a `body` to one of its notes.
- The shelf is the one remotes.yaml ties to the demo's GitHub name, or, when none does, one named after the
  repository's project, `demo`, which kamar then ties in remotes.yaml.
- `learn: false` in the launch's kamar.yaml leaves every task without notes: turn it on first.
- The learning settings are under Settings, What it knows, Brain; Performance is `/settings/performance`.
