# The board

The first page of the app, at `/`: Ideas, Issues, Running, Waits for you and Finished, side by side, as a list, or one
per screen on a phone. It comes whole from `GET /api/board`, opens with what the device kept and changes on press.

## Sub-features

- `board-cards`: what each card says: project, reference, clock, what its agent does, phases, round, lines, computer, and
  the image, the risk and the rounds of a pull request.
- `board-list`: the same in rows, with «List» at the top; the project of the bar filters both.
- `board-start`: an issue dragged to Running, or «Start it» in its menu, starts; one behind another stays and says why.
- `board-answer`: an option on the card answers, with 5 s to undo it; a question with no options has a field.
- `board-again`: one that did not work out goes on from its menu, and leaves Finished.
- `board-menu`: right click, or a long press on a phone, with only what can be done with that card.
- `board-phone`: opens on Finished, with what waits on top; a swipe or a tab goes to another column.
- `board-any`: one for any computer, when none can take it, says that they update, or that no available one takes its repository when
  one is on and does not, or that all are paused or off, or that all are off; the same before it starts, in how it starts, as in the
  queue. One for a computer of its own says how that one is.
- `board-by-hand`: a task that failed, with a pull request opened by hand from its branch, is what went in the day that merges, as in
  [the history](./history.md), and leaves the board the next.
- `board-yesterday`: under Finished, «N finished yesterday» opens that day of [the history](./history.md).
- `board-inbox`: the addresses of the inbox of before, `/inbox` and `/?view=…`, lead here, or to what they opened.

## How to get to it (user POV)

- It is where kamar opens, and «Board» in the bar. `docs/app/maqueta.html` is its mockup.
- Pressing a card opens its [work](./work.md) beside the board.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok` and `$V worker` running. Each journey is a new browser: it starts with
  `ON="goto=/ wait=[data-board]"`.
- `A`, `H` and `B` are the ids of the seeded `asks`, `needs_human` and `backlog` (`$V seed`).
- The handles: `[data-board=columns|list|phone]`, `[data-board-column=ideas|issues|working|waiting|ended]`,
  `[data-card=<task id>]` (its reference while it has no task), `[data-option=<n>]`, `[data-does=<action>]` in the menu,
  `[data-tab=<column>]` on a phone.

- **The whole walk.** One journey: it starts an issue by dragging it, answers a question, undoes it, answers it again and
  resumes one that did not work out.

  ```sh
  $V browse board $ON sleep=400 shot=before \
    "drag=[data-card=\"$B\"]::[data-board-column=working]" "gone=[data-board-column=issues] [data-card=\"$B\"]" shot=started \
    "click=[data-card=\"$A\"] [data-option=\"2\"]" "gone=[data-board-column=waiting] [data-card=\"$A\"]" shot=answered \
    'click=button:has-text("Undo")' "wait=[data-board-column=waiting] [data-card=\"$A\"]" shot=undone \
    "click=[data-card=\"$A\"] [data-option=\"1\"]" "gone=[data-board-column=waiting] [data-card=\"$A\"]" sleep=6000 \
    "rclick=[data-card=\"$H\"]" shot=menu "click=[data-does=again]" sleep=1500 shot=after
  ```

  Then `$V api GET /tasks/$A` and `$H` show the answer reached kamar, and `$B` that it started. The seeded `asks` and
  `needs_human` then fail with `the task's worktree is gone` and come to Finished as «Did not work out», with no «Try
  again» in their menu: `"rclick=[data-card=\"$H\"]" "wait=[data-does=open]" "gone=[data-does=again]"`.
- **One that goes on for real.** `$V mcp gate-fails edit_repo '{"repo":"demo","gates":["test=false"]}'` and a task added with
  `"start":true` leave one in Finished whose checks still fail, `F`, with its worktree. Put the gate back with
  `"gates":["test=sh test.sh"]`, then `"rclick=[data-card=\"$F\"]" "click=[data-does=again]"
  "expect=[data-board-column=ended] [data-card=\"$F\"]::Done::15"`.
- **What comes in.** With the board open, a task added with `[ask]` in its text puts its question first in Waits for you,
  over the decision and the pull request #8 of the seed, which stay one card each; its field answers it in words.
- **One left to go in.** With a pull request of [the page of them](./pulls.md) whose check is `pending`, `N` its card,
  `pull:<key>` or its task: `"rclick=[data-card*=\"$N\"]" "click=[data-does=merge]"`. It goes under «kamar goes on with
  them», at the end of Waits for you, says `Goes in on its own once its checks end` and is no longer counted there nor in the
  bar. Its menu has `[data-does=hold]`, which puts it back.
- **The menu.** `"rclick=[data-card=\"$B\"]" "wait=[data-does=start]" "gone=[data-does=stop]" press=Escape`.
- **A press anywhere.** `"click=[data-card=\"$H\"]" "wait=[data-work=\"$H\"]"` presses the middle of the card, over what it says
  under its title; only its buttons, options and field are apart.
- **The inbox of before.** `"goto=/?view=notices" "wait=[data-board]" "url=/"` is what an old notification opens, and
  `"goto=/inbox?open=ask:$A" "wait=[data-work=\"$A\"]"` one of a question.
- **The issues of a report.** With `--linear` and `--github`, `$V mcp report add_task '{"repo":"demo","task":"Say what it lacks
  [issues]","report":true,"start":true}'` proposes five in Linear, `P` in `$V api GET /proposals`. At `/?work=wait:proposal:$P`,
  `[data-issue] input` leaves one out, `[data-deed=create]` creates the rest, four seconds each, and `[data-stands]` and
  `[data-issue=created|failed|unsure|left]` say what came of each: the first time, Linear refuses the second and loses the
  answer of the third, which kamar then finds there by its title: `unsure` is only for one it cannot ask Linear for, or one of
  GitHub. Close the page after the first: `$RUN/linear/created.jsonl` still gets the others, each once, and
  `[data-deed=retry]` creates only the one refused. A repository with no team in kamar.yaml has them on GitHub, which
  `$V github refuse issues` has say no; with `public: true`, `[data-public]` says who will read them.
- **A work with no pull request.** After `$V github refuse pulls`, or `refuse pushes`, a task with `"pr":true` ends in Finished as
  «Did not work out», with its reason and `[data-does=publish]`; `$V github refuse` alone lets it through, and
  `[data-does=leave]` in its menu takes it off. Try it with `"machine":"verify-worker"` too, on and off.
- **kamar's alerts.** `$V cli pause -- kamar pause` puts the queue in `button[data-alerts]`, under More on a phone. The others are
  rows of `flags` in `$RUN/server/data/kamar.db`, `alert:<key>` with the JSON of `store.Alert`. In each `[data-notice]`,
  `[data-does=settle]` is its button and `[data-goes]` its place.
- **The list.** `'click=role=button[name="List"]' "wait=[data-board=list]" sleep=200 shot=list "click=[data-project=<name>]"`.
- **For any computer.** With `$V worker`, pause it (`$V api POST /machines/pause '{"machine":"verify-worker"}'`), add a task with
  `"machine":"any"` (`$V api POST /tasks`), which goes to the backlog, and start it (`$V api POST /tasks/<id>/start '{}'`): its card
  says «All the computers are paused or off», whole, in two lines if it needs them. Leave the computer without the repository
  (`$V api POST /machines/repos '{"name":"verify-worker","repos":[]}'`) and resume it: «No available computer takes this
  repository». Stop the worker by its `WORKER_PID` and only then give it every one back (`"repos":null`), or it takes the task: a
  minute later, «All the computers are off».
- **The phone.** With `VK_SIZE=390x844 VK_TOUCH=1`: `"wait=[data-tab=ended][aria-selected=true]" shot=ended
  "swipe=[data-board=phone]::right" "wait=[data-tab=waiting][aria-selected=true]" "click=[data-tab=issues]"
  "wait=[data-tab=issues][aria-selected=true]" sleep=600 "longpress=[data-board-column=issues] [data-card]" "wait=[data-does=move]"
  shot=menu`. The column takes a moment to slide in, and what is held before then is not the card; a plain `[data-does]` is also a
  button of the cards that did not work out.
- **How fast it is.** 6 that run, 6 that wait and 30 that ended, opened with what the device kept:

  ```sh
  python3 -I - > $RUN/many.json <<'PY'
  import json, datetime
  now = datetime.datetime.now(datetime.timezone.utc)
  ago = lambda m: (now - datetime.timedelta(minutes=m)).isoformat()
  of = lambda n, i: {"task": f"{n}{i}", "title": f"Greet in the language number {i}", "repo": "acme/shop", "project": "shop", "issue": f"SHO-{i}", "machine": "server"}
  run = [{**of("r", i), "state": "running", "phase": "work", "round": 1, "since": ago(i * 7), "additions": 40 * i, "deletions": i, "doing": {"kind": "tool", "tool": "Edit", "detail": "greet.sh"}} for i in range(6)]
  ask = [{**of("w", i), "key": f"w{i}", "kind": "question", "since": ago(i * 9), "question": "Which word?", "recommended": 1, "options": [{"option": 1, "label": "adiós"}, {"option": 2, "label": "hasta luego"}]} for i in range(6)]
  end = [{**of("e", i), "kind": "production", "state": "done", "ended": ago(i), "worked": 1200} for i in range(30)]
  ok = {"state": "ok"}
  print(json.dumps({"ideas": [], "issues": [], "working": run, "waiting": ask, "ended": end, "ended_yesterday": 9, "github": ok, "linear": ok}))
  PY
  VK_SIZE=1440x900 $V browse board-fast answer=/board::$RUN/many.json $ON sleep=1500 \
    "within=[data-slot=yesterday]::400" "within=[data-slot=yesterday]::200" "within=[data-slot=yesterday]::200" \
    "glide=[data-scrolls=ended]::50" shot=many
  ```

  «N finished yesterday» comes after the last card, so once it is there the board is whole. The first of the three also
  compiles the app, which a browser does once for each version of kamar: it took up to 251 ms. The others
  took from 100 to 175 ms, and over 200 while other builds and tests kept every core busy: look at `uptime` first.
- **Beside the mockup.** `VK_SIZE=1440x900` and `390x844`, `VK_SCHEME=light` and `dark`, with `VK_LOCALE=es-ES`. For the
  empty one, `answer=/board::<file>` with `{"ideas": [], "issues": [], "working": [], "waiting": [], "ended": [],
  "ended_yesterday": 0, "github": {"state": "ok"}, "linear": {"state": "ok"}}`; for a title of two lines, a longer `title` in the file above.

## Gotchas

- `answer` is for looks and speed alone: what is pressed over it goes to the isolated kamar, which knows none of it.
- Run the journeys in `VK_SCHEME=dark` one at a time: with another at once in the same browser, its pages come out light.
- An answer is sent 5 s after the press: read the task in the API after `sleep=6000`.
- The agent double ends in less than a second. For a card that stays in Running, write `400` in `$RUN/plan-frees-in` and
  add a task with `[plan-limit]` in its text.
- A finished task of another day is not on the board, unless it did not work out.
