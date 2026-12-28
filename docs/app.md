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
- `start`, `proposals`, `other_guards` and `releases`: a task that waits for your OK to start, what
  kamar proposes, the other guards and the next releases.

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
