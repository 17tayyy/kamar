# Conversations with Claude Code

The user talks with Claude Code from kamar: a conversation runs on one of the user's computers when one has a free
slot, or else on kamar's server, stays alive between messages, asks the user each permission Claude Code would ask,
can be stopped in the middle of a turn, and goes on in its session after kamar worker restarts. The web's Chat
(`/chat`, `/chat/<id>`) is the user's path; the API below reads it back.

## Sub-features

- `chat-create` starts a conversation, on the worker when it has a free slot, which takes that slot.
- `chat-tools` has Claude Code use a tool (Bash, ls) and kamar keep the call, its output, the text and the cost.
- `chat-permission` has Claude Code ask a permission, which the user answers.
- `chat-interrupt` stops a turn in the middle.
- `chat-restart` sends a message after kamar worker restarted: the same conversation goes on with `--resume`.
- `chat-server` starts one on kamar's server when no computer has room, up to `chat.server_slots`.

## How to get to it (user POV)

- `POST /api/chats` (`where`, `repo`, `model`, `permission`, `text`), `POST /api/chats/<id>/messages`,
  `/interrupt`, `/permissions/<request>`, `/close`, `/continue`; `GET /api/chats/<id>` and its stream
  `GET /api/chats/<id>/events`.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`, then `$V worker`, and `$V doctor` again with the worker lines `ok`. The
  agent double answers a conversation by a word in each message: `LIST` runs `ls` with Bash, `ASK` asks the permission
  to `touch chat-made.txt`, `SLOW` writes a little and waits for an interrupt, `TOUR` thinks, runs Bash, Read, Grep,
  Edit and kamar's `get_task` and answers in markdown, and `STREAM` writes an answer over about twenty seconds.

- **The screen.** `$V browse chat goto=/chat fill=.ch-input::"TOUR the repo" press=Enter url=…`: the conversation
  opens at `/chat/<id>` and its turn ends with the tool cards (`.ch-tool`), the task card (`.ch-kamar`) and the
  answer. With `STREAM`, a `goto=` of the same page in the middle shows what was written so far (the stream's `draft`)
  and goes on; a second `$V browse` journey open at once shows the same. The stop button is `.ch-send.stop`.

- **Create on the worker.** `$V api POST /chats '{"repo":"demo","text":"LIST the files"}'` answers the conversation,
  `C`, with `"machine":"verify-worker"`; the worker log says `conversation C runs here`. `$V api GET /chats/C` shows
  `user`, `tool_use` (Bash, ls), `tool_result` with `greet.sh`, `text`, `cost` and `turn_end`, `"state":"idle"`.
- **Permission.** `$V api POST /chats/C/messages '{"text":"ASK"}'`; `GET /chats/C` says `"state":"waiting"` and the
  last event is a `permission` with its `request`, `R`. `$V api POST /chats/C/permissions/R '{"decision":"allow"}'`;
  the turn ends with `Made chat-made.txt.` and the file is in the repository's folder, `$RUN/src/demo`: its source is a
  folder on this machine, which a conversation runs in as it is.
- **Interrupt.** `$V api POST /chats/C/messages '{"text":"SLOW"}'`, then `$V api POST /chats/C/interrupt '{}'`: the
  turn ends with `turn_end` `error_during_execution` and an `interrupted` notice.
- **Restart.** `$V worker restart`, then `$V api POST /chats/C/messages '{"text":"hello again"}'`: the turn ends with
  `Hello`, and the double's new `$RUN/agent/args-<n>` has `--resume` and the session of the first ones.
- **The server.** `$V api POST /chats '{"where":"server"}'` twice works, a third answers 409 `no_room`.

## Gotchas

- The worker asks for its conversations' commands with a long poll; a message reaches it at once, but give a turn a
  couple of seconds before reading it back.
- The worker runs with `slots: 1`: a conversation there takes its only slot, so no task runs on it meanwhile, and a
  second conversation goes to the server.
