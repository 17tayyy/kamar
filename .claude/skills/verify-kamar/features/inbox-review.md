# The review of the inbox

`/review`, opened by Review at the top of the inbox (or the round button by the search on a phone), goes over what
waits for the user one decision at a time. An agent with no tools, run the way the notes of a release are, reads the
inbox's waits and its newest unread notices, up to `inbox_review.notices` (20 unless set) (`POST /api/inbox/review`) and answers in the shape `factory.InboxReview`: a decision for
each thing, in the order of what holds things up the most, each with a summary, why it needs the user, what was decided
without asking, facts, a question and 2 to 4 options with their effect and one recommended; the alike ones in a batch,
with «One by one»; and a few lines on what does not need the user. kamar keeps it by what the inbox held, and makes it
anew on Redo or when that changes. On the left, the queue (done, current, pending) and «Don't need you, so you know»;
in the middle, one decision; 1 to 4 pick, J and K move, Esc leaves. Picking does what the rest of the app does, after
the five seconds of the undo toast: merge at the head the user saw, answer the task, approve or reject the proposal,
take the release to prepare it; «Leave it for later» does nothing. «Ask for changes» on someone else's pull request
drafts a review comment (`POST /api/pulls/<pull>/changes`) that waits with the drafts of the pull request's decisions:
on its page, in the inbox and in the review, published on GitHub only with Publish. Each decision of a pull request that
waits (the inbox's `decisions:` rows) is a decision of the review with its own options, answered with
`POST /api/pulls/<pull>/decisions/<id>`. On a phone, one card at a time under a bar of
steps, and what does not need the user at the bottom.

## Sub-features

- `review-prepare` the agent's review, kept by the inbox's state, with Redo and the line «Prepared by an agent …».
- `review-decide` picking with the mouse or 1 to 4, J and K, Esc; merge, answer, later, approve, prepare.
- `review-batch` the small pull requests of one author in a batch, and «One by one».
- `review-draft` «Ask for changes» on someone else's pull request: a draft, nothing sent until Publish.
- `review-end` the summary once every decision is taken.
- `review-phone` the card, the steps and what does not need the user at the bottom.

## How to get to it (user POV)

- The inbox's Review button, beside J K and ↵, in Waiting for you.
- `/review` straight, which the chat can open too.
- On a phone, the round button left of the search on the inbox.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. The seed's waits: the task `asks` (with its decision), `needs_human`, the
  next release of `verify-kamar-seed/demo`, the proposal of a note (`proposal` in `$V seed`), #8 (a teammate's), #7 (a
  draft of a task), #17 (a task's) and #21 to #23 (`small`, of `contributor`), which the agent double puts in a batch.
- The agent double answers the review's prompt (it says «Prepare a review of the inbox») with decisions in Spanish
  from the ids in the prompt; read what it got in `$RUN/agent/prompt-*`.
- For the mockups, `VK_SIZE=1440x900` or `VK_SIZE=390x844`, `VK_LOCALE=es-ES`.

- **Open and wait for the agent.** `$V browse review goto=/ "click=a:has-text('Review')" "url=/review" "expect=.rv-q-title:has-text('Arreglos pequeños de contributor')::Arreglos pequeños de contributor::30" sleep=400 shot=queue`.
  `$V api POST /inbox/review '{"items":[],"notices":[]}'` answers at once; the page's own request is in
  `$RUN/server.log`.
- **Answer, batch, later, end.** On the same journey: `press=1` on the question (the task's own option, after the
  undo toast: `$V cli after -- kamar task $A` says `queued`), `press=j`, `press=4` on a decision leaves it for later
  (nothing reaches the API), and the merge of the batch with `press=1`. With every decision taken, `.rv-finished`
  says what came of it, with each draft left and its Publish; a click on the queue opens a decision again.
- **A draft, not published.** Pick «Ask for changes» on #8, fill `.rv-write textarea`, Keep the draft;
  `$V api GET /pulls/verify-kamar-seed/demo/8/decisions` has it as a question with a draft that waits, no `act` call
  went out, and `/pulls/verify-kamar-seed/demo/8` shows it to edit, Publish or Drop.
- **On a phone.** `VK_SIZE=390x844 VK_LOCALE=es-ES $V browse review-phone goto=/review "expect=.rv-steps" "click=.rv-phone-aside-head" sleep=400 shot=card`.

## Gotchas

- Merging needs GitHub, which has none of the seeded pull requests, with `launch --github` or without: the merge reaches `/act` and GitHub's refusal comes back
  in a toast, which takes the decision back. With `launch --github`, one that kamar opened there does merge
  ([github.md](./github.md)). To see the review go on past the merge of a seeded one, answer `/act` in the browser with
  a script of your own on the run's Chromium (see the note on a Playwright of one's own), and say so in log.md.
- What the user decided is kept on the device by the review's key (`kamar:review:<key>` in localStorage): a new browse
  starts from none. Drafts wait on the server: `$V api GET /pulls/verify-kamar-seed/demo/8/decisions`.
- The double puts the questions first: wait for a title of the queue with `:has-text`, never for the first one.
- The review is of what the inbox held when the page opened: «N new since» says what came after, Redo takes it in.
