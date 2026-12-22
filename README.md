# kamar

A self-hosted system that runs coding agents on your issues.

```sh
kamar demo                 # an example task from issue to pull request: no network, none of your plan
kamar doctor               # checks what kamar needs on this computer, and says how to fix what fails
kamar init ~/code/myproject   # adds a repository to kamar.yaml, with the gates its files call for
```

`kamar demo` runs one task through the whole pipeline on an example repository it makes:
a planner turns an issue into a task, an agent works it in rounds judged by a gate, it
tries its change end to end, a reviewer reads it, and it ends in a draft pull request,
written as a file. Every agent there is a scripted claude, so you see what kamar does
before it spends any of your Claude plan, and it needs neither Claude Code nor GitHub.

`kamar doctor` checks Claude Code and the sign-in of the account its tasks run with, git and who
commits, GitHub and its token, systemd (or launchd on macOS), kamar's data folder, `kamar.yaml` and
the port `kamar serve` listens on, and says how to fix each thing that fails; and it says where
`kamar worker` keeps its log.

`kamar init` reads a repository's `go.mod`, `package.json`, `pyproject.toml`,
`Cargo.toml` or `Makefile`, at its root and in the folders right under it, shows the
entry it would add to `kamar.yaml`, with the setup and the gates, and saves it once you
say yes; `--agent` has a Claude Code agent read its CI and docs instead. Then `kamar run`
or `kamar serve`, below, take tasks on it. None of this needs Linear, Tailscale or
Cloudflare: they are for later, if you want them.

You talk to kamar from Claude Code, in its desktop app, a terminal or on your phone: kamar's
plugin gives any session its tools and Strange, the orchestrator, who reads what is going on
and hands ready work to the factory. The factory runs several Claude Code agents in parallel,
each in its own git worktree, judges each change with your checks and a reviewer agent, and
every piece of work ends in a draft pull request that kamar follows to the merge. Kamar's own
app shows what needs you, the tasks, the pull requests and what reached production.

**Status:** early. The factory, the intake from GitHub and Linear, the pull request briefs,
the plugin and its MCP server, the API and a first desktop app work; mobile is the same
interface opened from the phone.

## Install

On Linux or macOS, amd64 or arm64:

```sh
curl -fsSL https://raw.githubusercontent.com/17tayyy/kamar/main/install.sh | sh
```

It downloads kamar's latest release for your system, with the interface inside, checks its
signature and its checksum, installs it as `~/.local/bin/kamar` and says what it did. It
installs nothing when either does not match. `KAMAR_VERSION=v0.1.0` picks a release and
`KAMAR_INSTALL_DIR` another folder; pass them to `sh`, as in `curl … | KAMAR_VERSION=v0.1.0 sh`.
It checks the signature with `cosign` when you have it, and otherwise with
[cosign](https://github.com/sigstore/cosign)'s own release, whose checksum `install.sh` carries.

### Checking a release by hand

Each [release](https://github.com/17tayyy/kamar/releases) has a `kamar-<os>-<arch>` for
each system, `SHA256SUMS` with their checksums, and `SHA256SUMS.sigstore.json`, the signature of
`SHA256SUMS`. `.github/workflows/release.yml` builds them from the tag and signs with
[Sigstore](https://www.sigstore.dev/) without a key: Sigstore certifies which workflow, of which
repository and at which tag, signed, and its public log keeps the record, so there is no key that
could leak, and nobody else, a fork included, can sign as this repository. With
[cosign](https://docs.sigstore.dev/cosign/system_config/installation/), in a folder with the files
of a release, here `v0.1.0`:

```sh
cosign verify-blob --bundle SHA256SUMS.sigstore.json \
  --certificate-identity https://github.com/17tayyy/kamar/.github/workflows/release.yml@refs/tags/v0.1.0 \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS     # shasum -a 256 --ignore-missing -c SHA256SUMS on macOS
```

The first says `Verified OK` when this repository's release workflow signed `SHA256SUMS` for that
tag; the second, `kamar-<os>-<arch>: OK` for each file you downloaded. A pre-release made with
the workflow's Run workflow button, which runs only on `main`, is signed by the workflow there:
`…/release.yml@refs/heads/main` in place of `…@refs/tags/v0.1.0`. `install.sh` takes no other
branch, since a `release.yml` changed on one could sign any version. As such a signature does not
say the version, the first line of `SHA256SUMS`, a comment the checks skip, does: check that it
is `# kamar v0.1.0`, the version you meant to download, as `install.sh` does.

From a clone of this repository, `make build` makes kamar with its interface, and
`go build -o ~/.local/bin/kamar ./cmd/kamar` makes it without; `make release` makes what a
release publishes, in `build/release`.

## Try it

`kamar run` takes one task through an agent and the gates, in a clone and worktree of
its own, so your checkout is never touched:

```sh
kamar run --repo ~/code/myproject \
  --task "Fix the off-by-one in the pager" \
  --gate vet="go vet ./..." --gate test="go test ./..." \
  --pr
```

Each `--gate` is a command run in the worktree after the agent, as `NAME=COMMAND` or
`COMMAND`. With `--pr`, a done task's branch is pushed and gets a draft pull request.
The GitHub token goes in `github-token` in kamar's config folder (`~/.config/kamar` on
Linux, `~/Library/Application Support/kamar` on macOS), readable only by you
(`chmod 600`): a fine-grained token with Contents and Pull requests set to read and
write, and Issues too, to read, or to read and write for kamar to create the ones you
approve. Agents never see it. `kamar run --help` has the rest.

With a GitHub Enterprise, say where it is before connecting it, in Settings, GitHub, or in
`kamar.yaml`:

```yaml
github:
  web: https://github.example.com   # where you open it; github.com unless set
  # api: https://github.example.com/api/v3   # only when its API is somewhere else
```

kamar then clones, pushes and opens pull requests only there, and your computers with it. It
works with one GitHub at a time, and Settings does not change the address while kamar is
connected or keeps a token, so that none reaches another GitHub: disconnect it and remove its
tokens first. Connecting again registers an app on the new one. kamar's own builds still come
from github.com, with no token.

For more than one task, leave `kamar serve` running and pick your repositories in the
app: the first time, it lists the git checkouts in your home folder and the repositories
your GitHub token reaches to choose from, so kamar can run on a server with none checked
out, and Settings changes them later, along with Linear and the keys. It
runs queued tasks a few agents at a time, waits when the Claude plan nears its limits,
takes GitHub and Linear issues that carry the `kamar` label, and follows every pull
request and release of those repositories. The app keeps all of it in `kamar.yaml` in the same
folder, which you can also write by hand; kamar reads it again when it changes:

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
  release:                        # notices of what main has not deployed; these are the defaults
    day: mon                      # each week on this day, or off
    at: "09:00"                   # at this time, in strange.zone
    pulls: 10                     # once past this many pull requests, until the next release; 0 for never
    days: 7                       # once its oldest pull request waited longer; 0 for never
```

- Each round of a task passes the gates its repository has as the round starts, so a change of
  its gates reaches the tasks made before it, and so does the check of a task's open pull
  request when its base moves. A task made with `kamar add --gate` keeps its own.
- Only what you mark starts on its own. Tasks made in the app or Claude Code, or taken from
  GitHub or Linear, wait in the backlog until you start each, from its page, on the server or
  one of your computers; the app and Claude Code can also create and start at once. A task you mark
  automatic, with the tasks it goes after, starts by itself once "the factory works alone" is
  on (`autostart.on` in `kamar.yaml`, off by default), each task it goes after is merged into
  main or done with no pull request, its computer has a free slot and the plan is below
  `--pause-5h` and `--pause-week`; the backlog's order, which you drag in Work, says which
  goes first, and if a task it goes after fails or is cancelled it goes back to manual and
  the Inbox tells you. `kamar add --start auto --after <id>` makes one, and
  `kamar start-mode <id>` changes one already in the backlog, and `kamar edit <id> --task` what
  it asks. `kamar start <id>`
  starts one, `kamar add` queues a task at once, `kamar tasks` and `kamar task <id>` show how
  they went, and `kamar cancel <id>` drops one or stops it while it runs, with `--reason`
  saying why. Every stopped task keeps who stopped it, when and why, kamar too when it stops
  one on its own. `kamar pause`
  keeps queued tasks from starting, and `kamar resume` lets them go on; the apps do the
  same from the sidebar.
- Work that repeats can be scheduled: each week on some days at a time, each month on a day
  at a time, or every so many hours or days, in the time zone of Settings. Each time it
  comes due kamar makes its task first in the backlog, and first in the queue once started;
  it starts on its own as an automatic task does, or waits for your OK in the Inbox. While
  the task it made last has not ended it makes none and its history says so, and after the
  server was off it runs once, not once for each time it missed. One of report (`--report`)
  makes tasks that only read: no gates and no pull request, the reviewer judges the report,
  what the agent changed in the repository stays unpublished and the task says so, and the
  issues the report proposes wait in the Inbox, each created only once you approve it: in
  Linear, in its team or else the repository's `linear.team`, or on GitHub, in the
  repository. Scheduled tasks live in kamar's database: Work, Scheduled, in the app; `kamar schedules` and
  `kamar schedule add|edit|on|off|run|show|rm` at a terminal; and the `*_schedule` tools of
  `kamar mcp`.
- Guards have kamar act when something happens. When the CI of a main branch goes red it runs
  the failed jobs again once: green again, its history keeps it as flaky, with the test the log
  names; still red, it makes the task to fix it, with the log and the commit that broke it, the
  first red one after the last green. When GitHub did not start the CI for billing, it only
  tells. A new error in an error tracker makes a task that investigates it and changes nothing,
  following the skill `investigate-error` of kamar's plugin, waiting for your OK by default: its
  report opens with its verdict, and ends with one decision on what kamar does with the error,
  the task that fixes it, the report as a comment on it, a state in the tracker, or nothing.
  `kamar guard investigate <tracker> <issue>`, or the `investigate_error` tool, does the same
  with any issue of a tracker, past ones too; and an open pull request of someone else's that sits idle
  for some days reaches the Inbox with kamar's brief. Each goes off once for the same thing,
  makes as many tasks a day in each repository as its cap at most and none while the plan is
  over kamar's threshold, and tells you in the Inbox and by push. They live with the
  scheduled tasks: Work, Scheduled and watches, in the app; `kamar guards` and
  `kamar guard add|edit|on|off|show|rm`; and the `*_guard` tools of `kamar mcp`. Error
  trackers go in `kamar.yaml`, or in Settings, Error trackers; kamar asks them every few
  minutes, as their webhooks may not reach a server behind a login, with the issues API of
  trackers compatible with Sentry, and reads their token from a secret of the repository. Its
  kind sets the search kamar asks unless it has its own: `is:unresolved` for `sentry`, none for
  `other`; with no kind, kamar asks Sentry's and, if the tracker answers as another does or
  refuses it, asks with none from then on:

  ```yaml
  error_trackers:
    - name: production
      kind: other              # sentry, or another tracker with Sentry's issues API
      url: https://errors.example.com
      token: ERRORS_TOKEN      # a secret of the repository the guard's tasks work on
      project: "1"             # optional, as are environment, query and every (5m)
      environment: production
  ```

  A guard that fails three times in a row over an hour, such as one whose tracker does not take
  its token, stops trying: the Inbox tells what failed and what to do, and it looks again once
  you try it again there, edit it, or turn it off and on.
  So does other work kamar does on its own: the setup of the worktree a computer keeps ready,
  after three failures in a row whatever its base brings, until you try it again or change the
  setup or its secrets; and reading the plan's usage, once kamar cannot make sense of Claude
  Code's `/usage`, on the server or on a computer, until you try it again or Claude Code or
  kamar is another version there. A GitHub token of kamar's that is about to expire is told
  seven days before, or `github_token_notice` in `kamar.yaml`, also in Settings, GitHub.
- A repository's secrets, in Settings, Repositories, or with `kamar secrets set`, reach its
  tasks as environment variables: the agent, the setup and the gates. Kamar hides their values
  in what it keeps, but the agent can read them. Give a secret the hosts it goes to and it no
  longer can: see [Secrets the agent cannot read](#secrets-the-agent-cannot-read).
- The agents of a repository's tasks may use the MCP servers it lists, by HTTP or started as a
  command, on the server and on your computers alike; nothing else reaches them. Their headers
  and env name the repository's secrets as `${NAME}`: kamar puts the values in a config only
  you can read, outside the worktree, for as long as the task runs, and a task whose secret is
  missing waits for it. They go in `kamar.yaml` or in the repository's settings, Agents:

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
- On a public repository, where anyone can read its pull requests, kamar writes nothing
  internal there: a task's branch is `change/<token>`, with a Linear issue in front if it has
  one, and names neither the task nor kamar; its pull request has a neutral description in
  English its agent writes, its checks, the open pull requests on the same files, by number,
  and, when its issue is one of that repository on GitHub, the line that closes it, but not
  the task's text, nor other work under way, nor a link to kamar; its commits carry no
  `Task:`; the pull request that undoes a merge says only what it undoes and why; a draft
  comment on a pull request's decision carries nothing of the brain; and the issues a report
  proposes there are written with nothing internal, whose evidence stays in the report, and
  their proposal says anyone will be able to read them. Kamar asks GitHub each time, and a
  repository it cannot tell of counts as public. A private one you are about to open goes the
  same way, whatever GitHub says, with `public: true` under it in `kamar.yaml`, "Write as
  public" in its settings or `public` in `edit_repo`: mark it before opening it: what
  kamar wrote there before stays as it was, and a task whose branch was made before waits for
  you instead of pushing more. Once GitHub says the repository is public, kamar rewrites the
  title and text of its tasks' open pull requests, once.
  Briefing pull requests on its own still goes by what GitHub says.
- A repository's issues come from GitHub, or from Linear when it names a team under `linear:`;
  `issues: github` or `issues: linear` under it in `kamar.yaml`, or "Where its issues come
  from" in its settings, says it outright. Left unsaid, the app lists those of both places,
  and the label and the reports go by the team. An open issue on GitHub with the `kamar` label
  becomes a task in the backlog, once; kamar writes nothing on the issue, and merging the
  task's pull request closes it. `github:` in `kamar.yaml` changes the `label`, how often
  kamar looks (`every`, `2m` unless set) and whether a planner turns the issue into the task
  first (`plan`), as `linear:` does for Linear. That planner reads the issue with its
  comments, and reads both again when the task starts; on a public repository, where
  anyone may write on it after the label, the task keeps the text of when kamar took it.
  `autostart.github` has these tasks come in automatic, as `autostart.linear` does Linear's:

  ```yaml
  github:
    label: kamar
    every: 2m
  repos:
    - source: https://github.com/acme/api.git
      issues: github              # or linear; left out, linear if it has a team there
  ```
- When a task from a Linear issue starts, a planner that only reads, with no network, first
  turns the issue and its comments into a task for an agent: why, what to do, when it is
  done with the proof of each point, what stays out and what is decided. It shows on the
  task's page and goes to the issue as a comment. An issue that needs a decision of yours,
  contradicts itself or is done already waits for your answer instead, with its questions
  on the issue too. `plan: false` under `linear:` in `kamar.yaml` takes issues as they are.
- Every hour kamar compares its tasks with their issues, on Linear and GitHub, and `status`
  lists those that no longer agree: a task still to finish whose issue is closed, and an open
  issue whose task merged its pull request. It looks for the second in the 30 days after the
  merge, and keeps one it found until it is settled or its tracker no longer has the issue. It
  changes neither: you settle them.
- Starting a task says which other tasks, at work or in the queue, and which open pull requests
  touch the files its text names or that it changed already; for those tasks count too the
  files they changed so far and those their texts name. A name with no folder that only two
  texts say counts when kamar's clone has that file at the root. One that starts on its own
  says it as it is added, by `kamar add` and `add_task`, and in the server's log. Trying one
  again from the app counts also those the attempt before changed, with its pull request while
  it is open. `status`, for those running, and its pull request, by what it changed, say it
  too, without those in the queue.
- `get_metrics` also counts, 14 and 30 days after a task's pull request merged, the fixes that
  changed lines it wrote and its reverts, by the titles of the commits that came after it: each
  in the week its days ended, whenever the task was created. One whose base is gone counts in
  none.
- `kamar prs` lists the pull requests waiting for a merge, yours, your teammates' and
  kamar's, each with a brief: what it does, why, its risks by area of the code and what it
  does beyond what it was asked. When a pull request gets new commits, its next brief says
  what they changed, which risks are new and which went away. Kamar briefs a private
  repository's pull requests on its own, and a public one's, where anyone can open one, only
  when you ask on its page; each repository's settings change that. `kamar pr owner/name#7` shows
  a brief whole, and `kamar releases` shows what reached production and why. `kamar sync`
  reads the pull requests and releases and briefs them at once, as `kamar serve` does every few
  minutes; it was called `kamar watch` before, a name that now follows tasks.
- Each repository's next release is prepared from Claude Code with kamar's tools
  (`get_next_release`, `take_release`, `check_release_item`, `drop_release`): the pull requests merged since
  its latest release with their briefs and risks, the sections of their descriptions and the
  files that `release.sections` and `release.files` pick, the brain's notes with
  `pending: release`, and a checklist that records who checked each thing and when. One
  Claude Code session holds the release while preparing it; another
  that tries gets told who holds it and since when. It is let go by hand, or on its own when
  the new tag appears. Kamar never tags nor deploys. A repository with `release.on_merge`,
  on by default for the one kamar updates itself from unless it takes its releases,
  ships on each merge and has no next release: `get_next_release` says the commit that runs instead, and since when.
  Kamar tells you on its own, with a notification, what the next release
  of each repository with releases carries: how many pull requests since its latest tag and
  since when, their medium and high risks, and what is left to do on deploying. It does each
  week on the day and time of `notify.release`, once when the release passes its pull requests
  or its days without deploying, and as soon as a pull request with a high risk comes into
  main; each of those once until the next release. `release.notify: false` turns it off for a
  repository, and `what_happened` carries the same in `next_releases`.
- Kamar's plugin for Claude Code (`claude plugin marketplace add <this repository>`, then
  `claude plugin install kamar@kamar`) gives every session the same: what is going on, the
  tasks, the pull requests and their briefs, the releases, and work to queue, answer, stop
  or publish, through `kamar mcp`, which on a computer connected with `kamar worker connect`
  reaches your kamar server. Its `strange` skill delegates the way kamar's agents need: ready
  tasks only, shown to you before they are queued. It also keeps Claude Code's memory in the
  brain. Without the plugin, `claude mcp add --scope user kamar -- kamar mcp` adds the tools.
- A session can also add a repository (a GitHub one kamar's access reaches, or a checkout on the
  server) and set its gates, setup, base branch or project, mark it public, or accept the setup
  kamar proposed,
  with `list_repos`, `add_repo` and `edit_repo`, each change once you agree to it; removing a
  repository, its secrets and its automerge stay in Settings.
- Each Claude Code session hears only of the tasks it queued or chose to follow: `kamar watch`,
  run from the session, prints a line when one of them is done, asks you something, stops
  short or is cancelled, and nothing for the rounds in between. `--task`, `--repo`,
  `--project` and `--all` watch something else, and `--on` picks which of those lines to print.
  It remembers where it was, so that started again it prints what happened meanwhile, once.
  While a session has none running, what `add_task`, `start_task`, `answer_task` and `follow`
  give back reminds it to start one with Monitor. Without a watch running, the plugin's hooks add the same lines to the session's context with
  your next message, and say how its tasks stand when it starts or resumes; neither repeats
  what the other told. If kamar does not answer within two seconds, they add nothing.
- With each of your messages in a repository linked to the brain, the same hook adds the notes
  of its project that the message is about, as the brain's search finds them (below). It gives
  their name, description and path, not their body, at most `prompt_notes.max` (5) and only those that score
  `prompt_notes.min_score` (6) and `prompt_notes.best_share` (0.8, from 0.1 to 1) of the best one's score, each once in
  the session, and keeps nothing of the message.
  `prompt_notes.off: true`, or Settings, turns it off; on a computer connected to a server,
  the server's `kamar.yaml` says, as it last told a session that started.
- Before an agent reads or changes a file (Read, Edit, MultiEdit, Write, NotebookEdit, or the
  files a Bash command names), the plugin's hook shows the notes of its project that cite or
  apply to it, each once in the session. A task's agent gets the same, whether or not tasks
  learn, from a copy of the notes of its repository's shelves and your preferences, which its prompt
  says how to search with `kamar note search --brain <copy>` and read with `kamar note show`.
  The block of notes a task's prompt begins with says how many it left out for room.
- A note one of whose `sources` files changed in git after its `verified` date, or after it was
  last written when it has none, comes marked "to review: <file> changed on <date>" wherever
  it reaches an agent: on a file, with a message or in a task's block. `kamar check` lists it
  for review. What git said is kept in the brain's `.kamar/changed.json`, by commit, and on
  the server in its data folder, so a hook asks again only after a new commit. The block is
  marked from kamar's clone of the repository on the server: the first task of a repository,
  which makes that clone, and a task on a repository kamar.yaml does not have, get it unmarked,
  though the notes still come marked on each file.
- One search finds the brain's notes for the hook of each message, the notes each task's agent
  gets, the `search_notes` tool and `kamar note search`: BM25 over a note's name, description,
  tags, `keys`, paths (`sources` and `applies_to`) and body, each weighed apart, plus how close
  its paths come to the files the text names. Accents do not count, words of two letters such
  as `ci` or `db` do, and Spanish and English forms of a word share a stem. `keys` in a note's
  frontmatter, a list such as `[migration, alembic, "relation does not exist"]`, are more words
  to find it by. On each computer, the brain's `.kamar/search/` keeps what the search read of
  each note and reads again only the notes that changed.
- `kamar brain eval [cases]` measures that search against your brain: for each case, how many of
  the notes it should find come among the first 5, and at what place the first of them comes,
  and the same in total. Without a file it reads `brain-eval.yaml` in kamar's config folder
  (`~/.config/kamar/` on Linux), so that your cases, which name your notes, stay out of any
  repository. A file of cases is YAML:

  ```yaml
  shelf: shop          # the shelf to search, me or a project's id, unless a case says its own
  repo: shop           # the repository the text is on, for the sources that cite file:shop/...; the shelf unless set
  cases:
    - text: the migration fails in production    # what a message or a task says
      paths: [backend/migrations/0042.py]        # optional: the files it is about
      want: [manual-migrations]                  # the names of the notes it should find
  ```

  `memory/testdata/eval/` in [wong](https://github.com/17tayyy/wong) has an invented brain and cases in this format.
- Settings › Performance, under Notes, says whether the notes serve, by shelf: those most tasks received, in the
  block their prompt began with or as they touched a file; those no task received in
  `note_use.unused_weeks` (4) weeks; the reviewer's findings that repeat a note their task had
  received, as the reviewer says or scoring `note_use.repeat_score` (100) for the finding's
  file and words, a sign that a rule should block it; and how the notes your sessions read
  reached them: with your message, on touching a file, searching or from the index. A session
  keeps only which notes it read and how, never what you said. Only the librarian (below)
  archives on its own.
- Each note has a utility, kept by kamar's server: how many tasks were given it, how many times
  your sessions read it, and how many tasks said, as they ended, that it helped, went unused or
  confused them, or whose reviewer found it repeated. Each mark weighs half after
  `note_use.half_life_weeks` (8) weeks. The app shows it on each note and `read_note` gives it;
  Settings › Performance lists the notes that serve best, those that confused a task, and those given to
  `note_use.ignored_after` (3) tasks that nobody read or used. The search moves each note by its
  utility, at most `note_use.search_weight` (0.2) of its score, or not at all with
  `note_use.search_off: true`; your computers keep the latest utilities at each session's end.
  A note that confused a task lately is to review in `kamar check`.
- Each shelf's `MEMORY.md`, which every session loads, stays small: below what you write on top
  of kamar's mark, which kamar keeps, it holds the core, the shelf's preferences that hold
  everywhere (not only for some files), the most useful first; the notes the sessions read
  most, which the librarian picks each day, up to `brain.most_read` (50) and as far as they fit; the shelf's map, or its tags
  until the librarian draws one; and how to search the shelf for the rest, with `search_notes`
  or `kamar note search`. The pitfalls and decisions on a file reach the agent as it reads or
  edits that file. `brain.index_kb` (6) caps it, and the hooks load no more of `me/MEMORY.md`
  than that either.
- The librarian keeps every shelf of the brain once a day, at `librarian.at` (04:00) in your time
  zone. Its agents go through all there is to do while the plan is under the limits that pause
  the queue, and go on once it is again. On its own, each kind as one change of the brain's history, it fills
  the `keys` of the notes with none and brings them up to date when a note changed; rewrites the
  description of the notes given to `note_use.ignored_after` (3) tasks that nobody read or used;
  archives the notes no task was given and no session read in `librarian.idle_weeks` (8) weeks,
  never a preference, and only once kamar has kept that long what tasks and sessions did; orders
  the core of the shelf's `MEMORY.md` by each preference's utility and lists there the notes the
  sessions read most; and writes the shelf's map,
  its subjects with how many notes each, between marks of its own in that `MEMORY.md`. What changes what a note says it
  puts to the reviewer of the notes: merging
  the notes on one subject (the one that stays supersedes the others, which go to the archive),
  fixing the notes the last check found to review, and rewriting a note of state as a pitfall
  or a decision, or archiving it. The brain's Corrections
  page runs it now and undoes what one of its runs wrote, as one change. `librarian.off: true`,
  or Settings, turns it off.
- What kamar proposes on its own waits for you in the app, or with `kamar proposals`,
  `kamar approve` and `kamar reject`. The brain is the exception: it is for kamar's agents, and
  nothing of it waits for you, nor is in the Inbox, the notices, the daily summary or what
  `status` says waits. A reviewer that only reads settles all that is proposed for it: the notes
  a task learned and its changes to notes you have, your preferences and what you decided on
  pull requests, and the fixes and rewrites of the librarian and of the check. It checks each
  one against the code, the repository's docs and the brain, and kamar keeps those it approves,
  as changes of the brain's history you can undo, and drops the rest, keeping why with the
  proposal. It looks at what waits as soon as it is proposed and for as long as the plan of the
  account the server's tasks run with is under the limits that pause the queue, the oldest first,
  until none is left. When a run of its fails, or judges nothing, it waits before the next one,
  longer each time, and a change it could not judge in three runs of its own is dropped too, saying
  so. When it drops several so in a row, with a verdict on none in between, or its runs fail
  whatever the change, it stops with a notice in the Inbox until you have it try again. Each note
  has one change waiting at most, the newest, whatever proposed it. `kamar proposals --all` lists
  what waits for the reviewer too, to decide by hand; `review_notes: false` in kamar.yaml has
  everything wait for you.
- A task learns whether it went well or failed, at most `learn_notes` (3) notes. Before kamar
  keeps one, the task's agent weighs it against the 5 notes of the brain the search finds
  closest to it: a new note, a change to one of them, those merged into one, or nothing. Every
  way a note is written (kept on its own, a computer's push, a new note in the app) passes the
  checks your agents' notes get: tags in use, links that reach a note, no note on the same
  subject, `sources` for a pitfall, a decision or a reference, and no state (what is under way,
  not deployed yet, a plan for a date), which lives in the tracker, git and kamar.
- Repositories group into projects, such as a product with its backend and its frontend; a new
  one goes to the project named after the folder it lives in. Pick a project at the top of the
  sidebar to see only its work.
  Each project can sign its commits with an author of its own.

### Secrets the agent cannot read

A secret may say which hosts it goes to, and in which header. Its tasks then get a marker in its
variable, different for each task, and never the value. For each such task kamar runs a proxy on
the task's computer, which the task's environment names, and the proxy puts the value in as the
request leaves: only in that header, and only to those hosts.

```yaml
repos:
  - source: owner/name
    secrets:
      - name: PAYMENTS_KEY            # its value stays in kamar's vault, never here
        hosts: [api.example.com]
        header: "Authorization: Bearer"   # the default; or x-api-key, api-key, Authorization: Basic…
```

The same goes in Settings, Repositories, Secrets, or at a terminal:
`kamar secrets set owner/name PAYMENTS_KEY --host api.example.com`, `kamar secrets hosts` to
change them, and `--anywhere` to take them away. A host is one whole name, by HTTPS on port 443
unless it says another, as `api.example.com:8443`; `http://` before it allows plain HTTP. A header
with a scheme, such as `Bearer`, takes the value only after that scheme.

What it protects:

- The agent, the setup and the gates cannot print, commit or send the value: kamar does not give
  it to them. In a task, `kamar secrets env` leaves these secrets out. Once a repository has one, no
  `kamar secrets` command run by a task changes its secrets or their hosts, and the rules of its
  agent deny it those commands.
- A request that carries the marker to any other host is cut. The task says so, and so does an
  alert in the Inbox: something tried to take the secret out. So does one of the setup of a
  worktree kamar makes ready before any task.
- A task says which secrets its agent could read, and which it only had a marker of.

What it does not:

- A secret without hosts works as before: the agent can read it.
- What goes on outside HTTP and HTTPS, such as a database's password or an encryption key, and
  what runs in Docker containers, need the value itself: leave those secrets without hosts. The
  same goes for a program that signs with the secret instead of sending it.
- The agent can still use the secret at its own hosts, for whatever they let it do; and a host
  that answers with the headers it got shows it the value. Give a key as few rights as it needs.
- The marker is looked for as it is, in the address, the headers and the body. Compressed or
  encoded it passes unseen, as in a WebSocket or in what the agent tells its own model; it is
  worth nothing there, but no alert says so. A program that ignores the proxy sends only the marker too.
- The agent runs as your user. Kamar keeps its file tools out of kamar's folder, but until its
  terminal is sandboxed a command could look for the value where kamar has it, in the vault or in
  its memory, or ask kamar's server for it as you, with this computer's token or by making
  `kamar secrets` believe it runs outside a task: see [the plan](docs/agent-boundary.md).
- Your own Claude Code sessions and the app's conversations get every secret as it is.
- A worktree whose setup wrote the value to a file before the secret had hosts still has it.
- The hosts are what makes a secret one of these. Remove the repository in the app and kamar
  forgets its secrets with hosts, so give them again if you add it back; delete the hosts from
  `kamar.yaml` by hand and its tasks get the value.

An MCP server that names such a secret as `${NAME}` gets the marker too, so the secret's hosts have
to include the server's.

In a task with such a secret, every HTTPS request but those to Claude itself goes through the
proxy, with a certificate authority made for that task: curl, Git, Go, Node.js, Python, Deno and
Cargo trust it through their variables. A program that only trusts its own list of authorities, as
Java, a browser and Go on macOS do, fails instead. Requests to this computer (`localhost`) go
straight, unless a secret goes there. A computer connected with an older kamar gets
none of these secrets until it updates.

Node.js takes the proxy from its environment since 22.21 in version 22, and since 24. An older one
ignores it, as some programs do: the marker reaches the API as it is, and the API answers that the
key is wrong, usually with a 401. The value does not leave, but nothing in kamar says why either:
update Node.js, or have the program use the proxy in `HTTPS_PROXY`.

## With Codex, OpenCode or Cursor

Claude Code takes kamar from its plugin (`kamar plugin install`). For another agent, used on its
own or inside an app that runs it, one command writes kamar into that agent's user
configuration:

```sh
kamar setup --agent codex      # or opencode, or cursor
```

It adds three things, and keeps every other entry of those files:

- kamar's MCP server, `kamar mcp`, with `status`, the tasks and the brain's notes;
- the brain's hooks, `kamar hook <event> --agent <agent>`: the brain's context when a session
  starts, the notes of a file before the agent reads or changes it, what a note it wrote lacks,
  and the brain synced when the session ends;
- the skills of kamar's plugin, each in a folder kamar marks as its own, so that a skill of
  yours with the same name is left alone.

| Agent | MCP server | Hooks | Skills |
| --- | --- | --- | --- |
| Codex | `~/.codex/config.toml` | `~/.codex/hooks.json` | `~/.agents/skills` |
| OpenCode | `~/.config/opencode/opencode.json` | a plugin, `~/.config/opencode/plugins/kamar.js` | `~/.config/opencode/skills` |
| Cursor | `~/.cursor/mcp.json` | `~/.cursor/hooks.json` | `~/.cursor/skills` |

`CODEX_HOME` and `XDG_CONFIG_HOME` move Codex's and OpenCode's folders as those agents do.
Running it again changes nothing; after updating kamar, run it again to bring the skills up to
date. `kamar setup --agent <agent> --remove` takes out what it added and nothing else. Codex
runs a hook only once you trust it: open `/hooks` in Codex and trust kamar's. New sessions pick
kamar up; restart the ones open now.

## The Claude account kamar uses

Every agent of kamar's is your own Claude Code, run as `claude -p` on your computer with the
account it is signed in to there. With a Claude subscription they spend its plan, the same one you
use yourself, and nothing is billed apart.

**What runs, and what it spends.** A task runs an agent that writes the change, another that
reviews it, and, in each round the gates or the reviewer send it back, both again; at the end, one
writes the pull request's description and one what the task learned. Outside the tasks, kamar runs
agents to brief each pull request and release, keep the brain, propose the setup of a new
repository and look into what a guard found, and each conversation you open is one more. Settings,
Agents says the model and effort of each. Each task says the tokens and the dollars its agents
took, and Settings, Performance adds them up: with a subscription those dollars are what the same
work would cost by the API, not a bill.

**The plan's usage.** Every 15 minutes kamar asks Claude Code's `/usage`, which spends nothing, and
Settings, Computers shows how much of the five hours and of the week each account has used, and when
each starts over. `kamar serve` starts no task past `--pause-5h` and `--pause-week`, and goes on
once the window starts over.

**The accounts.** An account is a folder of Claude Code's configuration: `~/.claude`,
`~/.claude-work`. A computer may have several, one for its tasks and another for its conversations,
and with `auto` its tasks go to the subscription with the most room left. Settings, Computers signs
in to them and chooses; [The app](#the-app) has the detail.

**An API key, Bedrock or Vertex.** An account may also be paid by use. Add it in Settings,
Computers, "Add an API key, Bedrock or Vertex", and choose it there for the tasks or the
conversations of any computer, or of the server. `kamar.yaml` keeps it without its key:

```yaml
claude_accounts:
  - folder: ~/.claude-api
    kind: api_key
  - folder: ~/.claude-bedrock
    kind: bedrock
    region: us-east-1
    profile: claude               # an AWS profile of the computer, when there is no key
  - folder: ~/.claude-vertex
    kind: vertex
    region: global
    project: my-project
claude_config: ~/.claude-api      # the account of the server's tasks: a folder, or auto
```

- Its key is kept as the other secrets are, sealed in the server's vault, never shown again, and
  given only to the computers whose tasks or conversations run with that account. An API key is
  Anthropic's; Bedrock takes a Bedrock API key or an AWS profile, and Vertex a service account's key
  in JSON, or the computer's own sign-in with gcloud. Claude Code reads that key from a file: where the
  account is in use, the server included, kamar writes it unsealed in the account's folder, readable
  only by you, and deletes it once the account is no longer used there and what ran with it ends, a
  `kamar run` of yours included.
- Adding the account again in the same folder changes it. Saving Bedrock with a profile, or Vertex with
  its key empty, deletes the key it had: to change only the project of Vertex, give its key again.
- kamar hides the key, as the repository's secrets, in what it keeps of a task: its logs, its report
  and its evidence.
- Claude Code has the key in its environment, so the commands an agent runs can read it, as they can
  the secrets of its repository: give it a spending limit where its provider lets you.
- The secrets of a repository never change the account. With Bedrock on a profile, its agents do not
  get the repository's own `AWS_*` credentials, nor with Vertex its `GOOGLE_*` ones; its gates and
  setup do.
- With `auto`, an account paid by use takes the tasks only on a computer with no subscription. With
  one at its limit, or that `claude -p` does not read, the tasks wait for it, unless you choose the other
  account; and while Claude Code does not say whose a folder is, kamar takes it for what it was when it
  last said, or for a subscription if it never did. A folder signed in to an account with no plan, such as
  one of the Anthropic Console, is paid by use too: with no subscription the tasks go to it, and to the
  first account of `kamar.yaml` when there is none. One whose plan's usage `/usage` gives is a
  subscription, also when Claude Code does not name its plan.
- `kamar run`, `kamar sync` and `kamar init --agent` go with the account `claude_config` names when it
  is paid by use, and otherwise with the one Claude Code is signed in to.
- No plan holds its tasks. Settings, Computers says what kamar's runs cost on it on each computer, a
  sign-in with no plan too, in dollars, this month and in all, as Claude Code estimates it; the bill is
  its provider's.
- One in `kamar.yaml` whose key the server does not have runs nothing: `kamar serve`, `kamar doctor` and
  Settings say what it lacks, and the limits of the plan hold the tasks still. A key Claude Code does not
  take stops each task, which says to give it again.
- On Bedrock and Vertex, set in Settings, Agents models the provider has, by an alias such as `opus`
  or by its own name for them.
- Remote Control needs a subscription.

**If `claude -p` stops reading the subscription.** Its `--bare` mode takes only an API key, and
Claude Code has no option yet to ask for the other mode, should bare become the default. kamar looks
for it with `/usage`: `kamar doctor` says so of the account the tasks run with, and so do `kamar serve`
and `kamar worker` when they start, before they take any task, every 15 minutes, and at once when a run
says that nobody is signed in, with an alert in the app. The tasks of that computer wait in the queue,
the one that found out too, instead of failing one by one, until you sign in again with `/login` in case
the session is over, go back to a Claude Code that reads the subscription (`claude install <version>`),
update kamar, or choose an account paid by use. With `auto` they go on with another subscription of the
computer while `claude -p` reads it, and wait only when it reads none.

## The app

`kamar serve` also serves kamar's interface and its API, on `127.0.0.1:7473` by default
(`--listen`): what needs you, the tasks with their agents at work, the pull requests with
their briefs, your conversations with Claude Code, and the settings. Build kamar with it
inside with `make` (it needs Node and pnpm for `ui/`). Links to kamar's pages from before,
such as those of pull requests to a task's evidence, still open their page. Open it from:

- **The desktop app**, in `app/`: a window on that interface with an icon in the tray, built
  with [Wails](https://wails.io). `make app` builds it for Windows.
- **A browser or a phone**, at kamar serve's address. On a phone, add it to the home screen.

Every device pairs once: it shows a code, and `kamar pair <code>` at a terminal of yours
approves it. `kamar devices` lists them and `kamar devices rm <id>` unpairs one.

Kamar notifies you when a task finishes or asks you something, or kamar proposes something:
turn it on per device in Settings, Notifications, and choose what about. A phone or a
browser gets them even with kamar closed, through its push service (Apple's, Google's or
Mozilla's), encrypted for that one device so the service cannot read them; the desktop app
shows them while it runs. While you look at kamar on one device, the others keep quiet. On an
iPhone, add kamar to the home screen first and turn notifications on from there.

A phone needs kamar over HTTPS, for the home screen app and notifications. The
simplest way keeps kamar private to your own devices: [Tailscale](https://tailscale.com) on the
machine kamar runs on and on the phone, then `tailscale serve --bg 7473` on that machine, and
open the `https://<machine>.<tailnet>.ts.net` address it gives on the phone. kamar trusts what
a proxy on its own machine says of the address the browser used, so it needs nothing else.

To reach kamar from anywhere without a VPN, run it on a server behind a Cloudflare tunnel with
Cloudflare Access in front, and tell kamar which Access application that is:
`kamar serve --access-team <team>.cloudflareaccess.com --access-aud <audience tag>`. kamar then
checks the token Access signs for every request and answers nothing else, so it stays closed if
the tunnel is ever left open; `--access-email` narrows it to you even if the Access policy lets
in more, and `--access-service` lets in the service tokens of your computers.

On Windows, Settings offers the desktop app for download. Opened once, it installs itself for
you, without asking for an administrator: in the Start menu and among your apps, starting with
Windows in the tray. It updates itself from kamar's server, which carries the latest one when built
with `make server`; the page downloads it through Access and the app checks its SHA-256 before
putting it in place. When the app runs tasks on its computer, the update waits for them: kamar
worker takes no new ones and stops once those it runs end, and only then does the app update.

Your computers can run tasks too, with their own Claude, clones and GitHub token, while kamar's
server keeps everything in sync and runs the rest. On each, `kamar worker connect
https://kamar.example.com` asks to be paired, which you approve on the server with `kamar pair`,
and `kamar worker` runs the tasks meant for that computer. Each task says where it runs, the
server or one of your computers, and waits for that computer while it is off; Settings says
where new tasks go. You change it at any moment, on the task's page, with a right click on it in
Tasks or with `set_machine`: a task that runs stops and goes back to the queue there, and one that
waits has its next round there. On another computer a new agent goes on from the task's published
branch, or from the beginning when nothing of it is published. A task can also be for any computer:
the first in the order of Settings, Computers that is on, has a free slot and takes its repository
runs it, and the task is that computer's from then on. Each computer takes every repository until
you say which there; none runs tasks of one it does not take, and a new task whose computer in
Settings does not take its repository is for any of them. Kamar's server takes tasks for any
computer once you choose its repositories, or every one, or when you have no other. A computer runs the setup and the checks of one task at a time, and gives
each task's `pytest -n auto` its share of the cores; with `memory: 10G` in its `worker.yaml`,
the agents, setups and checks of all its tasks share at most that much memory, in a systemd
user slice. What goes over it dies, and kamar, out of the slice, goes on. Settings, Computers
changes how many tasks each computer runs at once and its memory limit, over its `worker.yaml`,
and its `kamar worker` takes them the next time it asks for work, with no restart. When systemd
cannot hold a computer's tasks to the limit, as without `loginctl enable-linger` for its user,
they run with none, and Settings, Computers says why and how to fix it; kamar tries again every
minute. With `claude_config: ~/.claude-agents`, its agents, conversations and Remote Control
run with the Claude Code configuration and login in that folder, as `CLAUDE_CONFIG_DIR`, so
they can spend another account's plan than the one you use yourself on that computer.
With `chat_claude_config: ~/.claude-chats` besides, its conversations and Remote Control run with
the account in that folder and its tasks with the other, so that each spends its own plan;
`~/.claude` is Claude Code's own. Settings, Computers sets that folder for each computer, over its
`worker.yaml`, and for the server (`chat.claude_config` in `kamar.yaml`), and its button signs in to
the account there: it opens Claude's page and takes the code the page gives, with no terminal.
What `kamar worker` says it also keeps in `~/.local/state/kamar/worker.log`, or under `XDG_STATE_HOME`,
on Linux, WSL and macOS: when it started and stopped and why, and each task; at 5 MB it starts another
and keeps the last four beside it.
When a computer stops its `kamar worker`, as when it shuts down or restarts or a spot instance is
taken back (SIGTERM), the tasks it ran go on there by themselves, each in its own session, once it
is back. A new one whose agent had not started yet starts anew, once; it waits for you instead when
its planner had already made its task, or when no agent had heard yet what you told it. If an agent
had worked there and the computer could not say so, as with no network, what it did stays in a
local branch, `kamar-aside/<task>/<commit>`, which the new agent is told of. Stopping it by hand, with
Ctrl-C or Cancel them and stop in the desktop app (SIGINT), cancels them. A task the server handed a
computer in an answer that never got there has not started: it is handed again the next time that
computer asks for work, or waits in the queue when it has no room for it.
kamar reads the plan's usage of both accounts every 15 minutes, and the interface shows each by
its name; only that of the tasks holds the queue. A conversation open when the account changes goes
over to the new one, in its session, once its turn ends and no subagent goes on in its background. With
no folder, everything runs with the one account.

In the interface, Settings, Computers lists the Claude accounts each computer and kamar's server
have signed in to (`~/.claude` and each `~/.claude-*` folder with Claude Code's login), with how much
of each plan is used and when it starts over. One click sends a computer's tasks to another of its
accounts and another click its conversations, with no restart: a task's round in flight ends with the
account it started with, and its next step runs with the new one, in the same session. "The one with
the most room" has kamar move them on its own to the account with the most room left in its plan, and,
on a tie, to the one that starts over first; "Sign in to another account" signs in there in a folder of
its own, which nothing uses until you choose it. The MCP tool `set_account` does the same, and for the
server so does `claude_config` in `kamar.yaml` (a folder, or `auto`). Each computer starts no new task
while the plan of the account its tasks spend is at the limit, whatever the plans of the others.

While a task runs, wherever it runs, its Changes tab shows what its worktree changes over its
base, new files included, and updates itself: the computer looks every `live_changes.every`
(5s) and sends it only when it changed, with at most `live_changes.max_mb` (2) MB of diffs,
the files written last first; past that, and for binary files, only the name and the lines go.
`live_changes.off: true`, or Settings, turns it off.

You can also talk with Claude Code itself through kamar's API (`/api/chats`): your own Claude
Code, with your settings, plugins and MCP servers, in your home folder or in one of kamar's
repositories: its folder when it is one on that computer, or a worktree of its own when you ask
for one (`worktree`, and `base` for a branch other than the default one), on the branch
`kamar/chat-<id>`; a repository that is no folder there always gets one, of kamar's clone.
Archiving the conversation takes its worktree away when it holds nothing that is only there, and
otherwise leaves it and says what it holds. Each conversation says whether it is in a turn
(`answering`), waits for you to answer a permission or a question (`waiting`), or neither (`idle`,
or `closed`). What you say in the middle of a turn waits in its queue and goes when the turn ends,
unless you take it out or send it at once, which stops the turn; when a turn fails or you stop it,
the queue waits until you say something more. What you say while an archived conversation's
worktree is taken away waits there too, for the moment that takes.

A conversation with a worktree of its own says which files each turn changed there, committed or
not, with their diffs at `/api/chats/<id>/changes/<seq>`, and what it all changes over its base
branch at `/api/chats/<id>/changes`: up to 300 files, and how many more. What a subagent of Claude
Code's does comes under the call that launched it, with what it writes only for an app that asks
with `?subagents=1`, and the tasks of kamar a conversation makes are listed at
`/api/chats/<id>/tasks`.

A conversation runs on one of your computers when one has a free slot, where it takes that slot,
or else on the server, in up to `chat.server_slots` at once (2 by default). It starts in the permission mode `chat.permission` says (`auto` by default), asks
you each permission Claude Code would ask, and its questions (AskUserQuestion) as a choice of
options, in the chat and in the Inbox, with a notification unless `notify.off` lists `chats`; kamar
never answers one for you. It stops its Claude Code after `chat.idle` (30m)
waiting for you, to go on in the same session with your next message. You choose its `model` and
`effort` when it starts, and change them later (`POST /api/chats/{id}/model`), from Claude's next
answer on, with an empty one for Claude Code's own; the conversation keeps those Claude Code says it goes on with; `GET /api/chats/commands` lists the commands and skills it takes with a slash, where the conversation `chat` runs or where a new one on `repo` would. If the computer it runs
on goes off in the middle, the conversation goes on on the server from a summary of it. On the
server, the agents and conversations run with `oom_score_adj: 500`, so that when memory runs
out the kernel kills them before kamar serve, and so do they on your computers. With `memory: 4G`
in `kamar.yaml`, or in Settings, Computers, the agents, setups and checks of the server's tasks
share at most that much, in the slice of the systemd user manager of kamar's user, which
`sudo loginctl enable-linger <user>` keeps running for a service.

The Changes tab of a task or a pull request draws the lines near the screen first and the rest
while the browser is idle. It comes with the files that match `diff.generated` closed (globs, by
default lockfiles, snapshots, minified, vendored and built files), and any file of more than
`diff.fold_lines` lines of diff (600 by default, 0 for none) behind a button; Settings,
Appearance changes both.

### Kamar's own repository

A pull request merged on its own (`automerge: safe`) may not touch the files of any
repository's CI and deploy: `.github/**`, `.gitlab-ci.yml`, `.circleci/**` and
`scripts/deploy*`. A repository names its own paths in `automerge_protected`, which replaces
those. A kamar that works on this repository names, in its `kamar.yaml`, where kamar keeps its
secrets and its Access and the sums of its published migrations, one file each:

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

### Deploying the server

`KAMAR_DEPLOY_SSH=<user@host> make deploy` updates a server that runs kamar as the systemd
service `kamar`. It refuses a tree with uncommitted changes, runs `go vet` and `go test`, and
asks the server for the tasks running anywhere, the server or your computers: while there are
some, it lists them and where they run, and stops. Then it runs `make server`, looks at the
tasks again in case one started meanwhile, checks the service's data folder has its
`kamar.db`, installs the
Linux binary where the service starts it from, the path of its `ExecStart`, and those of
`build/dist/` in the `dist` folder of the service's data, owned by its user (the binary only
when its folder is the user's too; elsewhere it stays root's, and kamar cannot update itself
there), restarts the service, and checks it is active and that its process says the version
just built. It refuses an `ExecStart` whose program is not `kamar`. If a step fails it stops
and says which.

- `WAIT=1` pauses the queue instead of refusing, waits for the running tasks to end, deploys,
  and resumes the queue at the end, also when the deploy fails; a queue that was paused
  already stays paused.
- `FORCE=1` deploys without looking at the tasks.

The ssh user needs `sudo` on the server; it asks for a password when you run it at a terminal.
The first deploy onto a kamar older than `kamar tasks --running` and `kamar pause --status`
cannot look at the tasks: check
them with `kamar tasks` there and deploy with `FORCE=1`.

### The server updates itself

With `update: {on: true}` in `kamar.yaml`, `kamar serve` looks every five minutes for a newer
kamar and installs it. `update.channel` says from where:

- `releases`, the releases `v*` of `17tayyy/kamar` that `install.sh` installs, for Linux and macOS
  on amd64 and arm64, prereleases aside. Before it downloads any program it checks, as `install.sh`
  does but with no `cosign` to install, that `release.yml` of that repository signed the release's
  `SHA256SUMS` at its tag or on `main`, and that they name its version. It installs nothing whose
  signature or sums do not hold, and never tries that release again. Sigstore's keys, which it
  brings up to date from `tuf-repo-cdn.sigstore.dev`, stay in `sigstore/` of the data folder.
- `main`, each build of `main` that CI published as a prerelease `build-<version>` once its checks
  passed (or, while there is none, the newest green run that kept the build as an artifact, as CI
  did before). It is only for Linux on amd64, and carries `SHA256SUMS` but no signature.

Left out, kamar goes on from where the one that runs came: a release takes the releases, and a
build of `main`, or a kamar that updated itself to one, goes on with `main`, as does one with
`update.branch` set. Either way it installs only what comes after the version that runs. A release
does not carry the desktop app for Windows, which a server on `main` offers. `repo`, `branch` (of
the builds), `every` and `wait` change where and how often it looks.

It waits only for what a restart of `kamar serve` cuts: the tasks and the conversations that run
on the server itself, and what the server is doing, such as a merge, a publication or a summary.
The tasks of your computers go on there while it restarts and report to it once it answers, so
they hold nothing, and your computers keep taking tasks all along. When something still runs on
the server after `wait` (30m by default), the server starts no task or conversation of its own,
saying why, for up to `max_hold` (15m by default, also in Settings, Server); past that it goes on,
and the update waits until nothing runs there. It cuts nothing. The status of the queue in the app
says which version waits, for what, and since when the server is held. Then it downloads the new
version, checks it against its `SHA256SUMS` and that its kamar says the version expected, puts
`dist/` in the data folder and the new kamar in place of its own program, keeping the one before as
`<program>.prev`, and runs it in its stead. The new kamar lets the server start its own tasks
again once it answers.

Your computers follow it. One whose kamar is older than the server's, on a system the server has
kamar for, takes no new tasks, also on the first time it asks after starting: it ends those it
runs, updates and goes on. Its tasks, and those you start there, wait in its queue meanwhile, and
the app shows it as updating. It waits so for up to `update.machine_hold` (1h by default, also
in Settings, Server); past that it takes tasks again and updates as soon as it is free.

The kamar before watches the first start of the new one, which runs as its child: when the new
program cannot run, ends before it answers, for whatever reason, or takes over ten minutes, the
one before puts itself back, with its `dist/`, and serves again, with nothing needed of the new
one or of what runs the service. The new one is never installed again. While the one before closes,
the new one waits as `<program>.next`, and only its watcher puts it in place. So a kamar told to
stop in the middle of an update, or killed before the new one starts, leaves the one before in
place, which installs the new version later. Only a power cut in that first start, or a SIGKILL of
both, leaves a new version in place that nobody has seen serve. The watcher, `kamar watch-update`,
stays as the main process of the service until the next restart. This has been tried on Linux,
under systemd; on macOS, under launchd, it builds but nobody has tried it. From then on the
new version looks after itself while on trial: when it does not answer within two minutes, or
starts a fourth time in a row without staying up, as when systemd restarts it again and again, it
gives way to the one before too. The log says `updated itself to …` and `rolled back to …`;
Settings, Server says the version that runs, the last one installed on its own and what went
wrong. `update.json`, in the data folder, keeps the same.

The releases of a public repository need no GitHub token. `main` does: one that reaches the
repository with Contents set to read, for the prereleases (and Actions set to read while it still
takes artifacts). Either way kamar has to write where its program is: a kamar in `/usr/local/bin`,
owned by root, only says so. Install it where the service's user writes, such as
`~/.local/bin/kamar`, and point the service's `ExecStart` to it. `update.api` points it at another
address that stands for GitHub's API, which gets no token, as tests do.

## Checks

Every pull request to `main` and every push to `main` runs `.github/workflows/ci.yml`: on a
pull request it tests the merge with `main` as it is then. `make test` runs the same at home,
which is, one by one:

```sh
go vet ./...
go test ./...
cd ui && pnpm install --frozen-lockfile && pnpm check
go run ./scripts/pluginversion origin/main
```

The last one, the `plugin` job of a pull request, fails when the branch changes something
under `plugin/` against where it left the base and `version` in
`plugin/.claude-plugin/plugin.json` is not greater (semver) than the base's: `claude plugin
update` compares that version, and a computer that installed the plugin from a marketplace
would keep the old files. It lists the files that changed and the version to set. If
`.claude-plugin/marketplace.json` gives the plugin a version, it has to be the same. It counts
uncommitted and new files too. `make plugin-version` runs it alone, against `origin/main` or
`BASE=<ref>`; as a kamar gate:

```yaml
- plugin= make plugin-version
```

`pnpm check` in `ui/`, the `ui` job, checks its types, its format and its tests; as a kamar gate,
which runs only for what it covers:

```yaml
- ui[ui/**,NOTICE]=cd ui && pnpm install --frozen-lockfile && pnpm check
```

On a push to `main`, once those pass, the `build` job runs `make server` with the version
`make deploy` would give the same commit (`git describe --always --dirty --exclude='*'`) and
publishes what it makes as the prerelease `build-<version>`, at that commit, with one file,
`kamar-<version>.zip`: the Linux binary `kamar-linux-amd64`, with the desktop app inside, the
binaries of `dist/` and `SHA256SUMS`. Releases do not count against the account's storage for
Actions, as artifacts did. The job keeps the three newest of these prereleases and deletes the
older ones with their tags; they are not releases, and `install.sh`, which follows the latest
release, never takes them. It is on the repository's Releases page, or with the GitHub CLI:

```sh
gh release download build-<version> --pattern 'kamar-*.zip'
unzip kamar-<version>.zip
sha256sum -c SHA256SUMS
chmod +x kamar-linux-amd64 dist/*
```

The zip may lose the binaries' executable bit.

A change to the database is a new file `internal/store/migrations/<YYYYMMDDhhmm>-<what>.sql`,
named after the time it is written, whatever the last one is: kamar applies the ones a
database lacks, in the order of their names, and records each in its `schema_migrations`.
`go test ./internal/store` fails while it has no fingerprint, and on a published one that
changed; `KAMAR_RECORD_MIGRATIONS=1 go test ./internal/store -run
TestPublishedMigrationsAreNotEdited` records it in `internal/store/testdata/migrations/`. A
published step is never edited: what changes goes in a new file.

## How it is meant to work

- **One Go program.** `kamar serve` runs the factory and the API on one SQLite database,
  and `kamar mcp` serves the same to Claude Code. The same binary is the client on your
  machines.
- **The factory is code, not a model.** Each task moves through fixed steps: admission,
  plan, reproduce, implement, gates, review, draft pull request, learn. Code decides
  what runs, in what order and within which limits: agents at once, time per step, and
  two review rounds before a person takes over. A second agent reads the code again for
  each finding of the reviewer that blocks: one it shows to be wrong becomes minor and
  costs no round. A round that changes nothing of what failed, or a problem the reviewer
  finds again after a round to fix it, takes the task to a person with rounds left.
- **Agents are Claude Code.** Each step is `claude -p` in the task's worktree, with
  stream-json output, a session id and narrow permissions. Lint, types and tests run
  outside the agent, and the agent that implements cannot touch the tests that judge it.
  Agents commit locally; kamar pushes the branch and opens the pull request, so agents
  never hold a token that writes to GitHub in their environment.
- **The agents' boundary.** What each agent may read, write, run and reach today, what
  text others wrote reaches them, what the Claude Code sandbox closes as tried, and the
  plan to close the rest: [docs/agent-boundary.md](docs/agent-boundary.md).
- **You talk to it from Claude Code.** Kamar keeps no chat of its own: any Claude Code
  session with kamar's plugin reads the tasks, the pull requests, what reached production
  and the brain, and hands ready work to the factory, which you confirm before it runs.
- **A board of its own.** Tasks show on a board with their state and their live agent
  sessions. Issues from Linear are mirrored, and
  progress is written back there.
- **A log between agents.** Each agent leaves what it did, what it decided and what it
  ran into. The next agents read it, and the learn step turns what lasts
  into tests, rules or notes in the memory.
- **Memory.** Notes tied to the code, commits and issues they cite, checked against
  them, from [wong](https://github.com/17tayyy/wong). The brain's core, `github.com/17tayyy/wong/memory/...`,
  is changed in 17tayyy/wong, and kamar takes the change by raising its version of `github.com/17tayyy/wong`.

Everything goes through an API, so the desktop app is one more client.

## License

AGPL-3.0, see [LICENSE](LICENSE). [NOTICE](NOTICE) lists what is adapted from others, with its license.
