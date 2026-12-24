# The notices

What kamar tells the user on their devices, on a webhook and with the system's notifications: only what needs them, each
thing once, and each type with a switch of its own. Each is understood without opening kamar, and pressing it opens the
task, the pull request, the proposal, the conversation or the guard it is about.

## Sub-features

- `notice-types`: `serious` (an error in production, a secret kamar cut), `question`, `secret`, `pull`, `failed` and
  `report`, and `start`, `proposals`, `chats`, `other_guards` and `releases`. All are on by default.
- `notice-switches`: `notify.on.<type>` for each. The app at `/` switches them by kind (`tasks` is `question`, `secret`,
  `pull`, `failed`, `report` and `start`; `guards` is `serious` and `other_guards`), and a kind is on if one of its
  types is.
- `notice-pull`: a pull request of a task tells once it waits for the user and kamar has nothing left to do on it, or
  after an hour, saying then what it lacks. One that goes in on its own tells nothing.
- `notice-once`: nothing is told twice, nor after a restart; what happened while kamar was off, up to a day before, is
  told when it is back.
- `notice-webhook`: the webhook gets each with its `kind` and `group`, as always, and its `type`.
- `notice-summary`: the daily summary, off until `notify.summary` has an hour.

## How to get to it (user POV)

- Settings › Notifications (`/settings/notifications`), where each device turns them on, with the switch of each kind,
  the summary, the webhook and the system's.
- The search of Settings: each type is found by its name and leads to the row of its switch.
- Pressing a notification.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`, and a web server of this run's own on 127.0.0.1 that keeps the body of each
  POST it gets, as the webhook.

- **The webhook.** `$V api POST /settings '{"notify":{"webhook":{"url":"http://127.0.0.1:<port>/"}}}'`, and `$V api GET
  /settings` has `notify.on` with every type `true` and `notify.summary` `off`.
- **One of each.** With the worker (`$V worker`), a task that asks ([worker-end-to-end.md](./worker-end-to-end.md)) gives
  `question`, one that fails `failed`, one of a repository whose MCP server lacks its secret
  ([mcp-servers.md](./mcp-servers.md)) `secret`, and a scheduled report that came due `report`; one done by hand gives
  none. With `launch --github` ([github.md](./github.md)), a task's pull request gives `pull` once its brief and its CI
  are read.
- **One off.** `$V api POST /settings '{"notify":{"on":{"failed":false}}}'` and another task that fails: the webhook gets
  nothing of it, and still gets the next question.
- **The switches.** `$V browse notices-switches goto=/settings/notifications "expect=#opt-notify-off-tasks::"`: with one
  type off its kind is still on; pressing it turns all of them off, and `$V api GET /settings` says so in `notify.on`.
- **The search.** In `/settings`, looking for the name of a type leads to `/settings/notifications#opt-notify-off-tasks`
  or its kind's.
- **Quiet.** With nothing going on, an open app does not read `/api/status` again: kamar looks for news each minute and
  writes only when there is some.

## Gotchas

- The first time a kamar looks, what already waits counts as told: the seed's tasks give no notice.
- A pull request of the seed waits up to an hour for its checks, which only a launch with `--github` reads.
- While a page of kamar is in sight, the devices keep quiet; the webhook does not.
- A device's own push needs `ServiceWorker.deliverPushMessage`, as [the interface](./new-interface.md) says.
