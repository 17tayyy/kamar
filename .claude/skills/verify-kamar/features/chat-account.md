# The Claude account of the chats

A computer, or kamar's server, whose conversations and Remote Control run with another Claude account than its tasks:
Settings, Claude accounts, lists each account with the computers that have it, signs in to one more and sends the tasks or
the chats of a computer to another, and the plan at the foot of the bar shows how much of each account's is used, by its
email. Only the plan of the tasks holds the queue.

## Sub-features

- `account-none`: with nothing set, conversations and tasks run with the same configuration and the foot names no account.
- `account-connect`: the button asks Claude Code there for Claude's page, takes the code the page gives and signs in, and
  the fold of the conversations has those of the computer go with it.
- `account-apart`: a conversation and a task of the same computer run with a different `CLAUDE_CONFIG_DIR`.
- `account-folder`: the folder set by hand in `worker.yaml` or `kamar.yaml`.
- `account-usage`: both plans at the foot of `/`, and the queue that goes on though the chats' plan is full.

## How to get to it (user POV)

- Settings, Claude accounts: signing in to another, and folded, the account of the conversations of each computer.
- `chat_claude_config` in a computer's `worker.yaml`; `chat.claude_config` in the server's `kamar.yaml`.
- The plan, at the foot of the bar; `chat_plans` in `status`.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. Give the tasks an account of their own before the worker starts:
  `C=$RUN/worker/home/.claude-tasks; mkdir -p $C; echo tasks@example.com > $C/double-account; echo 34 > $C/double-used`.
  Then `$V worker`, add `claude_config: ~/.claude-tasks` to `$RUN/worker/home/.config/kamar/worker.yaml` and
  `$V worker restart`.

- **Nothing set.** `$V api POST /chats '{"repo":"demo","text":"LIST"}'` and a task on the worker: every new
  `$RUN/agent/config-<n>` says `.claude-tasks`. `$V browse one goto=/ 'click=[data-pop-opens=plan]' 'wait=[data-pop]' sleep=400 shot=plan` has one account.
- **Sign in to it.** `$V browse connect 'goto=/?settings=accounts' 'click=[data-do=sign-in]' 'click=[data-on=verify-worker]'
  'wait=[data-login][data-stage=code]' sleep=400 shot=page 'fill=[data-login] input::good' press=Enter
  'wait=[data-row="account-chats@example.com"]' sleep=400 shot=signed-in`.
  The code `bad` ends in `[data-stage=failed]` with what Claude Code said. It goes to a folder of its own, the
  first of `~/.claude-2`, `~/.claude-3`… that is free: `.claude-2` below.
- **Give it the chats.** `$V browse use-for-chats 'goto=/?settings=accounts' 'click=[data-fold]' 'click=[data-row=chats-verify-worker] button'
  'click=[role=menuitemradio]:has-text("chats@example.com")' sleep=600 shot=chats`: the row then says that account.
- **Each with its own.** Another conversation and another task on the worker: the last `$RUN/agent/config-<n>` of the
  conversation (its `args-<n>` has `--permission-prompts`) says `.claude-2`, and those of the task `.claude-tasks`.
  While a conversation is open, `tr '\0' '\n' < /proc/<pid>/environ | grep CLAUDE_CONFIG_DIR` says it of the process.
- **An open one goes over.** Open a conversation on the worker before giving the account the chats: within seconds of it,
  `running` in `$V api GET /chats/<id>` is false, and its next message (`$V api POST /chats/<id>/messages '{"text":"LIST"}'`)
  runs with `.claude-2` and `--resume`. `$RUN/worker/data/chat-accounts` has every folder they ran with.
- **Both plans.** `$V browse two goto=/ 'click=[data-pop-opens=plan]' 'expect=[data-account="tasks@example.com"]::34'
  'expect=[data-account="chats@example.com"]::12' sleep=400 shot=plan`; `$V api GET /status` has `plan.account` and `chat_plans`. The plan of the
  tasks is that of the computer where the last one started: with that on the server, the foot keeps the seed's 12 % and
  88 %. Run one on the worker and `$V worker restart` before this.
- **The chats' plan holds nothing.** `echo 100 > $RUN/worker/home/.claude-2/double-used`, `$V worker restart`, and
  once `chat_plans` says 100 a task still starts.
- **Remote Control.** Add `remote_control: ~/` to `worker.yaml`: within a minute `$RUN/agent/config-remote-control` says
  `.claude-2`.

## Gotchas

- The double takes any code but `bad` and signs in as `chats@example.com`; no run reaches Claude.
- `~/.claude` goes to Claude Code without the variable, as it is its own folder: `config-<n>` says `none`.
- `kamar worker` reads `worker.yaml` when it starts; what Settings say reaches it at once.
- The usage is read when the account changes and every 15 minutes: restart the worker to have it read again.
