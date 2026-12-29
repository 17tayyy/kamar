# Notes the user corrects and forgets

The user tells kamar what is wrong with a note of the brain, in their words, and kamar holds to it. It puts the words in
the note at once, in front of its text and of its description, and then an agent writes the note again whole, with
nothing for the user to approve. Undoing the correction brings the note back as it was. From then on no agent writes
against those words: not a task that started before, nor the reviewer of the notes, nor the librarian, which never
archives the note. A note the user forgets leaves the brain with the links others had to it, and is not learned again
by that name or another, until the user recovers it. The user may also teach kamar something, which is a note at once and
holds the same way. The app has the buttons for all of it ([brain.md](./brain.md)); this is the API under them.

## Sub-features

- Correcting: `POST /api/wong/notes/correct` with `path` and `text`; the words in the note at once.
- The rewriting: an agent with the model of `fix_notes`, once the plan lets agents start; it retries when it fails, and
  after the fifth failure the words stay in front. `POST /api/wong/notes/rewrite` asks for it again, after the fifth or
  without waiting for the next try. A note changed while the agent writes it counts as a failure: its next try reads it anew.
  One renamed, moved or archived meanwhile is written where it is now, with no failure counted. One of the shelf `me` that is
  not a preference is not one after either, whatever the agent says, as every task gets those.
- `POST /api/wong/notes/undo-correction`: the note as it was, rewritten or not; refused if it changed after.
- Forgetting and recovering: `POST /api/wong/notes/forget` and `/recover`.
- Teaching: `POST /api/wong/notes/teach` with `text` and `project`, or none for what holds in all of them. The note is a
  preference called by its first words, with the words as they are; its shelf is that of the repository they name, or the one
  most repositories of the project have. An agent then gives it a title, a kind and tags, or takes it into the note there was
  of the same as a correction (`teach-into` in the history); undoing that correction brings the taught note back too. That
  note, if of a kind no task starts with, such as `reference`, is a `preference` from then on. Of the shelf `me`, only a
  preference takes something in, and not with `audience: sessions`: the rest of `me` reaches no task.
- What the user said of a note: `GET /api/wong/words?path=<path>`, or every note's without `path`: the words, when, and
  for a correction `waiting` (with `held` when it is for the plan), `rewriting`, `done` or `failed` (with `why`).
- What a task learned against it: dropped with the reason `corregida` or `olvidada`, in «What it has learned» of the
  task beside the board. A note merged
  with the forgotten one counts as bringing it back. So it goes too when the user corrects the note while what the task
  learned waits for the reviewer of the notes, a change to it or a new note on its subject, also when the task goes on
  after and says the same again.
- A note over 12,000 bytes, which agents are not shown whole: what a task learned for it is dropped with `larga`, and
  neither the librarian nor the daily check has it fixed.
- The user's computers: kamar's note wins over a change made without knowing of the correction, and the computer's copy
  is kept aside. The session of Claude Code that was starting there is told to leave the note as it is. A computer that
  knew of the correction may archive, move or rename the note, and the words go with it.

## How to get to it (user POV)

At the foot of a note in the app, through the API, or by asking an agent that uses it. The corrections and what was
forgotten show in the brain, in «What has changed», and what a task could not keep, with its reason, in «What it has
learned» of the task.

## Driving it with verify-kamar

Preconditions: a fresh `$V launch`, `$V worker` for the clash with a computer, and `$V doctor` all `ok`. The agent
double answers the rewriting (`bin/claude`): the user's words as the text, with "Written again by the agent double.",
their first line as the description, kind `pitfall` and the tag `corrected`. With `[unclear]` in the words it answers
that it cannot tell what they mean, and while the file `$RUN/agent/hold` exists it does not answer, which keeps the
note at `rewriting`.

- Pick a note: `$V api GET /memory/notes` lists them; `<path>` below is one of the project `demo`, whose text you keep
  from `$V api GET '/memory/note?path=<path>'`.
- Correct it with the rewriting held: `touch $RUN/agent/hold`, then `$V api POST /wong/notes/correct
  '{"path":"<path>","text":"greet.sh says bye, not hello"}'`. The note says at once "Corrected by the user:" and
  "It said before:" ("Corregido por el usuario:" and "Antes decía:" when the brain's language is Spanish), and `$V api GET '/wong/words?path=<path>'` has the words, `at` and `waiting` or `rewriting`.
- Let it go: `rm $RUN/agent/hold`; in seconds the words are `done` and the note is the double's, with its name and
  sources as they were and nothing in `$V api GET /proposals`.
- Tasks get the shelf's notes once learning is on, `$V api POST /settings '{"learn":true}'`, and a task that says
  `[learn]` has tied the demo to its shelf, as in learned-notes.md. That one also learns `greet-says-hello-twice`.
- A new task gets it: `$V mcp add-task add_task '{"repo":"verify-kamar-seed/demo","task":"Add a line to double.txt
  about what greet.sh says","start":true}'`; the implementer's prompt, the newest `$RUN/agent/prompt-<n>` with the task's
  text, has the corrected note and none of what it said before. The tasks of the worker keep theirs in `$RUN/agent/` too.
- A task from before does not write over it: queue one that says `[ask] [learn]`, on the worker with
  `"machine":"verify-worker"`; once it is `waiting`, correct `projects/demo/greet-says-hello-twice.md` and answer it with
  `$V mcp answer answer_task '{"id":"<id>","answer":"yes"}'`. `get_task` has that note `dropped` with the reason
  `corregida`, and the note stays as the user corrected it. So it is with the note renamed, moved or archived before the
  answer: `dropped` too, with the path the note has now, and no new note says what it said before.
- Teach: `$V api POST /wong/notes/teach '{"project":"<its project>","text":"Prices are shown with taxes"}'` gives its path. `GET
  '/brain/note?ref=<path>'` has `words` with `taught` and its `state`, and `origin.from` `user`. The double orders it as a
  `decision`, or, when the first line of the words is in a note of the project, answers that it is of the same: the taught
  path then opens that note, corrected. A token in the words is refused with 422 and `code` `secret`, and nothing is written.
- Its title: `GET '/memory/notes?q=<words>'` has `description` with the user's words in front, for the agents, and `title`
  without them. Forgotten or deleted while it waits, `GET '/brain/note?ref=<path>'` has `gone`, that `title`, and the `place`
  and `project` it had. A question of a pull request that cites a decision corrected so has its `cites.description` as it was,
  and changing it drafts a comment with no "Why", unless the answer has a note.
- Undo and correct again: `$V api POST /wong/notes/undo-correction '{"path":"<path>"}'` leaves the first text, byte for
  byte, and no words.
- Undo the undoing: `$V api GET /wong/changes` lists the changes with their `seq`; `$V api POST /wong/changes/<seq>/undo
  '{}'` with the undoing's has the correction hold again, `waiting` or `done` as it was. With a recovery's, the note is
  forgotten again. With a rewriting's, the words are back in front and `failed`, as its rewriting was undone; undoing that
  has it `done` again, and the correction can still be undone.
- Forget: `$V api POST /wong/notes/forget '{"path":"<path>"}'`. `GET /memory/note` answers 404, the notes that linked
  to it have its name as plain text, and `/wong/words` has it `forgotten`. Forget `greet-says-hello-twice` too, and
  another task that says `[learn]` has it `dropped` with the reason `olvidada`.
- Recover: `$V api POST /wong/notes/recover '{"path":"<path>"}'` brings it back, with its links, and no words are left.
- The clash with a computer: `$V cli --worker sync -- kamar brain sync`, change the note's file in the worker's brain
  folder, correct the note through the API and sync again. The worker's file is kamar's, and the sync says that it
  kept the computer's copy aside, in `$RUN/worker/home/.local/state/kamar/brain-conflicts`. Changing it again once
  synced, the computer knows of the correction and its change goes up. Forgetting a note the computer had changed goes
  the same way: its file leaves the computer, and its copy is kept aside, also when the computer had archived, moved or
  renamed it. A copy that goes up with the user's words still in front, after an agent wrote the note again, has the
  words `waiting` once more, also at the path the computer moved it to. Once synced, rename the file of a corrected note there and its `name:` with it, and sync:
  `/wong/words` has the words at the new path, and an agent still writes the note if it had not. So it goes with a note
  whose `name:` was not its file's, and when its text changes too; renamed so before the computer knew that the user had
  it forgotten, it does not go up, and is kept aside.
- A note that lost its text there, as a full disk leaves it: once synced, `: > $RUN/worker/brain/<path>` and `$V cli --worker
  emptied -- kamar brain sync`. It says that the note had text and was empty, and that kamar's came down again; the file has its text,
  `$V api GET '/memory/note?path=<path>'` is as it was, and nothing went up. With another note of its shelf corrected through
  the API before that sync, the shelf's `MEMORY.md` still lists the one that was empty, there and on kamar. Deleted on kamar
  meanwhile, the file goes, and the sync says so. With the file deleted there instead, the note goes from kamar too.
- A session that ends only sends up: forget a note through the API, rename it in the worker's brain folder and end one,
  `echo '{"session_id":"s1","cwd":"/tmp"}' | $V cli --worker end -- kamar hook session-end`. Nothing of it reaches kamar, the
  file stays there, and the next `kamar brain sync` keeps it aside. So it is with a corrected note, and with one that an
  agent wrote again meanwhile: when the computer knew of the correction, the next sync takes the note where it moved it,
  with its words. While the note waits, so do the `MEMORY.md` of its shelf and of the one it went to, and a note where the
  session wrote a link to its new name: kamar's keeps the old link, and the computer says at each sync why its own stays.
- The librarian: with the example shelf of librarian.md, correct `old-test-runner`, which it would archive, and set its
  `updated_at` in `brain_files` and its `at` in `brain_history` ten weeks back, as correcting makes it recent. After
  `$V api POST /brain/librarian '{}'` it is still on the shelf; with the correction undone and aged again, it is archived.
  The run may have marked it `verified`, and its correction is undone all the same. That shelf also has two notes on one
  subject, which the double merges into the first, `greet-prints-hello`: with `greet-says-hello` corrected, in words close
  to its own, nothing is merged and `$RUN/logs/server.log` says why; with `greet-prints-hello` corrected instead, it stays
  and the other one goes to the archive.

## Gotchas

- The rewriting waits while the plan is over its limits, as every agent of the brain: `held` says why. Once the plan is
  under them, what waited goes within a minute.
- `$V api` hides why kamar refuses something: call the API with `curl` and the token of `$V seed` to read it.
- Correcting a note again before it is rewritten puts the new words in place of the first ones. With the same words it
  only asks for the rewriting again, `failed` or not, and answers with the `op` of the first; but once the note is rewritten it is a new correction: `waiting`, with the words in
  front again. The double then writes the same note, so the first correction holds as before, `done`.
- A merge that waited when the user corrects a note it would put aside is dropped with `corregida`, also when it knows the
  note by a name or a path it had before, or another shelf has a note called the same. A forgotten note is known by its
  old names, paths and shelves too, and, if it had been corrected, by what it said before that.
- Undoing refuses with 409 once somebody changed the note after the correction, even before the agent wrote it again,
  and leaves it as it is. A new name or shelf is a change too; the day kamar last found it to hold, its `verified`, and
  archiving it are not.
- What a task learned is `approved` for a moment after the task is `done`, until kamar settles it: wait for `kept`,
  `dropped` or `waiting` before reading it.
- With a corrected note in the archive, a new task may still learn on its subject: its agents read what the user said of
  it, and the double, which approves without reading, keeps it all the same.
- A note that a computer renamed and changed in the same sync is known by its subject: with another subject, it is another
  note. While the file a corrected note moved to cannot go up, as without its `sources`, the note stays on kamar and the
  sync says why.
- The sync's last line counts the notes kept as the user left them on kamar apart from those changed on both sides.
- The double writes whatever the words say: it proves kamar's path, not that a real agent keeps the rest of the note.
