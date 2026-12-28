# The interface of before

**kamar no longer draws this app.** Its pages are still in `ui/src/pages/`, but every address opens the app of
[new-app.md](./new-app.md), so the journeys below have nothing to drive: do not walk them. What still holds is how to send a push,
in the gotchas, and what goes through the API, such as the conversations.

It was kamar's app, built from `ui/` and served at `/`: one sidebar with the project, search, the sections and what each has
for the user, the conversations, the computers, the plan's usage and the settings. A conversation has its page, with
its thread and the box to write to Claude. Each section has its address.

## Sub-features

- `next-counts`: the sections' counts, from the API: Now, Work, Pull requests, Scheduled and Guards.
  Now leaves out the pull requests, which have their own, and what the brain proposes for itself, and Pull requests
  leaves out the drafts: 5 in the seed, of the 6 `/pulls?state=open` lists.
- `next-brain`: Settings → Brain has what the brain does and its settings, its history with undo, how sound it is, and
  a search to read a note. Nothing of it waits for the user, in any page.
- `next-chat-page`: the address of any conversation, also of one the sidebar does not list, such as an archived one.
- `next-thread`: a conversation live: messages, thinking and tools folded, permissions, questions, files, what each turn
  cost, and notices.
- `next-box`: the box to write: `@`, `#` and `/`, files, the arrows for what was said before, the queue, stopping, and the
  model and the effort.
- `next-new-chat`: a new conversation, with its repository, its worktree and its model.
- `next-notification`: a push notification, also on a phone with the app installed, opens its page in this app.
- `next-old-addresses`: an address of kamar's first web, as a pull request's link to a task's evidence, or one under
  `/next/`, where this app was before, opens the page that has its things now.
- `next-chats`: the conversations as "Pinned and recent" or "By project", a choice the device remembers, with how each
  stands: running, waits for the user, or quiet.
- `next-keys`: G and a letter to each section, C for a new conversation, Ctrl K or / to search, Ctrl , for the settings.
- `next-theme`: the system's theme, light or dark, under the same key the first web kept it.
- `next-live`: an open page follows what changes, with each list asked for at most once every 2 or 20 seconds.

## How to get to it (user POV)

- `/`, `/tasks`, `/pulls`, `/schedules`, `/guards`, `/chat`, `/chat/<id>`, `/settings`. An address under `/next/`
  sends to the same one without `/next`.
- `/schedules?open=<id|new>` and `/guards?open=<id|new>` open the editor beside the list.
- `/settings/<page>`: every page of the settings is here, also `performance` and `agents`, which were `/metrics`
  and `/agents`. `/settings/brain` takes `?view=history`, `health` or `notes`, and `&change=<seq>` or
  `&note=<path>` with them.
- `/tasks/<id>?tab=proofs`: the evidence of a task, whose page a pull request links to.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`, then `$V worker`. The seed has no conversations: make two with
  `$V api POST /chats '{"repo":"demo","text":"LIST the files"}'` and `'{"repo":"demo","text":"ASK"}'`, and pin the first
  with `$V api POST /chats/<id>/pin '{"pinned":true}'`.

- **The sidebar.** `$V browse next goto=/ wait='[data-chat]' sleep=400 shot=recent`: the pinned conversation is
  under "Pinned" and the other under "Today", with "Waits". `expect='[data-section=tasks]::1'` and the like read a
  count, and `expect='[data-computer=verify-worker]::idle'` a computer.
- **By project.** `click='[aria-label="How to list the chats"]' click='text=By project' wait='[data-project]'
  shot=by-project goto=/ wait='[data-view=project]'`: the choice outlives a reload.
- **The project.** The seed has one, which has no menu: copy `$RUN/src/demo` to `$RUN/src/shop`, point its `origin` at
  another name and add it as a `source` under `repos:` in `$RUN/server/home/.config/kamar/kamar.yaml`, which the server
  reads again by itself. Then `click='role=button[name="Project"]' click='role=menuitemradio[name=/shop/]'` leaves its
  chats and counts alone, and `goto=/` keeps it.
- **A conversation's page.** Close a conversation and archive it with `$V api POST /chats/<id>/archive
  '{"archived":true}'`: `goto=/chat/<id> expect='main::<its title>'` still has it, and
  `goto=/chat/00000000 expect='main::There is no such page'`.
- **A new conversation.** `goto=/chat click='role=button[name="Repository"]' click='role=menuitemradio[name=/demo/]'
  click='role=button[name="Own worktree"]' click='.tiptap' fill='.tiptap::ASK' press=Enter wait='[data-ask=permission]'
  click='role=button[name="Allow"]' expect='[data-slot=thread]::Made'`. The double's words for the rest are QUESTION
  (`[data-ask=question]`), TOUR (a finished turn folds behind `[data-slot=turn-fold] button`, "Worked for …"; then
  `[data-slot=work]` opens a group of steps and `[data-tool=Bash] [role=button]` a step), SHOWCASE (below) and
  SLOW, during which what is sent goes to `[data-slot=queue]` and `click='role=button[name="Stop Claude"]'` stops it.
- **The thread to look at.** `SHOWCASE running=<id> done=<id> pull=<repo>#<n>` thinks, reads, searches, edits
  greet.sh, runs the tests, shows those two tasks and that pull request as kamar's cards, and streams a long answer in
  markdown three words every quarter of a second, about fifteen seconds. A running task: `echo 900 >
  $RUN/plan-frees-in` and `$V cli add -- kamar add --repo $RUN/src/demo --task "Greet in French [plan-limit]"` (the
  `--repo` has to be the local path). The webm of a journey that sends it and waits shows the text arriving a few
  words at a time; `[data-streaming]` is on the message while it does. It also names the conversation "Greet whoever
  is named", as Claude Code titles one, which is the message the header's Commit proposes.
- **Commit and pull request.** In a conversation with its own worktree and changes, `click='[data-quick=commit]'`
  opens the commit dialog, `click='[data-action=commit]'` commits as kamar's `--author` and the thread says
  "Committed …"; then `[data-quick=pr]` pushes and opens a draft, on the local GitHub with `launch --github`; without it, it stops
  at the GitHub boundary: with no token, a toast says "connect GitHub in kamar's settings" and nothing is pushed.
  On the local GitHub, have the conversation run on `verify-worker` (`$V worker`): one on the server clones with no token,
  which the local GitHub refuses. `$V github check <n> tests success` gives it the checks a merge needs.
  Only the conversation's branch, `kamar/chat-<id>`, goes up: after `git checkout -b other` in its worktree, Create PR
  says so in a toast and pushes nothing. Merge on a draft
  only marks it ready for review, and kamar waits a minute and a half for the checks skipped on the draft to run; kamar merges once checks
  ran and passed, every page of them read, and only that branch's pull request; once merged or closed, a new commit
  offers Create PR again, over the base as it is then. A folder's branch goes only to the repository on GitHub kamar
  noted of it (`github:` in kamar.yaml), whatever its origin says.
- **The themes.** The same journey with `VK_SCHEME=dark`, or `goto=/settings/appearance
  click='role=button[name="Dark"]' wait='html[data-theme=dark]'`.
- **Scheduled tasks and guards.** `goto=/schedules?open=new fill='#sched-name::Review'
  fill='#sched-task::LIST the files' click='role=radio[name="Asks for your OK"]' click='role=button[name="Create"]'
  click='role=button[name="Run now"]'`: "Latest runs" has the run, waiting for the user's OK, on both pages. A guard is
  the same with `/guards?open=new` and `#guard-name`.
- **The order of the computers.** After `$V worker`, `goto=/settings/computers click='role=button[name="Move Server
  up"]' wait='[aria-label="Move verify-worker up"]:not([disabled])'`, and `$V api GET /machines/places` has the server
  first. With one computer only there is no order to show.
- **A secret.** `goto=/settings/secrets fill='[aria-label="NAME"]::DEPLOY_KEY' fill='[aria-label="Value"]::x'
  click='role=button[name="Add a secret"]' wait='code:text-is("DEPLOY_KEY")'`: the list shows its
  name only. `text=DEPLOY_KEY` would pass on the notice alone.
- **The brain.** With a note changed in the isolated brain, `goto='/settings/brain?view=history'
  click='[aria-label^="Undo the change of"]' wait='text=Undone'`: the undo is a change of its own, the first of the list.
  A note just created has no undo in its row; its page has it. With the new app on, that address is
  «What has changed» of [its brain](./new-brain.md).
- **The phone.** `VK_SIZE=390x844 VK_TOUCH=1` before any of these.
- **The keys.** `goto=/ press=g press=p url=/pulls press=Control+k fill='[data-slot=command-input]::guards'
  press=Enter url=/guards`.
- **Live.** With a page open in a journey that waits, `$V api POST /chats …` adds its row within about two seconds.

## Gotchas

- `launch --no-web` has the interface only when the last launch here built it from `ui/` as it is now: after changing
  `ui/`, launch without it.
- A conversation on `verify-worker` takes its one slot: close it before a task is to run there.
- No step presses a notification: with a page at `/`, which registers `/sw.js` by itself once notifications are on,
  send the push with `ServiceWorker.deliverPushMessage` of CDP, its `data` as `internal/api/notify.go` writes it, and
  dispatch a `notificationclick` in that service worker from playwright, standing in for `WindowClient.prototype.focus`,
  which needs a real press. Give the context `grantPermissions(["notifications"])` first, or nothing shows.
- The run's Chromium has no push service. To have kamar serve send for real, give the page a subscription to an https
  server of this computer by standing in for `PushManager.prototype.subscribe` and `getSubscription`, and start kamar
  serve again with `SSL_CERT_FILE` at its certificate. kamar sends nothing while a page is looked at: hide it first.
- The classes are Tailwind's and say nothing: use `data-section`, `data-chat`, `data-project`, `data-computer`,
  `data-state` and `data-view`, and in a conversation `data-slot`, `data-tool`, `data-ask`, `data-queued`, `data-file`
  and `data-turn`, roles and text.
- The double does not say which commands it takes: `/` offers them only after the real Claude Code ran once.
