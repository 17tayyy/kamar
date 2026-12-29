# Security policy

kamar runs coding agents with your credentials on your computers, so a flaw in it can reach a lot. Thank you for telling
us in private first.

## Report a vulnerability

Use [GitHub's private report form](https://github.com/17tayyy/kamar/security/advisories/new), which is also in the
repository's Security tab, under "Report a vulnerability". Only the maintainers and you see it. Do not open an issue or
a pull request for it, nor write about it in a public one.

Say what you can of:

- the version (`kamar --version`, or the commit), the system, and whether it is `kamar serve`, a worker or the desktop app;
- the steps or the smallest example that shows it, and what somebody gains with it;
- how you would like to be credited, if you would.

Take out real secrets, tokens and private code before you send it.

kamar is kept by few hands: expect an answer in days, not hours. We confirm it with you there, prepare the fix in
private, and publish the advisory with the release that carries the fix, with your name if you want it.

## Versions

Fixes go to `main` and to the next release. Older releases get none: update to the latest one.

## In scope

- Reaching the app or the API of `kamar serve` without a paired device or its token, or from another site open in the
  same browser.
- Text somebody else writes, such as an issue, a comment, a pull request or a CI log, that has kamar itself do
  something it should not: run a command, push or merge what it should hold, or give an agent that only reads the means
  to change something.
- A secret that [names its hosts](docs/security.md#secrets-the-agent-cannot-read) and reaches the agent, the logs or
  another host.
- Something internal that kamar writes in [a public repository](docs/security.md#public-repositories).
- kamar's GitHub token in the environment of an agent, or used by a git that an agent can configure.
- `install.sh`, the updates or the releases taking a file that this repository did not sign or build.
- A task, a worker or a device that reads or changes what belongs to another and should not.

## Out of scope

- What [the security page](docs/security.md) and [the agents' boundary](docs/agent-boundary.md) already say an agent can
  reach: it runs as your user, with the whole terminal, and reads a secret that names no hosts. A way around a limit
  those pages say does hold is in scope.
- What needs somebody to be already in your account or your computer.
- Flaws of Claude Code, GitHub or another program kamar uses: report them to whoever makes it. If the way kamar uses it
  makes them worse, tell us too.
- What a scanner prints, with no way to use it against kamar.

Try it only on a kamar and on repositories of your own.
