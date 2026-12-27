# A look at every screen of the new app

Every page, panel and window of the new app in its sizes, themes and languages, taken in one go to be looked at one by one.
What was found the last time, and what was left as a question, is in `docs/app/repaso.md`.

## Sub-features

- `review-pages`: the board in columns and in a list, the pull requests, the history, what is automatic, the brain, how it
  stands (`brain-health`), the performance and its agents (`performance-agents`), in Spanish: 1440×900 and 390×844 in light
  and dark, and 1024×720 in light, and those two also in English on a phone. Each also with nothing in it
  (`-empty`), and with titles of 200 letters, numbers of five digits and long names of projects (`-long`). On a phone the
  board is a screen for each column: `board-ideas`, `board-issues`, `board-working` and `board-waiting`.
- `review-states`: what the seed never has, in Spanish at both sizes and in English on a phone (`state-`): a guard that
  stopped, a note that could not be fixed, an account that did not sign in, the proposal for a project ready and failed, a
  connection with an error, GitHub opened to connect it from the desktop app, the notices of this device on and off, how the
  brain stands as it is checked, and it, a page, older pull requests and a conversation that did not come. And the sections of the settings with every one of them
  changed (`state-changed-`), which is when each says what it came with; what is automatic with guards alone, a history
  with nothing in two weeks, and a work of the queue open beside the board.
- `review-settings`: the nine sections of the settings, with their folds open, also in English on a phone.
- `review-panels`: an idea, an issue, a work under way, one that asks, one that lacks a key, a pull request to review with
  each of its tabs, one that did not work out, a merged one, someone else's, a note, a scheduled task and a guard, also in
  English on a phone.
- `review-wide`: a pull request, an issue, a note, a scheduled task and a guard over the whole page (`-wide`).
- `review-windows`: the search, noting an idea, a new scheduled task, a new guard, the use of the plan and a work's menu.
- `review-beside`: each list beside an open panel (`-beside`), at 1440 and at 1024, where a row has the least room.

## How to get to it (user POV)

- They are the screens of the app, each where its own file says: [the frame](./new-app.md), [the board](./new-board.md),
  [a work](./new-work.md), [the pull requests](./new-pulls.md), [the history](./new-history.md),
  [what is automatic](./new-auto.md), [the brain](./new-brain.md), [the performance](./new-performance.md) and
  [the settings](./new-settings.md).

## Driving it with verify-kamar

Preconditions: `$V launch` and `$V doctor`. The switch of the new app is not needed: the script puts it on in each browser.

- **What there is.** `$V shots --list` says each picture with its size, theme, language and address, with no run.
- **All of them.** `$V shots`. They come out in the evidence as `<name>-<look>.png`, where the look is `light`, `phone`,
  `mid`, `phone-en`, `dark` or `phone-dark`. What does not fit, of a page, a panel or a section, goes on in `-2`, `-3` and
  so on, from its top to its end: look at all of them. It ends with an error, and names them, when one could not be
  taken. It is some 270 pictures and two minutes, or four with a build or tests under way: leave it in the background.
- **Some of them.** `$V shots --only '^board-list|^panel-ready'`, a regular expression over `<name>-<look>`.
- **The ones of before.** Take them with `--as before`, which puts `before-` in front of each name, from a checkout of the
  commit the branch comes from: `git worktree add --detach <folder> <base>`, copy this skill's `bin/` there, launch there
  and copy its evidence. They need the seed of that commit, so what the seed changed is seen too.
- **What it measures.** `shots.md`, in the evidence, says of each picture what goes past the window or sideways, a title with
  less than 60 px, a text cut with no sign of it, a contrast under 4.5 and what moved as it loaded or opened. It is a lead and
  not a verdict: look at each picture at its real size, and what is wrong in one place is looked for in all that share the
  piece.
- **What the seed lacks.** The idea, the issue and the scheduled task are made as a person would, once. A work under way, one
  that lacks a key, one that goes in on its own, the states, the empty pages and the long ones are the real answer of kamar
  changed on its way to the page. That this device takes notices is said to the page too: headless Chromium has no push.

## Gotchas

- Two themes at once in one browser change each other's: the script takes all the light ones and then the dark ones. Do not
  run `browse` while it goes.
- A part from an earlier run stays when a page got shorter: delete the pictures before taking all of them again.
- kamar keeps 200 MB of evidence of a task, all its rounds together, and drops by name what goes past it. All the pictures are
  some 45 MB, and as much again those of before: take them whole once, and in a later round only what changed, with `--only`.
- The history is at `/tasks` and the performance at `/settings/performance`.
- The answers are changed by the shape they have now: a new field with a title, a name or a number goes in `long`, and a new
  list in `empty`, or its page is not empty.
- The names, addresses and repositories in the pictures are the seed's, all made up.
- Safari on an iPhone, the notices of a phone and the app of Windows are not in it.
