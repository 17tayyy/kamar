# Ideas and issues of kamar's own

kamar keeps the ideas the user notes, with their captures, and issues of its own, for the projects whose issues are not
in Linear. An issue has a definition and no task until it starts, by hand or on its own; its task then runs with the
definition and the captures, and the issue is done once its pull request gets in. The board has them, and
from a session the MCP tools do; the first steps below go through the API.

## Sub-features

- `idea` notes an idea with captures, edits it, orders it, drops it and takes it back.
- `idea-to-issue` makes an issue of an idea with a project, and refuses one without.
- `issue-define` keeps why, what changes, when it is done, what is out and what is decided, and by whom.
- `issue-start` makes its task, whose agent opens the captures, outside the repository.
- `issue-order` orders the issues and the tasks of the backlog in one list, and what starts on its own follows it.
- `issue-source` shows them beside GitHub's and Linear's in the board, `list_issues` and the search, and one whole.
- `session-tools` does all of it from a session, by MCP: `add_idea`, `list_ideas`, `edit_idea`, `drop_idea`, `create_issue`,
  `get_issue`, `edit_issue`, `order_issue`, `drop_issue` and `start_issue`. There an issue needs its whole definition.
- `issue-in-linear` refuses ideas and issues of a project with a team of Linear, and says where they go.

## How to get to it (user POV)

- `GET /api/board` has the open ideas and the issues; `GET /api/issues/one?ref=DEM-1` has one whole, of any source, with
  `&kind=linear` for one of Linear called the same.
- `list_issues` in a session, and `kamar tasks`, which shows the issue of each task.
- In the app, `[data-card="<id or ref>"]` is a card of the board and `/board?work=idea:<id>` or `/board?work=issue:kamar:DEM-1`
  opens it. `C` opens the panel to note one, `[data-panel="idea"]`, with `[data-note="idea"]` and `[data-note="issue"]`.
  A right click on a card has its actions in `[data-does]`, what kamar asks comes as `[data-choice]`, and one dropped has
  `[data-restore]` in the search.

## Driving it with verify-kamar

Preconditions:

- `$V launch --github`, then `$V doctor` and `$V worker`. With `--linear` too, for a clash of names, the demo has the team
  DEMO: take its `linear: {team: DEMO}` line out of `$RUN/server/home/.config/kamar/kamar.yaml`, which kamar reads again by itself.

- **Note an idea.** `$V api POST /ideas '{"text":"Gift cards","files":[{"name":"card.png","type":"image/png","data":"<base64>"}]}'`
  gives its `id` `I`, and `$V api GET /board` has it in `ideas` with `"files": 1`.
- **Make it an issue.** `$V api POST /ideas/$I/issue '{"project":"demo","machine":"verify-worker"}'` gives `DEM-1`; the board has it in
  `issues`, with `"kind":"kamar"` and no `task`, and no longer in `ideas`. Without the project it answers 409.
- **Define it.** `$V api POST /issues/DEM-1 '{"definition":{"why":"…","what":["…"],"done_when":[{"point":"…","proof":"…"}],"decided":[{"what":"…","by":"person"}]}}'`:
  the board says `"defined": true`.
- **Start it.** `$V api POST /issues/DEM-1/start '{}'` gives its task `T`, and the board has it in `working`. The double keeps what it
  read of the captures in `$RUN/agent/captures-<n>` and in the evidence of the task, `double-captures-<n>.txt`: the sha256 is
  that of the file sent, and the branch does not have it.
- **To the end.** Its pull request says `Issue: DEM-1`; after `$V github check <n> tests success` kamar merges it and
  `$V api GET '/issues/one?ref=DEM-1'` says `done`. `$V github pulls` has the number, by the task in its branch.
- **Closed without merging.** `. $RUN/state.env; curl -X PATCH -H "Authorization: Bearer $(cat $RUN/github/key)" -d '{"state":"closed"}' $GITHUB_WEB/api/v3/repos/verify-kamar-seed/demo/pulls/<n>`:
  within seconds the issue is `open` again with `"start_mode":"manual"`, and `/start` gives it another task.
- **A task that fails.** Copy `$RUN/github/repos/verify-kamar-seed/demo.git` to `strict.git` beside it and add it to `repos` in kamar.yaml with
  `project: strict` and `gates: ["false"]`: its task ends in `needs_human` and the issue is still `running`. With the gate `true`,
  `$V mcp go-on answer_task '{"id":"<T>","answer":"go on"}'` takes it to its pull request; `cancel_task` opens the issue again.
- **On its own.** Two issues with `"start_mode":"auto"`, the second with `"after":["<the first>"]`, and
  `$V mcp on set_setting '{"key":"autostart.on","value":true}'`: the first starts, and the second only once the first is done.
- **One order.** `$V api POST /issues/order '{"item":"DEM-2","position":0}'`, where `item` is an issue or a task of the backlog. A task
  put first with `$V api POST /tasks/<T>/start-mode '{"move":"top"}'` goes ahead of the issues too, on the board and to start.
- **Dropped with a task that failed.** With `base: nowhere` in the repository of `strict`, the task ends `failed`: `/drop` answers
  409 until `$V api POST /tasks/<T>/cancel '{}'`. With the task `done`, 409 until its pull request closes.
- **Dropped.** `$V api POST /issues/DEM-2/drop '{}'` takes it off the board; `$V api GET '/search?q=<a word>'` has it as `dropped`, and `/restore`
  brings it back. The same goes for `/ideas/$I`.
- **A clash with Linear.** `$V linear issue DEM-3 "Of Linear" "theirs"` when kamar has a DEM-3: `/issues/one?ref=DEM-3` gives kamar's and
  `&kind=linear` that of Linear, and `/issues/take` with `"kind":"linear"` starts that one. The board and `/issues` have both, a minute
  later, once that of Linear has `"assignee": "Verify"` and no label in `$RUN/linear/issues.json`.
- **On the board.** At `/board`, with `DEM-1` defined and not started, and an idea `I`:
  - `click=[data-card=DEM-1] [data-title]` opens it beside the board. `click=[data-picks="Priority"]` and `click=[data-pick="1"]`
    set its priority; `click=[data-point] [data-shown]` opens a point of its «done when», which `Control+Enter` keeps.
  - `click=[data-board-view=columns]`, and `drag=[data-card=DEM-1]::[data-board-column=working]` starts it. On a phone nothing is dragged: a long press has «Start».
  - `press=c`, a text and `press=Control+Enter` keep an idea. `[data-capture]` is each capture pasted in the panel.
  - `rclick=[data-card="<I>"]` and `click=[data-does=drop]` drop it, 5 s later; `press=/` finds it and `click=[data-restore]` brings
    it back. `drag=[data-card="<I>"]::[data-board-column=issues]` makes it an issue.
  - The search finds an issue of Linear by its reference, such as `demo-41`, and by words of its title in any order.
  - A point added while its answer never comes, with the app opened again, is in the issue once and is not marked as not
    saved. In a second tab it is not marked either while the first one, still open, has it on its way.
  - `/tasks?pulls=all&work=issue:kamar:DEM-1` and `/tasks?pulls=all&work=idea:<I>` open them beside the pull requests, and what is pressed in them
    opens there too.
- **From a session.** `$V mcp` calls the tools as a session of the server and `$V mcp --worker` as one of another computer, whose
  `kamar mcp` sends the captures. Put a PNG in `$RUN/tmp/card.png`, and then, each answer giving what the next one needs:
  1. `$V mcp --worker --session s1 idea add_idea '{"text":"Sell gift cards in the shop","captures":["'$RUN'/tmp/card.png"]}'` gives the
     idea `I`, with no project. The same text again is refused, naming `I`; `edit_idea` with `add` adds to it; `list_ideas` has one.
  2. `create_issue` with `{"idea":"<I>","title":"Sell gift cards","repo":"demo","start":true}` creates nothing and names the five parts it
     lacks. With `why`, `what`, `done_when` (`point` and `proof`), `out` and `decided` (`what` and `by`) too, it gives the reference
     and its `task`, and `list_ideas` has none. Without `start`, `start_issue` with the `ref` starts it.
  3. `get_task` with the task: its text has every part of the definition, and the evidence `double-captures-<n>.txt` the sha256 of the PNG.
     `$V mcp --worker --session s1 follows following '{}'` has the task.
  4. A capture that is a text file, or a path there is not, is refused on the computer of the session, and nothing is kept.
- **In Linear.** With the team in kamar.yaml, `POST /issues` for the demo answers 409 with `"goes_in":"linear"`, and `add_idea` and
  `create_issue` with `"project":"demo"` say that it goes in Linear.

## Gotchas

- `$V api` hides the body of an answer that is an error: `curl` without `-f`, with the token of `$RUN/state.env`, shows it.
- With `autostart.on`, the seed's guard of the CI of main may have a task in the backlog that starts too, and opens a pull
  request of its own.
- An issue whose task was cancelled, or whose pull request closed, is open again and by hand: it does not start on its
  own until it is told to.
- A cancelled task leaves its pull request open: the board still has it waiting, with the issue open beside it.
- `$V github` lists no issues, so one of GitHub cannot be seen whole here: `internal/api` has the tests of it.
