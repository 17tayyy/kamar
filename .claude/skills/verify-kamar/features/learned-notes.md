# What a task learned

When a task ends, its agent proposes notes for the user's brain with what it learned. A reviewer of the notes, in a
session of its own that only reads, judges each note of the project against the task's worktree and the brain: kamar
writes the ones it keeps in the brain on its own, and the ones it drops show their reason on the task's page. The
user's preferences for all their projects and a note that takes the name of one the brain has still wait for the user
on a card. A change to a note the brain has that the reviewer approves is kept too, as a change of the brain's history
by `reviewer` that Historial undoes.

## Sub-features

- The setting: Settings, "Learn from each task" and, under it, "Keep what tasks learn without asking you" (`review_notes` in
  kamar.yaml, on unless false).
- The task's page, in its Session tab: the block "What it learned", each note with "Kept in your brain" (a link to the note in Wong),
  "Dropped" with "Why: …", or "Waiting for you".
- The brain: the kept note on the project's shelf, with no proposal waiting for it.
- The MCP tools: `get_task`'s `notes`, `what_happened`'s `notes_learned` (those waiting for the user, or all with `whole`) and `notes_learned_by_outcome`, `get_metrics`' `notes_kept` and `notes_stale`.
- Trust: the figure "Notes kept by kamar".

## How to get to it (user POV)

Settings, turn on "Learn from each task"; queue a task; once it ends, open its page and read "What it learned" beside
the Session tab's thread; open the kept note in Wong; Trust shows how many notes kamar kept on its own.

## Driving it with verify-kamar

Preconditions: a fresh `$V launch` (its kamar.yaml has `learn: false`) and `$V doctor` all `ok`.

- Turn learning on: `$V browse learn-setting goto=/settings/brain 'wait=text=Learn from each task'
  shot=before 'click=#opt-learn input.check' 'wait=#opt-review_notes input.check:not([disabled])' shot=after`;
  `$V api GET /settings` then says `"learn":true` and `"review_notes":true`.
- Queue a task whose agent learns: `$V mcp add-task add_task '{"repo":"verify-kamar-seed/demo","task":"Add a line to
  double.txt [learn]","start":true}'`, then `$V api GET /tasks/<id>` until its state is `done` (seconds).
- The task's page: `$V browse learned-notes 'goto=/tasks/<id>?tab=session' 'expect=.tk-band::Open its draft pull request::30' 'expect=.tk-session-side::What it learned'
  'expect=.learned-list::Kept in your brain' 'expect=.learned-list::Why: already in the code or the docs' shot=notes
  'click=.learned-list a.link' 'wait=text=A test that counts the lines' shot=note-in-wong`: the kept note opens in
  Wong, on the shelf `demo`, created by `kamar`.
- The brain and the proposals: `$V api GET '/memory/note?path=projects/demo/greet-says-hello-twice.md'` answers the
  note, the dropped one's path answers 404, and `$V api GET /proposals` has none for the task.
- The MCP tools: `$V mcp mcp-get-task get_task '{"id":"<id>"}'` lists both notes with `outcome` `kept` and `dropped`
  (`reason` `ya-en-docs`), `what_happened` counts them in `notes_learned_by_outcome` (`kept` 1, `dropped` 1) and
  has them whole in `notes_learned` with `"whole":true`, and `get_metrics '{"weeks":1}'` says
  `notes_kept` 1.
- Trust: `$V browse trust goto=/ 'click=text=Trust' 'expect=.m-cards::Notes kept by kamar' shot=notes-kept`.

## Gotchas

- The double proposes notes only for a task whose text says `[learn]`, and judges them the same way every time: it
  proves kamar's path from the learn run to the brain, not what a real reviewer would judge.
- The shelf is the one remotes.yaml ties to the demo's GitHub name, or, when none does, one named after the
  repository's project, `demo`, which kamar then ties in remotes.yaml.
- `learn: false` in the launch's kamar.yaml leaves every task without notes: turn it on first.
- The learning settings are under Settings, What it knows, Brain; Trust has no route of its own to type: open it from the rail.
