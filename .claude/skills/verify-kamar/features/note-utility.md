# The utility of a note

When a task ends, its agent says of each note of the brain it was given whether it helped, went unused or confused it,
and why; its reviewer names the note a finding repeats. kamar's server keeps those marks with the tasks that gave each
note and the sessions that read it, the older the less, as each note's utility. The app shows it on each note and
marks the notes that confuse, `read_note` gives it, the search moves notes by it, Trust lists the notes that serve best,
those that confuse and those given often that nobody uses, and `kamar check` has a note that confused a task to review.

## Sub-features

- The learn run: the notes the task was given, by path, and the answer's `notes_used`, kept in the report as `Served`.
- The reviewer: a finding's `note`, the note it repeats.
- The brain in the app: a note's panel says its utility and, when it confuses, what the task said; the list marks it
  "Confuses".
- The MCP tools: `read_note`'s `utility`; `get_metrics` with `brain`, each shelf's `serving`, `confusing` and `ignored`.
- Trust › Notes: "The notes that serve best", "Notes that confused a task", "Given to 3 tasks or more and nobody uses
  them".
- `kamar check`: the note that confused a task, `review confused`.
- Settings › Computers, under the notes: half-life, ignored after, whether the search favours the notes that serve and
  by how much.

## How to get to it (user POV)

Turn on learning in Settings; let tasks that are given notes run; open a note in the brain, or Trust › Notes; run
`kamar check`.

## Driving it with verify-kamar

Preconditions: a fresh `$V launch` and `$V doctor` all `ok`; learning on, as in learned-notes.md.

- Two notes on the demo's shelf, as history: `$V api POST /memory/note '{"shelf":"demo","content":"---\nname:
  greet-where\ndescription: greet.sh prints the greeting the demo shows\nkind: pitfall\n---\n\nChange the greeting in
  greet.sh.\n"}'` and the same for `test-in-scripts` ("test.sh lives in scripts/", kind decision).
- Queue a task given both: `$V mcp add-task add_task '{"repo":"verify-kamar-seed/demo","task":"Change the greeting of
  greet.sh and its test [notes-used] [repeat-note]","start":true}'`, then `$V api GET /tasks/<id>` until `done`. The
  double says the first note listed helped, the second confused it, and its first review names the first note in a
  minor finding; `$RUN/agent/prompt-<n>` of the learn run lists both notes with their paths.
- The marks in the report: `$V api GET /tasks/<id>` has `Served` with both verdicts and the review's finding with
  `note`.
- `read_note`: `$V mcp read-helped read_note '{"note":"greet-where"}'` gives `utility` with `helped` and `repeated`
  near 1 and a score above 0; `$V mcp read-confused read_note '{"note":"test-in-scripts"}'` gives `confused` 1, the
  why and a score below 0.
- The app: `$V browse utility goto=/memory 'click=text=test-in-scripts' 'wait=.cb-peek' 'expect=.cb-peek::Utility'
  'expect=.cb-peek::The latest task it confused said' shot=confusing 'click=text=greet-where' 'expect=.cb-peek::helped'
  shot=helpful`; the list marks test-in-scripts "Confuses".
- Trust: `$V browse trust goto=/ 'click=text=Trust' 'click=text=Notes' 'expect=text=The notes that serve best'
  'expect=text=Notes that confused a task' shot=trust-notes`; `$V mcp metrics get_metrics '{"weeks":1,"brain":true}'`.
- `kamar check`: the server's check runs every 30 minutes; `$V cli check -- kamar check` lists what this computer's
  brain had from kamar at a session's end, so read the server's side with `$V api GET /brain/utility`, which names
  test-in-scripts under `confused`.

## Gotchas

- The double judges the notes by their order in the learn prompt, not by what they say: it proves kamar's path from the
  verdicts to the utility, not a real agent's judgement.
- A note reaches the task only when the block the task starts with names it: both notes are on the demo's shelf, which
  the demo's repository is tied to; with no notes, the learn prompt lists none and the double says nothing of them.
- The utility weighs each mark less with time; right after the task, each counts about 1.
