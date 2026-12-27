# The new app's frame

The app that takes the place of today's, behind a switch each device keeps: a bar with search, "Note an idea", six pages
and the projects, the plan's usage at its foot, and on a phone five tabs. The pages not made yet open today's inside it.

## Sub-features

- `app-switch`: "New app" in today's sidebar, and "Back to the old one" in the new bar, at the same address.
- `app-bar`: the pages with what waits for the user, and the projects with what runs in each.
- `app-plan`: two rings at the foot, which open the plan of each account and the computers with their slots.
- `app-search`: `/`, tasks, pull requests, notes, scheduled tasks, guards and each setting by their words. The settings open
  over the page, in [their window](./new-settings.md).
- `app-idea`: `C`, a panel at the right of the board, that keeps an idea or makes an issue, with its captures.
- `app-phone`: up to 820 px, the top with the project, the rings, the search and the idea, and the tabs at the foot.
- `app-scrollbar`: what scrolls has one thin bar, light or dark as the theme, also in the search, the menus, the windows and the
  pages of before inside the frame; today's app keeps the browser's.
- `app-nowhere`: an address there is not says so, and its button goes to the board; in today's app, to Now.
- `app-kept`: what the frame and the new pages last showed is there at once when the app opens again.

## How to get to it (user POV)

- The switch at the foot of today's sidebar; every address is the same in both apps.
- `docs/app/maqueta.html` is the mockup it follows, and `docs/app/DESIGN.md` its colors, sizes and words.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`. Each journey is a new browser, which starts in today's app: turn the switch
  on first. On a phone, today's sidebar opens with `click='[aria-label="Open the sidebar"]'`.

- **The frame.** `VK_SIZE=1440x900 VK_LOCALE=es-ES $V browse app goto=/ click='[role=switch]' wait='[data-frame=new]'
  sleep=400 shot=frame`; again with `VK_SCHEME=dark`. `[data-page=board]` and the like are the pages,
  `[data-project=<name>]` the projects.
- **The plan.** `click='[data-pop-opens=plan]' wait='[data-pop]' sleep=200 shot=plan press=Escape gone='[data-pop]'`:
  the seed has one account with 88 % of the week.
- **The search.** `press=/ wait='[role=combobox]' sleep=200 shot=search fill='[role=combobox]::greet'
  expect='[role=option]::greet'`.
- **An idea.** `press=c wait='[data-panel=idea]' shot=idea fill='[data-panel=idea] textarea::Say hello in Welsh'
  click='[data-note=idea]'`, and `$V api GET /board` has it in `ideas`.
- **One scrollbar.** `VK_SIZE=1000x420`, light and `VK_SCHEME=dark`, for everything to scroll: `goto=/ click='[role=switch]'
  wait='[data-app=new] [data-board=columns]' sleep=400 shot=board click='role=button[name="List"]' wait='[data-board=list]' sleep=200
  shot=list goto='/?settings=agents' wait='[data-row=rounds]' sleep=400 shot=settings press=Escape press=/ wait='[role=combobox]'
  fill='[role=combobox]::e' sleep=400 shot=search`, and a task with `?work=<id>&tab=session` for the Session tab. Today's app, for the
  one of the browser: `goto=/tasks sleep=400 shot=today`, before the switch.
- **An address there is not.** `goto=/nowhere 'expect=main::Go to Now'`, and with the switch on, `'expect=main::Go to the Board'`.
- **The phone.** The same with `VK_SIZE=390x844 VK_TOUCH=1`, and `click='[data-pop-opens=more]'` for what has no tab.
- **Beside the mockup.** Open `docs/app/maqueta.html` at the same size and scheme, press its foot for the plan and `/`
  for the search, and put each pair side by side.

## Gotchas

- With `VK_LOCALE=es-ES` the words are Spanish: use the `data-*` attributes and roles, not the text.
- The pages of before keep their own looks and sizes inside the frame: compare only the frame with the mockup.
- The seed has one Claude account. For the foot with two, answer `/api/frame` in the browser with two of them and names of
  12 and 14 letters: each has a line of its own, no name is cut and the plan opens over both.
- What the device kept is under `kamar.kept:` in the browser's storage and is not read by another build of kamar.
