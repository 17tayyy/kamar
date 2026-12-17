# The new interface

The interface that will replace the web at `/`, built from `ui/` and served at `/next/`: one sidebar with the project,
search, the sections and what each has for the user, the conversations, the computers, the plan's usage and the
settings. A conversation has its page, with its thread and the box to write to Claude. Each section has its address,
which says for now what will be there.

## Sub-features

- `next-counts`: the sections' counts, from the same API as the web's: Now, Work, Pull requests, Scheduled, Guards and
  Brain. Now leaves out the pull requests, which have their own, and that one leaves out the drafts and the repositories
  kamar no longer has: 5 in the seed, of the 9 `/pulls?state=open` lists.
- `next-chat-page`: the address of any conversation, also of one the sidebar does not list, such as an archived one.
- `next-thread`: a conversation live: messages, thinking and tools folded, permissions, questions, files, what each turn
  cost, and notices.
- `next-box`: the box to write: `@`, `#` and `/`, files, the arrows for what was said before, the queue, stopping, and the
  model and the effort.
- `next-new-chat`: a new conversation, with its repository, its worktree and its model.
- `next-notification`: a notification pressed with this app as the open window takes it to its page of the web at `/`.
- `next-chats`: the conversations as "Pinned and recent" or "By project", a choice the device remembers, with how each
  stands: running, waits for the user, or quiet.
- `next-keys`: G and a letter to each section, C for a new conversation, Ctrl K or / to search, Ctrl , for the settings.
- `next-theme`: the system's theme, light or dark, under the same key the web keeps it.
- `next-live`: an open page follows what changes, with each list asked for at most once every 2 or 20 seconds.

## How to get to it (user POV)

- `/next/`, `/next/tasks`, `/next/pulls`, `/next/schedules`, `/next/guards`, `/next/memory`, `/next/chat`,
  `/next/chat/<id>`, `/next/settings`. `/` is still the web.
- `/next/schedules?open=<id|new>` and `/next/guards?open=<id|new>` open the editor beside the list, and
  `/next/settings/repos`, `/secrets`, `/computers`, `/devices` and `/appearance` the settings that are here. The others
  are in the menu with an arrow, and open in the web at `/`.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`, then `$V worker`. The seed has no conversations: make two with
  `$V api POST /chats '{"repo":"demo","text":"LIST the files"}'` and `'{"repo":"demo","text":"ASK"}'`, and pin the first
  with `$V api POST /chats/<id>/pin '{"pinned":true}'`.

- **The sidebar.** `$V browse next goto=/next/ wait='[data-chat]' sleep=400 shot=recent`: the pinned conversation is
  under "Pinned" and the other under "Today", with "Waits". `expect='[data-section=tasks]::1'` and the like read a
  count, and `expect='[data-computer=verify-worker]::idle'` a computer.
- **By project.** `click='[aria-label="How to list the chats"]' click='text=By project' wait='[data-project]'
  shot=by-project goto=/next/ wait='[data-view=project]'`: the choice outlives a reload.
- **The project.** The seed has one, which has no menu: copy `$RUN/src/demo` to `$RUN/src/shop`, point its `origin` at
  another name and add it as a `source` under `repos:` in `$RUN/server/home/.config/kamar/kamar.yaml`, which the server
  reads again by itself. Then `click='role=button[name="Project"]' click='role=menuitemradio[name=/shop/]'` leaves its
  chats and counts alone, and `goto=/next/` keeps it.
- **A conversation's page.** Close a conversation and archive it with `$V api POST /chats/<id>/archive
  '{"archived":true}'`: `goto=/next/chat/<id> expect='main::<its title>'` still has it, and
  `goto=/next/chat/00000000 expect='main::There is no such page'`.
- **A new conversation.** `goto=/next/chat click='role=button[name="Repository"]' click='role=menuitemradio[name=/demo/]'
  click='role=button[name="Own worktree"]' click='.tiptap' fill='.tiptap::ASK' press=Enter wait='[data-ask=permission]'
  click='role=button[name="Allow"]' expect='[data-slot=thread]::Made'`. The double's words for the rest are QUESTION
  (`[data-ask=question]`), TOUR (`[data-slot=work] button` opens its steps, then `[data-tool=Bash] button` a tool) and
  SLOW, during which what is sent goes to `[data-slot=queue]` and `click='role=button[name="Stop Claude"]'` stops it.
- **The themes.** The same journey with `VK_SCHEME=dark`, or `goto=/next/settings/appearance
  click='role=button[name="Dark"]' wait='html[data-theme=dark]'`.
- **Scheduled tasks and guards.** `goto=/next/schedules?open=new fill='#sched-name::Review'
  fill='#sched-task::LIST the files' click='role=radio[name="Asks for your OK"]' click='role=button[name="Create"]'
  click='role=button[name="Run now"]'`: "Latest runs" has the run, waiting for the user's OK, on both pages. A guard is
  the same with `/next/guards?open=new` and `#guard-name`.
- **The order of the computers.** After `$V worker`, `goto=/next/settings/computers click='role=button[name="Move Server
  up"]' wait='[aria-label="Move verify-worker up"]:not([disabled])'`, and `$V api GET /machines/places` has the server
  first. With one computer only there is no order to show.
- **A secret.** `goto=/next/settings/secrets fill='[aria-label="NAME"]::DEPLOY_KEY' fill='[aria-label="Value"]::x'
  click='role=button[name="Add a secret"]' wait='code:text-is("DEPLOY_KEY")'`: the list shows its
  name only. `text=DEPLOY_KEY` would pass on the notice alone.
- **The keys.** `goto=/next/ press=g press=p url=/next/pulls press=Control+k fill='[data-slot=command-input]::guards'
  press=Enter url=/next/guards`.
- **Live.** With a page open in a journey that waits, `$V api POST /chats …` adds its row within about two seconds.

## Gotchas

- `launch --no-web` serves what `internal/web/next` holds: after changing `ui/`, launch without it.
- A conversation on `verify-worker` takes its one slot: close it before a task is to run there.
- No step presses a notification: with a page at `/next/` that has registered `/sw.js`, dispatch a `notificationclick`
  in that service worker from playwright, standing in for `WindowClient.prototype.focus`, which needs a real press.
- The classes are Tailwind's and say nothing: use `data-section`, `data-chat`, `data-project`, `data-computer`,
  `data-state` and `data-view`, and in a conversation `data-slot`, `data-tool`, `data-ask`, `data-queued`, `data-file`
  and `data-turn`, roles and text.
- The double does not say which commands it takes: `/` offers them only after the real Claude Code ran once.
