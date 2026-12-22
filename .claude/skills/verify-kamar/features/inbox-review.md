# The review of the inbox

`/review`, opened by Review at the top of the inbox, goes over what waits for the user one decision at a time. An agent
with no tools, run the way the notes of a release are, reads the inbox's waits and its newest unread notices, up to
`inbox_review.notices` (20 unless set) (`POST /api/inbox/review`) and answers in the shape `factory.InboxReview`: a
decision for each thing, in the order of what holds things up the most, each with a summary, why it needs the user, what
was decided without asking, facts, a question and 2 to 4 options with their effect and one recommended; the alike ones
in a batch, with «One by one»; and a few lines on what does not need the user. kamar keeps it by what the inbox held,
and makes it anew on Redo or when that changes. On the left, the queue (done, current, pending) and «Don't need you, so
you know»; in the middle, one decision; 1 to 4 pick, J and K move, Esc leaves. Picking does what the rest of the app
does, after the five seconds of the undo toast: merge at the head the user saw, answer the task, approve or reject a
proposal that has a task; «Leave it for later» does nothing. «Ask for changes» on someone else's pull request drafts a review comment
(`POST /api/pulls/<pull>/changes`) that waits with the drafts of the pull request's decisions: on its page, in the inbox
and in the review, published on GitHub only with Publish. Each decision of a pull request that waits (the inbox's
`decisions:` rows) is a decision of the review with its own options, answered with
`POST /api/pulls/<pull>/decisions/<id>`. On a phone, one card at a time under a bar of steps, and what does not need the
user at the bottom.

## Sub-features

- `review-prepare` the agent's review, kept by the inbox's state, with Redo and the line «Prepared by an agent …».
- `review-decide` picking with the mouse or 1 to 4, J and K, Esc; merge, answer, later.
- `review-proposal` approving or rejecting a proposal that has a task.
- `review-batch` the small pull requests of one author in a batch, and «One by one».
- `review-draft` «Ask for changes» on someone else's pull request: a draft, nothing sent until Publish.
- `review-end` the summary once every decision is taken.
- `review-phone` the card, the steps and what does not need the user at the bottom.

## How to get to it (user POV)

- The inbox's Review button, in Waiting for you.
- `/review` straight, which the chat can open too.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. The seed's waits: the task `asks` (with its decision), `needs_human`, #8 (a
  teammate's), #7 (a draft of a task), #17 (a task's), #21 to #23 (`small`, of `contributor`), which the agent double
  puts in a batch, the task «Look into the error «TypeError…»» that a guard leaves for the user to start, and the decision of #8
  «The greeting is written in uppercase.», whose comment waits. With the batch as one, 8 decisions; the double says nothing of the last two,
  and the app adds them.
- The agent double answers the review's prompt (it says «Prepare a review of the inbox») with decisions in Spanish
  from the ids in the prompt; read what it got in `$RUN/agent/prompt-*`.
- For the mockups, `VK_SIZE=1440x900` or `VK_SIZE=390x844`, `VK_LOCALE=es-ES`.

- **Open and wait for the agent.** `$V browse review goto=/ "click=main >> a[href=\"/review\"]" url=/review "expect=h1::Review the inbox" "wait=aside button:has-text(\"Arreglos pequeños de contributor\")" "expect=main::Prepared by an agent" sleep=400 shot=queue`.
  `$V api POST /inbox/review '{"items":[],"notices":[]}'` answers at once; the page's own request is in
  `$RUN/server.log`.
- **Pick a decision of the queue.** Continue with `"click=aside button:has-text(\"Arreglos pequeños de contributor\")" "expect=article h2::Arreglos pequeños de contributor" "expect=article [role=group]::Mergear los 3" sleep=400 shot=batch`:
  the queue's row opens its card, with an option per button in a `[role=group]` named after the question.
- **To the end, all for later.** With `L='click=article [role=group] button >> nth=-1'`, the last option of the card, once for
  each of the 8 decisions of the seed (`main` says «N of 8»):
  `$V browse review-end goto=/review "wait=article h2" "$L" "$L" "$L" "$L" "$L" "$L" "$L" "$L" "expect=article h2::Review done" sleep=400 shot=done "click=article >> text=Back to the inbox" url=/`.
  Nothing reaches the API. The end says what came of each, with each draft left and its Publish; a click on the queue
  opens a decision again.
- **Answer.** The question goes first: `$V browse review-answer goto=/review "expect=article h2::Say goodbye in Spanish too" press=1 sleep=6000 shot=answered`
  picks the task's own option, and after the undo toast `$V cli after -- kamar task $A` says `queued`, or already `failed`
  with a worker running. `press=j` moves, `press=4` picks the fourth option, and `press=1` on the batch merges it.
- **A proposal with a task.** The seed has none: put two in the server's store, while it runs (there is no sqlite3):

  ```sh
  python3 -I - "$RUN/server/data/kamar.db" "$RUN/src/demo" <<'PY'
  import datetime as dt, json, sqlite3, sys
  db = sqlite3.connect(sys.argv[1], timeout=20)
  now = dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
  for id, task in (("task0001", "Greet in Italian"), ("task0002", "Greet in Basque")):
      item = {"kind": "task", "repo": "verify-kamar-seed/demo", "source": sys.argv[2], "task": task}
      db.execute("INSERT INTO proposals (id, why, items, state, created_at) VALUES (?, ?, ?, 'pending', ?)",
                 (id, "The team asked for it: " + task, json.dumps([item]), now))
  db.commit()
  PY
  ```

  `$V browse review-proposal goto=/review "click=aside button:has-text(\"Greet in Italian\")" "expect=article h2::Greet in Italian" sleep=400 shot=proposal press=1 sleep=6000 "click=aside button:has-text(\"Greet in Basque\")" "expect=article h2::Greet in Basque" press=2 sleep=6000 shot=decided`
  approves the first and rejects the second: `$V api GET '/proposals?all=1'` has them `approved`, with the `task_id` of a task that
  `$V cli tasks -- kamar tasks` lists in the backlog, and `rejected`. The double's words on the card are of a note, whatever it holds.
- **A draft, not published.** `$V browse review-draft goto=/review "click=aside button:has-text(\"Greet in uppercase\")" "click=article [role=group] >> role=button[name=/Pedir cambios/]" "wait=article textarea" sleep=400 shot=draft "click=article >> role=button[name=\"Keep the draft\"]" sleep=6000`;
  `$V api GET /pulls/verify-kamar-seed/demo/8/decisions` has it as a question with a draft that waits, no `act` call
  went out, and `/pulls/verify-kamar-seed/demo/8` shows it to edit, Publish or Drop.
- **On a phone.** `VK_SIZE=390x844 $V browse review-phone goto=/review "wait=article h2" sleep=400 shot=card "click=details summary:has-text(\"need you\")" sleep=400 shot=aside`.
  What does not need the user comes from the unread notices: with all of them read, there is no such fold.

## Gotchas

- Merging needs GitHub, which has none of the seeded pull requests, with `launch --github` or without: the merge reaches `/act` and GitHub's refusal comes back
  in a toast, which takes the decision back. With `launch --github`, one that kamar opened there does merge
  ([github.md](./github.md)). To see the review go on past the merge of a seeded one, answer `/act` in the browser with
  a script of your own on the run's Chromium (see the note on a Playwright of one's own), and say so in log.md.
- What the user decided is kept on the device by the review's key (`kamar:review:<key>` in localStorage): a new browse
  starts from none. Drafts wait on the server: `$V api GET /pulls/verify-kamar-seed/demo/8/decisions`.
- The double puts the questions first: wait for a title of the queue with `:has-text`, never for the first one.
- The app's own words follow the browser's language, but the double's titles and options are always in Spanish.
- A proposal that only has notes for the brain, as the seeded one, and the next release do not wait in the inbox, so
  the review has no decision on them.
- The review is of what the inbox held when the page opened: «N new since» says what came after, Redo takes it in.
