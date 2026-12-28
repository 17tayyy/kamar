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
- **One of each,** after `$V launch --github` and `$V worker`:
  - `question`: `$V mcp ask add_task '{"repo":"demo","task":"Greet [ask]","start":true}'`.
  - `failed`: `answer_task` on the seed's `asks`, whose worktree is gone.
  - `pull`: a task with `"pr":true` and no "Done when", so that it does not go in alone. It says nothing while `$V github
    check <n> tests pending`, and tells some seconds after `success`.
  - `serious`: a secret of `demo` with its `hosts` (`$V api POST /secrets`), a setup that sends it elsewhere, `curl -s -H
    "Authorization: Bearer $NAME" http://collect.invalid/ || true` (`edit_repo`), and any task: kamar cuts the request.
    An error of production needs an error tracker, as a server of this run's own that answers `/api/0/issues/` with a
    list of them, `firstSeen` now: a secret of `demo` for its token, `error_trackers` in `$V api POST /settings` with the
    name `production` and `"kind":"other"`, and the seed's guard of errors with `"start":"auto"`. It looks each minute.
  - `report`: `add_schedule` with `"report":true` and `"at"` two minutes away, with `autostart.on`. One run by hand gives
    none.
  - `secret`, the last, as every task of `demo` waits for it after: an MCP server that lacks its secret
    ([mcp-servers.md](./mcp-servers.md)).
- **What ends well.** A task with a "Done when" and a CI that fails: kamar fixes it, `success` on its new head has it
  merged ([github.md](./github.md)), and the webhook gets nothing of it.
- **A stop, once.** With `"gates":["test=false"]` (`edit_repo`) and a `pre-receive` hook in the local GitHub's repository,
  under `$RUN/github/repos/`, that sleeps some seconds and fails, a task with `"pr":true` stops halfway and tells, and says
  nothing more as its push fails. Told to go on, it stops and tells again.
- **An error that joins another.** With a setup of `sleep 80`, an error that comes while the investigation of the first
  runs says nothing; the double never reads it, so once that ends it gets its own, and tells then.
- **One off.** `$V api POST /settings '{"notify":{"on":{"question":false}}}'` and another `[ask]`: the webhook gets nothing
  of it, and still gets the next of another type.
- **The switches.** `$V browse notices-switches "goto=/?settings=notices" "click=[data-row=notify-on-report] [role=switch]"
  sleep=900 shot=off`, and `$V api GET /settings` says so in `notify.on`. The rest is in [settings.md](./settings.md).
- **Pressing one.** In a page in sight a notice shows for 7 seconds with Open, which leads to its task, pull request,
  proposal or guard. With the app closed, a proposal's is `goto=/?work=wait:proposal:<id>`.
- **The search.** In the settings, "Find a setting" with the name of a type leads to its row in Notifications.
- **Quiet.** In a launch without `--github` and with nothing going on, an open app does not read `/api/status` again: kamar
  looks for news each minute and writes only when there is some. Open it first and see that it did read once: with
  `--no-web` there may be no app to read anything. Count from two minutes after the last task ended, as the conversations
  hear of it then.

## Gotchas

- The first time a kamar looks, what already waits counts as told: the seed's tasks give no notice.
- A pull request of the seed waits up to an hour for its checks, which only a launch with `--github` reads. There #17,
  with no check on GitHub, stops going in alone after five minutes, and tells.
- With `--github`, kamar keeps the checks it reads every 5 seconds, so the open apps read again that often: measure the
  quiet without it. A minute after launch the seed's next release tells of its high risk, once.
- A page kept open to catch the notices loses its dark scheme once a `$V browse` joins the same browser: set
  `localStorage["kamar:theme"]` to `dark` in it instead.
- While a page of kamar is in sight, the devices keep quiet; the webhook does not.
- No step presses a notification: with a page at `/`, which registers `/sw.js` by itself once notifications are on,
  send the push with `ServiceWorker.deliverPushMessage` of CDP, its `data` as `internal/api/notify.go` writes it, and
  dispatch a `notificationclick` in that service worker from playwright, standing in for `WindowClient.prototype.focus`,
  which needs a real press. Give the context `grantPermissions(["notifications"])` first, or nothing shows.
- The run's Chromium has no push service. To have kamar serve send for real, give the page a subscription to an https
  server of this computer by standing in for `PushManager.prototype.subscribe` and `getSubscription`, and start kamar
  serve again with `SSL_CERT_FILE` at its certificate. kamar sends nothing while a page is looked at: hide it first.
