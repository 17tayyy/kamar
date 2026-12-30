# Security

What kamar protects and what it does not. To report a vulnerability, see [the security policy](../SECURITY.md).

## What an agent can reach

Every agent runs as the user who runs kamar. So it reads what that user reads, the task's agent has the whole
terminal, and its commands reach any host:

- **The GitHub token is not in its environment.** Agents commit on their computer, and kamar pushes the branch and
  opens the pull request, with a git that loads nothing an agent could configure. But the token is a file in
  kamar's folders, and an agent that goes looking for it can read it.
- **A secret of the repository is in its environment**, unless you say which hosts it goes to, as below.
- **It is only asked not to weaken the tests and the checks that judge it.** The reviewer looks for that: it is told
  which files that define the checks changed, and asks whether a test was weakened. And `automerge: safe` leaves for
  you a pull request that touches [the paths you protect](configuration.md#pull-requests-that-merge-on-their-own).
- **A task's agents load your own Claude Code settings**, with your skills, plugins and hooks, unless you say
  otherwise, and of your MCP servers only those you name: see [what a task's agents work
  with](configuration.md#what-a-tasks-agents-work-with).

[The agents' boundary](agent-boundary.md) says it agent by agent, with the code that does each thing, what the
Claude Code sandbox closes when tried, and the steps to close the rest.

## Secrets the agent cannot read

A secret may say which hosts it goes to, and in which header. Its tasks then get a marker in its variable,
different for each task, and never the value. For each such task kamar runs a proxy on the task's computer,
which the task's environment names, and the proxy puts the value in as the request leaves: only in that
header, and only to those hosts.

```yaml
repos:
  - source: owner/name
    secrets:
      - name: PAYMENTS_KEY            # its value stays in kamar's vault, never here
        hosts: [api.example.com]
        header: "Authorization: Bearer"   # the default; or x-api-key, api-key, Authorization: Basic…
```

The same goes in the repository's keys, in Settings, Projects, or at a terminal:
`kamar secrets set owner/name PAYMENTS_KEY --host api.example.com`, `kamar secrets hosts` to change them, and
`--anywhere` to take them away. A host is one whole name, by HTTPS on port 443 unless it says another, as
`api.example.com:8443`; `http://` before it allows plain HTTP. A header with a scheme, such as `Bearer`, takes
the value only after that scheme.

What it protects:

- The agent, the setup and the gates cannot print, commit or send the value: kamar does not give it to them.
  In a task, `kamar secrets env` leaves these secrets out. Once a repository has one, no `kamar secrets`
  command run by a task changes its secrets or their hosts, and the rules of its agent deny it those commands.
- A request that carries the marker to any other host is cut. The task says so, and so does an alert in the
  app: something tried to take the secret out. So does one of the setup of a worktree kamar makes ready before
  any task.
- A task says which secrets its agent could read, and which it only had a marker of.

What it does not:

- A secret without hosts works as before: the agent can read it.
- What goes on outside HTTP and HTTPS, such as a database's password or an encryption key, and what runs in
  Docker containers, need the value itself: leave those secrets without hosts. The same goes for a program
  that signs with the secret instead of sending it.
- The agent can still use the secret at its own hosts, for whatever they let it do; and a host that answers
  with the headers it got shows it the value. Give a key as few rights as it needs.
- The marker is looked for as it is, in the address, the headers and the body. Compressed or encoded it passes
  unseen, as in a WebSocket or in what the agent tells its own model; it is worth nothing there, but no alert
  says so. A program that ignores the proxy sends only the marker too.
- The agent runs as your user. Kamar keeps its file tools out of kamar's folder, but until its terminal is
  sandboxed a command could look for the value where kamar has it, in the vault or in its memory, or ask
  kamar's server for it as you, with this computer's token or by making `kamar secrets` believe it runs
  outside a task: see [the agents' boundary](agent-boundary.md).
- Your own Claude Code sessions get every secret as it is.
- A worktree whose setup wrote the value to a file before the secret had hosts still has it.
- The hosts are what makes a secret one of these. Remove the repository in the app and kamar forgets its
  secrets with hosts, so give them again if you add it back; delete the hosts from `kamar.yaml` by hand and
  its tasks get the value.

An MCP server that names such a secret as `${NAME}` gets the marker too, so the secret's hosts have to include
the server's.

In a task with such a secret, every HTTPS request but those to Claude itself goes through the proxy, with a
certificate authority made for that task: curl, Git, Go, Node.js, Python, Deno and Cargo trust it through
their variables. A program that only trusts its own list of authorities, as Java, a browser and Go on macOS
do, fails instead. Requests to this computer (`localhost`) go straight, unless a secret goes there. A computer
connected with an older kamar gets none of these secrets until it updates.

Node.js takes the proxy from its environment since 22.21 in version 22, and since 24. An older one ignores it,
as some programs do: the marker reaches the API as it is, and the API answers that the key is wrong, usually
with a 401. The value does not leave, but nothing in kamar says why either: update Node.js, or have the
program use the proxy in `HTTPS_PROXY`.

## Public repositories

On a public repository, where anyone can read its pull requests, kamar writes nothing internal there: a task's
branch is `change/<token>`, with a Linear issue in front if it has one, and names neither the task nor kamar;
its pull request has a neutral description in English its agent writes, its checks, the open pull requests on
the same files, by number, and, when its issue is one of that repository on GitHub, the line that closes it,
but not the task's text, nor other work under way, nor a link to kamar; its commits carry no `Task:`; the pull
request that undoes a merge says only what it undoes and why; a draft comment on a pull request's decision
carries nothing of the brain; and the issues a report proposes there are written with nothing internal, whose
evidence stays in the report, and their proposal says anyone will be able to read them. Kamar asks GitHub each
time, and a repository it cannot tell of counts as public. A private one you are about to open goes the same
way, whatever GitHub says, with `public: true` under it in `kamar.yaml`, "Write in it as public" in its
settings or `public` in `edit_repo`: mark it before opening it: what kamar wrote there before stays as it was,
and a task whose branch was made before waits for you instead of pushing more. Once GitHub says the repository
is public, kamar rewrites the title and text of its tasks' open pull requests, once. Briefing pull requests on
its own still goes by what GitHub says.
