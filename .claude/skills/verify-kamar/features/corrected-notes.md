# Notes the user corrects and forgets

The user tells kamar what is wrong with a note of the brain, in their words, and kamar holds to it. It puts the words in
the note at once, in front of its text and of its description, and then an agent writes the note again whole, with
nothing for the user to approve. Undoing the correction brings the note back as it was. From then on no agent writes
against those words: not a task that started before, nor the reviewer of the notes, nor the librarian, which never
archives the note. A note the user forgets leaves the brain with the links others had to it, and is not learned again
by that name or another, until the user recovers it. The app has no button for any of it yet: it goes through the API.

## Sub-features

- Correcting: `POST /api/wong/notes/correct` with `path` and `text`; the words in the note at once.
- The rewriting: an agent with the model of `fix_notes`, once the plan lets agents start; it retries when it fails, and
  after the fifth failure the words stay in front and `POST /api/wong/notes/rewrite` asks for it again.
- `POST /api/wong/notes/undo-correction`: the note as it was, rewritten or not; refused if it changed after.
- Forgetting and recovering: `POST /api/wong/notes/forget` and `/recover`.
- What the user said of a note: `GET /api/wong/words?path=<path>`, or every note's without `path`: the words, when, and
  for a correction `waiting` (with `held` when it is for the plan), `rewriting`, `done` or `failed` (with `why`).
- What a task learned against it: dropped with the reason `corregida` or `olvidada`, on the task's page.
- The user's computers: kamar's note wins over a change made without knowing of the correction, and the computer's copy
  is kept aside.

## How to get to it (user POV)

Through the API, or by asking an agent that uses it. In the app, the corrections and what was forgotten show in
Settings › Brain › History, and what a task could not keep, with its reason, in "What it learned" on the task's page.

## Driving it with verify-kamar

Preconditions: a fresh `$V launch`, `$V worker` for the clash with a computer, and `$V doctor` all `ok`. The agent
double answers the rewriting (`bin/claude`): the user's words as the text, with "Written again by the agent double.",
their first line as the description, kind `pitfall` and the tag `corrected`. With `[unclear]` in the words it answers
that it cannot tell what they mean, and while the file `$RUN/agent/hold` exists it does not answer, which keeps the
note at `rewriting`.

- Pick a note: `$V api GET /memory/notes` lists them; `<path>` below is one of the project `demo`, whose text you keep
  from `$V api GET '/memory/note?path=<path>'`.
- Correct it with the rewriting held: `touch $RUN/agent/hold`, then `$V api POST /wong/notes/correct
  '{"path":"<path>","text":"greet.sh says bye, not hello"}'`. The note says at once "Corregido por el usuario:" and
  "Antes decía:", and `$V api GET '/wong/words?path=<path>'` has the words, `at` and `waiting` or `rewriting`.
- Let it go: `rm $RUN/agent/hold`; in seconds the words are `done` and the note is the double's, with its name and
  sources as they were and nothing in `$V api GET /proposals`.
- A new task gets it: `$V mcp add-task add_task '{"repo":"verify-kamar-seed/demo","task":"Add a line to double.txt
  about what greet.sh says","start":true}'`; the implementer's prompt, the newest `$RUN/agent/prompt-<n>` with the task's
  text (the worker's own `agent/` when it ran there), has the corrected note and none of what it said before.
- Undo and correct again: `$V api POST /wong/notes/undo-correction '{"path":"<path>"}'` leaves the first text, byte for
  byte, and no words.
- Forget: `$V api POST /wong/notes/forget '{"path":"<path>"}'`. `GET /memory/note` answers 404, the notes that linked
  to it have its name as plain text, and `/wong/words` has it `forgotten`.
- Recover: `$V api POST /wong/notes/recover '{"path":"<path>"}'` brings it back, with its links, and no words are left.
- The clash with a computer: `$V cli --worker sync -- kamar brain sync`, change the note's file in the worker's brain
  folder, correct the note through the API and sync again. The worker's file is kamar's, and the sync says that it
  kept the computer's copy aside, which is in the conflicts folder of the worker's data. Changing it again once synced, the computer knows of the correction and its change goes up.

## Gotchas

- The rewriting waits while the plan is over its limits, as every agent of the brain: `held` says why.
- Correcting a note again before it is rewritten puts the new words in place of the first ones.
- Undoing refuses with 409 once somebody changed the note after the correction, and leaves it as it is.
- The double writes whatever the words say: it proves kamar's path, not that a real agent keeps the rest of the note.
