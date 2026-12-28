# Kamar verification map

This directory is the maintained source for verifying what the user does with kamar. Read this index before driving,
then use the matching feature file as the recipe. Keep it true as kamar changes (`/kamar:maintain-verification-skill`).

## Baseline preconditions

- A kamar launched by this run: `$V launch`, then `$V doctor` with every line `ok` (`V=.claude/skills/verify-kamar/bin/verify-kamar`).
- The seed of that launch: `$V seed` gives the ids of the tasks `done`, `asks`, `needs_human`, `failed` and `backlog`,
  the repository `verify-kamar-seed/demo`, the pull requests 6, 7 and 8, the release `v0.2.0`, and after it the
  merged pull requests 9 and 10 and a note of the brain left for the next release; `small`, the open pull requests 21
  to 23 of one author, and `proposal`, a proposal to keep a note in the brain, for the review of the inbox.
- The worker, `verify-worker`, only for the features that say so: `$V worker`.
- Never drive a kamar this run did not start, and never the user's.

## Driving conventions

- Browser actions go through `$V browse <journey> <steps>`, one journey per user path, so each has its own video.
- Terminal actions go through `$V cli <name> -- kamar <args>`, MCP calls through `$V mcp <name> <tool> '<json>'`;
  `--worker` for the worker computer.
- Stable handles only: routes, `href`s, roles with their names, `aria-label`s, `data-*`, ids and visible English text.
  The classes of the app at `/`, built from `ui/`, are Tailwind's: they say nothing and change with the look.
- `expect`, `click` and `fill` take the first element the selector finds: start with the part of the page it is in
  (`main`, `aside[aria-label="Quick view"]`, `section[aria-label="Next"]`, `[role=tabpanel]`) and chain with `>>`.
- A name with a count after it, such as a tab's, goes as a pattern: `role=tab[name=/^Reviewer/]`. The option of a
  question has its key before its label («2 hasta luego»): find it by text, `button:has-text("hasta luego")`.
- After a mutation, read the result from a second view: the terminal, the MCP tools or `$V api GET`.
- Note each check with `$V log "…"`.

## Proof and skip reporting

- The video of each journey, a screenshot before and after each action, and the transcripts of the second views.
- Record the feature and entry point with each artifact: the journey's name says them.
- An entry point you could not drive is reported as not verified, with the command and what was missing; never as
  verified through another path.
- Where the agent double stops a journey, or GitHub does in a launch without `--github`, say so in log.md.

## Feature entry contract

Each feature file starts with an H1 title and a paragraph of what the user sees, then exactly four H2 sections:
`Sub-features`, `How to get to it (user POV)`, `Driving it with verify-kamar` (starting with `Preconditions:`, then
labeled bullets pairing each action with its exact command and what proves it) and `Gotchas`.

## Features

- [Tasks and a task's page](./tasks-and-task-page.md): the list of tasks, and a task's rounds, gates, review and
  evidence, in the web, the terminal and the MCP tools.
- [The inbox](./inbox.md): the home page, with what waits for the user, the notices and what merged by itself, and
  the quick view of the one picked: merging a pull request and answering a question from there.
- [The notices](./notices.md): what kamar tells the user on their devices and on a webhook, once each thing, with a switch
  for each type.
- [The review of the inbox](./inbox-review.md): an agent's decisions on what waits, one at a time, with batches and
  what does not need the user, from the inbox's Review.
- [Answer or go on](./answer-and-go-on.md): answering a task's question, or telling a stopped task how to go on, from
  the web.
- [A pull request's page](./pull-request-page.md): the list of pull requests and one's brief, risks and overlaps.
- [GitHub](./github.md): with `launch --github`, a task's pull request opened on a local GitHub, its CI followed and fixed, and its
  automerge; and the address of GitHub in kamar.yaml and Settings.
- [The decisions of a pull request](./pull-decisions.md): a brief's product and design decisions as questions, on the
  pull request's page and in the inbox; the note proposed, the draft comment that waits for the user's OK, and the
  reviewer of a later task told the decision.
- [Releases](./releases.md): what reached production and a release's notes, from the terminal and Claude Code.
- [The next release](./next-release.md): what the next release carries and leaves to do on deploying, who holds it,
  and its checklist, in the MCP tools.
- [A task on the worker, end to end](./worker-end-to-end.md): a task that runs on the user's computer, asks, is
  answered, goes on and ends done, with the agent double.
- [The plan's limit in the middle of a round](./plan-limit.md): a task whose run the plan's limit stops waits for the
  plan, says so, and goes on in the same round once it frees.
- [What a task learned](./learned-notes.md): the notes a task learned, kept in the brain by kamar on its own once the
  reviewer of the notes approves them, or dropped with their reason, on the task's page and in the MCP tools.
- [The utility of a note](./note-utility.md): what a task's agent says of each note it was given and the notes its
  reviewer says a finding repeats, kept as each note's utility, on the note in the app, in `read_note`, in Settings › Performance and in
  `kamar check`.
- [The librarian](./librarian.md): what kamar's librarian does to a shelf of the brain on its own (keys, descriptions,
  archiving what nobody used, the map) and undoes, in Settings › Brain › Health and in the Inbox, and what it proposes
  (merges, fixes, notes of state), through the API.
- [Notes the user corrects and forgets](./corrected-notes.md): the user's words in a note at once and an agent that
  writes it again, undoing it, forgetting a note and recovering it, teaching one, and a computer that had it changed,
  through the API.
- [Conversations with Claude Code](./chat-conversations.md): a conversation on the worker that uses Bash, asks a
  permission, is stopped in the middle and goes on after kamar worker restarts; the server's slots; and the queue of
  what is said in the middle of a turn and a worktree for a conversation, through the API.
- [MCP servers of a repository](./mcp-servers.md): a repository's MCP servers set in its settings, a task that waits
  for the secret one names, and its agent calling a tool of a local test server, on the server and on the worker.
- [The interface of before](./new-interface.md): the app kamar no longer draws, which nothing leads to. It is not to be
  walked: only how to send a push and its conversations through the API still hold.
- [The new app's frame](./new-app.md): the only app, at `/`: its bar, the plan at its foot,
  its search, noting an idea and its tabs on a phone, to compare with the mockup in `docs/app/`.
- [The new app's board](./new-board.md): its five columns and its list, an issue started by dragging it, a question
  answered, undone and answered again, one that did not work out resumed, its menu, and how fast it opens and scrolls.
- [Ideas and issues of kamar's own](./ideas-and-issues.md): an idea with a capture that becomes an issue, is defined and
  started, on its own or by hand, until its pull request gets in; their one order, dropping them, and Linear's beside.
- [A work beside the board](./new-work.md): a task with its pull request, or someone else's, with its tabs, what can be
  done with it by its state, and going through what waits one at a time.
- [The pull requests of the new app](./new-pulls.md): each in one group by what it waits for, the merged ones by day,
  one button to merge, the conversation, and the filter over all kamar keeps.
- [The history of the new app](./new-history.md): what ended by day under the bars of two weeks, its filters, what each
  row opens, what waits for a release with what is left to do, and the old addresses that lead there.
- [What is automatic, in the new app](./new-auto.md): the week ahead, the scheduled tasks and the guards with how their
  last times went, one done now and its work opened, each changed where it is read, a new one of each made or left
  halfway, a stopped guard tried again, and the old addresses that lead there.
- [The performance page of the new app](./new-performance.md): a week at a time, how far kamar's work goes without the user,
  by project and repository, what slows it down and in which works, and what it cost, with those works and the costliest
  opened beside it, and the old addresses that lead there.
- [The settings of the new app](./new-settings.md): their window over any page, on a phone too, its search, its folds and the
  old addresses that lead there; the notifications of a device and their types, the devices, and what kamar is connected to; its
  projects, with what goes in alone, their checks, keys and work, what hardly anyone touches of a repository, its MCP servers,
  the proposal of an agent, and adding one and taking it out; all it shows in one answer, one setting saved at a time, also two
  at once from the app and an agent, and why kamar does not take one.
- [The brain of the new app](./new-brain.md): the page and a note beside it, and what the server answers for both, with several
  notes of each type: the cards, the filters, the lists by how its notes serve, the rows that follow, a search with the archived apart, a note to its work and
  back, where a note comes from, one that is gone, a thousand notes, correcting, forgetting and teaching notes, what has
  changed and turning it back, and the old addresses that lead there.
- [A look at every screen of the new app](./new-review.md): each page, panel and window in its sizes, themes and languages,
  empty and with long texts, taken in one go with `verify-kamar shots` to be looked at one by one.
- [The pictures of the README](./readme-pictures.md): the board, a work, the brain and the recording, made with `verify-kamar readme`.
- [The Claude account of the chats](./chat-account.md): a computer whose conversations and Remote Control run with
  another Claude account than its tasks, connected with a button in Settings, and the plan of each at the sidebar's foot.
