# The decisions of a pull request

A pull request's brief lists the choices it made that nobody asked for, each with the alternative it did not take and
whether it is about the product, the design or only technical. Those of product and design come as questions, on the
pull request's page and in the inbox, grouped by pull request: leave it, change it to the alternative, or talk it
over. The recommended answer is "Change it" when the decision goes against a decision note of the user's brain, which
the question cites, and "Leave it" otherwise. What the user decides becomes a note of kind decision of the project, with
the pull request as its source, which the reviewer of the notes settles without asking them; changing a decision of someone else's pull request drafts a review
comment that goes to GitHub only when the user publishes it, and on a pull request of a kamar task it has the task go
on with a round that changes it. Each task's reviewer is then told the decision notes its change touches.

`pull_decisions.mode` says who answers. `recommended`, the default, has kamar answer each decision alone with its
recommended option as soon as a brief brings it, and on start for the open pull requests already briefed, the seeded
ones too: the inbox shows no decisions, save the draft of a comment on someone else's pull request, which still waits
for the user's OK; the pull request's page shows each answer as kamar's, with a button for the other option. `ask`
is the questions described here, and `off` leaves them as text in the brief. To try the questions, choose "Ask me"
in Settings, then delete kamar's answers from the run's database (`DELETE FROM pull_answers WHERE by_kamar = 1`):
switching alone leaves the seeded ones answered.

## Sub-features

- The pull request's page: "Decisions to settle", one question per product or design decision, under "Why"; the
  technical ones stay in "Decided without asking" as text.
- The inbox: a row per pull request with decisions that wait ("N decisions to settle", "a comment waits for your OK"),
  and its quick view with the same questions.
- The answer: the proposal of the note (`GET /proposals/<id>`, with what came of it once settled), the draft with "Publish on GitHub" and "Drop it", or the
  task that goes on.
- The setting: Settings, Working alone (`/settings/factory`), "Decisions of pull requests" (recommended, ask, off)
  and "Which decisions" (`pull_decisions` in kamar.yaml).
- The reviewer: a new task's review prompt lists the decision notes its change touches, and `get_task`'s review names
  them in `decisions`.

## How to get to it (user POV)

Open the inbox, pick the row of #8's decisions, or open `/pulls/verify-kamar-seed/demo/8`; answer a question; read
the draft, edit it if needed and publish it; find the note in the brain's history; queue a task that touches the file
the note applies to and read its review.

## Driving it with verify-kamar

Preconditions: a fresh `$V launch` and `$V doctor` all `ok`. The seed gives #8, by `teammate`, a brief with a product
decision against the brain's `greetings-stay-lowercase` (`$V seed` says its path in `decision`), a design one and a
technical one. With the default mode kamar answers them on start, so the questions need "Ask me" first and its answers
deleted, as told above; the first two bullets do both.

- As kamar's: `$V browse decided-alone 'goto=/pulls/verify-kamar-seed/demo/8?part=decisiones'
  'expect=#fd-decisiones::kamar decided it with the recommended option' sleep=400 shot=by-kamar`, before anything else:
  each answer says kamar gave it, with a button for the other option.
- Ask me: `$V browse ask-me goto=/settings/factory 'click=#opt-pull_decisions-mode button' 'click=role=menuitemradio[name=/^Ask me/]'
  'expect=#opt-pull_decisions-mode::Ask me' sleep=400 shot=ask`, then the `DELETE` above on the run's database.
- The questions: `$V browse pull-decisions goto=/pulls/verify-kamar-seed/demo/8 'expect=#fd-decisiones::Decisions to settle'
  'expect=#fd-decisiones::It goes against your decision «greetings-stay-lowercase»' sleep=400 shot=before`; the block is
  open while a decision waits. Each question is a `[role=group]` named after its decision: the first one recommends
  "Change it to lowercase, as now", the second "Leave it as it is".
- Change it: `… 'click=[role=group][aria-label="The greeting is written in uppercase."] button:has-text("Change it to lowercase, as now")'
  sleep=6000 'expect=#fd-decisiones::Review comment, waiting for your OK' sleep=400 shot=draft`;
  `$V api GET /pulls/verify-kamar-seed/demo/8/decisions` says the answer's `draft` and
  `proposal`, with no `posted`; `$V api GET /proposals` is `[]`, and `$V api GET /proposals/<proposal>` has a rewrite of
  `greetings-stay-lowercase` with `https://github.com/verify-kamar-seed/demo/pull/8` added to its sources, `pending` until
  the reviewer settles it, a couple of minutes after the launch at most: then its item is `kept`, with its `outcome`, and
  `$V api GET /wong/changes` has the change by `reviewer`, to undo with `POST /wong/changes/<seq>/undo`.
- The inbox: `$V browse decisions-inbox goto=/
  'expect=[data-ib^="decisions:verify-kamar-seed/demo#8:"]::a comment waits for your OK'
  'click=[data-ib^="decisions:verify-kamar-seed/demo#8:"]'
  'expect=aside[aria-label="Quick view"]::Review comment, waiting for your OK' sleep=400 shot=inbox` shows the draft in the
  quick view.
- Publishing stops at GitHub: "Publish on GitHub" answers `github: connect GitHub in kamar's settings` (the isolated
  kamar has no token), and the answer keeps no `posted`: nothing left the computer.
- The reviewer of a task: `$V api POST /proposals/<id>/decide '{"keep":[1]}'` keeps the note at once, by hand. A review
  gets only the decisions on a file the change touches, and the double's change is a line in `double.txt`, so it takes one on that file:
  `$V api POST /memory/note '{"shelf":"demo","content":"---\nname: double-lines-are-short\ndescription: Each line of double.txt is short\nkind: decision\nscope: project:demo\nsources:\n  - file:demo/double.txt\napplies_to: [double.txt]\n---\n\nDecided when double.txt was first written.\n"}'`,
  then `$V mcp add-task add_task '{"repo":"verify-kamar-seed/demo","task":"Change greet.sh to greet twice","start":true}'`.
  Once done, the reviewer's prompt in `$RUN/agent/prompt-*` (it starts "You are reviewing") lists it under "The user made these decisions for the
  project", without `greetings-stay-lowercase`, and `$V api GET /tasks/<id>` has `"decisions":["double-lines-are-short"]` in the review.

## Gotchas

- The double writes briefs with no decisions: those to answer are the seed's; a new one only comes from Claude.
- Answering waits 5 s behind a toast with Undo before it is sent: give the next step the time.
- When the question cites a note, the proposal rewrites that note: changing #8's first decision, to lowercase, adds #8
  to the sources of `greetings-stay-lowercase`, and leaving it rewrites that note with the new criterion, keeping its sources, tags and files, and renames it
  after the decision's topic (`the-greeting-is-written-in-uppercase`) once approved. A question
  with no note cited proposes a new note named after what the decision is about, such as
  `the-greeting-ends-with-three-exclamation-marks`.
- A seeded task has no worktree: "Change it" on #7, a task's pull request, queues the task, which then fails with
  `the task's worktree is gone`.
