# The app

`kamar serve` also serves kamar's interface and its API, on `127.0.0.1:7473` by default (`--listen`): what
needs you, the tasks with their agents at work, the pull requests with their briefs, what kamar finished, what
it does on its own, the brain, how each agent does, and the settings. Build kamar with it inside with `make`
(it needs Node and pnpm for `ui/`). Links to older addresses of kamar's pages, such as those of pull requests
to a task's evidence, still open their page. Open it from:

- **The desktop app**, in `app/`: a window on that interface with an icon in the tray, built with
  [Wails](https://wails.io). `make app` builds it for Windows. It speaks the language of Windows, English or
  Spanish, and opens where you left it.
- **A browser or a phone**, at kamar serve's address. On a phone, add it to the home screen; on a Mac, open it
  in Safari and choose File, Add to Dock.

Over HTTPS, or on the computer kamar runs on, each device keeps the interface of kamar's version and the last
it showed, so the app opens at once, and also while kamar does not answer. It catches up by itself once kamar
does. A kamar built without a version keeps nothing.

Every device pairs once: it shows a code, and `kamar pair <code>` at a terminal of yours approves it.
`kamar devices` lists them and `kamar devices rm <id>` unpairs one.

## Notifications

Kamar notifies you when something needs you: turn it on per device in Settings, Notifications. Each type of
notice has a switch of its own, `notify.on.<type>`, all on by default:

- `serious`: a new error in production, one that came back or one that shot up, and a secret kamar cut because
  it was going where it should not.
- `question`: a task asks you or leaves you a decision. `secret`: it waits for a secret only you have.
- `pull`: a pull request of a task waits for your OK, with the open decisions of its brief. It tells once
  kamar has nothing left to do on it (its brief, its checks, a red CI or a clash it fixes on its own), or
  after an hour, and again only if you have its task go on.
- `failed`: a task failed, was left undone, stopped halfway or went back to manual, and why.
- `report`: a report is ready, one you asked for or the one of a scheduled task or a guard. Not that of a
  scheduled task you ran by hand, nor an investigation of an error you asked for, which told you with its
  question.
- `start`, `proposals`, `chats`, `other_guards` and `releases`: a task that waits for your OK to start, what
  kamar proposes, a conversation that asks you, the other guards and the next releases.

What ends well tells nothing: a pull request that goes in on its own, a task with no pull request nor report,
or a CI that passes when run again. Each thing tells once, also after a restart. The webhook gets the type as
`type`, and as `kind` and `group` the kind it belongs to: tasks is `question`, `secret`, `pull`, `failed`,
`report` and `start`, and guards is `serious` and `other_guards`. The daily summary is off until you give it
an hour in `notify.summary`.

A phone or a browser gets them even with kamar closed, through its push service (Apple's, Google's or
Mozilla's), encrypted for that one device so the service cannot read them; the desktop app shows them while it
runs. While you look at kamar on one device, the others keep quiet. On an iPhone, add kamar to the home screen
first and turn notifications on from there.

## From a phone or from anywhere

A phone needs kamar over HTTPS, for the home screen app and notifications. The simplest way keeps kamar
private to your own devices: [Tailscale](https://tailscale.com) on the machine kamar runs on and on the phone,
then `tailscale serve --bg 7473` on that machine, and open the `https://<machine>.<tailnet>.ts.net` address it
gives on the phone. kamar trusts what a proxy on its own machine says of the address the browser used, so it
needs nothing else.

To reach kamar from anywhere without a VPN, run it on a server behind a Cloudflare tunnel with Cloudflare
Access in front, and tell kamar which Access application that is:
`kamar serve --access-team <team>.cloudflareaccess.com --access-aud <audience tag>`. kamar then checks the
token Access signs for every request and answers nothing else, so it stays closed if the tunnel is ever left
open; `--access-email` narrows it to you even if the Access policy lets in more, and `--access-service` lets
in the service tokens of your computers.

## The desktop app on Windows

On Windows, Settings, General offers the desktop app for download. Opened once, it installs itself for you, without
asking for an administrator: in the Start menu and among your apps, starting with Windows in the tray. It
updates itself from kamar's server, which carries the latest one when built with `make server`; the page
downloads it through Access and the app checks its SHA-256 before putting it in place. When the app runs tasks
on its computer, the update waits for them: kamar worker takes no new ones and stops once those it runs end,
and only then does the app update.

Once it connected to a server, the app opens on it right away with what the device keeps, whether kamar
answers or not; Change server… in the tray asks for another. The device keeps it only over HTTPS or from a
kamar on the same computer. On a computer whose tasks it runs, the notifications of Settings, Notifications
come from Windows also with its window closed, and pressing one opens what it is about; while you look at
kamar in the app, only its page shows them.

## The changes of a task

While a task runs, wherever it runs, its Changes tab shows what its worktree changes over its base, new files
included, and updates itself: the computer looks every `live_changes.every` (5s) and sends it only when it
changed, with at most `live_changes.max_mb` (2) MB of diffs, the files written last first; past that, and for
binary files, only the name and the lines go. `live_changes.off: true`, or Settings, General, turns it off.

The Changes tab of a task or a pull request draws the lines near the screen first and the rest while the
browser is idle. It comes with the files that match `diff.generated` closed (globs, by default lockfiles,
snapshots, minified, vendored and built files), and any file of more than `diff.fold_lines` lines of diff (600
by default, 0 for none) behind a button; Settings, General changes both.

## Conversations through the API

kamar has no chat of its own, and its app shows none. For an app of yours, its API (`/api/chats`) holds
conversations with Claude Code itself: your own Claude Code, with your settings, plugins and MCP servers, in
your home folder or in one of kamar's repositories: its folder when it is one on that computer, or a worktree
of its own when you ask for one (`worktree`, and `base` for a branch other than the default one), on the
branch `kamar/chat-<id>`; a repository that is no folder there always gets one, of kamar's clone. Archiving
the conversation takes its worktree away when it holds nothing that is only there, and otherwise leaves it and
says what it holds. Each conversation says whether it is in a turn (`answering`), waits for you to answer a
permission or a question (`waiting`), or neither (`idle`, or `closed`). What you say in the middle of a turn
waits in its queue and goes when the turn ends, unless you take it out or send it at once, which stops the
turn; when a turn fails or you stop it, the queue waits until you say something more. What you say while an
archived conversation's worktree is taken away waits there too, for the moment that takes.

A conversation with a worktree of its own says which files each turn changed there, committed or not, with
their diffs at `/api/chats/<id>/changes/<seq>`, and what it all changes over its base branch at
`/api/chats/<id>/changes`: up to 300 files, and how many more. What a subagent of Claude Code's does comes
under the call that launched it, with what it writes only for an app that asks with `?subagents=1`, and the
tasks of kamar a conversation makes are listed at `/api/chats/<id>/tasks`.

A conversation runs on one of your computers when one has a free slot, where it takes that slot, or else on
the server, in up to `chat.server_slots` at once (2 by default). It starts in the permission mode
`chat.permission` says (`auto` by default), asks you each permission Claude Code would ask, and its questions
(AskUserQuestion) as a choice of options, with a notification unless `notify.on.chats` is off; kamar never
answers one for you. It stops its Claude Code after `chat.idle` (30m) waiting for you, to go on in the same
session with your next message. You choose its `model` and `effort` when it starts, and change them later
(`POST /api/chats/{id}/model`), from Claude's next answer on, with an empty one for Claude Code's own; the
conversation keeps those Claude Code says it goes on with; `GET /api/chats/commands` lists the commands and
skills it takes with a slash, where the conversation `chat` runs or where a new one on `repo` would. If the
computer it runs on goes off in the middle, the conversation goes on on the server from a summary of it.
