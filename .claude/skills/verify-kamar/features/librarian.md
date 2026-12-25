# The librarian

Once a day, at `librarian.at`, kamar's librarian keeps every shelf of the brain. On its own, each kind as one change of
the brain's history, it fills the notes' `keys`, rewrites the description of the notes given often and never read,
archives the notes nobody touched in `librarian.idle_weeks` weeks (never a preference, nor a note the user corrected) and writes the shelf's map into
its `MEMORY.md`. Merging the notes on one subject, fixing the notes to review and rewriting the notes of state as a
pitfall or a decision, or archiving them, go to the reviewer of the notes: kamar keeps what it approves and drops the
rest. Its agents go through all there is to do while the plan is under the limits that pause the queue, and go on once
it is again. Settings › Brain › Health runs it now and undoes what one of its runs wrote. With `review_notes: false`
those changes wait on one proposal per shelf instead, and the Inbox's notices tell what it did: this walk turns it off
first, to see both. The app says such a proposal is there and does not show it: a notice over the page, "Strange asks for
your go-ahead", has an "Open" that leads to `/`, whose Waiting for you leaves out the proposals that only have notes. That is a
fault of the app, not of this walk: until it is fixed, read the proposal and decide it through the API or the MCP tools.

## Sub-features

- Settings › Brain › How it works: the librarian on, the time of day, weeks unused before archiving.
- Settings › Brain › Health (`/settings/brain?view=health`): the Librarian section, "Run now", each run's summary by
  shelf and its "Undo".
- The Inbox's Notices: one per run that wrote something, "The librarian kept N notes".
- The proposal, with `review_notes: false`: a rewrite for a merge and for a note of state, an archive for the notes a
  merge supersedes.
- The brain: the notes' `keys`, the shelf's `MEMORY.md` with its map between the librarian's marks, the archive, and
  the history (`/settings/brain?view=history`), where each kind is one change by `librarian`.

## How to get to it (user POV)

Open Settings › Brain › Health and press "Run now"; or wait for its time of day. Read what it did in the Inbox's Notices
and in Health, and undo a run from Health.

## Driving it with verify-kamar

Preconditions: a fresh `$V launch` and `$V doctor` all `ok`. launch writes `brain: {off: true}`, which keeps the
librarian from running on its own: "Run now" still runs it. The agent double answers the librarian's agents
(`bin/claude`): keys `clave de <note>`, `key of <note>` and `greet.sh` for each note, a description "What <note> holds,
as the librarian double says it", a map of one topic, "The demo", with every note, a merge that keeps the first note,
a note of state rewritten as a decision that cites `file:demo/greet.sh`, and that each note to review holds.

- Leave the changes to the user: `$V api POST /settings '{"review_notes":false}'`. Left on, the double approves them all:
  the run says `reviewed` with the notes it changed, and there is no proposal nor notice.
- An example shelf, `demo`: the app and a computer's push refuse a note on the same subject as another, so write it
  into the server's store, as history, with `python3 -I` (there is no sqlite3), while the server runs:

  ```sh
  RUN=/tmp/verify-kamar-$(id -u)/$(printf %s "$(git rev-parse --show-toplevel)" | sha1sum | cut -c1-10)   # this checkout's run
  python3 -I - "$RUN/server/data/kamar.db" <<'PY'
  import hashlib, sqlite3, sys, datetime as dt
  db = sqlite3.connect(sys.argv[1])
  old = (dt.datetime.now(dt.timezone.utc) - dt.timedelta(weeks=10)).strftime("%Y-%m-%dT%H:%M:%SZ")
  notes = {
   "greet-prints-hello": "---\nname: greet-prints-hello\ndescription: greet.sh prints hello to whoever it is given\nkind: pitfall\nscope: project:demo\nsources:\n  - file:demo/greet.sh\n---\n\ngreet.sh prints hello and the name.\n",
   "greet-says-hello": "---\nname: greet-says-hello\ndescription: greet.sh prints hello to whoever it is given as its argument\nkind: pitfall\nscope: project:demo\nsources:\n  - file:demo/greet.sh\n---\n\nThe greeting is hello, then the name.\n",
   "greeting-rollout": "---\nname: greeting-rollout\ndescription: How the new greeting rollout goes\nkind: project\nscope: project:demo\n---\n\nThe new greeting is under way; next steps: test it.\n",
   "old-test-runner": "---\nname: old-test-runner\ndescription: test.sh runs greet.sh once\nkind: pitfall\nscope: project:demo\nsources:\n  - file:demo/test.sh\n---\n\ntest.sh runs greet.sh.\n",
   "greeting-locale": "---\nname: greeting-locale\ndescription: Notes on locales\nkind: decision\nscope: project:demo\nsources:\n  - file:demo/greet.sh\n---\n\ngreet.sh greets in the language of LANG, and in English when it has none.\n",
   "greeting-punctuation": "---\nname: greeting-punctuation\ndescription: The greeting ends with an exclamation mark\nkind: pitfall\nscope: project:demo\nsources:\n  - file:demo/greet.sh\n---\n\nAs [[greeting-style-guide]] says, the greeting ends with an exclamation mark.\n",
   "lowercase-greetings": "---\nname: lowercase-greetings\ndescription: Greetings are written in lowercase\nkind: preference\nscope: project:demo\n---\n\nLowercase.\n",
  }
  for name, text in notes.items():
      p, c = "projects/demo/%s.md" % name, text.encode()
      sha = hashlib.sha256(c).hexdigest()
      db.execute("INSERT OR REPLACE INTO brain_files (path, sha, content, updated_at, machine) VALUES (?, ?, ?, ?, 'PC')", (p, sha, c, old))
      db.execute("INSERT INTO brain_history (path, sha, content, at, machine, op) VALUES (?, ?, ?, ?, 'PC', 'edit')", (p, sha, c, old))
      print("seeded", p, "written", old)
  now = dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
  db.execute("INSERT INTO note_reads (at, path, via) VALUES (?, 'projects/demo/greet-prints-hello.md', 'file')", (old,))
  for name in ("greet-prints-hello", "greet-says-hello", "greeting-rollout"):
      db.execute("INSERT INTO note_reads (at, path, via) VALUES (?, ?, 'file')", (now, "projects/demo/%s.md" % name))
      print("read today", name)
  for i in range(3):
      db.execute("INSERT INTO note_marks (task, at, path, kind) VALUES ('seed-shown', ?, 'projects/demo/greeting-locale.md', 'shown')", (now,))
  print("given to 3 tasks today, never read: greeting-locale")
  db.execute("INSERT INTO note_reads (at, path, via) VALUES (?, 'projects/demo/greeting-punctuation.md', 'file')", (now,))
  print("read today greeting-punctuation, which links to a note that does not exist")
  db.commit()
  for (p,) in db.execute("SELECT path FROM brain_files WHERE path LIKE 'projects/demo/%' ORDER BY path"):
      print("on the shelf:", p)
  PY
  ```

  All were written ten weeks ago, and kamar keeps what sessions read from then on. A session read the two notes on
  one subject, the note of state and `greeting-punctuation` today, and three tasks were given `greeting-locale`, which
  nobody read: so only `old-test-runner` goes unused and is archived, the preference `lowercase-greetings` stays and
  is never merged, `greeting-locale` gets a new description, and `greeting-punctuation`, whose link reaches no note,
  is to fix. The seed's own notes of `demo` are new: they get keys, not the archive. With launch's `brain: {off:
  true}` the brain was never checked: "Run now" checks it first, as it does whenever the last check is over an hour
  old, so that what it writes never hides a note to review.
- Run it: `$V browse librarian-run 'goto=/settings/brain?view=health' 'wait=role=button[name="Run now"]' sleep=400 shot=before 'click=role=button[name="Run now"]'
  'expect=[role=status]:has-text("The librarian went through the shelf demo")::Strange asks for your go-ahead::60' shot=go-ahead
  'click=[role=status]:has-text("The librarian went through the shelf demo") >> role=button[name="Open"]' url=/ 'wait=[data-ib]' 'gone=[data-ib^="proposal:"]' sleep=400 shot=not-there
  'goto=/settings/brain?view=health' 'expect=section[aria-label="Librarian"]::The librarian kept::30' sleep=400 shot=after`.
  Each proposal that waits gives a notice with the same title, those of what kamar decided alone on the seed's pull
  requests too, so the step looks for the text of the librarian's own. Its "Open" leads to the Inbox, which has no row
  for it (see above). The section lists the run,
  `demo: keys for …, 1 description rewritten, 1 archived unused, a map of 1 subject`; the counts of keys follow the seed.
  What it proposes is only in the run's `ops` and in the proposal.
- What it wrote: `$V api GET /brain/librarian` gives the run with its `ops`. `$V api GET
  '/memory/note?path=projects/demo/lowercase-greetings.md'` has `keys: [clave de lowercase-greetings, …]` and stays on
  the shelf unless the proposal merges it; `old-test-runner` is in `projects/demo/archive/`; the notes of the proposal have no keys. `$V api GET
  '/memory/note?path=projects/demo/MEMORY.md'` has `## Map` and `- **The demo** (…): …` between `<!-- kamar's
  librarian writes this map of the shelf's subjects -->` and `<!-- end of the map -->`.
- The history: `$V browse librarian-history 'goto=/settings/brain?view=history' 'wait=main >> text=/librarian/i' 'wait=[aria-label^="Undo the change of"]' sleep=400 shot=history`.
- The Inbox: `$V browse librarian-inbox 'goto=/?view=notices' 'click=[data-ib^="notice:librarian:"]' 'expect=aside[aria-label="Quick view"]::The librarian kept'
  sleep=400 shot=notice`: the number is the notes it touched on every shelf, keys, descriptions and archived; read it from the run
  of `GET /brain/librarian` rather than writing it into the step.
- The proposal: `$V api GET /proposals` has one with "The librarian went through the shelf demo and proposes merging a
  group of notes on one subject, fixing 2 notes to review and rewriting or archiving 2 notes of state": the fixes of
  `greeting-punctuation.md` (its link) and the seed's `tests-run-offline.md` (it confused a task), which the double
  says hold, a rewrite of `greet-prints-hello.md` (with `supersedes: [greet-says-hello]`), the archive of
  `greet-says-hello.md` (after `greet-prints-hello.md`: it goes to the archive only once that one is written in the
  same approval) and a rewrite of `greeting-rollout.md` and `greetings-on-production.md` as `kind: decision`. Approve it
  with `$V api POST /proposals/<id>/decide '{"keep":[1,2,3,4,5,6]}'`, a number for each of its items: then
  `projects/demo/archive/greet-says-hello.md` exists and the notes it rewrote read as the proposal said.
- Undo: `$V browse librarian-undo 'goto=/settings/brain?view=health' 'click=section[aria-label="Librarian"] >> role=button[name="Undo"]' 'expect=section[aria-label="Librarian"]::you undid what it wrote' sleep=400 shot=undone`;
  then `old-test-runner.md` is back on the shelf, the notes have no keys and
  `MEMORY.md` no map, as `$V api GET` shows. Undoing after approving the proposal fails: a later change rewrote one of the
  notes; undo before approving, or from a fresh launch. Undoing also writes the shelf's index again from its notes, so
  the notes it brings back are listed even when, as here, they were put in the store without the index.
- Settings: `$V browse librarian-settings goto=/settings/brain 'wait=#opt-librarian-on [role=switch]' 'fill=#opt-librarian-at input::05:30' press=Tab
  sleep=1500 shot=settings`; read `librarian.at` back with `$V api GET /settings`.

## Gotchas

- The double answers by the prompt's shape, not by what the notes say: it proves kamar's path from the agents'
  answers to the brain, the proposal and the Inbox, not a real agent's judgement.
- A proposal that only has notes never shows in the Inbox, not even with `review_notes: false`, though its notice's "Open"
  leads there: a fault of the app.
- A second "Run now" right after the first does nothing new: the keys are up to date, the map's notes did not change
  and it does not ask again about what it already proposed.
- The server checks the brain every 30 minutes only while `brain.off` is false; with launch's `brain: {off: true}` the
  check never ran, so there are no notes to review and no fixes in the proposal.
- The run is per shelf: notes the server got from `kamar-seed` on other shelves are kept too.
