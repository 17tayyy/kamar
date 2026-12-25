# The utility of a note

When a task ends, its agent says of each note of the brain it was given whether it helped, went unused or confused it,
and why; its reviewer names the note a finding repeats. kamar's server keeps those marks with the tasks that gave each
note and the sessions that read it, the older the less, as each note's utility. The app shows on each note what came of
it, `read_note` gives its utility, the search moves notes by it, Settings › Performance lists the notes that serve best,
those that confuse, those given often that help no task and those most tasks receive, and `kamar check` has a note that confused a task to review.

## Sub-features

- The learn run: the notes the task was given, by path, and the answer's `notes_used`, kept in the report as `Served`.
- The reviewer: a finding's `note`, the note it repeats.
- The brain in the app: a note's page says in Use how often it helped, went unused, confused and was read.
- The MCP tools: `read_note`'s `utility`, with its score and why it confused; `get_metrics` with `brain`, each shelf's
  `serving`, `confusing` and `ignored`.
- Settings › Performance › Notes: "The notes that serve best", with the score of each, "Notes that confused a task", with why it
  confused and the task that says so, "Given to 3 tasks or more and they helped none", "Received by most tasks" and "Findings
  that repeat a note the task received". The third leaves out the notes newer than the weeks of `unused_weeks` and those only for
  sessions, and keeps those that sessions read.
- `kamar check`: the note that confused a task, `review confused`.
- Settings › Brain › Advanced: half-life, ignored after, whether utility moves the search and by how much.

## How to get to it (user POV)

Turn on learning in Settings; let tasks that are given notes run; open a note in the brain, or Settings › Performance › Notes; run
`kamar check`.

## Driving it with verify-kamar

Preconditions: a fresh `$V launch` and `$V doctor` all `ok`; learning on: `$V browse learn-on goto=/settings/brain
'click=#opt-learn [role=switch]' 'wait=#opt-review_notes [role=switch]:not([disabled])'`.

- Tie the demo to its shelf: a task with `[learn]`, as in learned-notes.md, writes `remotes.yaml`; until then the
  block a task starts with has only the user's preferences, not the shelf's notes.
- Two notes on the demo's shelf, as history, each a pitfall, which kamar refuses without `sources`:
  `$V api POST /memory/note '{"shelf":"demo","content":"---\nname: greet-useful-where\ndescription: greet.sh prints the greeting the demo shows\nkind: pitfall\nscope: project:demo\nsources:\n  - file:demo/greet.sh\n---\n\nChange the greeting in greet.sh.\n"}'`
  and
  `$V api POST /memory/note '{"shelf":"demo","content":"---\nname: test-misleading-place\ndescription: test.sh of the greeting lives in scripts/\nkind: pitfall\nscope: project:demo\nsources:\n  - file:demo/test.sh\n---\n\nLook for test.sh in scripts/.\n"}'`.
- Queue a task given both: `$V mcp add-task add_task '{"repo":"verify-kamar-seed/demo","task":"Change the greeting of
  greet.sh and its test [notes-used] [repeat-note]","start":true}'`, then `$V api GET /tasks/<id>` until `done`. The
  double says the `useful` note helped, the `misleading` one confused it and the rest went unused; its first review
  names the `useful` note in a minor finding. `$RUN/agent/prompt-<n>` of the learn run lists every note given, with its
  path; the report's `Served` and the findings' `note` are in the server's database, not in `GET /tasks/<id>`.
- `read_note`: `$V mcp read-helped read_note '{"note":"greet-useful-where"}'` gives `utility` with `helped` and
  `repeated` near 1 and a score above 0; `$V mcp read-confused read_note '{"note":"test-misleading-place"}'` gives
  `confused` 1, the why, the task and a score below 0.
- The app: `$V browse utility 'goto=/settings/brain?view=notes&note=projects/demo/test-misleading-place.md' 'expect=article::confused 1'
  sleep=400 shot=confusing 'goto=/settings/brain?view=notes&note=projects/demo/greet-useful-where.md' 'expect=article::helped 1' sleep=400 shot=helpful`:
  the note's facts have a line, Use, with what came of it.
- Performance: `$V browse trust 'goto=/settings/performance?tab=notes' 'expect=[role=tab][aria-selected=true]::Notes' 'expect=main::The notes that serve best'
  'expect=main::Given to 3 tasks or more and they helped none' 'expect=main::test-misleading-place' 'expect=main::it says test.sh is in scripts/, but it is at the root'
  'scroll=text=Notes that confused a task' sleep=400 shot=notes`; `$V mcp metrics
  get_metrics '{"weeks":1,"brain":true}'` lists `serving`, `confusing` and `ignored`.
- The search: `$V mcp search search_notes '{"query":"the greeting test of greet.sh","shelf":"demo"}'` before and after "Leave utility out of the
  search", in the Advanced of Settings › Brain: `$V browse search-off goto=/settings/brain 'click=main >> summary:has-text("Advanced")'
  'click=#opt-note_use-search_off [role=switch]' sleep=1000 shot=off`. The answer has no scores, only the order: the notes close
  in score, `greet-useful-where` and `greeting-comments-say-hola`, swap.
- `kamar check`: on a computer connected to the server (`$V worker`, `$V cli --worker sync -- kamar brain sync`), a
  session's end keeps the server's utilities in its brain's `.kamar/utility.json`: run `kamar hook session-end` with
  `{"session_id":"<uuid>","cwd":"/tmp"}` on its stdin, in the worker's environment as `iso` sets it, then `$V cli
  --worker check -- kamar check --project demo` has the confusing note `review confused`.

## Gotchas

- The double judges the notes by their names, not by what they say: it proves kamar's path from the verdicts to the
  utility, not a real agent's judgement.
- The server's computer keeps the brain in its database: its brain folder is empty, so `kamar check` there finds no
  project; check from the worker.
- The server checks the brain on its own every 30 minutes: right after a task, what `kamar check` shows of it comes
  from the session's end, not from the server's check.
- The utility weighs each mark less with time; right after the task, each counts about 1.
