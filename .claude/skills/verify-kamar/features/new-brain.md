# The brain of the new app, what the server answers

What the page Brain of the new app is drawn from: `GET /api/brain`, the page in one answer, and `GET /api/brain/note`, a note
whole. No page shows them yet: they are asked for with `$V api`.

## Sub-features

- `brain-page`: how many notes there are and how many times tasks were given them, since which day; a card for the user's
  own, one for each project with notes and `others`, each with its types and what it is about; how many of each type; and the
  rows by day, those that came as a computer was connected at the end, with `before`.
- `brain-filters`: `project=<name>`, `card=me|others`, `kind=pitfall|decision|preference|other` and `limit`: every number is of
  what meets them. `after=<next>` gives the rows that follow.
- `brain-search`: `q=<words>`, the rows by how well they answer and how many they are, and the archived ones in `archived`, whose
  following rows are asked for with `archived=1&after=<archived.next>`.
- `brain-note`: `ref=<path, name, or a path or a name it had>`: what it says, who it is given to, where it comes from, the tasks that had it
  and what they said, how many times sessions read it, its changes and the notes around. One that is gone says `gone`.

## How to get to it (user POV)

- Nowhere yet: the page is to come. The brain of today is in Settings › Brain.

## Driving it with verify-kamar

Preconditions: `$V launch --no-web` and `$V doctor` with no `FAIL`. The seed has a few notes of the shelf `demo`, those its tasks
were given and what they said of them, but few of each type and no `remotes.yaml`. Until it has one, `demo` is of the project for its
name alone: `$V api GET "/brain/note?ref=greeting-comments-say-hola"` has the repository in `given.repos` without `start`.

- **Several of each type.** They come as a computer brings them, with the shelf tied to the repository:

  ```sh
  python3 -I - > /tmp/brain-push.json <<'PY'
  import base64, json
  def note(shelf, name, kind, description, body, more=""):
      folder = "me" if shelf == "me" else "projects/" + shelf
      text = f"---\nname: {name}\ndescription: {description}\nkind: {kind}\n{more}---\n\n{body}\n"
      return folder + "/" + name + ".md", text
  src = "sources:\n  - file:demo/%s\n"
  files = [
      ("remotes.yaml", "verify-kamar-seed/demo: {project: demo}\nverify-kamar-seed/gone: {project: gone}\n"),
      note("demo", "locale-falls-back", "pitfall", "LANG unset greets in English", "An empty LANG is English. It never fails.", src % "greet.sh"),
      note("demo", "quotes-in-names", "pitfall", "A name with quotes breaks the output", "Quote the argument in `demo/greet.sh`. See [[locale-falls-back]].", src % "greet.sh"),
      note("demo", "one-binary", "decision", "Everything ships as one script", "No installer is needed.", src % "test.sh"),
      note("demo", "exit-codes", "decision", "Errors leave with code 2", "Code 1 belongs to the shell.", src % "test.sh"),
      note("demo", "shell-map", "reference", "Where each function lives", "Each function has its file.", src % "greet.sh"),
      note("demo", "support-hours", "reference", "When the support team answers", "On weekdays, until six.", src % "test.sh"),
      note("me", "plain-words", "preference", "Plain words in every text", "No jargon. Short sentences."),
      note("me", "dark-screens", "preference", "Screenshots of both themes", "Light and dark, side by side.", "audience: sessions\n"),
      note("gone", "queue-order", "pitfall", "The queue keeps no order", "Two workers swap messages.", "sources:\n  - file:gone/queue.sh\n"),
  ]
  print(json.dumps({"uploads": [{"path": p, "content": base64.b64encode(c.encode()).decode()} for p, c in files]}))
  PY
  $V api POST /brain/push "$(cat /tmp/brain-push.json)"
  ```

  No result has an `error`.
- **The page.** `$V api GET /brain | python3 -m json.tool`: a card `me`, one of the project `demo` and one `others`, with
  `queue-order`; `notes` is what `kinds` adds up to and what the cards do; `since` is the day of the first task that was given one; the rows
  are under today.
- **A filter.** `$V api GET "/brain?project=demo&kind=decision&limit=1"`: `notes` is all the decisions of `demo`, with one row, and
  `next`. `$V api GET "/brain?project=demo&kind=decision&limit=1&after=<next>"` gives another.
- **While a note comes in.** Between those two, `$V api POST /wong/notes/new '{"shelf":"demo","name":"tabs-not-spaces","description":"Scripts
  are indented with tabs","kind":"decision","body":"As the shell folds them.","sources":["file:demo/greet.sh"]}'`: no row comes twice.
- **A search.** `$V api GET "/brain?q=quotes"`: `quotes-in-names` first, with no `days`. After
  `$V api POST /wong/notes/archive '{"path":"projects/demo/quotes-in-names.md"}'` it is in `archived`, and `$V api GET /brain` has one note less.
- **A note.** `$V api GET "/brain/note?ref=greeting-comments-say-hola"`: `tasks` has the seeded ones it was given to, with what each said,
  one with `repeated`; `reads` has `file` and `prompt`; `given` has `verify-kamar-seed/demo` in `repos`, now with `start`, and `greet.sh` among its files.
  `$V api GET "/brain/note?ref=dark-screens"` is given to `nobody`, with `sessions`. The origin of `plain-words` is a computer.
- **Who gets a note, with more repositories.** Clone `$RUN/src/demo` to `$RUN/src/web` and `$RUN/src/tools`, each with its origin at
  `https://github.com/verify-kamar-seed/<name>.git`, and add both to the run's `kamar.yaml`, with their `github`, `web` with `project: demo`.
  Push a note on a shelf `web`, tied in `remotes.yaml`, and one on `tools`, tied to nothing. `given.repos` of the first is `web` alone, with `start`,
  and not `demo`, of the same project; of the second, `tools` without `start`. A task with `[ask]` on each has in its prompt just those that
  say so, and `$RUN/server/data/task-brain/<id>` has the one of `tools`.
- **A shelf of two projects.** With `verify-kamar-seed/tools` tied to the shelf `demo` in `remotes.yaml`, `$V api GET /brain` counts its notes in
  the cards of both projects, and `$V api GET "/brain?project=tools"` has the card of `tools` alone, with as many notes as `notes`.
- **A path of before.** After the archiving, `$V api GET "/brain/note?ref=projects/demo/quotes-in-names.md"` gives it in the archive, with
  `archived` and `created` in its `changes`.
- **One that is gone.** `$V api POST /wong/notes/delete '{"path":"projects/demo/exit-codes.md"}'` and
  `$V api GET "/brain/note?ref=exit-codes"`: `gone`, with its title. A name nobody ever had answers 404.
- **A name that is not that of the file.** `$V api POST /wong/notes/new` with a `name` with spaces, `The big box`, which goes in
  `the-big-box.md`; then `/wong/notes/rename` to `The old box`, and `/wong/notes/delete`. After each, `$V api GET "/brain/note?ref=The%20big%20box"`
  finds it: at its path, at the new one, and `gone` with its title.
- **A task from its start to its end.** With learning on, `$V api POST /settings '{"learn":true}'`, and the two notes of
  note-utility.md, queue a task that says `[ask] [learn] [notes-used] [repeat-note]`. While it waits, `$RUN/agent/prompt-1` has
  just the notes of `me` and `demo` whose `given` has `start`, and each has the task in `tasks`, `running`. Once answered and `done`, each has
  what it said of it, and `$V api GET "/brain/note?ref=greet-says-hello-twice"` comes from the task. After
  `$V api POST /tasks/<id>/delete '{}'` that origin is `gone`, and what the task said stays.
- **One of a pull request.** With learning on, `$V api POST /wong/notes/delete '{"path":"projects/demo/greetings-stay-lowercase.md"}'`, or the
  decision goes in that note, and answer the one of #8 on uppercase with `$V mcp decide answer_pull_decision`, `option` 1. In a couple of
  minutes `$V api GET "/brain/note?ref=the-greeting-is-written-in-uppercase"` comes from the pull request, `by` the `user`, and `says` what
  was turned down with its label.
- **As before.** `$V api GET /wong/library` and `$V api GET "/wong/note?path=one-binary"` still answer.

## Gotchas

- More than 20 new notes of one computer within a minute are its first upload: they have no day, and go last under `before`.
- A shelf is of the repositories whose tasks get its notes, not of a whole project: those `remotes.yaml` ties to it, and one it
  ties to none when the shelf is named after its project, whose tasks get them only on their files and as they search.
- `used` counts tasks, once each and those that go on now with them; how many times sessions read a note is only in `reads`.
- Pushing a note on the subject of another is refused, with an `error` in its result, and the rest go in.
- What each origin says is in `internal/api/brainpage_test.go`; how fast it answers, with a thousand notes, in `brainspeed_test.go`, with
  `KAMAR_SPEED=1`.
