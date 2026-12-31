# The board

The page of the work, at `/board`: Running, To review, Issues, Ideas and Finished today, as a list or side by side. What else
waits for the user is in [the inbox](./inbox.md). It comes whole from `GET /api/board`, opens with what the device kept and
changes on press.

## Sub-features

- `board-list`: how it comes: a line for each work under its group, which folds, and stays folded on that device.
- `board-cards`: the same in columns, with «Columns» at the top; each card goes to its place. The project of the bar filters both.
- `board-gist`: what each work is about, under its title in a card and after it in a row, out of its own text; and what is known of
  it: points, parts, what it goes behind, how many wait for it, who opened it, rounds, computer, lines, files and how long it took.
- `board-review`: the pull requests the inbox has are in To review, with how each stands, and open over the board to be merged;
  one that goes in on its own is in Running, and one that did not work out today, in Finished today.
- `board-asks`: a work that asks is the first of Running, with «Asks you», and leads to the inbox.
- `board-start`: an issue dragged to Running, or «Start it» in its menu, starts; one behind another stays and says why.
- `board-again`: one that did not work out today goes on from its menu, and leaves Finished today.
- `board-menu`: right click, or a long press on a phone, with only what can be done with that card.
- `board-phone`: the list, or the columns with a button at the top, each most of the screen, with a swipe to the next.
- `board-any`: one for any computer, when none can take it, says that they update, or that no available one takes its repository when
  one is on and does not, or that all are paused or off, or that all are off; the same before it starts, in how it starts, as in the
  queue. One for a computer of its own says how that one is.
- `board-room`: one whose computer has no room on its disk waits and says so, here, on its page, in the notices of kamar and in
  Settings, Computers; it starts by itself once there is room.
- `board-by-hand`: a task that failed, with a pull request opened by hand from its branch, is what went in the day that merges, as in
  [the history](./history.md), and leaves the board the next.
- `board-yesterday`: under Finished today, «N finished yesterday» opens that day of [the history](./history.md).

## How to get to it (user POV)

- «Board» in the bar, or in the tabs of a phone.
- Pressing a card opens its [work](./work.md) over the right of the board, where nothing moves for it.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok` and `$V worker` running. Each journey is a new browser: it starts with
  `ON="goto=/board wait=[data-board]"`, and `COLS="click=[data-board-view=columns] wait=[data-board=columns] sleep=400"` for one in columns.
- `A`, `H` and `B` are the ids of the seeded `asks`, `needs_human` and `backlog` (`$V seed`).
- The handles: `[data-board=columns|list]`, `[data-board-view=columns|list]`, `[data-board-column=ideas|issues|working|review|ended]`,
  `[data-card=<task id>]` (its reference while it has no task), `[data-asks]` in one that asks, `[data-fold=open|shut]`,
  `[data-does=<action>]` in the menu. In a card, `[data-top]` over the title, `[data-gist]` under it and
  `[data-fact=after|points|parts|part-of|behind|files|by|opened|alone]`; in a row, `[data-beside]` after the title; `[data-ref]` in both.

- **The whole walk.** One journey: it folds a group, passes to the columns, starts an issue by dragging it, resumes one that
  did not work out and goes to the one that asks.

  ```sh
  $V browse board $ON sleep=400 shot=list "click=[data-board-column=ideas] h2 button" "wait=[data-board-column=ideas] [data-fold=shut]" \
    sleep=400 shot=folded $COLS shot=columns \
    "drag=[data-card=\"$B\"]::[data-board-column=working]" "gone=[data-board-column=issues] [data-card=\"$B\"]" shot=started \
    "rclick=[data-card=\"$H\"]" shot=menu "click=[data-does=again]" sleep=1500 shot=after \
    "click=[data-card=\"$A\"] a" "wait=[data-inbox]" "wait=[data-work=\"$A\"]" sleep=400 shot=asks
  ```

  Then `$V api GET /tasks/$H` shows the answer reached kamar, and `$B` that it started. The seeded `needs_human` then fails with
  `the task's worktree is gone` and comes back to Finished today as «Did not work out», with no «Try again» in its menu:
  `"rclick=[data-card=\"$H\"]" "wait=[data-does=open]" "gone=[data-does=again]"`.
- **What a card is about.** With `--linear`, write three issues in `$RUN/linear/issues.json`, two of them with the `parent` of the
  other, a `priority` from 1 to 4, a `creator` who is not `Verify` and a `description` with `**Why**` and `**Done when**`. Then add a
  task with no reference and one behind it:

  ```sh
  cat > $RUN/linear/issues.json <<'JSON'
  [{"identifier": "DEMO-1", "title": "Greet in the language of whoever reads", "priority": 1, "creator": "Ann", "assignee": "Verify", "labels": ["Languages"],
    "description": "**Why**\nHalf of those who read it do not speak English.\n\n**Done when**\n- It greets in three languages."},
   {"identifier": "DEMO-2", "title": "Greet in Spanish", "parent": "DEMO-1", "assignee": "Verify", "creator": "Verify", "description": "The one asked for most."},
   {"identifier": "DEMO-3", "title": "Greet in French", "parent": "DEMO-1", "creator": "Bob", "description": "Three people asked for it in a week."}]
  JSON
  F=$($V api POST /tasks '{"repo":"demo","task":"Greet by name\n\nEverybody is greeted alike.\n\n**Done when**\n- It takes a name."}' | python3 -I -c 'import json,sys; print(json.load(sys.stdin)["id"])')
  $V api POST /tasks "{\"repo\":\"demo\",\"task\":\"Say goodbye too\",\"after\":[\"$F\"],\"machine\":\"any\"}"
  $V browse gist $ON "expect=[data-card=\"$F\"] [data-beside]::Everybody is greeted alike" sleep=400 shot=list $COLS \
    "expect=[data-card=\"$F\"] [data-fact=points]::1 to meet" "expect=[data-card=\"$F\"] [data-fact=behind]::1 waits for it" \
    "expect=[data-card=DEMO-1] [data-fact=parts]::2 parts::60" "expect=[data-card=DEMO-2] [data-fact=part-of]::Greet in the language" shot=columns
  ```

  kamar reads Linear again half a minute later. The ended ones of the seed say what their brief does and what they changed.
- **One that goes on for real.** `$V mcp gate-fails edit_repo '{"repo":"demo","gates":["test=false"]}'` and a task added with
  `"start":true` leave one in Finished today whose checks still fail, `F`, with its worktree. Put the gate back with
  `"gates":["test=sh test.sh"]`, then `"rclick=[data-card=\"$F\"]" "click=[data-does=again]"
  "expect=[data-board-column=ended] [data-card=\"$F\"]::Done::15"`.
- **The menu.** `"rclick=[data-card=\"$B\"]" "wait=[data-does=start]" "gone=[data-does=stop]" press=Escape`.
- **A press anywhere.** `"click=[data-card=\"$H\"]" "wait=[data-work=\"$H\"]"` presses the middle of the card, over what it says
  under its title; only its buttons, options and field are apart.
- **The issues of a report.** With `--linear` and `--github`, `$V mcp report add_task '{"repo":"demo","task":"Say what it lacks
  [issues]","report":true,"start":true}'` proposes five in Linear, `P` in `$V api GET /proposals`. At `/?work=wait:proposal:$P`,
  `[data-issue] input` leaves one out, `[data-deed=create]` creates the rest, four seconds each, and `[data-stands]` and
  `[data-issue=created|failed|unsure|left]` say what came of each: the first time, Linear refuses the second and loses the
  answer of the third, which kamar then finds there by its title: `unsure` is only for one it cannot ask Linear for, or one of
  GitHub. Close the page after the first: `$RUN/linear/created.jsonl` still gets the others, each once, and
  `[data-deed=retry]` creates only the one refused. A repository with no team in kamar.yaml has them on GitHub, which
  `$V github refuse issues` has say no; with `public: true`, `[data-public]` says who will read them.
- **A work with no pull request.** After `$V github refuse pulls`, or `refuse pushes`, a task with `"pr":true` ends in Finished today as
  «Did not work out», with its reason and `[data-does=publish]`; `$V github refuse` alone lets it through, and
  `[data-does=leave]` in its menu takes it off. Try it with `"machine":"verify-worker"` too, on and off.
- **kamar's alerts.** `$V cli pause -- kamar pause` puts the queue in `button[data-alerts]`, under More on a phone. The others are
  rows of `flags` in `$RUN/server/data/kamar.db`, `alert:<key>` with the JSON of `store.Alert`. In each `[data-notice]`,
  `[data-does=settle]` is its button and `[data-goes]` its place.
- **One project.** `"click=[data-project=<name>]"` leaves only its work, in the list and in columns.
- **For any computer.** With `$V worker`, pause it (`$V api POST /machines/pause '{"machine":"verify-worker"}'`), add a task with
  `"machine":"any"` (`$V api POST /tasks`), which goes to the backlog, and start it (`$V api POST /tasks/<id>/start '{}'`): its card
  says «All the computers are paused or off», whole, in two lines if it needs them. Leave the computer without the repository
  (`$V api POST /machines/repos '{"name":"verify-worker","repos":[]}'`) and resume it: «No available computer takes this
  repository». Stop the worker by its `WORKER_PID` and only then give it every one back (`"repos":null`), or it takes the task: a
  minute later, «All the computers are off».
- **A disk with no room, and room again.** With `$V worker`, and a web server of this run's own as the webhook
  ([notices.md](./notices.md)). `$V disk worker 147G 5G`: kamar there cleans Go's cache first, and a minute later `$V mcp room-none
  status '{}'` has `verify-worker` in `computers_without_room`, with what is left. `$V mcp room-add add_task
  '{"repo":"demo","task":"Greet from the worker","machine":"verify-worker","start":true}'` gives `R`, which waits:

  ```sh
  VK_SIZE=1440x900 $V browse room-none $ON "expect=[data-card=\"$R\"]::has no room on its disk" shot=board \
    "goto=/board?work=$R" "expect=[data-queued-why=room]::The disk of verify-worker has no room" sleep=400 shot=task \
    goto=/ "click=button[data-alerts]" "expect=[data-notice^=\"no_room:\"]::5 GB of 147 GB left" \
    "gone=[data-notice^=\"no_room:\"] [data-does=settle]" sleep=400 shot=notice \
    "goto=/?settings=computers" "expect=[data-row=computer-verify-worker] [data-problem=no-room]::12 GB free" sleep=400 shot=settings
  ```

  The webhook got one POST of the `kind` `no_room`. `$V disk worker 147G 10G` and half a minute more: nothing changes but what is
  left. `$V worker restart` tells nothing again. Then `$V disk worker 147G 60G` and, with nothing pressed and a minute later:
  `VK_SIZE=1440x900 $V browse room-again "goto=/board?work=$R" "wait=[data-work=\"$R\"]" "gone=[data-queued-why=room]" sleep=400
  shot=started goto=/ "wait=[data-inbox]" "gone=button[data-alerts]" sleep=400 shot=no-notice`, and `$V api GET /tasks/$R` says it
  started.
- **No room and a pause.** `$V disk worker 147G 5G`, and a minute later `$V mcp room-pause pause_machine
  '{"machine":"verify-worker"}'` and `resume_machine` with the same: it answers that it still starts no task and why, as Settings
  does on `[data-row=computer-verify-worker] [data-do=resume]`. Pause it again and `$V disk worker 147G 60G`: the notice goes, and
  it stays paused.
- **The server with no room.** `$V disk server 500G 5G` and a task with `"machine":"server"` wait the same, with «kamar's server»
  in the notice, and the web goes on. `$V disk server 500G 300G` starts it.
- **The server and a worker on one disk.** `ln -sfn $RUN/server/disk $RUN/worker/disk` and `$V disk server 500G 5G`: within a minute
  there is one `[data-notice^="no_room:"]`, of «kamar's server and verify-worker», and the webhook got one POST. The next `$V disk
  worker` parts them again.
- **The phone.** With `VK_SIZE=390x844 VK_TOUCH=1`: `$ON shot=list "longpress=[data-board-column=issues] [data-card]"
  "wait=[data-does=move]" shot=menu press=Escape "click=[data-board-view=columns]" "wait=[data-board=columns]" sleep=400
  "swipe=[data-board=columns]::left" sleep=600 shot=columns`.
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
  VK_SIZE=1440x900 $V browse board-fast answer=/board::$RUN/many.json $ON $COLS sleep=1500 \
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
- Each browser of `browse` opens on the list: what this device chose is kept in it and goes with it.
- The agent double ends in less than a second. For a card that stays in Running, write `400` in `$RUN/plan-frees-in` and
  add a task with `[plan-limit]` in its text.
- A finished task of another day is not on the board. One that did not work out is in the inbox, whatever its day.
