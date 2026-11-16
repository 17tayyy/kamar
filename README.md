# kamar

A self-hosted system that runs coding agents on your issues.

You talk to one orchestrator, Strange, in a chat. It reads what is going on, splits the
work and proposes it; once you approve, a factory runs several Claude Code agents in
parallel, each in its own git worktree, and every piece of work ends in a draft pull
request. You watch the agents work live and merge what you want.

**Status:** early. The factory, the Linear intake, the pull request briefs, the MCP server,
Strange with its digests, the API and a first desktop app work; mobile is the same interface
opened from the phone.

## Try it

`kamar run` takes one task through an agent and the gates, in a clone and worktree of
its own, so your checkout is never touched:

```sh
go build -o ~/.local/bin/kamar ./cmd/kamar    # from a clone of this repository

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
write. Agents never see it. `kamar run --help` has the rest.

For more than one task, leave `kamar serve` running and pick your repositories in the
app: the first time, it lists the git checkouts in your home folder and the repositories
your GitHub token reaches to choose from, so kamar can run on a server with none checked
out, and Settings changes them later, along with Strange, the digests, Linear and the keys. It
runs queued tasks a few agents at a time, waits when the Claude plan nears its limits,
takes Linear issues that carry the `kamar` label, and follows every pull request and
release of those repositories. The app keeps all of it in `kamar.yaml` in the same
folder, which you can also write by hand; kamar reads it again when it changes:

```yaml
repos:
  - source: ~/code/myproject      # a checkout, or a URL git can clone
    gates: ["go vet ./...", "go test ./..."]
    release: {tags: "v*"}         # or {branch: main}: what reaching production means
```

- Nothing starts on its own. Tasks made in the app, approved from Strange or taken from Linear
  wait in the backlog until you start each, from its page, on the server or one of your
  computers; the app and Strange's card can also create and start at once. `kamar start <id>`
  starts one, `kamar add` queues a task at once, `kamar tasks` and `kamar task <id>` show how
  they went, and `kamar cancel <id>` drops one or stops it while it runs. `kamar pause`
  keeps queued tasks from starting, and `kamar resume` lets them go on; the apps do the
  same from the sidebar.
- `kamar prs` lists the pull requests waiting for a merge, yours, your teammates' and
  kamar's, each with a brief: what it does, why, its risks by area of the code and what it
  does beyond what it was asked. When a pull request gets new commits, its next brief says
  what they changed, which risks are new and which went away. Kamar briefs a private
  repository's pull requests on its own, and a public one's, where anyone can open one, only
  when you ask on its page; each repository's settings change that. `kamar pr owner/name#7` shows
  a brief whole, and `kamar releases` shows what reached production and why.
- `kamar mcp` gives Claude Code the same: what is going on, the tasks, the pull requests
  and their briefs, the releases, and work to queue, stop or publish. Add it once with
  `claude mcp add --scope user kamar -- kamar mcp`.
- `kamar strange` is a conversation with Strange. It reads all of the above and answers;
  when you want work done, it proposes it, and kamar shows you a card to approve all of
  it, part or none. Nothing runs before you approve, there or later with `kamar approve`.
  `kamar strange ls` lists the conversations, and `kamar strange <id>` goes on with one.
- Repositories group into projects, such as a product with its backend and its frontend; a new
  one goes to the project named after the folder it lives in. Pick a project at the top of the
  sidebar to see only its work, and Strange keeps to it in the conversations started there.
  Each project can sign its commits with an author of its own.
- You can talk to Strange: hold Space in the composer, or press the microphone. `kamar whisper`
  transcribes on your own machine with faster-whisper (on the GPU when there is one, brought by
  uv the first time), so your audio never leaves it; Settings, Voice, has a button that sets it
  up, and `kamar serve` keeps it running. Any service with OpenAI's transcription API works too.
- `kamar digest` has Strange tell what happened since the last digest, or what you ask,
  such as `kamar digest "what reached production this week, and why"`. `kamar serve`
  writes the digests you list in `kamar.yaml` on their own:

```yaml
strange:
  language: English               # what Strange answers in when you have not written
digests:
  - name: morning
    at: "09:00"
    days: [mon, tue, wed, thu, fri]
    ask: Everything since the last one, what needs me first.
  - name: production
    every: 24h
    ask: What reached production, and why.
```

## The app

`kamar serve` also serves kamar's interface and its API, on `127.0.0.1:7473` by default
(`--listen`): what needs you, Strange, the tasks as a list or a board with their live
sessions, the pull requests with their briefs, and what reached production. Build kamar with
it inside with `make` (it needs Node and pnpm for `web/`), and open it from:

- **The desktop app**, in `app/`: a window on that interface with an icon in the tray, built
  with [Wails](https://wails.io). `make app` builds it for Windows.
- **A browser or a phone**, at kamar serve's address. On a phone, add it to the home screen.

Every device pairs once: it shows a code, and `kamar pair <code>` at a terminal of yours
approves it. `kamar devices` lists them and `kamar devices rm <id>` unpairs one.

Kamar notifies you when a task finishes, Strange proposes work, a digest comes out or Strange
answers: turn it on per device in Settings, Notifications, and choose what about. A phone or a
browser gets them even with kamar closed, through its push service (Apple's, Google's or
Mozilla's), encrypted for that one device so the service cannot read them; the desktop app
shows them while it runs. While you look at kamar on one device, the others keep quiet. On an
iPhone, add kamar to the home screen first and turn notifications on from there.

A phone needs kamar over HTTPS, for the home screen app, the microphone and notifications. The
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
putting it in place.

Your computers can run tasks too, with their own Claude, clones and GitHub token, while kamar's
server keeps everything in sync and runs the rest. On each, `kamar worker connect
https://kamar.example.com` asks to be paired, which you approve on the server with `kamar pair`,
and `kamar worker` runs the tasks meant for that computer. Each task says where it runs, the
server or one of your computers, and waits for that computer while it is off; Settings says
where new tasks go.

## How it is meant to work

- **One Go program.** `kamar serve` runs the factory and the API on one SQLite database,
  and `kamar mcp` serves the same to Claude Code. The same binary is the client on your
  machines.
- **The factory is code, not a model.** Each task moves through fixed steps: admission,
  plan, reproduce, implement, gates, review, draft pull request, learn. Code decides
  what runs, in what order and within which limits: agents at once, turns per step, and
  two review rounds before a person takes over.
- **Agents are Claude Code.** Each step is `claude -p` in the task's worktree, with
  stream-json output, a session id and narrow permissions. Lint, types and tests run
  outside the agent, and the agent that implements cannot touch the tests that judge it.
  Agents commit locally; kamar pushes the branch and opens the pull request, so agents
  never hold a token that writes to GitHub.
- **Strange consults and delegates.** Each conversation is a Claude Code session whose
  only tools are kamar's: read the tasks, the pull requests and what reached production
  (later also the memory and the log), and propose work. It never approves its own
  proposals, and it never writes code itself.
- **A board of its own.** Tasks show on a board with their state, their live agent
  sessions and the conversation that started them. Issues from Linear are mirrored, and
  progress is written back there.
- **A log between agents.** Each agent leaves what it did, what it decided and what it
  ran into. The next agents and Strange read it, and the learn step turns what lasts
  into tests, rules or notes in the memory.
- **Memory.** Notes tied to the code, commits and issues they cite, checked against
  them, from [wong](https://github.com/17tayyy/wong).

Everything goes through an API, so the desktop app is one more client.

## License

AGPL-3.0, see [LICENSE](LICENSE).
