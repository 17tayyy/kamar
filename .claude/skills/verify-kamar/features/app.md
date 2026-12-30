# The app's frame

The app, with nothing to turn on: a bar with search, "Note an idea", six pages and the projects, the plan's usage
at its foot, and on a phone five tabs.

## Sub-features

- `app-moved`: every address of the app of before opens its place in this one, by the table in `ui/src/data/addresses.ts`.
- `app-bar`: the pages with what waits for the user, and the projects with what runs in each.
- `app-plan`: two rings at the foot, which open the plan of each account and the computers with their slots.
- `app-search`: `/`, tasks, pull requests, notes, scheduled tasks, guards and each setting by their words. The settings open
  over the page, in [their window](./settings.md).
- `app-idea`: `C`, a panel at the right of the board, that keeps an idea or makes an issue, with its captures.
- `app-phone`: up to 820 px, the top with the project, the rings, the search and the idea, and the tabs at the foot.
- `app-scrollbar`: what scrolls has one thin bar, light or dark as the theme, also in the search, the menus and the
  windows.
- `app-nowhere`: an address there is not says so, and its button goes to the board.
- `app-kept`: what the frame and the pages last showed is there at once when the app opens again.

## How to get to it (user POV)

- Open kamar, also on a device that was on the app of before.
- `docs/app/maqueta.html` is the mockup it follows, and `docs/app/DESIGN.md` its colors, sizes and words.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. Each journey is a new browser.

- **The addresses of before.** `goto=/inbox wait='[data-inbox]' url=/ goto='/?view=alone' url='/tasks?day=yesterday' goto=/pages
  url='/tasks?filter=report' goto=/settings/brain url=/brain`.
- **The frame.** `VK_SIZE=1440x900 VK_LOCALE=es-ES $V browse app goto=/ wait='[data-frame=new]'
  sleep=400 shot=frame`; again with `VK_SCHEME=dark`. `[data-page=inbox]` and the like are the pages,
  `[data-project=<name>]` the projects, and `[data-under-way] [data-live=<id>]` what runs or asks right now.
- **The plan.** `click='[data-pop-opens=plan]' wait='[data-pop]' sleep=200 shot=plan press=Escape gone='[data-pop]'`:
  the seed has one account with 88 % of the week.
- **The search.** `press=/ wait='[role=combobox]' sleep=200 shot=search fill='[role=combobox]::greet'
  expect='[role=listbox]::Greet in Spanish'`.
- **An idea.** `press=c wait='[data-panel=idea]' shot=idea fill='[data-panel=idea] textarea::Say hello in Welsh'
  click='[data-note=idea]'`, and `$V api GET /board` has it in `ideas`.
- **What kamar stopped.** `$V api POST /queue '{"paused":true}'`, then `$V browse app-paused goto=/ 'wait=[data-inbox]'
  'click=button[data-alerts]' 'wait=[data-notice=queue]' sleep=300 shot=paused 'click=[data-notice=queue] [data-does=settle]'
  'gone=[data-notice=queue]'`: the queue goes on, and `$V api GET /frame` no longer has `paused`.
- **One scrollbar.** `VK_SIZE=1000x420`, light and `VK_SCHEME=dark`, for everything to scroll: `goto=/board
  wait='[data-app=new] [data-board=list]' sleep=400 shot=list click='[data-board-view=columns]' wait='[data-board=columns]' sleep=400
  shot=board goto='/?settings=agents' wait='[data-row=rounds]' sleep=400 shot=settings press=Escape press=/ wait='[role=combobox]'
  fill='[role=combobox]::e' sleep=400 shot=search`, and a task with `?work=<id>&tab=session` for the Session tab.
- **An address there is not.** `goto=/nowhere 'expect=main::Go to the Board'`.
- **The phone.** The same with `VK_SIZE=390x844 VK_TOUCH=1`, and `click='[data-pop-opens=more]'` for what has no tab.
- **Beside the mockup.** Open `docs/app/maqueta.html` at the same size and scheme, press its foot for the plan and `/`
  for the search, and put each pair side by side.

## Gotchas

- With `VK_LOCALE=es-ES` the words are Spanish: use the `data-*` attributes and roles, not the text.
- The seed has one Claude account. For the foot with two, answer `/api/frame` in the browser with two of them and names of
  12 and 14 letters: each has a line of its own, no name is cut and the plan opens over both.
- What the device kept is under `kamar.kept:` in the browser's storage and is not read by another build of kamar.
- `launch --no-web` has the app only when the last launch here built it from `ui/` as it is now: after changing `ui/`,
  launch without it.
