# The Claude account of the chats

A computer, or kamar's server, whose conversations and Remote Control run with another Claude account than its tasks:
the user connects it with a button in Settings, Computers, and the foot of the new interface's sidebar shows how much of
each account's plan is used, by its name. Only the plan of the tasks holds the queue.

## Sub-features

- `account-none`: with nothing set, conversations and tasks run with the same configuration and the foot names no account.
- `account-connect`: the button asks Claude Code there for Claude's page, takes the code the page gives and connects it.
- `account-apart`: a conversation and a task of the same computer run with a different `CLAUDE_CONFIG_DIR`.
- `account-folder`: the folder set by hand in Settings or in `worker.yaml`, and back to `worker.yaml`.
- `account-usage`: both plans at the foot of `/next/`, and the queue that goes on though the chats' plan is full.

## How to get to it (user POV)

- Settings, Computers: "Connect an account for the chats" on a computer's row, or under the server's account.
- `chat_claude_config` in a computer's `worker.yaml`; `chat.claude_config` in the server's `kamar.yaml`.
- `/next/`, at the foot of the sidebar; `chat_plans` in `status`.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. Give the tasks an account of their own before the worker starts:
  `C=$RUN/worker/home/.claude-tasks; mkdir -p $C; echo tasks@example.com > $C/double-account; echo 34 > $C/double-used`.
  Then `$V worker`, add `claude_config: ~/.claude-tasks` to `$RUN/worker/home/.config/kamar/worker.yaml` and
  `$V worker restart`.

- **Nothing set.** `$V api POST /chats '{"repo":"demo","text":"LIST"}'` and a task on the worker: every new
  `$RUN/agent/config-<n>` says `.claude-tasks`. `$V browse one goto=/next/ sleep=400 shot=foot` names no account.
- **Connect it.** `$V browse connect goto=/settings/computers click='[data-chat-account=verify-worker] button:has-text("Connect an account")'
  wait='[data-chat-account=verify-worker] a.btn.primary' shot=page fill='[data-chat-account=verify-worker] input::good'
  click='[data-chat-account=verify-worker] button:has-text("Connect")'
  expect='[data-chat-account=verify-worker] .chat-account-now::chats@example.com::30' shot=connected`. The code `bad` ends
  with "The account did not connect" and what Claude Code said.
- **Each with its own.** Another conversation and another task on the worker: the last `$RUN/agent/config-<n>` of the
  conversation (its `args-<n>` has `--permission-prompts`) says `.claude-chats`, and those of the task `.claude-tasks`.
  While a conversation is open, `tr '\0' '\n' < /proc/<pid>/environ | grep CLAUDE_CONFIG_DIR` says it of the process.
- **An open one goes over.** Open a conversation on the worker before connecting the account: within seconds of it,
  `running` in `$V api GET /chats/<id>` is false, and its next message (`$V api POST /chats/<id>/messages '{"text":"LIST"}'`)
  runs with `.claude-chats` and `--resume`. `$RUN/worker/data/chat-accounts` has every folder they ran with.
- **Both plans.** `$V browse two goto=/next/ wait='[data-plan=Chats]' expect='[data-plan=Tasks]::34 %'
  expect='[data-plan=Chats]::12 %' shot=foot`; `$V api GET /status` has `plan.account` and `chat_plans`.
- **The chats' plan holds nothing.** `echo 100 > $RUN/worker/home/.claude-chats/double-used`, `$V worker restart`, and
  once `chat_plans` says 100 a task still starts.
- **Remote Control.** Add `remote_control: ~/` to `worker.yaml`: within a minute `$RUN/agent/config-remote-control` says
  `.claude-chats`.

## Gotchas

- The double takes any code but `bad` and signs in as `chats@example.com`; no run reaches Claude.
- `~/.claude` goes to Claude Code without the variable, as it is its own folder: `config-<n>` says `none`.
- `kamar worker` reads `worker.yaml` when it starts; what Settings say reaches it at once.
- The usage is read when the account changes and every 15 minutes: restart the worker to have it read again.
