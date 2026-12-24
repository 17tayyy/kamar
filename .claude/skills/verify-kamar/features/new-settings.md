# The settings of the new app, in the server

The settings of the new app will be a window over it. No page draws it yet: this is what it asks of the server, all the
window shows in one answer and one setting saved at a time. The settings of today's app keep their own addresses.

## Sub-features

- `settings-window`: `GET /api/settings/window` has General, Agents and What it does alone whole, each setting with its
  value, its default, its type, its limits and its words; the names of projects, repositories and keys; how many folded
  settings are not as kamar comes; and what is wrong with kamar.yaml.
- `settings-known`: it does not wait for GitHub nor Linear: `sources` says whose each key was, and when, or `unknown`.
- `settings-one`: `POST /api/settings/one` saves one setting by its key and answers how it is now. Two at once, by it or by
  `set_setting`, are both kept.
- `settings-refused`: what kamar does not take answers its `code` and `data`, besides the words `set_setting` gives.

## How to get to it (user POV)

- The API, with a paired device; `set_setting` and `get_settings` from Claude Code.
- Today's settings, `/settings/<page>`, change the same settings and show what these save.

## Driving it with verify-kamar

Preconditions: `$V launch` and `$V doctor` all `ok`; `jq` on the computer.

- **All of it.** `$V api GET /settings/window | jq '{folded_changed, projects, sources: .agents.sources, rounds:
  (.agents.settings[] | select(.key == "rounds"))}'`: `rounds` is a `number` from 1 to 10 and `demo` is among the repositories.
- **Two at once.** Two of one block, one from the app and one from an agent on the server:
  `$V api POST /settings/one '{"key":"prompt_notes.max","value":7}' & $V mcp two-at-once set_setting
  '{"key":"prompt_notes.min_score","value":9}'; wait`. Then `$V mcp both-kept get_settings '{"query":"prompt_notes"}'` has 7 and
  9, and `$V api GET /settings/window | jq .agents.folded_changed` counts both.
- **Refused.** `$V api` hides the body of an error, so ask with `curl` and the `TOKEN` and `PORT` of the run's state file:
  `curl -s -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' --data '{"key":"rounds","value":11}'
  "http://127.0.0.1:$PORT/api/settings/one"` answers `"code":"limits","data":{"max":10,"min":1}`, and `2.5` answers
  `"code":"type","data":{"type":"number","whole":true}`; `prompt_notes.min_score` does take `8.5`.
- **By hand, another way.** Write `pull_decisions: {mode: off}` and `autostart: {fallback: attic}` in the run's `kamar.yaml`.
  Saving `pull_decisions.mode` as `"recommended"` answers `recommended` and takes the block out; saving `autostart.linear` as
  `true` is not refused for the computer that is not there, whose line stays.
- **A kamar.yaml that is wrong.** Write `rounds: [` at the end of the run's `kamar.yaml`: the window still answers, with
  `problem`, and saving answers the code `file` with the same `problem`. Take the line out and both go.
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
- Without `launch --github --linear` the run keeps no key of theirs, and both `sources` are `missing`. After a change, compare
  `kamar.yaml` with a copy from before: only the line of that setting is new.
