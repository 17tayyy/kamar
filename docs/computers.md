# Your computers

Your computers can run tasks too, with their own Claude, clones and GitHub token, while kamar's server keeps
everything in sync and runs the rest. On each, `kamar worker connect https://kamar.example.com` asks to be
paired, which you approve on the server with `kamar pair`, and `kamar worker` runs the tasks meant for that
computer. Each task says where it runs, the server or one of your computers, and waits for that computer while
it is off; Settings says where new tasks go. You change it at any moment, on the task's page, with a right
click on it on the board or with `set_machine`: a task that runs stops and goes back to the queue there, and
one that waits has its next round there. On another computer a new agent goes on from the task's published
branch, or from the beginning when nothing of it is published.

## Connect one with a command

The command that Settings, Computers gives does it all at once, on Linux, WSL or macOS: it brings the kamar for
that system, in `~/.local/bin` or in `KAMAR_INSTALL_DIR`, with its plugin for Claude Code, connects the
computer and leaves `kamar worker` running as a service, `kamar-worker.service` of your systemd or
`dev.kamar.worker` of launchd; where it cannot, it says the command that starts it.

Only one `kamar worker` runs on a computer at a time: the desktop app leaves the one that already runs in WSL,
keeps WSL on while it does, and starts its own once that one ends. Without the app, Windows turns WSL off, and
the service with it, soon after its last window closes. *Use this computer for work*, in the app, proposes the
name WSL joined with; it connects the computer again, so it stops the one that runs, whose tasks go on with the
new connection. So does joining again with a command.

A server that runs a release has the kamar of every system: it downloads the others from that same release,
whose signature it checks, the first time one is needed, into `releases/` of its data folder. When it cannot,
it says why, and your computers of that system stay on the kamar they have.

## A task for any computer

A task can also be for any computer: the first in the order of Settings, Computers that is on, has a free slot
and takes its repository runs it, and the task is that computer's from then on. Each computer takes every
repository until you say which there; none runs tasks of one it does not take, and a new task whose computer
in Settings does not take its repository is for any of them. Kamar's server takes tasks for any computer once
you choose its repositories, or every one, or when you have no other.

## Slots and memory

A computer runs the setup and the checks of one task at a time, and gives each task's `pytest -n auto` its
share of the cores; with `memory: 10G` in its `worker.yaml`, the agents, setups and checks of all its tasks
share at most that much memory, in a systemd user slice. What goes over it dies, and kamar, out of the slice,
goes on. Settings, Computers changes how many tasks each computer runs at once and its memory limit, over its
`worker.yaml`, and its `kamar worker` takes them the next time it asks for work, with no restart. When systemd
cannot hold a computer's tasks to the limit, as without `loginctl enable-linger` for its user, they run with
none, and Settings, Computers says why and how to fix it; kamar tries again every minute.

## The disk

Each computer tells kamar, as it asks for work, how big the disk of kamar's data folder is and how much is left
on it for its user, and the server looks at its own; Settings, Computers shows both. Little is left under 20 GB or
15% of the disk, whichever is less. Settings then says so, and kamar there removes from Go's build cache, once an
hour at most, what no build used for over 24 hours, and says in its log how much that freed. Go alone keeps it
for five days. The cache is the one `go env GOCACHE` names: with no Go, with the cache `off` or on another disk,
or when the folder is a link or not a cache of Go, nothing is removed. Nothing else is, neither Docker's, nor
other tools' caches, nor worktrees.

When that was not enough and under 8 GB or 6% of the disk is left, whichever is less, the computer gets no new
tasks and no checks of pull requests, and prepares no worktrees ahead. What it runs goes on to its end and is
published, and open conversations go on. A task for any computer goes to another with room; one that is that
computer's waits, and its page says why. An urgent notification tells you once, and a notice in the inbox says how
much is left. Free some space on that computer, such as from old Docker images: with 12 GB or 9% free, whichever is
less, it takes work again by itself and the notice goes. This is apart from your own pause: either is enough to stop
it, and room coming back does not start one you paused.

## An account of its own

With `claude_config: ~/.claude-agents` in a computer's `worker.yaml`, its agents and Remote Control run with
the Claude Code configuration and login in that folder, as `CLAUDE_CONFIG_DIR`, so they can spend another
account's plan than the one you use yourself on that computer. With `chat_claude_config: ~/.claude-chats`
besides, the sessions you open on it from the Claude app, with Remote Control, run with the account in that
folder and its tasks with the other, so that each spends its own plan; `~/.claude` is Claude Code's own.
Settings, Claude accounts sets that folder for each computer, over its `worker.yaml`, and its button signs
in to the account there: it opens Claude's page and takes the code the page gives, with no terminal.

kamar reads the plan's usage of both accounts every 15 minutes, and the interface shows each by its name; only
that of the tasks holds the queue. When the account changes, Remote Control starts again with the new one.
With no folder, everything runs with the one account.

## The Claude accounts of each computer

In the app, Settings, Claude accounts lists the accounts each computer and kamar's server have signed in to
(`~/.claude` and each `~/.claude-*` folder with Claude Code's login), with how much of each plan is used and
when it starts over. One click sends a computer's tasks to another of its accounts and another click the
sessions you open on it from the Claude app, with no restart: a task's round in flight ends with the account
it started with, and its next step runs with the new one, in the same session. "The one with the most room"
has kamar move them on its own to the account with the most room left in its plan, and, on a tie, to the one
that starts over first; "Sign in to another account" signs in there in a folder of its own, which nothing
uses until you choose it. The MCP tool `set_account` does the same, and for the server so does
`claude_config` in `kamar.yaml` (a folder, or `auto`). Each computer starts no new task while the plan of
the account its tasks spend is at the limit, whatever the plans of the others.

## When a computer stops

`kamar worker` also keeps what it says in `~/.local/state/kamar/worker.log`, or under `XDG_STATE_HOME`, on
Linux, WSL and macOS: when it started and stopped and why, and each task; at 5 MB it starts another and keeps
the last four beside it. When a computer stops its `kamar worker`, as when it shuts down or restarts or a spot
instance is taken back (SIGTERM), the tasks it ran go on there by themselves, each in its own session, once it
is back. A new one whose agent had not started yet starts anew, once; it waits for you instead when its
planner had already made its task, or when no agent had heard yet what you told it. If an agent had worked
there and the computer could not say so, as with no network, what it did stays in a local branch,
`kamar-aside/<task>/<commit>`, which the new agent is told of. Stopping it by hand, with Ctrl-C or Cancel them
and stop in the desktop app (SIGINT), cancels them. A task the server handed a computer in an answer that
never got there has not started: it is handed again the next time that computer asks for work, or waits in the
queue when it has no room for it.
