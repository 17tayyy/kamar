# Configure kamar

What follows is in the app's settings, in `kamar.yaml`, or in both. `kamar.yaml` lives in kamar's config
folder: `~/.config/kamar` on Linux and `~/Library/Application Support/kamar` on macOS.

## GitHub

The simplest way is to connect it in the app, in Settings, Connections, GitHub: you approve kamar's app there
for the accounts you choose, with no token.

With a token instead, it goes in `github-token` in kamar's config folder (`~/.config/kamar` on Linux,
`~/Library/Application Support/kamar` on macOS), readable only by you (`chmod 600`): a fine-grained token with
Contents and Pull requests set to read and write, and Issues too, to read, or to read and write for kamar to
create the ones you approve. kamar never puts it in an agent's environment, but an agent runs as your user and
can read the file: see [security](security.md#what-an-agent-can-reach).

### GitHub Enterprise

With a GitHub Enterprise, say where it is before connecting it, in Settings, Connections, GitHub, or in
`kamar.yaml`:

```yaml
github:
  web: https://github.example.com   # where you open it; github.com unless set
  # api: https://github.example.com/api/v3   # only when its API is somewhere else
```

kamar then clones, pushes and opens pull requests only there, and your computers with it. It works with one
GitHub at a time, and Settings does not change the address while kamar is connected or keeps a token, so that
none reaches another GitHub: disconnect it and remove its tokens first. Connecting again registers an app on
the new one. kamar's own builds still come from github.com, with no token.

## kamar.yaml

For more than one task, leave `kamar serve` running and pick your repositories in the app: adding a project
there lists the git checkouts in your home folder and the repositories your access to GitHub reaches, so kamar
can run on a server with none checked out, and Settings changes them later, along with Linear and the keys. It
runs queued tasks a few agents at a time, waits when the Claude plan nears its limits, takes GitHub and Linear
issues that carry the `kamar` label, and follows every pull request and release of those repositories. The app
keeps all of it in `kamar.yaml` in the same folder, which you can also write by hand; kamar reads it again
when it changes. An agent changes one of kamar's own settings with `set_setting`, once you agree: it saves
that one alone, over what the file has at that moment, as the app's settings do, so two saved that way at once
are both kept; what the app changes of a repository, such as one of its checks, goes alone too. The file looks
like this:

```yaml
repos:
  - source: ~/code/myproject      # a checkout, or a URL git can clone
    gates: ["go vet ./...", "go test ./..."]
    release:
      tags: "v*"                  # or branch: main: what reaching production means
      sections: ["Steps to deploy"]   # optional: sections of each PR's description to show
      files: ["scripts/**"]           # optional: files each PR touches to show
      on_merge: true              # optional: each merge ships once its CI passes; no next release
      notify: false               # optional: no notices of its next release
notify:
  off: [report]                   # the types of notice that are off; none by default
  summary: "09:00"                # when the daily summary comes; none by default
  release:                        # notices of what main has not deployed; these are the defaults
    day: mon                      # each week on this day, or off
    at: "09:00"                   # at this time, in strange.zone
    pulls: 10                     # once past this many pull requests, until the next release; 0 for never
    days: 7                       # once its oldest pull request waited longer; 0 for never
```

## Checks

The checks of a repository, its `gates`, are the commands that judge each change. Each round of a task passes
those its repository has as the round starts, so a change of them reaches the tasks made before it, and so
does the check of a task's open pull request when its base moves. A task made with `kamar add --gate` keeps
its own.

## Projects

Repositories group into projects, such as a product with its backend and its frontend; a new one goes to the
project named after the folder it lives in. Pick a project in the sidebar to see only its work. Each project
can sign its commits with an author of its own.

A project can also name the people whose pull requests kamar reviews in all its repositories
([how](usage.md#reviews-of-your-teammates-pull-requests)):

```yaml
projects:
  - name: Acme
    reviews_of: [ada, bob]        # their GitHub logins; nobody by default, and never a bot
```

Reviewing a pull request runs its code on your computers, without the project's secrets: choose only people you
would let do that. How long kamar waits after the last commit and how many times a day it reviews one are those
of the briefs, `brief_wait` and `briefs_per_day`.

## The summary of each day

Once each day is over, an agent writes in the history what it was about, with its works by topic and each of them in a
sentence. That is one run of Claude a day on your plan, with the model of `agents.briefs`, once the plan lets agents start.
It is written only of yesterday, or of the day before when the plan had no room for it; of any other day you ask for it in
the history. To have none written by itself:

```yaml
day_summary: {off: true}
```

It is also in Settings, Agents, "Sum up each day". Without it the history has the same works by project.

## Where issues come from

A repository's issues come from GitHub, or from Linear when it names a team under `linear:`; `issues: github`
or `issues: linear` under it in `kamar.yaml`, or "Where its issues come from" in its settings, says it
outright. Left unsaid, the app lists those of both places, and the label and the reports go by the team. An
open issue on GitHub with the `kamar` label becomes a task in the backlog, once; kamar writes nothing on the
issue, and merging the task's pull request closes it. `github:` in `kamar.yaml` changes the `label`, how often
kamar looks (`every`, `2m` unless set) and whether a planner turns the issue into the task first (`plan`), as
`linear:` does for Linear. That planner reads the issue with its comments, and reads both again when the task
starts; on a public repository, where anyone may write on it after the label, the task keeps the text of when
kamar took it. `autostart.github` has these tasks come in automatic, as `autostart.linear` does Linear's:

```yaml
github:
  label: kamar
  every: 2m
repos:
  - source: https://github.com/acme/api.git
    issues: github              # or linear; left out, linear if it has a team there
```

When a task from a Linear issue starts, a planner that only reads, with no network, first turns the issue and
its comments into a task for an agent: why, what to do, when it is done with the proof of each point, what
stays out and what is decided. It shows on the task's page and goes to the issue as a comment. An issue that
needs a decision of yours, contradicts itself or is done already waits for your answer instead, with its
questions on the issue too. `plan: false` under `linear:` in `kamar.yaml` takes issues as they are.

## Secrets

A repository's secrets, in its keys in Settings, Projects, or with `kamar secrets set`, reach its tasks as
environment variables: the agent, the setup and the gates. Kamar hides their values in what it keeps, but the
agent can read them. Give a secret the hosts it goes to and it no longer can: see [secrets the agent cannot
read](security.md#secrets-the-agent-cannot-read).

## MCP servers

The agents of a repository's tasks may use the MCP servers it lists, by HTTP or started as a command, on the
server and on your computers alike, and those of your own you name ([what a task's agents work
with](#what-a-tasks-agents-work-with)); nothing else reaches them. Their headers and env name the repository's
secrets as `${NAME}`: kamar puts the values in a config only you can read, outside the worktree, for as long
as the task runs, and a task whose secret is missing waits for it. They go in `kamar.yaml` or in the
repository's settings, in Settings, Projects:

```yaml
repos:
  - source: owner/name
    mcp_servers:
      - name: errors
        type: http
        url: https://errors.example.com/mcp
        headers:
          Authorization: Bearer ${ERRORS_TOKEN}
      - name: docs
        type: stdio
        command: npx
        args: ["-y", "some-mcp-server"]
        env:
          API_KEY: ${DOCS_KEY}
```

## What a task's agents work with

The agent of a task, the one that tries its change and its reviewer work as a session of Claude Code does: with
its default tools, subagents, skills and web search included, and with your own Claude Code settings, so your
skills, plugins and hooks run in them. The reviewer does it in a copy of the worktree that goes once it ends, with
its Docker Compose projects: they have the copy's name there (`COMPOSE_PROJECT_NAME`). kamar takes down the projects an
agent or your checks leave running. One that was there before, which a compose file that fixes its project's name takes
over, keeps its data, and goes back to how it was: it goes on if it ran, and is stopped if it did not. When you start the
same project while they work, it goes on, with its data. One that several tasks share ends with the last of them.

Each task has a temporary folder of its own, in kamar's data folder and so on its disk: the `TMPDIR` of its agents, its
setup and its gates. kamar deletes it each time the task stops, also to wait for you, and the task gets it again, empty,
when it goes on. What a setup leaves for later goes in the worktree, not there.

`agents.harness` in `kamar.yaml` changes what they work with, also in Settings, Agents:

```yaml
agents:
  harness:
    user_settings: false      # default true: load your Claude Code settings besides the repository's
    user_mcp: [tracker]       # default none: your own MCP servers they get, by name
    denied: [WebFetch]        # default none: more uses of a tool they may never make
```

- `user_settings` brings your permission rules too. What they deny stays denied, and so does what they ask
  about, as nobody is there to answer: with `Bash(docker *)` in `ask`, no agent of a task runs Docker. The same
  goes for the rules of the repository.
- Your own `CLAUDE.md` and skills come with your settings, and they may speak of your sessions. The agents are told
  that what they say of how to talk to you, how to close a session and where to note what is pending, notes or ideas is
  not for them, since what they answer goes to the pull request; what they say of the code is.
- Claude Code keeps its settings, skills and plugins in the folder of the account it runs with. With another account
  for the tasks (`claude_config`, a folder or `auto`), they load what that account's folder has, and each round warns
  that it is not what your sessions have. To have the same, link in it what your folder has:

  ```sh
  for f in settings.json CLAUDE.md rules agents commands output-styles skills plugins; do
    [ -e ~/.claude/$f ] && ln -s ~/.claude/$f ~/.claude-agents/
  done
  ```

  Your folder is the `CLAUDE_CONFIG_DIR` kamar starts with, or else `~/.claude`. Only as it updates itself from a
  version that did not keep which one was yours it has to guess: if a round names the wrong one just after, restart
  kamar.
- `user_mcp` takes the servers `claude mcp add --scope user` keeps, one by one, since a task reads text that
  others wrote: those of your own sessions, whatever account the tasks run with, or else those of that account. One
  that is not on the computer a task runs on is told on its page. The keys in their `env` and `headers` are hidden in
  the logs and the reports, as secrets are.
- `denied` takes Claude Code's permission rules. `Bash(git push *)` and `EnterWorktree` are always denied, as
  kamar pushes the branch itself and the work has to stay on it, and `.claude/` is closed to them but for its
  skills. So are the tools that take something out of the computer or leave work for later: `PublishPlugin`,
  `SavePlugin`, `ShareOnboardingGuide`, `RemoteTrigger`, `PushNotification`, `CronCreate` and `ScheduleWakeup`, and
  `Agent(isolation:remote)`, a subagent in a session in the cloud.
- A tool that a newer Claude Code brings and kamar does not know stays closed until a version of kamar that does. A hook
  of kamar's closes it, so `disableAllHooks` in your settings or in the repository's does not count in a task: their
  hooks run there.
- A subagent isolated in a worktree of its own (`isolation: worktree`) works as in a session. It starts from what
  the agent committed, and the agent brings back what it wants of it: kamar removes the worktree with the task's.
- Each round of a task says the model, effort, tools and MCP servers of each agent, and the folder its settings of
  yours came from.

## Pull requests that merge on their own

With `automerge: safe`, or "Merge without waiting for you" in Settings, Projects, kamar merges a pull request
of its own once the reviewer approved it with no findings, the checks and the CI pass, each point of its task
has its proof, its brief has no new risks, it weakens no test and it changes no more than `automerge_lines`
lines, added and removed (400 unless set, "Largest size" in the same settings). A larger one waits for you.
One merged on its own may not touch the files of any repository's CI and deploy: `.github/**`,
`.gitlab-ci.yml`, `.circleci/**` and `scripts/deploy*`. A repository names its own paths in
`automerge_protected`, which replaces those. A kamar that works on this repository names, in its `kamar.yaml`,
where kamar keeps its secrets and its Access and the sums of its published migrations, one file each:

```yaml
repos:
  - source: <this repository>
    automerge: safe
    automerge_protected:
      - .github/**
      - scripts/deploy*
      - internal/vault/**
      - internal/access/**
      - internal/store/testdata/migrations/**
```
