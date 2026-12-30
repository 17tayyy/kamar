# The server

## Deploying it

`KAMAR_DEPLOY_SSH=<user@host> make deploy` updates a server that runs kamar as the systemd service `kamar`. It
refuses a tree with uncommitted changes, runs `go vet` and `go test`, and asks the server for the tasks
running anywhere, the server or your computers: while there are some, it lists them and where they run, and
stops. Then it runs `make server`, looks at the tasks again in case one started meanwhile, checks the
service's data folder has its `kamar.db`, installs the Linux binary where the service starts it from, the path
of its `ExecStart`, and those of `build/dist/` in the `dist` folder of the service's data, owned by its user
(the binary only when its folder is the user's too; elsewhere it stays root's, and kamar cannot update itself
there), restarts the service, and checks it is active and that its process says the version just built. It
refuses an `ExecStart` whose program is not `kamar`. If a step fails it stops and says which.

- `WAIT=1` pauses the queue instead of refusing, waits for the running tasks to end, deploys, and resumes the
  queue at the end, also when the deploy fails; a queue that was paused already stays paused.
- `FORCE=1` deploys without looking at the tasks.

The ssh user needs `sudo` on the server; it asks for a password when you run it at a terminal. The first
deploy onto a kamar older than `kamar tasks --running` and `kamar pause --status` cannot look at the tasks:
check them with `kamar tasks` there and deploy with `FORCE=1`.

## Memory

On the server, the agents run with `oom_score_adj: 500`, so that when memory runs out the
kernel kills them before kamar serve, and so do they on your computers. With `memory: 4G` in `kamar.yaml`, or
in Settings, Computers, the agents, setups and checks of the server's tasks share at most that much, in the
slice of the systemd user manager of kamar's user, which `sudo loginctl enable-linger <user>` keeps running
for a service.

## The disk

The server watches the disk of its data folder as [each computer](computers.md#the-disk) does its own, and with
little left cleans Go's build cache. With no room it starts none of its own tasks nor checks until there is again;
kamar itself, its web and your other computers go on.

## It updates itself

With `update: {on: true}` in `kamar.yaml`, `kamar serve` looks every five minutes for a newer kamar and
installs it. `update.channel` says from where:

- `releases`, the releases `v*` of `17tayyy/kamar` that `install.sh` installs, for Linux and macOS on amd64
  and arm64, prereleases aside. Before it downloads any program it checks, as `install.sh` does but with no
  `cosign` to install, that `release.yml` of that repository signed the release's `SHA256SUMS` at its tag or
  on `main`, and that they name its version. It installs nothing whose signature or sums do not hold, and
  never tries that release again. Sigstore's keys, which it brings up to date from
  `tuf-repo-cdn.sigstore.dev`, stay in `sigstore/` of the data folder.
- `main`, each build of `main` that CI published as a prerelease `build-<version>` once its checks passed (or,
  while there is none, the newest green run that kept the build as an artifact, as CI did before). It is only
  for Linux on amd64, and carries `SHA256SUMS` but no signature.

Left out, kamar goes on from where the one that runs came: a release takes the releases, and a build of
`main`, or a kamar that updated itself to one, goes on with `main`, as does one with `update.branch` set.
Either way it installs only what comes after the version that runs. A release does not carry the desktop app
for Windows, which a server on `main` offers. `repo`, `branch` (of the builds), `every` and `wait` change
where and how often it looks.

It waits only for what a restart of `kamar serve` cuts: the tasks that run on the server itself, and what
the server is doing, such as a merge, a publication or a summary. The tasks of your computers go on there
while it restarts and report to it once it answers, so they hold nothing, and your computers keep taking
tasks all along. When something still runs on the server after `wait` (30m by default), the server starts no
task of its own, saying why, for up to `max_hold` (15m by default, also in Settings, General); past that it
goes on, and the update waits until nothing runs there. It cuts nothing. The `status` tool of `kamar mcp`
says which version waits, for what, and since when the server is held. Then it downloads the new version,
checks it against its `SHA256SUMS` and that its kamar says the version expected, puts `dist/` in the data
folder and the new kamar in place of its own program, keeping the one before as `<program>.prev`, and runs
it in its stead. The new kamar lets the server start its own tasks again once it answers.

Your computers follow it. One whose kamar is older than the server's, on a system the server has kamar for,
takes no new tasks, also on the first time it asks after starting: it ends those it runs, updates and goes on.
Its tasks, and those you start there, wait in its queue meanwhile, and the app shows it as updating. It waits
so for up to `update.machine_hold` (1h by default, also in Settings, General); past that it takes tasks again
and updates as soon as it is free.

The kamar before watches the first start of the new one, which runs as its child: when the new program cannot
run, ends before it answers, for whatever reason, or takes over ten minutes, the one before puts itself back,
with its `dist/`, and serves again, with nothing needed of the new one or of what runs the service. The new
one is never installed again. While the one before closes, the new one waits as `<program>.next`, and only its
watcher puts it in place. So a kamar told to stop in the middle of an update, or killed before the new one
starts, leaves the one before in place, which installs the new version later. Only a power cut in that first
start, or a SIGKILL of both, leaves a new version in place that nobody has seen serve. The watcher,
`kamar watch-update`, stays as the main process of the service until the next restart. This has been tried on
Linux, under systemd; on macOS, under launchd, it builds but nobody has tried it. From then on the new version
looks after itself while on trial: when it does not answer within two minutes, or starts a fourth time in a
row without staying up, as when systemd restarts it again and again, it gives way to the one before too. The
log says `updated itself to …` and `rolled back to …`; Settings, General says the version that runs and which
ones did not work out. `update.json`, in the data folder, keeps the same.

The releases of a public repository need no GitHub token. `main` does: one that reaches the repository with
Contents set to read, for the prereleases (and Actions set to read while it still takes artifacts). Either way
kamar has to write where its program is: a kamar in `/usr/local/bin`, owned by root, only says so. Install it
where the service's user writes, such as `~/.local/bin/kamar`, and point the service's `ExecStart` to it.
`update.api` points it at another address that stands for GitHub's API, which gets no token, as tests do.
