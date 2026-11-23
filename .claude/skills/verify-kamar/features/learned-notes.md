# What a task learned

When a task ends, its agent proposes notes for the user's brain with what it learned. A reviewer of the notes, in a
session of its own that only reads, judges each note of the project against the task's worktree and the brain: kamar
writes the ones it keeps in the brain on its own, and the ones it drops show their reason on the task's page. The
user's preferences for all their projects and changes to notes the brain has still wait for the user on a card.

## Sub-features

- The setting: Settings, "Learn from each task" and, under it, "Keep what tasks learn on their own" (`review_notes` in
  kamar.yaml, on unless false).
- The task's page: the block "What it learned", each note with "Kept in your brain" (a link to the note in Wong),
  "Dropped" with "Why: …", or "Waiting for you".
- The brain: the kept note on the project's shelf, with no proposal waiting for it.
- The MCP tools: `get_task`'s `notes`, `what_happened`'s `notes_learned`, `get_metrics`' `notes_kept` and `notes_stale`.
- Trust: the figure "Notes kept by kamar".

## How to get to it (user POV)

Settings, turn on "Learn from each task"; queue a task; once it ends, open its page and read "What it learned" in the
side panel; open the kept note in Wong; Trust shows how many notes kamar kept on its own.

## Driving it with verify-kamar

Preconditions: a fresh `$V launch` (its kamar.yaml has `learn: false`) and `$V doctor` all `ok`.

- Turn learning on: `$V browse learn-setting goto=/settings 'click=text=Learn from each task >> xpath=../..//input' shot=on`,
  proved by `$V cli settings -- kamar` reading nothing and by `$V api GET /settings` saying `"learn":true` and
  `"review_notes":true`.
- Queue a task whose agent learns: `$V mcp add add_task '{"repo":"verify-kamar-seed/demo","task":"Add a line [learn]","start":true}'`,
  then `$V api GET /tasks/<id>` until its state is `done`.
- The task's page: `$V browse learned goto=/tasks/<id> 'expect=.props::Done::60' 'scroll=text=What it learned'
  'expect=text=greet-says-hello-twice >> xpath=../..::Kept in your brain' 'expect=text=test-runs-greet >> xpath=../..::already in the code or the docs' shot=notes`.
- The brain: `$V api GET '/memory/note?path=projects/demo/greet-says-hello-twice.md'` answers the note;
  `$V api GET /proposals` has none for the task.
- The MCP tools: `$V mcp task get_task '{"id":"<id>"}'` lists both notes with `outcome` `kept` and `dropped`
  (`reason` `ya-en-docs`); `$V mcp trust get_metrics '{"weeks":1}'` says `notes_kept` 1.

## Gotchas

- The double proposes notes only for a task whose text says `[learn]`, and judges them the same way every time: it
  proves kamar's path from the learn run to the brain, not what a real reviewer would judge.
- The shelf is the one remotes.yaml ties to the demo's GitHub name, or, when none does, one named after the
  repository's project, `demo`, which kamar then ties in remotes.yaml.
- `learn: false` in the launch's kamar.yaml leaves every task without notes: turn it on first.
