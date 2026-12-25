# The settings of the new app

A window over the page the user is at, with nine sections in three groups. General, Notifications, Devices, Agents, What it does
alone and Connections are whole; Projects, Claude accounts and Computers lead to their page of before, inside the new frame. All it shows comes in one answer, and each setting is saved
alone. Today's app keeps its settings as pages, at their own addresses.

## Sub-features

- `settings-over`: the gear, More on a phone and `Ctrl ,` open the window over the page; the X, a press outside, Escape and Back
  close it. The address is that of the page with `settings=<section>`, and a reload leaves both as they were.
- `settings-moved`: the addresses of before open the window over the board, at the section of the setting they point at.
- `settings-save`: a press is saved at once and what is written as its field is left, also by closing the window; what kamar
  does not take goes back, with why.
- `settings-find`: "Find a setting", and the search of the app, find each by its name or its sentence, the folded ones too, and
  projects, repositories and keys by their name.
- `settings-fold`: what hardly anyone touches is folded, with how many there are and how many are changed.
- `settings-notices`: whether this device gets notifications and what can be done, a switch for each type, the morning summary
  with its hour, and folded the other types, the next releases, the webhook, the system's notifications and the contact.
- `settings-devices`: this one, the others and the computers, each removed with Undo, and how to add another.
- `settings-connections`: GitHub, Linear and the error trackers, each opening inside at `settings=connections/<name>`: the
  account, the keys by owner, the label, how often it looks, and each tracker with the alert of its guards.
- `settings-tracker`: `POST /api/settings/tracker` adds one (`tracker`), changes the one called `was` or removes it (`remove`), and
  leaves the others.
- `settings-window`: `GET /api/settings/window` has those six sections whole, each setting with its
  value, its default, its type, its limits and its words; the version, the desktop app and the percent of the plan that stops
  the queue; the names of projects, repositories and keys, and of the settings of the other sections; how many folded
  settings are not as kamar comes; and what is wrong with kamar.yaml.
- `settings-known`: it does not wait for GitHub nor Linear: `sources` says whose each key was, and when, or `unknown`.
- `settings-one`: `POST /api/settings/one` saves one setting by its key and answers how it is now. Two at once, by it or by
  `set_setting`, are both kept.
- `settings-refused`: what kamar does not take answers its `code` and `data`, besides the words `set_setting` gives.

## How to get to it (user POV)

- The gear at the foot of the bar, "Settings" in More on a phone, `Ctrl ,`, or a setting in the search.
- `/settings/<page>` of before: `language`, `appearance`, `server`, `app`, `chat` and `inbox` open General, `factory` What it does
  alone, `agents` Agents, `notifications` Notifications, `devices` Devices, and `github`, `linear` and `errors` their connection. `/settings/agents?view=week` and `?agent=<id>` are still pages, as are `brain` and `performance`.
- `set_setting` and `get_settings` from Claude Code change and read the same ones.

## Driving it with verify-kamar

Preconditions: `$V launch` and `$V doctor` all `ok`; `jq` on the computer. Each journey starts in today's app: `$NEW` below is
`goto=/ 'click=[role=switch]' 'wait=[data-frame=new]'`. `[data-section=<id>]` are the sections, `[data-row=<key>]` the rows, with
`-` for each `.` of the key, `[data-fold]` the fold and `[data-hit="<key>"]` what the search finds.

- **Over two pages.** `VK_SIZE=1440x900 $V browse settings $NEW goto=/pulls 'click=[data-opens-settings]' 'wait=[data-row=look]'
  'url=/pulls?settings=general' sleep=400 shot=general 'click=[data-section=agents]' 'wait=[data-row=rounds]' sleep=200
  shot=agents press=Escape 'gone=[data-settings]' url=/pulls goto=/tasks press=Control+, 'url=/tasks?settings=general'
  'click=[data-section=auto]' 'wait=[data-row=pauses]' sleep=200 shot=auto 'click=[data-close]' url=/tasks`.
- **A folded one, and one of each type.** `$V browse settings-save $NEW 'goto=/pulls?settings=general' 'fill=[aria-label="Find a
  setting"]::how closely' sleep=200 shot=found 'click=[data-hit="prompt_notes.min_score"]' 'wait=[data-row=prompt_notes-min_score]'
  sleep=300 shot=marked 'fill=[data-row=prompt_notes-min_score] input::7.5' press=Enter 'click=[data-row=learn] [role=switch]'
  'fill=[data-row=librarian-at] input::05:30' press=Enter 'click=[data-row=agents-task-effort] button' press=ArrowDown press=Enter
  'click=[data-row=agents-task-model] button' 'click=[role=menuitemradio]:has-text("Other")' sleep=300
  'fill=[data-row=agents-task-model] input::claude-opus-9' press=Enter 'click=[data-row=pull_decisions-kinds] button >> nth=2'
  'click=[data-section=general]' 'fill=[data-row=strange-zone] input::Europe/Lisbon' press=Enter 'click=[data-fold]'
  'fill=[data-row=chat-idle] input::45m' press=Enter 'fill=[data-row=generated] textarea::**/a.lock' 'click=[data-settings] header
  h1' sleep=600 shot=duration 'goto=/pulls?settings=agents' 'wait=[data-row=rounds]' shot=after`. Then `$V api GET
  /settings/window | jq '[.general, .agents, .auto | .settings[] | select(.changed) | {key, value}]'` has them.
- **A model left unwritten.** `'click=[data-row=agents-task-model] button' 'click=[role=menuitemradio]:has-text("Other")' sleep=400
  shot=other 'click=[data-settings] header h1' 'wait=[data-row=agents-task-model] button'`: the field has the focus once the list
  closes, and left with nothing written it is the list again. On a phone too, which has no Escape.
- **From what was found to a section.** `'fill=[aria-label="Find a setting"]::diff' 'wait=[data-hit]' 'click=[data-section=general]'
  'expect=[data-settings] h1::General'`; and with something found, `press=Control+k 'fill=[role=combobox]::how closely a note'
  sleep=500 press=Enter 'expect=[data-settings] h1::Agents'`. "Guards" and "Scheduled" lead to `/schedules`, and "GitHub" to its connection.
- **Notifications.** `$V browse settings-notices $NEW 'goto=/pulls?settings=notices' 'wait=[data-row=device]' sleep=400 shot=notices
  'click=[data-row=notify-on-report] [role=switch]' 'click=[data-row=notify-summary] [role=switch]'
  'fill=[data-row=notify-summary] input::08:15' press=Enter 'click=[data-fold]' sleep=300 shot=folded
  'click=[data-row=notify-webhook-url] [data-do=write]' 'fill=[data-row=notify-webhook-url] input::https://hooks.example.com/a/b'
  'click=[data-row=notify-webhook-url] [data-save]' 'expect=[data-row=notify-webhook-url]::hooks.example.com' sleep=300 shot=webhook`.
  Then `.notices.settings` of `$V api GET /settings/window` has them and no `/a/b`. `[data-taking]` says how this device is. The
  browser of a run has no push service: the other states need a script over its CDP that gives `Notification.permission`,
  `navigator.serviceWorker.register` and the `push` of the answer, and `[data-do=try]` works in `open`.
- **Devices.** The run has one, and `kamar pair` does not run under an agent: add another to the run's store with
  `store.AddDevice` from a small program of your own, then `'goto=/pulls?settings=devices'
  'wait=[data-add]' shot=devices 'click=[data-row^=device-] [data-do=remove]' shot=removed 'click=[aria-live=polite]
  button:has-text("Undo")' shot=back`. Without Undo it goes 5 seconds later: end with `sleep=6000`.
- **Connections.** With `launch --linear`: `'goto=/pulls?settings=connections' 'wait=[data-connection=linear]' shot=connections
  'click=[data-connection=linear]' 'click=[data-row=key-linear] [data-do=write]' 'fill=[data-row=key-linear] input::<the key of the
  local Linear>' 'click=[data-row=key-linear] [data-save]' sleep=800 shot=linear 'click=[data-row=key-linear] [data-do=remove]'
  sleep=6000 'click=[data-back]' 'click=[data-connection=errors]' 'click=[data-do=add-tracker]' 'fill=[name=name]::production'
  'fill=[name=url]::https://errors.example.com' 'fill=[name=secret_name]::ERRORS_TOKEN' 'click=[data-tracker-form] [data-save]'
  'wait=[data-row=tracker-production]' shot=tracker`. A guard's alert is seeded in `flags`, as in the recipe of the guards. The
  local Linear takes any key: one that is refused is tried with `launch --github`, adding a key at `[data-row=key-new]`.
- **Back from GitHub.** `'goto=/pulls?settings=connections/github&github=connected'`: the address loses `github=`, and a notice says
  whether GitHub is connected, which without an account it is not. With `launch --github`, `[data-row=github] [data-do=connect]` goes to
  `/api/github/start?state=<state>`; `/api/github/created?state=<state>&code=x` then fails, and its link leads back to the window.
- **Refused.** `'fill=[data-row=rounds] input::11' press=Enter 'expect=[aria-live=polite]::between 1 and 10' sleep=300 shot=refused`: the
  field says what it said.
- **Half written.** `'fill=[data-row=strange-language] input::Port' 'click=[data-close]' 'gone=[data-settings]'` saves it; with `press=Escape`
  in the place of the click it is not saved and the window stays.
- **Nothing found.** `'fill=[aria-label="Find a setting"]::zzz' 'wait=[data-none]' shot=none`.
- **One request.** `'within=[data-row=rounds]::1000'` at `/pulls?settings=agents` draws it with what the device kept; in the log of the
  browser the only path of `/api/settings` is `/api/settings/window`.
- **The phone.** The same with `VK_SIZE=390x844 VK_TOUCH=1`, and `'click=[aria-label="Open the sidebar"]'` before the switch of
  `$NEW`: `'click=[data-pop-opens=more]' 'click=[data-pop] [data-opens-settings]' 'wait=[data-settings=all]' shot=list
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
- **Today's page.** `$V browse settings-today goto=/settings/factory 'wait=#opt-rounds input' sleep=400 shot=factory
  'fill=#opt-rounds input::6' press=Tab sleep=1200 shot=changed goto=/settings/brain sleep=400 shot=brain`, and again with
  `VK_SIZE=390x844 VK_TOUCH=1`: they show what was saved, and what is changed there is in `get_settings`.

## Gotchas

- `$V mcp` on the server is a kamar of its own that writes the same `kamar.yaml`: the open apps hear of it in some seconds.
- Today's page reads the settings again at most every 20 seconds, and saves a whole block as it last read it: what an agent
  changes in that block meanwhile is lost there, and typing the number the page still shows saves nothing.
- `value` is what is saved, so it is empty where kamar.yaml says nothing, as in `linear.every`; `default` is beside it.
- In this answer the secret an error tracker reads with is `secret_name`; for `set_setting` it is still `token`.
- `.notices` has no `notify.off`, as each type has its switch, and the value of `notify.webhook.url` is only its server.
- The accounts GitHub is connected on are `null` until it first answers, and a key just saved says whose it is at once.
- Without `launch --github --linear` the run keeps no key of theirs, and both `sources` are `missing`: the rows about their
  issues say so, with a link. After a change, compare `kamar.yaml` with a copy from before: only the line of that setting is new.
- `autostart.fallback` is of Computers, so `/settings/factory#opt-autostart-fallback` still opens its page of before.
- `expect` does not read what a field says: look at it in the screenshot or ask `$V api`.
- The frame asks for the window ahead of time, once, after the page: it is there before the gear is pressed.
