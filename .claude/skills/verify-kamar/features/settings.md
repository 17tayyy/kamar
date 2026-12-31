# The settings

A window over the page the user is at, with nine sections in three groups. All it shows comes in one answer, and each setting is
saved alone.

## Sub-features

- `settings-over`: the gear, More on a phone and `Ctrl ,` open the window over the page; the X, a press outside, Escape and Back
  close it. The address is that of the page with `settings=<section>`, and a reload leaves both as they were.
- `settings-moved`: the addresses of before open the window over the board, at the section of the setting they point at.
- `settings-save`: a press is saved at once and what is written as its field is left, also by closing the window; what kamar
  does not take goes back, with why.
- `settings-find`: "Find a setting", and the search of the app, find each by its name or its sentence, the folded ones too, and
  projects, repositories and keys by their name.
- `settings-says`: each setting in sight has a short phrase of its own in both languages, `says` in the answer, of 90 letters at
  most; a folded one has the first sentence of its description. The effort of an agent is said in words.
- `settings-top`: the nine sections start at the same height, with a title of a group or with a row, and so does Projects with
  none yet.
- `settings-fold`: what hardly anyone touches is folded, with how many there are and how many are changed.
- `settings-notices`: whether this device gets notifications and what can be done, a switch for each type, the morning summary
  with its hour, and folded the other types, the next releases, the webhook, the system's notifications and the contact.
- `settings-devices`: this one and the others, each removed with Undo, and how to add another.
- `settings-accounts`: each Claude account once, by its email, with its plan and the computers that have it; which one the tasks of
  each computer use; signing in to another, which kamar keeps while the window is closed; and folded, that of the sessions
  opened from the Claude app.
  It says that one signed in only with a new `signed_in_at` in the answer: one cancelled elsewhere, or lost, is just gone.
- `settings-computers`: kamar's server and each computer with what it is doing, how many at once, its memory, its pause and its
  problem; where what is new goes, the order, the repositories of each and what waits for one that is off; connecting another,
  removing one with Undo and going back to its own file; and folded, the memory of the server and the fine tuning. One that is
  off says as its own only what is not set there, and what is set there counts once it is on.
- `settings-disk`: in each computer and the server, the room left on the disk of kamar's data folder, `disk` in the answer, in whole
  GB; under 20 GB or 15% of it, whichever is less, it stands out (`[data-problem=disk]`, with `low`), and kamar there removes from Go's
  build cache what was not used for over a day, once an hour at most. One with a kamar of before says nothing of it.
- `settings-runs`: `POST /api/machines/settings` changes only what comes of `slots` and `memory`: what Settings say nothing of goes
  by the computer's own file, `own_slots` or `own_memory` in the answer. An empty `memory` is no limit. After
  `/machines/settings/forget`, `going_back` says that the computer has yet to answer how it runs by that file: a few seconds when
  it is on, and until then its row does not say what was forgotten.
- `settings-order`: `POST /api/machines/order` with `move` and `by`, and `/api/machines/repos` with `add` or `drop`, change what there
  is then: two in a row are both kept.
- `settings-connections`: GitHub, Linear and the error trackers, each opening inside at `settings=connections/<name>`: the
  account, the keys by owner, the label, how often it looks, and each tracker with the alert of its guards.
- `settings-tracker`: `POST /api/settings/tracker` adds one (`tracker`), changes the one called `was` or removes it (`remove`), and
  leaves the others.
- `settings-window`: `GET /api/settings/window` has the sections that are in it whole, each setting with its
  value, its default, its type, its limits and its words; the version, the desktop app and the percent of the plan that stops
  the queue; the projects with what the window changes of each repository; the server and the computers; how many folded settings
  are not as kamar comes; and what is wrong with kamar.yaml.
- `settings-projects`: a project in each row, which opens inside the window: what goes in alone, its checks, its keys and its work,
  by repository, and once its name and who signs. The address adds `settings-project=` and `settings-repo=`.
- `settings-parts`: `POST /api/settings/repo`, `/project` and `/key` save only what comes, a check or a path by what it is, over what
  kamar.yaml has then: two at once, or with `edit_repo`, are both kept. A key's value is in no answer.
- `settings-rest`: at the end of each repository, the fold with its project, whether it is public, its issue and its states of
  Linear, the briefs, the ready copy, how to try it, its MCP servers and how it reaches production.
- `settings-mcp`: `mcp` in `POST /api/settings/repo` changes one server, told by `was`; `set` writes headers or variables whole and
  `unset` takes them out. The window has their `names` and the `missing` keys, and no value of any.
- `settings-proposal`: what an agent proposes is over the settings of its repository, beside what there is, to accept, change
  first or dismiss; with none, the fold asks for one, and its row says how it goes and leads to it.
- `settings-add`: "Add" under the list looks for the repositories of kamar's computer and of GitHub, and takes an address;
  `POST /api/settings/repos/add` answers with each as the window has it. One of GitHub is the same by its address and in a folder.
- `settings-remove`: the last row of a repository takes it out once the time to undo it is over. `POST
  /api/settings/repos/drop` answers only its `source`. A project left
  with none, by this or by moving the last one, takes who signs in it out of `kamar.yaml`.
- `settings-known`: it does not wait for GitHub nor Linear: `sources` says whose each key was, and when, or `unknown`.
- `settings-one`: `POST /api/settings/one` saves one setting by its key and answers how it is now. Two at once, by it or by
  `set_setting`, are both kept.
- `settings-refused`: what kamar does not take answers its `code` and `data`, besides the words `set_setting` gives.

## How to get to it (user POV)

- The gear at the foot of the bar, "Settings" in More on a phone, `Ctrl ,`, or a setting in the search.
- `/settings/<page>` of before: `language`, `appearance`, `server`, `app`, `chat` and `inbox` open General, `factory` What it does
  alone, `agents` Agents, `notifications` Notifications, `devices` Devices, `computers` Computers, or Claude accounts with
  `#opt-claude_config`, and `github`, `linear` and `errors` their connection.
  `/settings/agents?view=week` and `?agent=<id>` open the page of the performance, `/settings/performance`, with that agent
  unfolded, and `brain` that of the brain, `/brain`, at what its `view` was.
- `/settings/projects`, `/settings/automerge` and `/settings/secrets` open Projects; `/settings/secrets?repo=<source>` and
  `/settings/repos/<repo>/quality` and `/secrets`, that repository. `/settings/repos` opens the list, and `?open=<source>` and
  `/settings/repos/<repo>` with `general`, `agents` or `deploy`, the repository: `agents` at the command that readies its copy, and
  `deploy` at the sections it shows, in the fold. `/settings/schedules` and `/settings/guards` are «Automatic».
- `set_setting` and `get_settings` from Claude Code change and read the same ones, and `edit_repo` those of a repository.

## Driving it with verify-kamar

Preconditions: `$V launch` and `$V doctor` all `ok`; `jq` on the computer. `$NEW` below is
`goto=/ 'wait=[data-frame=new]'`. `[data-section=<id>]` are the sections, `[data-row=<key>]` the rows, with
`-` for each `.` of the key, `[data-fold]` the fold and `[data-hit="<key>"]` what the search finds.

- **Over two pages.** `VK_SIZE=1440x900 $V browse settings $NEW goto=/schedules 'click=[data-opens-settings]' 'wait=[data-row=look]'
  'url=/schedules?settings=general' sleep=400 shot=general 'click=[data-section=agents]' 'wait=[data-row=rounds]' sleep=200
  shot=agents press=Escape 'gone=[data-settings]' url=/schedules goto=/tasks press=Control+, 'url=/tasks?settings=general'
  'click=[data-section=auto]' 'wait=[data-row=pauses]' sleep=200 shot=auto 'click=[data-close]' url=/tasks`.
- **A folded one, and one of each type.** `$V browse settings-save $NEW 'goto=/tasks?settings=general' 'fill=[aria-label="Find a
  setting"]::how closely' sleep=200 shot=found 'click=[data-hit="prompt_notes.min_score"]' 'wait=[data-row=prompt_notes-min_score]'
  sleep=300 shot=marked 'fill=[data-row=prompt_notes-min_score] input::7.5' press=Enter 'click=[data-row=learn] [role=switch]'
  'fill=[data-row=librarian-at] input::05:30' press=Enter 'click=[data-row=agents-task-effort] button' press=ArrowDown press=Enter
  'click=[data-row=agents-task-model] button' 'click=[role=menuitemradio]:has-text("Other")' sleep=300
  'fill=[data-row=agents-task-model] input::claude-opus-9' press=Enter 'click=[data-row=pull_decisions-kinds] button >> nth=2'
  'click=[data-section=general]' 'fill=[data-row=strange-zone] input::Europe/Lisbon' press=Enter 'click=[data-fold]'
  'fill=[data-row=update-machine_hold] input::45m' press=Enter 'fill=[data-row=generated] textarea::**/a.lock' 'click=[data-settings] header
  h1' sleep=600 shot=duration 'goto=/tasks?settings=agents' 'wait=[data-row=rounds]' shot=after`. Then `$V api GET
  /settings/window | jq '[.general, .agents, .auto | .settings[] | select(.changed) | {key, value}]'` has them.
- **The nine sections.** For each of `general notices devices projects agents auto accounts computers connections`, `"goto=/?settings=$S"
  'wait=[data-settings]' sleep=400 "shot=$S"`, with `VK_SIZE=1440x900` and `390x844`, and `VK_LOCALE=en-US` and `es-ES`: put them side by
  side, and the first words of each are at one height.
- **A project.** `VK_SIZE=1440x900 $V browse settings-project $NEW
  'goto=/tasks?settings=projects' 'wait=[data-open-project=demo]' sleep=400 shot=list 'click=[data-open-project=demo]'
  'wait=[data-row=automerge]' sleep=400 shot=project 'click=[data-row=automerge] [role=switch]' 'wait=[data-row=lines] [inert]'
  sleep=200 shot=off 'click=[data-row=automerge] [role=switch]' 'fill=[aria-label="Add a folder"]::pay/**'
  press=Enter 'wait=[data-path="pay/**"]' 'click=[data-deed=new-gate]' 'fill=[data-new] [aria-label="Name of the check"]::lint'
  'fill=[data-new] [aria-label="Command"]::sh lint.sh' 'click=[data-new] [data-deed=add]' 'wait=[data-gate=lint]'
  'click=[data-deed=new-key]' 'fill=[aria-label="Name of the key"]::PAY_KEY' 'fill=[aria-label="Value"]::made-up' sleep=200 shot=key
  'click=[data-new] [data-deed=add]' 'wait=[data-key=PAY_KEY]' 'click=[data-key=PAY_KEY] [data-deed=remove]'
  'click=[data-confirm] [data-deed=sure]' 'gone=[data-key=PAY_KEY]' 'fill=[aria-label="Branch it starts from"]::develop' press=Enter
  'fill=[aria-label="Name of the project"]::shop' press=Enter 'expect=[data-settings] h1::shop' sleep=600 shot=renamed`. The run's
  `kamar.yaml` starts with `automerge: safe`, so the first press turns it off and the second one on. Then `$V api GET
  /settings/window | jq '.projects.projects'` has it all, and in `kamar.yaml` only those lines changed, besides the `strange:` block
  kamar writes with the browser's zone and language the first time one comes. The same with `VK_SIZE=390x844 VK_TOUCH=1`, which
  leaves the same file.
- **Projects the seed has not.** Clone `$RUN/src/demo` beside it and write the copies in the run's `kamar.yaml`: two with one
  `project:`, one with no `gates:` and one whose folder is not there. A `package.json` with a `test` script gives a check that was
  seen in its files. A few seconds later the list says "goes in alone in 1 of 2" and what kamar does not find, and the Checks of
  the one with none, where the proposal of an agent stands (`[data-note=proposal]`), once `$V api POST /settings/repos/detect
  '{"source":"<source>"}'` asks for it; the list only says one that is ready. Written with a program, `brain: {off: true}` has to
  keep `off` as it is: `false` there is a `kamar.yaml` that is wrong.
- **The addresses of a repository.** With `<source>` escaped as `encodeURIComponent` does, `goto=/settings/repos/<source>` alone and
  with `/general`, `/agents`, `/quality`, `/secrets` and `/deploy`, `goto=/settings/repos?open=<source>` and
  `goto=/settings/secrets?repo=<source>` open that project in the window, and `goto=/settings/repos` the list.
- **A proposal, asked for and accepted.** The double answers one with `sh setup.sh`, how to try it and two checks. `VK_SIZE=1440x900 $V
  browse settings-proposal $NEW 'goto=/tasks?settings=projects&settings-project=demo' 'click=[data-fold]' 'wait=[data-row=propose]'
  sleep=300 shot=fold 'click=[data-deed=propose]' 'expect=[data-row=propose] [role=status]::Preparing it' sleep=300 shot=asking
  'click=[data-deed=see-proposal]' 'wait=[data-part=gates]' sleep=600 shot=proposal 'click=[data-deed=edit-proposal]'
  'fill=[data-part=setup] textarea::sh setup.sh --quiet' sleep=200 shot=changed 'click=[data-deed=accept]'
  'gone=[data-note=proposal]' sleep=600 shot=accepted`. In `kamar.yaml` the setup, the verify and the gates of `demo` are those.
- **An MCP server with a key.** `$V browse settings-mcp $NEW 'goto=/tasks?settings=projects&settings-project=demo#opt-mcp'
  'click=[data-deed=new-mcp]' 'fill=[data-new] [aria-label="Name of the server"]::errors' 'fill=[data-new]
  [aria-label="Address"]::https://errors.example.com/mcp' 'fill=[data-new] [aria-label="Headers"]::Authorization: Bearer
  ${ERRORS_TOKEN}' sleep=200 shot=new 'click=[data-new] [data-deed=add]' 'wait=[data-mcp=errors] [data-says=missing]'
  'click=[data-mcp=errors] [data-deed=change]' 'fill=[data-mcp=errors] [aria-label="Address"]::https://eu.example.com/mcp'
  press=Enter sleep=600 shot=changed`. `kamar.yaml` has the new address and the header as it was, and `$V api GET /settings/window |
  jq '.projects.projects[].repos[].mcp'` its name and not its value.
- **How it reaches production.** `$V browse settings-ships $NEW 'goto=/tasks?settings=projects&settings-project=demo#opt-on-merge'
  'fill=[data-row=sections] textarea::Steps to deploy' 'click=[data-row=on-merge] [role=switch]' 'gone=[data-row=notify]'
  'wait=[data-row=sections] [inert]' sleep=600 shot=ships`: `kamar.yaml` has `on_merge: true` and the section, and the sections
  and the files are dimmed; pressed again, `on_merge` is not in it.
- **One more repository, and taking it out.** With a clone of `$RUN/src/demo` in `<folder>`: `$V browse settings-add $NEW
  'goto=/tasks?settings=projects' 'click=[data-deed=add-project]' 'wait=[data-github=none]' sleep=300 shot=add 'fill=[aria-label="Its
  address"]::<folder>-not' 'click=[data-deed=add-typed]' 'wait=[data-why]' shot=refused 'fill=[aria-label="Its address"]::<folder>'
  'click=[data-deed=add-typed]' 'wait=[data-repo-open]' sleep=400 shot=added 'click=[data-deed=remove-repo]' sleep=500 shot=removing
  sleep=7000`: it is only gone from `kamar.yaml` once the time to undo it is over. With `launch --github` the list has those of
  GitHub too. With no `repos:` in `kamar.yaml` the section is how to add the first one.
- **From the Board and an alert.** Added so, `<folder>` has a proposal at once, which waits in the Board: `$V browse
  settings-from-board $NEW 'click=[data-card]:has-text("<name>")' 'wait=[data-settings] [data-project-open=<name>]'
  'wait=[data-note=proposal] [data-part=gates]' sleep=600 shot=window`. For the alert of a setup that always fails, write in the
  table `flags` of `$RUN/server/data/kamar.db`, as in the recipe of the guards, `alert:setup:server:<source>` with the JSON of a
  `store.Alert` of kind `setup`; then `goto=/ 'click=button[data-alerts]' 'wait=[data-notice]' sleep=400 shot=alert
  'click=[data-notice]:has-text("<name>") [data-goes]' 'wait=[data-settings] [data-project-open=<project>]'`.
- **Who signs goes with the project.** In the project of `<folder>`, `'fill=[aria-label="Who signs the commits"]::Ada
  <ada@example.com>' press=Enter`, take the repository out, wait for the time to undo it and add it again: the field is empty and
  `kamar.yaml` has no `ada@example.com`. The same when its only repository is moved with "Project it belongs
  to" in the fold. Before, that row and `[data-says=remove]` name Ada; with nobody signing, or two repositories, neither does.
- **A name that is taken.** `'fill=[aria-label="Name of the project"]::<another>' press=Enter 'expect=[aria-live=polite]::already'`:
  the field has again the name it had.
- **Several folders, and a key without addresses.** `'fill=[aria-label="Add a folder"]::pay/**, prices/**' press=Enter
  'wait=[data-path="prices/**"]'` adds two. On a key with addresses, `'fill=[data-key=<NAME>] [aria-label="Addresses it goes to"]::'
  press=Enter 'wait=[data-confirm]' sleep=500 'click=[data-confirm] button:has-text("Cancel")'` asks before the agents get its
  value, stays until it is answered, as the Enter that left the field is not an answer, and leaves the addresses it had.
- **Two of a repository at once.** `$V api POST /settings/repo '{"source":"<source>","gate":{"name":"a","command":"make a"}}' & $V api POST
  /settings/repo '{"source":"<source>","gate":{"name":"b","command":"make b"}}' & $V mcp base edit_repo
  '{"repo":"demo","base":"develop"}'; wait`: the three are there.
- **A model left unwritten.** `'click=[data-row=agents-task-model] button' 'click=[role=menuitemradio]:has-text("Other")' sleep=400
  shot=other 'click=[data-settings] header h1' 'wait=[data-row=agents-task-model] button'`: the field has the focus once the list
  closes, and left with nothing written it is the list again. On a phone too, which has no Escape.
- **From what was found to a section.** `'fill=[aria-label="Find a setting"]::diff' 'wait=[data-hit]' 'click=[data-section=general]'
  'expect=[data-settings] h1::General'`; and with something found, `press=Control+k 'fill=[role=combobox]::how closely a note'
  sleep=500 press=Enter 'expect=[data-settings] h1::Agents'`. "Guards" and "Scheduled" lead to `/schedules`, and "GitHub" to its connection.
- **Notifications.** `$V browse settings-notices $NEW 'goto=/tasks?settings=notices' 'wait=[data-row=device]' sleep=400 shot=notices
  'click=[data-row=notify-on-report] [role=switch]' 'click=[data-row=notify-summary] [role=switch]'
  'fill=[data-row=notify-summary] input::08:15' press=Enter 'click=[data-fold]' sleep=300 shot=folded
  'click=[data-row=notify-webhook-url] [data-do=write]' 'fill=[data-row=notify-webhook-url] input::https://hooks.example.com/a/b'
  'click=[data-row=notify-webhook-url] [data-save]' 'expect=[data-row=notify-webhook-url]::hooks.example.com' sleep=300 shot=webhook
  'click=[data-row=notify-webhook-url] [data-do=remove]' 'gone=[data-row=notify-webhook-url] [data-do=remove]' shot=removed
  'click=[aria-live=polite] button:has-text("Undo")' 'expect=[data-row=notify-webhook-url]::hooks.example.com'`.
  Then `.notices.settings` of `$V api GET /settings/window` has them and no `/a/b`. `[data-taking]` says how this device is. The
  browser of a run has no push service: the other states need a script over its CDP that gives `Notification.permission`,
  `navigator.serviceWorker.register` and the `push` of the answer, and `[data-do=try]` works in `open`.
- **Devices.** The run has one, and `kamar pair` does not run under an agent: add another to the run's store with
  `store.AddDevice` from a small program of your own, then `'goto=/tasks?settings=devices'
  'wait=[data-add]' shot=devices 'click=[data-row^=device-] [data-do=remove]' shot=removed 'click=[aria-live=polite]
  button:has-text("Undo")' shot=back`. Without Undo it goes 5 seconds later: end with `sleep=6000`.
- **Claude accounts.** Two accounts on the worker before it starts: `for n in tasks spare; do C=$RUN/worker/home/.claude-$n; mkdir -p $C;
  echo $n@example.com > $C/double-account; echo 34 > $C/double-used; echo '{}' > $C/.claude.json; done` (a folder without
  `.claude.json` is not seen), then `$V worker`, `claude_config: ~/.claude-tasks` in its
  `worker.yaml` and `$V worker restart`. `VK_SIZE=1440x900 $V browse settings-accounts $NEW 'goto=/tasks?settings=accounts'
  'wait=[data-row="account-tasks@example.com"]' sleep=400 shot=accounts 'click=[data-row=tasks-verify-worker] button' sleep=300
  shot=choose 'click=[role=menuitemradio]:has-text("spare@example.com")' sleep=600 shot=chosen 'click=[data-do=sign-in]' sleep=200
  shot=where 'click=[data-on=verify-worker]' 'wait=[data-login][data-stage=code]' sleep=300 shot=code 'click=[data-close]'
  'gone=[data-settings]' 'goto=/tasks?settings=accounts' 'wait=[data-login][data-stage=code]' shot=back 'click=[data-login]
  [data-do=cancel]' 'gone=[data-login]' shot=cancelled`. Then `$V api GET /settings/window | jq '.computers.machines[].accounts'`.
  Started again, the code `bad` ends in `[data-stage=failed]` with why and "Try again", and any other signs in.
- **Computers.** With the worker: `VK_SIZE=1440x900 $V browse settings-computers $NEW 'goto=/tasks?settings=computers'
  'wait=[data-row=computer-verify-worker]' sleep=400 shot=computers 'fill=[aria-label="Pieces of work at once on verify-worker"]::2' press=Enter
  'expect=[data-row=computer-verify-worker] [data-says=own]::How many at once is set here' 'click=[data-row=computer-verify-worker]
  [data-do=pause]' sleep=200 shot=pausing 'click=[data-do=pause-now]' 'wait=[data-row=computer-verify-worker] [data-says=paused]' sleep=300
  shot=paused 'click=[data-row=computer-verify-worker] [data-do=resume]' 'gone=[data-row=computer-verify-worker] [data-says=paused]'
  'click=[data-row=place-server] [data-do=up]' sleep=400 shot=order 'click=[data-row=computer-verify-worker] [data-do=remove]' sleep=200
  shot=removing 'click=[data-do=remove-now]' sleep=300 shot=removed sleep=6000`. Before the last step, `$V api GET /settings/window |
  jq '.computers | {machines, places}'` has 2 at once with `own_memory`, and the server first.
- **The disk, with room and with little.** With the worker, `EVID` from the run's state file, and a made-up disk and cache: `$V disk worker 147G 60G`, `$V disk server
  500G 300G`, `$V gocache worker fill | tee $EVID/gocache-before.txt` and, 40 seconds later, `VK_SIZE=1440x900 $V browse
  settings-disk-room $NEW 'goto=/tasks?settings=computers' 'expect=[data-row=computer-verify-worker] [data-says=disk]::60 GB of 147 GB'
  'expect=[data-row=server] [data-says=disk]::300 GB of 500 GB' sleep=400 shot=room`. Then `$V disk worker 147G 12G` with the window
  open: `VK_SIZE=1440x900 $V browse settings-disk-low $NEW 'goto=/tasks?settings=computers' 'wait=[data-row=computer-verify-worker]
  [data-problem=disk]' 'expect=[data-row=computer-verify-worker] [data-problem=disk]::12 GB of 147 GB' sleep=400 shot=low`. `$V
  gocache worker | tee $EVID/gocache-after.txt` has lost the three pieces of 25 hours ago, one of them a folder, and keeps those of 23
  hours, `notes.txt` and `fuzz/`; and `grep "little room" $RUN/logs/worker.log` says once that it freed 60.0 MB. `$V gocache worker
  fill` again and a minute more: nothing goes until the hour is over, also after `$V worker restart`. The server does the same with
  `server` in the place of `worker`, in `$RUN/logs/server.log`. In Spanish, with `VK_LOCALE=es-ES`, and with `VK_SIZE=390x844
  VK_TOUCH=1`: the note takes the whole row, and no figure is parted from its GB. A minute after the worker is stopped, its row says
  "the last it said". With a worker of a kamar from before, built with `-X main.release=dev` for it not to update itself, its row
  has neither `[data-says=disk]` nor `[data-problem=disk]`.
- **A disk with no room for new work.** Under 8 GB or 6%, whichever is less, the row says "No room" and `[data-problem=no-room]`, in
  the place of `[data-problem=disk]`, what is left and with how much it goes on. The walk, with a task that waits, is in
  [the board](./board.md).
- **A disk that barely moves.** With `curl -sN -H "Authorization: Bearer $TOKEN" "http://127.0.0.1:$PORT/api/events"` open in another
  terminal, `$V disk worker 147G 60.4G` and, half a minute later, `60.8G` send no `changed`; `57G` sends one.
- **Connections.** With `launch --linear`: `'goto=/tasks?settings=connections' 'wait=[data-connection=linear]' shot=connections
  'click=[data-connection=linear]' 'click=[data-row=key-linear] [data-do=write]' 'fill=[data-row=key-linear] input::<the key of the
  local Linear>' 'click=[data-row=key-linear] [data-save]' sleep=800 shot=linear 'click=[data-row=key-linear] [data-do=remove]'
  sleep=6000 'click=[data-back]' 'click=[data-connection=errors]' 'click=[data-do=add-tracker]' 'fill=[name=name]::production'
  'fill=[name=url]::https://errors.example.com' 'fill=[name=secret_name]::ERRORS_TOKEN' 'click=[data-tracker-form] [data-save]'
  'wait=[data-row=tracker-production]' shot=tracker`. A guard's alert is seeded in `flags`, as in the recipe of the guards. The
  local Linear takes any key: one that is refused is tried with `launch --github`, adding a key at `[data-row=key-new]`. The
  run has the user's own there, so without an owner, or with one that has a key, `[data-says=there]` says so and nothing is saved.
  Remove that one and, before its 5 seconds, save there one that is refused: the notice that it goes comes back, and it goes.
- **Back from GitHub.** `'goto=/tasks?settings=connections/github&github=connected'`: the address loses `github=`, and a notice says
  whether GitHub is connected, which without an account it is not. With `launch --github`, `[data-row=github] [data-do=connect]` goes to
  `/api/github/start?state=<state>`; `/api/github/created?state=<state>&code=x` then fails, and its link leads back to the window.
- **Refused.** `'fill=[data-row=rounds] input::11' press=Enter 'expect=[aria-live=polite]::between 1 and 10' sleep=300 shot=refused`: the
  field says what it said.
- **Half written.** `'fill=[data-row=strange-language] input::Port' 'click=[data-close]' 'gone=[data-settings]'` saves it; with `press=Escape`
  in the place of the click it is not saved and the window stays.
- **Nothing found.** `'fill=[aria-label="Find a setting"]::zzz' 'wait=[data-none]' shot=none`.
- **One request.** `'within=[data-row=rounds]::1000'` at `/tasks?settings=agents` draws it with what the device kept; in the log of the
  browser the only path of `/api/settings` is `/api/settings/window`.
- **The phone.** The same with `VK_SIZE=390x844 VK_TOUCH=1`, after `$NEW`:
  `'click=[data-pop-opens=more]' 'click=[data-pop] [data-opens-settings]' 'wait=[data-settings=all]' shot=list
  'click=[data-section=agents]' 'wait=[data-row=rounds]' shot=agents 'click=[data-back]' 'wait=[data-settings=all]'`.
- **From another device.** With the window open at Agents, a field half written and a `sleep=9000`, `$V mcp other set_setting
  '{"key":"rounds","value":7}'` from another terminal: `rounds` says 7 by itself and the field keeps what was being written.
- **Open work behind.** At `/tasks?work=<id>` the gear, then `'within=[data-row=look]::1500'`: the address has both, and Escape
  leaves `/tasks?work=<id>`.
- **Beside the mockup.** `VK_SIZE=1440x900` and `390x844`, `VK_SCHEME=light` and `dark`, `VK_LOCALE=es-ES`, and the gear of
  `docs/app/maqueta.html` at the same size. One after the other: with two at once, the dark one is drawn light.
- **All of it, from the API.** `$V api GET /settings/window | jq '{folded_changed, projects, sources: .agents.sources, rounds:
  (.agents.settings[] | select(.key == "rounds"))}'`: `rounds` is a `number` from 1 to 10 and `demo` is among the repositories.
- **Two at once.** Two of one block, one from the app and one from an agent on the server:
  `$V api POST /settings/one '{"key":"prompt_notes.max","value":7}' & $V mcp two-at-once set_setting
  '{"key":"prompt_notes.min_score","value":9}'; wait`. Then `$V mcp both-kept get_settings '{"query":"prompt_notes"}'` has 7 and
  9, and `$V api GET /settings/window | jq .agents.folded_changed` counts both.
- **Refused, from the API.** `$V api` hides the body of an error, so ask with `curl` and the `TOKEN` and `PORT` of the run's state
  file: `curl -s -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' --data '{"key":"rounds","value":11}'
  "http://127.0.0.1:$PORT/api/settings/one"` answers `"code":"limits","data":{"max":10,"min":1}`, and `2.5` answers
  `"code":"type","data":{"type":"number","whole":true}`; `prompt_notes.min_score` does take `8.5`.
- **By hand, another way.** Write `pull_decisions: {mode: off}` and `autostart: {fallback: attic}` in the run's `kamar.yaml`.
  Saving `pull_decisions.mode` as `"recommended"` answers `recommended` and takes the block out; saving `autostart.linear` as
  `true` is not refused for the computer that is not there, whose line stays.
- **A kamar.yaml that is wrong.** Write `rounds: [` at the end of the run's `kamar.yaml`: the window still answers, with
  `problem`, which it says at the top (`[data-problem]`), and saving answers the code `file` with the same `problem`. Take the
  line out and both go.
- **GitHub and Linear silent.** With `launch --github --linear`, `.agents.sources` is `unknown` the first time and `saved`, with
  `who` and `at`, a second later. `kill -STOP` the `GITHUB_PID` and `LINEAR_PID` of the state file and make what kamar kept old
  (`UPDATE cached SET at = '2026-01-01T00:00:00Z' WHERE key LIKE 'whose:%'` in `$RUN/server/data/kamar.db`): the window
  answers the same, as fast. `kill -CONT` both, and `at` is new a second later; the open apps hear `changed` only when whose
  the key is changed.
- **The addresses of before.** `$V browse settings-before goto=/settings/factory 'wait=[data-settings=auto]'
  'goto=/settings/agents#opt-rounds' 'wait=[data-settings=agents] [data-row=rounds]' sleep=400 shot=agents
  'fill=[data-row=rounds] input::6' press=Tab sleep=1200 shot=changed goto=/settings/brain 'wait=[data-brain]' url=/brain`, and
  again with `VK_SIZE=390x844 VK_TOUCH=1`: what is changed there is in `get_settings`.

## Gotchas

- How each check went, the default branch, the checks of the files and whether a repository is there come as last known: the first
  answer of a run has none of them, and the window fills in by itself a moment later.
- `$V mcp` on the server is a kamar of its own that writes the same `kamar.yaml`: the open apps hear of it in some seconds.
- `value` is what is saved, so it is empty where kamar.yaml says nothing, as in `linear.every`; `default` is beside it.
- In this answer the secret an error tracker reads with is `secret_name`; for `set_setting` it is still `token`.
- `.notices` has no `notify.off`, as each type has its switch, and the value of `notify.webhook.url` is only its server.
- The accounts GitHub is connected on are `null` until it first answers, and a key just saved says whose it is at once.
- Without `launch --github --linear` the run keeps no key of theirs, and both `sources` are `missing`: the rows about their
  issues say so, with a link. After a change, compare `kamar.yaml` with a copy from before: only the line of that setting is new.
- `autostart.fallback` is of Computers, so `/settings/factory#opt-autostart-fallback` opens there and not in What it does alone.
- A computer that is off keeps what it last said, and takes what is changed once it is on: `$V worker stop` is not a command, so stop
  the worker by the `WORKER_PID` of the state file, and its row says "Off" a minute later. One that was removed connects again with
  its `worker.yaml` deleted and `$V worker`, and keeps what was set here by its name.
- A bad `memory` in `worker.yaml` keeps the worker from starting: the look of its problem goes with `answer=/settings/window::<file>`,
  the real answer with `{"limit":"6G","problem":{"kind":"manager","user":"ada"}}` as the `memory` of the computer.
- The disk of each computer of a run is made up, in `$RUN/<server or worker>/disk`, which its kamar reads through `KAMAR_DISK`; without
  that file it says nothing of its disk, as a kamar of before. The hour between two cleanings is kept in `go-cache-cleaned`, in its
  data folder: remove it to clean again.
- `expect` does not read what a field says: look at it in the screenshot or ask `$V api`.
- The frame asks for the window ahead of time, once, after the page: it is there before the gear is pressed.
