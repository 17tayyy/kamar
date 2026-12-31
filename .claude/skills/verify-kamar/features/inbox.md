# The inbox

The first page of the app, at `/`: all that waits for the user, the latest first, with what is open at its side, and under
it what they settled today. It comes with the board, from `GET /api/board`, opens with what the device kept and changes on
press.

## Sub-features

- `inbox-list`: a row for each question, key, pull request to merge, proposal, work that asks to start and work that did not
  work out, of any day, with its project, its state, what it needs and since when. The project of the bar filters it.
- `inbox-repo`: a pull request of a project with several repositories says which one it is of, before its number.
- `inbox-first`: on a computer the first one is open from the start, with `/` as its address; `J` and `K` pass to the others.
- `inbox-why`: one that did not work out says why in a line, with no error of a program, and that it went in when what failed
  is what the user asked after its merge. One that only kamar tried again after the merge is not here.
- `inbox-settle`: one that is answered, merged, left or dropped goes out of the list and the next one opens, with 5 s to undo
  it; it comes back with why when kamar could not do it.
- `inbox-resolved`: under what waits, «Settled today» has what a person settled and how, and opens it.
- `inbox-now`: «Right now», in the bar of every page, has what runs and what asks, and leads to where each is.
- `inbox-phone`: the list has the screen, what is pressed comes over it, and the tab has the number.
- `inbox-before`: the addresses of the inbox of before, `/inbox` and `/?view=…`, lead here, or to what they opened, and one of
  the board of before, `/?work=<id>&in=<column>`, to the board.

## How to get to it (user POV)

- It is where kamar opens, and «Inbox» in the bar, with how many wait, or in the tabs of a phone.
- What a notification opens, and a work of the board that asks.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok` and `$V worker` running. Each journey is a new browser.
- `A`, `H`, `F`, `D` and `B` are the ids of the seeded `asks`, `needs_human`, `failed`, `done` and `backlog` (`$V seed`).
- The handles: `[data-inbox]`, `[data-inbox] [data-card=<task id>]`, with `data-kind`; `[data-out]` around one on its way
  out; `[data-resolved] [data-how=merged|answered|changes|again|approved|dropped|left]`; `[data-slot=inbox-empty]`;
  `[data-under-way] [data-live=<id>]`, in the bar.

- **The whole walk.** One journey: it answers a question, undoes it, passes with a key, leaves one that did not work out and
  sees it settled.

  ```sh
  VK_SIZE=1440x900 $V browse inbox goto=/ "wait=[data-work=\"$A\"]" sleep=400 shot=before \
    "click=[data-panel=work] [data-option=\"2\"]" "gone=[data-inbox] [data-card=\"$A\"]" sleep=400 shot=answered \
    'click=button:has-text("Undo")' "wait=[data-inbox] [data-card=\"$A\"]" sleep=400 shot=undone press=j sleep=400 shot=next \
    "click=[data-inbox] [data-card=\"$F\"] a" "wait=[data-work=\"$F\"]" "click=[data-deed=leave]" \
    "gone=[data-inbox] [data-card=\"$F\"]" sleep=6500 "wait=[data-resolved] [data-how=left]" shot=left
  ```

- **Why it did not work out.** `"expect=[data-inbox] [data-card=\"$F\"]::stopped answering"` is the row; open, `"click=[data-inbox]
  [data-card=\"$F\"] a" "wait=[data-why]" "wait=[data-advice]" "wait=[data-does]"` has what happened, what kamar recommends and
  what each button of the foot does, and `[data-whole]` the error, folded. The seed has two kinds only: for others, change
  `error` in `tasks` of the run's `server/data/kamar.db` for a text of `internal/reason/reasons.json` with its error after it,
  such as `the agent did not finish: write /x: no space left on device`. For what came after a merge, give a seeded merged task
  `state` `failed`, `finished_at` after the merge, `Unheard` in its `report` and a row in `task_replies` by `user`; by `kamar`,
  it is out of the inbox and in the history as merged. Do it only in the store of the isolated kamar.
- **From the menu.** `"rclick=[data-inbox] [data-card=\"$H\"]" shot=menu "click=[data-does=again]" sleep=6000`: `$V api GET /tasks/$H`
  shows the answer reached kamar. The seeded one then fails with `the task's worktree is gone`, and is back in the inbox.
- **To GitHub.** `"click=[data-inbox] [data-card=\"$D\"] a" "click=[data-on-github]"` opens the pull request in another tab, and so does
  `"rclick=[data-inbox] [data-card=\"$D\"]" "click=[data-does=github]"`: with `$V launch --github`, `$V github requests` has a
  `GET /verify-kamar-seed/demo/pull/7` for each. The local GitHub is only an API and answers them 401: the request is the
  proof.
- **Several repositories.** The seed's project has one, and its rows do not say it. With `$V api GET /frame` in a file and
  another repository added to `repos` in it, `"answer=/frame::<file>" goto=/ "expect=[data-inbox] [data-card=\"$D\"] [data-repo]::demo"`.
  With one of the same name, such as `acme/demo`, it says `verify-kamar-seed/demo`.
- **One kamar cannot merge.** The seeded pull request is not in the local GitHub: `"click=[data-inbox] [data-card=\"$D\"] a"
  "click=[data-deed=merge]" "wait=[role=alert]" "wait=[data-inbox] [data-card=\"$D\"]"` has it back with why.
- **What comes in.** With the inbox open, a task added with `[ask]` in its text puts its question first, and what is open stays
  open.
- **One left to go in.** With a pull request of [the list of them](./pulls.md) whose check is `pending`, `N` its card:
  `"rclick=[data-inbox] [data-card*=\"$N\"]" "click=[data-does=merge]"`. It leaves the inbox and is in Running on
  [the board](./board.md), with `Goes in on its own once its checks end`. Its menu there has `[data-does=hold]`, which puts it back.
- **The addresses of before.** `"goto=/?view=notices" "wait=[data-inbox]" "url=/"` is what an old notification opens,
  `"goto=/inbox?open=ask:$A" "wait=[data-work=\"$A\"]"` one of a question, and `"goto=/?work=$B&in=issues" "url=/board?work=$B&in=issues"`
  one of the board.
- **Nothing left.** `answer=/board::<file>` with the empty board of [the board](./board.md): «All caught up».
- **The phone.** With `VK_SIZE=390x844 VK_TOUCH=1`: `goto=/ "wait=[data-inbox]" "gone=[data-panel=work]" shot=list
  "click=[data-inbox] [data-card=\"$A\"] a" "wait=[data-work=\"$A\"]" sleep=400 shot=over`.
- **How fast it is.** With the many of [the board](./board.md): `"within=[data-inbox] [data-card=w5]::400"`.

## Gotchas

- An answer is sent 5 s after the press: read the task in the API after `sleep=6000`.
- A row on its way out is still there for a quarter of a second: `gone` waits for it, and a count of `[data-card]` has it.
- `answer` is for looks and speed alone: what is pressed over it goes to the isolated kamar, which knows none of it.
