# Conversations with Claude Code

The user talks with Claude Code from kamar: a conversation runs on one of the user's computers when one has a free
slot, or else on kamar's server, stays alive between messages, asks the user each permission Claude Code would ask,
can be stopped in the middle of a turn, and goes on in its session after kamar worker restarts. The app's chat
(`/chat`, `/chat/<id>`) is the user's path; the API below reads it back.

## Sub-features

- `chat-create` starts a conversation, on the worker when it has a free slot, which takes that slot.
- `chat-tools` has Claude Code use a tool (Bash, ls) and kamar keep the call, its output, the text and the cost.
- `chat-permission` has Claude Code ask a permission, which the user answers on its card in the thread or in the
  Inbox.
- `chat-question` has Claude Code ask with AskUserQuestion, shown as a decision with options, whose answer goes back
  to Claude as the tool's result.
- `chat-interrupt` stops a turn in the middle.
- `chat-restart` sends a message after kamar worker restarted: the same conversation goes on with `--resume`.
- `chat-server` starts one on kamar's server when no computer has room, up to `chat.server_slots`.
- `chat-attach` sends files with a message: images reach Claude as image blocks, and every file lands in the
  conversation's folder of files (`<data>/chat-files/<id>`, given to Claude with `--add-dir`), with its path in the
  message; the thread shows a thumbnail or a chip, served by `GET /api/chats/<id>/files/<file>`.
- `chat-mention` picks with `@` a task, pull request, release or note, which reaches Claude as a `<kamar-mentions>`
  block (kamar's tool, its arguments and its path) and shows as a chip in the message.
- `chat-menus` is the right click on a conversation of the sidebar (`[data-chat="<id>"]`): open, open beside, mark as
  unread, pin, fork, export as Markdown and archive, each a `role=menuitem`. Archived ones leave the list for the one
  «How to list the chats» › Archived opens. Closing one and its title go through the API (`/close`, `/title`).
- `chat-queue` keeps what the user says in the middle of a turn until it ends, one message a turn, in order. Each can be
  taken out, or sent now, which stops the turn; a turn that fails or that the user stops holds the queue until they say
  something more.
- `chat-worktree` gives a conversation on a repository a worktree of its own, on the branch `kamar/chat-<id>`, from a
  base branch. Archiving it takes the worktree and the branch away when they hold nothing that is only there; otherwise
  they stay, and the thread says what they hold. What is said meanwhile waits in the queue.
- `chat-changes` says which files each turn changed in the conversation's worktree, with their diffs, and what the whole
  conversation changes over its base branch.
- `chat-subagents` has what a subagent does come under the call that launched it, by its `parent`. What it writes, and
  its end when it went on in the background, come only to an app that asks for them with `subagents=1`.
- `chat-tasks` lists the tasks of kamar a conversation made.
- `chat-phone` is the chat at 390 px: the thread full screen, the box at the bottom, and the conversations in the
  sidebar that «Open the sidebar» slides in.

## How to get to it (user POV)

- `POST /api/chats` (`where`, `repo`, `worktree`, `base`, `model`, `permission`, `text`), `POST /api/chats/<id>/messages`,
  `/interrupt`, `/permissions/<request>`, `/archive` (`archived`), `/close`, `/continue`, and `/queue/<item>/send` and
  `/queue/<item>/remove` with the `id` of a message of its `queue`; `GET /api/chats/<id>` and its stream
  `GET /api/chats/<id>/events`; `GET /api/chats/<id>/changes`, `/changes/<seq>` with the `seq` of a `files_changed` event,
  and `/tasks`. The app has the queue over the box (`[data-slot=queue]`), the worktree in a new conversation and the
  changes in the thread's Changes (`[data-slot=diff-panel]`); its recipe is in [the interface](./new-interface.md). The
  bullets below drive the same through the API, which also gives the subagents' steps and the tasks.
  Files go in `files` of a message or a new conversation, each `{"name","type","data"}` with `data` in base64, up to
  `chat.attach_mb` (20 MB) a message.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`, then `$V worker`, and `$V doctor` again with the worker lines `ok`. The
  agent double answers a conversation by a word in each message: `LIST` runs `ls` with Bash, `SKILL` loads a skill as
  Claude Code does (its instructions and a reminder come as messages of the user's), `ASK` asks the permission
  to `touch chat-made.txt` (denied with words, it says them back), `QUESTION` asks with AskUserQuestion which file to
  start with (`README.md` recommended), writes the answer to `chat-chosen.txt` and says it back, `SLOW` writes a little and waits for an interrupt, `TOUR` thinks, runs Bash, Read, Grep,
  Edit and kamar's `get_task` and answers in markdown, `DELEGATE` has a subagent write `delegated.txt` and then adds a
  line to `greet.sh` itself, `APART` leaves one in the background that adds a line to `apart.txt` every two seconds, and
  `STREAM` writes an answer over about twenty seconds. A
  message with files or mentions has it `Read` each file at the path kamar gave and call `get_task` for each task
  mentioned, and answer `I was shown N image(s), read <file> (<bytes> bytes), read task <id> with get_task.`

- **The screen.** Say `TOUR` with `$V api POST /chats '{"repo":"demo","text":"TOUR the repo"}'`, `C`, and
  `$V browse chat goto=/chat/C "wait=[data-slot=turn-fold] button" sleep=400 shot=folded "click=[data-slot=turn-fold] button" "click=[data-slot=work]" "wait=[data-tool=Bash]" "wait=[data-card=task]" sleep=400 shot=tour`:
  the turn ends with its tools folded behind «Worked for …» and, inside, in one line that opens too, «Ran 1 command, …»;
  then the task's card and the answer. With `STREAM`, a `goto=` of
  the same page in the middle shows what was written so far (the stream's `draft`) and goes on; a second `$V browse`
  journey open at once shows the same. The stop button is `role=button[name="Stop Claude"]`.
- **The menu of a conversation.** `$V browse chat-menu goto=/ "rclick=[data-chat=\"C\"]" "wait=role=menuitem[name=\"Fork\"]" sleep=400 shot=menu "click=role=menuitem[name=\"Archive\"]" "gone=[data-chat=\"C\"]" sleep=400 shot=archived`;
  `$V api GET /chats/C` says it is archived, and `$V api POST /chats/C/archive '{"archived":false}'` brings it back.

- **Create on the worker.** `$V api POST /chats '{"repo":"demo","text":"LIST the files"}'` answers the conversation,
  `C`, with `"machine":"verify-worker"`; the worker log says `conversation C runs here`. `$V api GET /chats/C` shows
  `user`, `tool_use` (Bash, ls), `tool_result` with `greet.sh`, `text`, `cost` and `turn_end`, `"state":"idle"`.
- **Skill.** `$V api POST /chats/C/messages '{"text":"SKILL"}'`: `GET /chats/C` has the `tool_use` Skill, its
  `tool_result` and a `tool_detail` with the skill's instructions, and no `notice`; in the thread the Skill card,
  opened, shows them, and nothing is said after the answer.
- **Permission.** `$V api POST /chats/C/messages '{"text":"ASK"}'`; `GET /chats/C` says `"state":"waiting"` and the
  last event is a `permission` with its `request`, `R`. `$V api POST /chats/C/permissions/R '{"decision":"allow"}'`;
  the turn ends with `Made chat-made.txt.` and the file is in the repository's folder, `$RUN/src/demo`: its source is a
  folder on this machine, which a conversation runs in as it is.
- **Cards.** In the thread, a permission is `[data-ask=permission]` with Allow, Always allow when Claude Code offers it
  and Don't allow, and a box, «Say what to do instead», whose words deny it. A question is `[data-ask=question]` with a
  button per option, the recommended one marked «Recommended», a box for the user's own words, Answer and Don't answer:
  `$V api POST /chats/C/messages '{"text":"QUESTION"}'`, then `$V browse chat-question goto=/chat/C "expect=[data-ask=question]::Recommended" sleep=400 shot=question "click=[data-ask=question] button:has-text(\"README.md\")" "gone=[data-ask=question]" "expect=[data-slot=thread]::README.md" sleep=400 shot=picked`:
  with one question of one answer, the pick alone sends it.
- **In the Inbox.** While one waits, `GET /chats?state=waiting` lists it with `asks`, and the Inbox under questions. With
  a new `ASK` waiting: `$V browse chat-inbox goto=/ "click=[data-ib^=\"chat:C:\"]" "expect=aside[aria-label=\"Quick view\"]::Allow in this conversation" sleep=400 shot=ask "click=aside[aria-label=\"Quick view\"] >> role=button[name=/^Allow\s*↵?$/]" "gone=[data-ib^=\"chat:C:\"]" sleep=400 shot=allowed`.
  There Enter allows, Esc denies and 1 to 4 pick an option. A device with notifications gets one (`chats` in Settings,
  Notifications).
- **Interrupt.** `$V api POST /chats/C/messages '{"text":"SLOW"}'`, then `$V api POST /chats/C/interrupt '{}'`: the
  turn ends with `turn_end` `error_during_execution` and an `interrupted` notice.
- **Queue.** `$V api POST /chats/C/messages '{"text":"SLOW"}'`, then say `one`, `two` and `three`: `GET /chats/C` has the
  three in `queue`, each with its `id`, and `"state":"answering"`. `$V api POST /chats/C/queue/<id of two>/remove '{}'`
  takes `two` out, and `$V api POST /chats/C/queue/<id of three>/send '{}'` stops the turn: the thread goes `SLOW`,
  `turn_end` with `"stop":"cancelled"`, `three`, `one`, and never `two`. With `SLOW` again, `later` said and then
  `/interrupt`, `later` stays in `queue` with `"queue_held":true` until something more is said, which goes before it.
- **Worktree.** `$V api POST /chats '{"where":"server","repo":"demo","worktree":true,"base":"main","text":"LIST"}'` answers
  `W`, with `"branch":"kamar/chat-W"`; it runs in `$RUN/server/data/chats/W` (`$RUN/worker/data/chats/W` on the worker), and
  `git -C $RUN/src/demo branch` lists its branch. `touch` a file there and
  `$V api POST /chats/W/archive '{"archived":true}'`: both stay, `GET /chats/W` has `worktree_left` and its last event is a
  `notice` with `"code":"worktree_kept"`. Put it back with `'{"archived":false}'`, delete the file and archive it again:
  the folder and the branch go within seconds, and a message brings them back, with `--resume` in `$RUN/agent/args-<n>`.
- **Changes and a subagent.** `$V api POST /chats '{"where":"server","repo":"demo","worktree":true,"text":"DELEGATE"}'`
  answers `D`. `GET /chats/D?subagents=1` has the `tool_use` Agent (`t-agent`) with its `subagent`, the subagent's text
  and Bash with `"parent":"t-agent"`, and a `files_changed` before `cost` with `delegated.txt` added and `greet.sh`
  modified, without diffs. Without `subagents=1` the subagent's text is not there, nor in the thread of the web. `GET /chats/D/changes/<seq>` has their diffs. Say `DELEGATE` again: its turn has both modified, by a line, and
  `GET /chats/D/changes` two lines in each over `"base":"main"`. After `LIST`, no new `files_changed`. Without
  `worktree`, there is none, and `/changes` has no `at`. The same with `"where":"verify-worker"` goes through the worker.
- **A subagent in the background.** In a conversation with a worktree, `APART` ends its turn and its subagent goes on:
  `GET /chats/D?subagents=1` gets a `text` of `t-apart` every two seconds. Open `/chat/D` and say `STREAM`, and then
  `SLOW`, stopped after some seconds: the answer never goes back, what `SLOW` wrote stays, and nothing of the subagent
  shows. The `files_changed` of each turn has the lines of `apart.txt` since the turn before. `touch $RUN/agent/apart-ends`:
  a `subagent_end` comes, and a turn Claude Code starts by itself; take the file away before another `APART`. Closing the
  conversation, or `$V worker restart` for one there, ends the subagent instead with a `subagent_end` with `is_error`.
- **Changes past the limits.** During `SLOW`, add 700 files to the worktree and interrupt: `files_changed` has 300 and
  `"more":400`. With the worktree's `.git` moved away, the turn of `LIST` has `"unread":true`, and `/changes` keeps what it
  had, with `unread` too, until a turn after it is back.
- **Its tasks.** With the `session` of `GET /chats/D`, `$V mcp --session <session> chat-task add_task
  '{"repo":"demo","task":"Greet in French"}'`, also with `--worker`: `GET /chats/D/tasks` lists them, the latest first,
  each with `"chat":"D"`, and none made with another `--session`.
- **Restart.** `$V worker restart`, then `$V api POST /chats/C/messages '{"text":"hello again"}'`: the turn ends with
  `Hello`, and the double's new `$RUN/agent/args-<n>` has `--resume` and the session of the first ones.
- **The server.** `$V api POST /chats '{"where":"server"}'` twice works, a third answers 409 `no_room`.
- **Files and a mention.** `$V api POST /chats/C/messages` with `{"text":"…","files":[{"name":"shot.png",
  "type":"image/png","data":"<base64>"}]}` and a text ending in a `<kamar-mentions>` block (as the app's `@` writes
  it, a line each: `- task "<id>" "<title>": get_task {"id":"<id>"} · GET /api/tasks/<id>`): the double's `$RUN/agent/chat-<n>` has the image block and the path, and the turn has a `Read` of that path,
  a `get_task` of the task, and the answer above. In the app, Attach files or a paste attaches, `@` opens
  `role=listbox[name="Suggestions"]`, and the message shows `[data-file="shot.png"]` and `[data-mention=task]`:
  `$V browse chat-files goto=/chat/C "wait=[data-file=\"shot.png\"]" "wait=[data-mention=task]" sleep=400 shot=files`.
- **Phone.** `VK_SIZE=390x844 $V browse chat-phone goto=/chat/C "wait=[data-slot=thread]" sleep=400 shot=thread "click=role=button[name=\"Open the sidebar\"]" "wait=[data-chat=\"C\"]" sleep=400 shot=sidebar`:
  the thread takes the screen with the box at the bottom, and the conversations are in the sidebar. A headless browser
  shows no keyboard.

## Gotchas

- The worker asks for its conversations' commands with a long poll; a message reaches it at once, but give a turn a
  couple of seconds before reading it back.
- The server runs two conversations at once: close one (`$V api POST /chats/C/close '{}'`) before a third, or it answers
  409 `no_room`.
- The demo repository's `origin` is never reached, so a worktree starts from its local branch, after the fetch fails. To
  try a base that moved in `origin`, point it to a bare clone in `$RUN/src` (`git clone --bare`, `git remote set-url`).
- The real Claude Code takes a second or two to end when its archived conversation's worktree goes, and the double ends at
  once: what is said meanwhile is only seen in the queue with the real one.
- The worker runs with `slots: 1`: a conversation there takes its only slot, so no task runs on it meanwhile, and a
  second conversation goes to the server.
