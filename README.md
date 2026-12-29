<p align="center">
  <img src="scripts/icons/icon.svg" width="88" alt="kamar's logo">
</p>

<h1 align="center">kamar</h1>

<p align="center">Hand it an issue, get back a reviewed pull request.</p>

<p align="center">
  <a href="https://github.com/17tayyy/kamar/actions/workflows/ci.yml"><img src="https://github.com/17tayyy/kamar/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI of main"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/17tayyy/kamar" alt="License"></a>
</p>

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="docs/assets/demo-phone-dark.webp">
  <source media="(max-width: 600px)" srcset="docs/assets/demo-phone-light.webp">
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/demo-dark.webp">
  <img src="docs/assets/demo-light.webp" alt="A recording of kamar's app: an issue starts from the board, an agent works on it, the reviewer sends it back once and then approves it, and its pull request waits in the inbox with a screenshot">
</picture>

kamar runs Claude Code agents in parallel on your own computers, each in its own copy of the repository. Your checks
and a reviewer agent judge every change before you see it. It stops you only when there is something for you to decide.

## What makes it different

### An inbox of what waits for you

What needs you is in one place: a question from an agent, a missing key, a pull request to review. You settle one and
the next one opens. What is running moves on its own, and your phone can tell you when something new waits.

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="docs/assets/inbox-phone-dark.webp">
  <source media="(max-width: 600px)" srcset="docs/assets/inbox-phone-light.webp">
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/inbox-dark.webp">
  <img src="docs/assets/inbox-light.webp" alt="The inbox: a question from an agent, open with its two answers to pick from, and a pull request ready to merge under it; in the bar, what is running right now">
</picture>

### Every change comes with its proof

A task says when it is done, and its agent has to show each point: a test run, a screenshot, a video. They stay with
the task, next to what the checks printed and what the reviewer found.

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="docs/assets/work-phone-dark.webp">
  <source media="(max-width: 600px)" srcset="docs/assets/work-phone-light.webp">
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/work-dark.webp">
  <img src="docs/assets/work-light.webp" alt="A finished task: its checks passed, the reviewer approved it in the second round, two screenshots show the shop's cart, and the two points it had to meet are ticked with their proof">
</picture>

### The Brain

Agents leave notes on what they learned about your code and how you like things done, and the next ones get those that
bear on the files they touch. kamar checks the notes against the code they cite, and corrects those that no longer
hold.

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="docs/assets/brain-phone-dark.webp">
  <source media="(max-width: 600px)" srcset="docs/assets/brain-phone-light.webp">
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/brain-dark.webp">
  <img src="docs/assets/brain-light.webp" alt="The Brain: the notes in folders, about you and about each project, with yours open, such as that amounts go with two decimals, and beside them a graph of how all of them are linked">
</picture>

### You talk to it from Claude Code

There is no other chat to learn: kamar's plugin gives its tools to any Claude Code session. You say what you want in
your own words, and see each task before it is queued.

**You:** What is waiting for me in shop?

**Claude Code:** Two things. The pull request that fixes the pager is ready: its checks pass and the reviewer approved
it. And the task on the CSV export asks whether dates go in UTC or in the user's time zone; it recommends UTC.

**You:** UTC. And have kamar do issue 42.

**Claude Code:** Answered, and its agent goes on. For issue 42 I would queue this task: "Show the total before
checkout. Done when a test covers an empty cart and a screenshot shows the total." Shall I add it?

## Get started

You need Linux, WSL or macOS, with [Claude Code](https://code.claude.com/docs) signed in, and git with your name and
email set. Pull requests also need a GitHub account.

Install kamar as `~/.local/bin/kamar`, a folder that has to be on your `PATH`:

```sh
curl -fsSL https://raw.githubusercontent.com/17tayyy/kamar/main/install.sh | sh
```

See a task go from issue to pull request on an example repository. Its agents are scripted, so it uses no network and
none of your Claude plan:

```sh
kamar demo
```

Check that this computer has what kamar needs, and fix what fails, as it says, before you go on. A warning is something
kamar works without, such as GitHub until you connect it:

```sh
kamar doctor
```

Add a repository of yours. kamar reads its files, proposes how to set up a copy and the checks that will judge each
change, and saves them once you say yes. It does not run them: run each check there yourself, to see that it passes:

```sh
kamar init ~/code/shop
```

Leave kamar running, with its app at <http://127.0.0.1:7473>. It stays in that terminal until you press Ctrl-C:

```sh
kamar serve
```

Then, once each:

1. **Pair your browser.** Open the app: it shows a code. In another terminal, `kamar pair <code>` lets that browser in.
2. **Connect GitHub.** In the app, open Settings, Connections, GitHub. Until then, a change stays in a branch on your
   computer.
3. **Bring kamar to Claude Code.** `kamar plugin install` adds its plugin, and new sessions have it. Ask one what
   kamar is doing, or hand it your first task.

[Installing](docs/install.md) has how to check a release by hand and how to build kamar from a clone, and
[configuring](docs/configuration.md), what else you can set.

## How it works

Fixed code takes each task through these steps, and an agent only does the part that needs one:

```mermaid
flowchart TD
    issue([An issue]) --> plan[A planner turns it into a task]
    written([A task you write]) --> agent
    plan --> agent[An agent makes the change in its own copy of the repository]
    agent --> checks[Your checks run]
    checks -- one fails --> agent
    checks -- all pass --> trial[The agent tries it end to end, if the repository says how]
    trial --> review[A reviewer agent reads the change]
    review -- finds a problem --> agent
    review -- approves --> pull[Draft pull request]
    pull --> follow[kamar follows it until it is merged]
    follow -- CI fails or it conflicts --> agent
```

If two rounds are not enough, the task waits for you and says why. You can change that number, and
[how it works](docs/how-it-works.md) has each step in detail.

Agents run as your user, so they can read what you can. Read [what that means](docs/security.md) before you hand kamar
a repository or issues you do not trust.

## Status

kamar is starting out: expect things to change. It is used every day on Linux and on WSL, and less on macOS.

## Documentation

- [Install](docs/install.md) and [configure](docs/configuration.md) it
- [Use it](docs/usage.md): the queue, scheduled tasks, guards, pull requests and releases
- [The app](docs/app.md), on the desktop, in a browser or on a phone
- [The brain](docs/brain.md)
- [Your computers](docs/computers.md) and [the server](docs/server.md)
- [With Codex, OpenCode or Cursor](docs/other-agents.md)
- [Security](docs/security.md)
- [Tasks with other agents, and kamar's core and modules](docs/executor-and-core.md): two plans, not done yet

[The index](docs/README.md) has the rest, and [the changelog](CHANGELOG.md), what each version changes.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) says how to set kamar up, test it and propose a change, with each commit signed off.
To tell us that something fails or is missing, [open an issue](https://github.com/17tayyy/kamar/issues/new/choose);
a vulnerability goes in private, as [SECURITY.md](SECURITY.md) says. Coding agents follow [AGENTS.md](AGENTS.md), which
[CLAUDE.md](CLAUDE.md) gives to Claude Code, and everybody, the [code of conduct](CODE_OF_CONDUCT.md).

## License

kamar is under the [Apache-2.0](LICENSE) license, and [NOTICE](NOTICE) lists what it adapts from others.
