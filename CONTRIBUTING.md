# Contributing to kamar

Thank you for your help. Reports of what fails, ideas, docs and code are all welcome, under the
[code of conduct](CODE_OF_CONDUCT.md).

- **Something fails, or you miss something:** [open an issue](https://github.com/17tayyy/kamar/issues/new/choose).
- **A vulnerability:** never in an issue. [SECURITY.md](SECURITY.md) says how to tell us in private.
- **A small fix:** send the pull request.
- **Something larger, or that changes how kamar behaves:** open an issue first, so that we agree on it before you spend
  the time.

## Set it up

You need Linux, WSL or macOS, git, the version of [Go](https://go.dev/dl/) that [go.mod](go.mod) names, and for the
interface Node.js 22 and [pnpm](https://pnpm.io/installation).

```sh
git clone https://github.com/17tayyy/kamar.git
cd kamar
make build        # kamar with its interface inside, as ./kamar
./kamar demo      # a task through every step, with scripted agents: no Claude, no GitHub
```

`go build -o kamar ./cmd/kamar` is faster and leaves the interface out.

If you already use kamar on that computer, do not run your build against it. The recipes in
[`.claude/skills/verify-kamar`](.claude/skills/verify-kamar/SKILL.md) start one apart, with its own home, data and ports.

## Test it

```sh
go vet ./...
go test ./...
cd ui && pnpm install --frozen-lockfile && pnpm check     # when you change ui/
```

`make test` runs all that the CI runs. [Work on kamar](docs/development.md) explains each check, and how to change the
database.

[AGENTS.md](AGENTS.md) has the rules for the code, the tests and the names to use in them. They hold for people and for
coding agents, and Claude Code reads them through [CLAUDE.md](CLAUDE.md). A change made with an agent is welcome: you
read it, you try it and you answer for it.

## Propose the change

1. Work on a branch of your fork, with one subject in each pull request.
2. Write the commits in English, as `type(scope): description`, in lower case and the imperative, with the reason in the
   body: `fix(api): keep the pager waiting for its answer`. The CI checks the form. Some old subjects in `main` are in
   Spanish; they stay as they are, and from now on they all go in English.
3. Sign each commit off, as below.
4. Open the pull request against `main`. [Its template](.github/pull_request_template.md) asks what changes, why, and
   how you tried it: say what you ran and what you saw, with a screenshot when it changes the interface.

## Sign your commits

kamar takes contributions under the [Developer Certificate of Origin](https://developercertificate.org/), the DCO: by
signing a commit off you say that you wrote it, or have the right to send it, under kamar's license. There is no
contributor license agreement to sign.

`git commit -s` adds the line, with the name and the email of your git configuration:

```
Signed-off-by: Your Name <you@example.com>
```

Every commit of a pull request needs it. If you forgot, `git commit --amend -s` signs the last one, and
`git rebase --signoff origin/main`, all those of your branch.

## License

What you contribute is under kamar's license, [Apache-2.0](LICENSE). If you bring code from somewhere else, say so in the
pull request, and add it to [NOTICE](NOTICE) with its license.
