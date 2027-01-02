# The design of the app

What the app looks like and how it speaks. This file rules. The mockup, [`maqueta.html`](maqueta.html), is where it
came from: open it in a browser and touch it, and where the two do not say the same, it is as said here. Its data is made
up and its code is not to be copied. [`repaso.md`](repaso.md) has what the last look at every screen found, and what is
left for later.

The values live in `ui/src/index.css`, once: a component names them with utilities (`bg-app-card`, `text-app-mut`,
`h-app-row`) and never writes a color or one of these measures itself. Its tokens start with `app`. A new value
goes in both places; a test holds the colors below to that file.

## Colors

`data-theme` on the page is always `light` or `dark`, whichever is shown.

| Token | Light | Dark | For |
| --- | --- | --- | --- |
| `app-bg` | `#fcfcfd` | `#18181a` | The page |
| `app-card` | `#fff` | `#262629` | Cards, windows and panels |
| `app-fg` | `#222226` | `#ececef` | Text |
| `app-fg2` | `#45454c` | `#c6c6cc` | Text that goes second |
| `app-mut` | `#606069` | `#a6a6af` | Muted text and icons |
| `app-line` | `rgb(20 20 25 / 7.5%)` | `rgb(255 255 255 / 7.5%)` | Borders and rules |
| `app-line2` | `rgb(20 20 25 / 18%)` | `rgb(255 255 255 / 18%)` | A border under the pointer, or dashed |
| `app-ring` | `rgb(20 20 25 / 9%)` | `rgb(255 255 255 / 9%)` | The edge of a logo, over it |
| `app-soft` | `rgb(20 20 25 / 4.5%)` | `rgb(255 255 255 / 6%)` | Quiet surfaces: code, a field, a pair of buttons |
| `app-band` | `#f4f4f5` | `#1f1f21` | The heading of a group and a column, which nothing shows through |
| `app-side` | `#f0f0f1` | `#111113` | The bar and what is behind the page |
| `app-hov` | `rgb(20 20 25 / 4%)` | `rgb(255 255 255 / 4.5%)` | Under the pointer |
| `app-sel` | `rgb(20 20 25 / 7%)` | `rgb(255 255 255 / 8.5%)` | The one chosen |
| `app-track` | `rgb(20 20 25 / 13%)` | `rgb(255 255 255 / 15%)` | The empty part of a ring, a bar or a slot |
| `app-amber` | `#8f5206` | `#e9b469` | Text of what runs, and what is to be looked at |
| `app-amber-soft` | `rgb(217 135 28 / 11%)` | `rgb(230 161 68 / 12%)` | Its background |
| `app-green` | `#226f3a` | `#74c990` | Went well, and a pull request to review; what is added |
| `app-green-soft` | `rgb(43 128 71 / 10%)` | `rgb(98 185 128 / 13%)` | Its background |
| `app-done` | `#4b4b54` | `#b9b9c1` | In: merged or in production |
| `app-blue` | `#265dc6` | `#93b8f8` | Waits for the user; the focus and the number of the inbox |
| `app-blue-soft` | `rgb(44 102 212 / 9%)` | `rgb(123 167 245 / 14%)` | Its background |
| `app-red` | `#a83f2b` | `#f2a693` | Did not work out; what is taken out |
| `app-red-soft` | `rgb(176 67 46 / 8%)` | `rgb(238 149 128 / 11%)` | Its background |
| `app-gray-soft` | `rgb(20 20 25 / 6%)` | `rgb(255 255 255 / 8%)` | The background of a neutral chip |
| `app-on` | `#d9871c` | `#e6a144` | Running now, and a window of the plan from 60 % |
| `app-on-dim` | `rgb(217 135 28 / 45%)` | `rgb(230 161 68 / 45%)` | The phases already done |
| `app-meter` | `#8d8d97` | `#8d8d97` | The used part of a window of the plan |
| `app-chart` | `#5c5c66` | `#a9a9b2` | Bars and lines of a chart |
| `app-chart-red` | `#c4553d` | `#e07f68` | What did not work out, in a chart |
| `app-chart-green` | `#4b9a66` | `#4fa571` | What went well, in a chart |
| `app-heat-0` | `rgb(20 20 25 / 3%)` | `rgb(255 255 255 / 3%)` | A day of a calendar in which nothing ended |
| `app-heat-1` | `rgb(20 20 25 / 7%)` | `rgb(255 255 255 / 8%)` | One with some works, and darker the more there are |
| `app-heat-2` | `rgb(20 20 25 / 14%)` | `rgb(255 255 255 / 15%)` | With more |
| `app-heat-3` | `rgb(20 20 25 / 23%)` | `rgb(255 255 255 / 27%)` | With many |
| `app-heat-4` | `#55555e` | `#b4b4bc` | With the most |
| `app-heat-on` | `#fff` | `#18181a` | The number of a day with the most |
| `app-primary` | `#1d1d21` | `#ededf0` | The main button |
| `app-primary-fg` | `#fff` | `#1a1a1d` | Its text |
| `app-veil` | `rgb(20 20 25 / 28%)` | `rgb(0 0 0 / 55%)` | Behind a window |
| `app-mark` | `#e8743b` | `#e8743b` | The quarter of kamar's mark |
| `app-linear` | `#5e6ad2` | `#5e6ad2` | Linear's mark, beside the reference of its issues |
| `app-shadow` | `rgb(20 20 25 / 16%)` | `rgb(0 0 0 / 60%)` | The shadow of what floats |
| `app-shadow-soft` | `rgb(20 20 25 / 5%)` | `rgb(0 0 0 / 25%)` | The shadow of a card |

- Text has 4.5 or more of contrast, also muted or in the color of a state, on the page, on a card, on its own soft background
  and in a row that is chosen. A test holds it.
- The app is ink on paper: black, white and the grays between. A color says a state, never decorates, and goes in something
  small: an icon, a word, a dot. No row, card, header or number is colored whole.
- Each color says one thing, and the same everywhere: `app-blue`, that it waits for the user; `app-on` and `app-amber`, that
  it runs or is to be looked at; `app-green`, that it went well or can go in; `app-red`, that it did not work out. What is
  over and needs nothing, merged, in production, a report or cancelled, is in gray, whatever good news it was.
- Blue is also the focus and the number of the inbox, which are of the user too. It is not for links nor for what is chosen.
- What is not there is not said in a color either: a day with no failure has no green.
- Text on a soft background takes the color of the same name: `text-app-amber` on `bg-app-amber-soft`.
- The main button is `app-primary`: black on light, white on dark. Orange is for what runs, not for buttons.
- No block is marked with a colored strip on its side.
- Text that has to be read is not dimmed with opacity over its color, least of all `app-mut`, which has just the contrast it
  needs. What cannot be pressed now is the exception.
- What is chosen or open, a row too, is on `app-sel`, and what is under the pointer on `app-hov`.
- A chip that says no state is `app-fg2` on `app-gray-soft`.

## Sizes

There are six sizes and three weights, which a test holds: no component writes one of its own.

| Token | Size | On a phone | For |
| --- | --- | --- | --- |
| `text-app-sm` | 12 px | 13 px | What goes with something: whose, when, how many, a reference, a key |
| `text-app-md` | 13 px | 14 px | What it does or is about, under or after its title; filters, tabs and small buttons |
| `text-app` | 14 px | 15 px | The text of the app: a title in a list, a field, a button, what is read |
| `text-app-lg` | 16 px | 16 px | The heading of a day and kamar's name |
| `text-app-xl` | 20 px | 20 px | What a page is about: what is open beside it, the day of the history, the title of a page on a phone |
| `text-app-2xl` | 24 px | 24 px | The title of what is open when it has the whole page |

The three that are read most are one pixel larger on a phone, by themselves: nothing says a size apart for a phone. A field is
16 px there, or the browser zooms into it, and is the one exception.

The type is Inter. What is read weighs 400; a title in a list, a name and a button, `font-medium`, 500; and a heading,
`font-semibold`, 600. Nothing is heavier. What goes second is said with `app-mut` and a smaller size, not with a lighter
weight. Numbers that change are `tabular-nums`. Nothing is in capitals.

## Spaces and shapes

| Token | Size | For |
| --- | --- | --- |
| `app-side` | 248 px | The width of the bar |
| `app-row` | 32 px | A row of the bar, of a menu and of what only happened |
| `app-top` | 52 px | The header of a page and of what is open, on a phone too |
| `app-panel` | 330 px | The panel of the plan |
| `app-aside` | 560 px, and at most 46 % of the window | What is open at the right of the page |
| `app-rail` | 312 px | The data at the side of a text or a list |
| `app-text` | 768 px | A text to be read, with its margins |
| `app-dialog` | 600 px | A window, such as the search |
| `app-settings` | 920 px | The window of the settings, 660 px high |
| `app-tabs` | 56 px | The tabs of a phone |
| `app-touch` | 44 px | The least height of what is pressed on a phone |
| `rounded-app-mark` | 5 px | A project's logo or initial, a key and the box of what is marked as done |
| `rounded-app-badge` | 6 px | Chips, icon buttons and a day of a calendar |
| `rounded-app-row` | 8 px | Rows, buttons, fields and the heading of a group |
| `rounded-app-card` | 8 px | A card that stands alone, and a notice |
| `rounded-app-main` | 12 px | What holds others: the page, a box with rows, a column of the board, a menu and a window |

A corner is always one of these, which a test holds, or `rounded-full` in what is round. What is inside something has a
smaller corner than it.

Everything goes by steps of 4 px. The margins are few:

- 20 px from the edge of the page to what is in it, on a computer: 8 px of the page and 12 px of the row, so that the gray
  under a row stands out of its text. On a phone, 16 px in all.
- 10 px between an icon and what it is of, and 16 px between the facts of a row.
- 8 px between cards, 28 px over the heading of a section and 8 px under it.
- A list is not in a box and has no lines between its rows: the room around them parts them. Lines are only for what goes by
  its own, such as the header, what is open beside the page and the data at its side.

There are two shadows: `shadow-app`, hardly seen, for a card and a button with an edge, and `shadow-app-pop` for what floats
over the page, a menu, a window or a notice. What opens over the board has the second as `shadow-app-over`, which fills with
the page's background the 8 px around it, for no half letters to be seen there. Nothing else has one, and what is under the
pointer changes its background or its edge and not its shadow.

On a computer the page is a card 8 px away from the window's edge, with the bar behind it. Up to 820 px wide it is a
phone (`phone:`, and `usePhone` in code): no bar, no border, the tabs at the foot, and what opens comes from the foot.
Nothing scrolls sideways at 390 px but a row made for it, such as the board's columns.

What scrolls has a thin bar in `app-track` over nothing, said once in `ui/src/index.css` for all that is under
`data-app="new"`, which is on the page itself: a menu, a list and a window are drawn out of the frame, and the pages of
before have it too inside it. No component says its own; it only hides the one of a row of tabs or filters, or of a
column of the board, with `[scrollbar-width:none]`.

The title of a row never goes: what goes with it leaves first as the list narrows, and in the board's list the title
keeps at least 40 % of the row. It goes by the width of the list and not by the window's, since a panel may be open
beside it. What leaves is in the panel or under the pointer. Each page says below what leaves and when.
A page of cards in 544 px or less has the margin of a phone, 16 px and not 32, so that its titles have the rest.

A menu, and the list a field of a few choices opens, is a card with `shadow-app-pop` and rows of 32 px, 44 px on a phone,
with nothing seen through it. A notice of what was done is a card too, with the corners of one. The pieces out of
`ui/src/app/` take their look from `ui/src/app/look.ts`.

Text from GitHub and Linear, such as a comment or a description, looks as it does there, with its HTML too: what it folds is
folded, its comments are hidden and an image is the words it has for one. Only the tags of a closed list come in, with no
styles, scripts or images of theirs, and a text too tangled to be read shows as it was written. In a card it is plain
words, without its tags or what it folds.

Text an agent wrote has the size of what is around it. What is 0 is not said where it adds nothing, as what runs in the
header of the board.

A list with nothing says so in a box with a dashed border of `app-line2`, in `app-mut`.

Motion says where a thing comes from and where it goes, and never makes the user wait: what is pressed is done at once, and
moves meanwhile. It is one for the whole app, in `ui/src/app/look.ts` (`rise`, `enters`, `leaves`, `glide`, `draws`, `grows`, `aside`) over the
animations of `ui/src/index.css`, all on the curve `ease-app`, which starts fast and settles:

- A page, and what takes the place of something else, comes up 7 px as it appears, in 260 ms.
- What opens beside a page comes from its side in 300 ms, and on a phone from the edge, over the page.
- A row that leaves a list goes to the side as its room closes, in 260 ms, and one that comes back opens its own.
- The gray under what is chosen, in the bar and in a pair of buttons, glides to the next one, and a group folds, in 280 ms.
- The graph of the brain, on a canvas, goes from a note to another with `glideTime` and `glideEase`, which are those of `glide`.
- From the list to the columns of the board and back, each card goes to its place there, in 340 ms, where the browser can.
- A menu and a window open in 120 ms.
- A chart draws itself once, as its page opens, in 700 ms: a line and a bar that lies from their start, with `draws`, and a bar
  that stands from its foot, with `grows`. What is there does not draw itself again as its numbers change: its bars glide to them.

What repeats says that something runs. With reduced motion, nothing moves.

What is written or read beside the page opens in a panel at its right, `app-aside` wide, and its row in the bar stays
marked. "Note an idea" goes to the board and opens there, and so does the "+" of Ideas and of Issues, each with its own.
While it is open the page's own keys do nothing, wherever the focus is. On a phone it takes the whole screen, with an arrow to
go back. Where it goes depends on the page:

- Over the board, in columns and as a list, and over a page of before, which has a panel of its own there. It is a card that
  floats, 8 px away from the edges of the page, with an edge of `app-line2` and `shadow-app-over`. What is under it neither
  narrows nor moves as it opens, passes to another or closes, and what is in sight is pressed as ever. Only a column, or the
  list, goes up or down by itself, to one that the user passed to from the panel or that was out of sight.
- Beside the inbox, the history, Automatic and Performance, it takes its room from them.
- In the brain it goes in the middle, between the folders and the graph: see [The brain](#the-brain).

## The pieces

A page is made of these, and each has one look wherever it is. A new page takes them and draws none of its own.

The board, what is open and the history are made of them. The inbox, Automatic, the brain, Performance and the settings have the colors, the sizes and the corners of here, and still their rows, headings and boxes of before: what
their sections say of those holds until each is redrawn.

### A header

- 52 px high, over a line of `app-line`: the title of the page, 14 px and 600, and after it what the page shows, as text
  buttons 28 px high, `app-mut`, the one that is on in `app-fg` on `app-sel`. How many there are goes after its name in
  `text-app-sm`, never in a box.
- At its end, what looks for something in it and one button at most. What is done with a row is not here but in its menu.
- On a phone its title is 20 px, the buttons are icons of 44 px and what the page shows goes in a row under it that moves
  sideways, with the one that is on in sight.

### A row

- One line, 40 px high, with no edge: its state, what it is known by where all of them have it, its title in 500, what it
  does or is about in `app-mut` and, at the end, its facts in `text-app-sm` and `app-mut`, each in its own column, with when
  the last one.
- What did not work out takes two lines, 8 px over and under: why goes under its title, in `app-red`.
- The title goes first and never goes out. The facts leave whole, the least useful first, as the list narrows.
- Only its state has a color. Its lines are `app-mut` in a list, and green and red only in what is open.
- What only happened, such as a release or a pass of the brain, is a quieter row: 32 px, `text-app-md` and `app-mut`, with an
  icon with no color.
- Under the pointer it is on `app-hov` and open on `app-sel`, with the corners of a row and with nothing at its side.
- On a phone its title takes the lines it needs, up to three, and under it go its facts in a line, with a dot between each
  and the next.

### The heading of a group

- 36 px high, on `app-band`, with the corners of a row: whose the group is, in 500, and what it adds up to in `app-mut`. It
  stays at the top while its rows go by, and nothing shows through it.
- The heading of a day has no background: its name in 16 px and 600, its date in `app-mut` and, at the end, what it adds up
  to.

### A card

- For what is seen beside others, as in the columns of the board, never for a list: `app-card` over `app-bg`, an edge of
  `app-line`, `shadow-app`, 12 px inside. One that is not there yet, as in the queue, has a dashed edge and no background.
- From top to bottom: what it is known by and, at the end, how it stands; its title, in 500 and up to five lines; what it is
  about, in two; its facts, in `text-app-sm`; and at the foot, whose it is and when. Each is in its place in all of them, so
  that a column is read down one line.

### What is open

- It reads as a page, from top to bottom, and not as a form: its title in 20 px, one line in `app-mut` with where it is, and
  then its text, 14 px, with no boxes around what is only read.
- Its headings are 14 px and 600, 28 px under what goes before. A box, `app-card` with the corners of what holds others, is
  only for what is a list to be pressed or to be decided.
- Its data go in one column, `app-rail` wide, at its right when it has the whole page and under it when it does not: the name
  of each in `app-mut` and what it says in `app-fg`. The line under its title says the same in short, and leaves only where
  that column is.
- That column is at the same place in all its tabs, its Session too: the text goes by beside it, it goes by on its own when
  it is taller than the page, and passing from one tab to another neither moves it nor draws it again.
- Under them go its rounds, a line each. One is pressed only once there is a tab with what was checked in them.
- What can be done is at its foot, always in sight, with no line over it: the text goes out little by little under it. The
  main button is the only one that is black.

## State icons

Drawn on a 14 × 14 box, 14 px in a list: a ring of radius 6 and stroke 1.6, or a full disc of radius 7 with its sign cut
out in `app-bg`. A ring is something to come or halfway; a disc is settled or asks for something. Each has its words
as its `aria-label`, since no state is told by color alone.

| State | Drawing | Color | English | Spanish |
| --- | --- | --- | --- | --- |
| Idea | Ring in dashes of 2.1 and 1.67 | `app-mut` | Idea | Idea |
| Issue | Ring | `app-mut` | Issue | Issue |
| Queued | Ring in dots of 1.2 and 1.9 | `app-on` | Queued | En cola |
| Running | Ring, with a pie as full as the phases gone of the five | `app-on` | Its phase | Su fase |
| Asks | Disc with a question mark | `app-blue` | Asks you | Te pregunta |
| Needs a key | Disc with a key | `app-blue` | A key is missing | Falta una clave |
| To review | Ring with a full pie | `app-green` | PR to review | PR por revisar |
| Someone else's PR | Ring with a dot of radius 2.6 | `app-green` | Someone else's PR | PR de otra persona |
| Merged | Ring with a tick | `app-done` | Merged, not released | Mergeado, sin publicar |
| Done, with no PR or one kamar does not follow | Ring with a tick | `app-green` | Done | Hecho |
| In production | Disc with a tick | `app-done` | In production | En producción |
| Did not work out | Disc with a cross | `app-red` | Did not work out | No ha salido |
| Cancelled | Disc with a line across | `app-mut` | Cancelled | Cancelado |
| Report | Disc with three lines | `app-mut` | Report | Informe |

Where kamar does not say whether a merged one is out, as in the search, it is only Merged: Mergeado.

A pull request the user opened, or one that undoes another, is to review too, and has no reviewer.

The five phases are Prepare, Build, Check, Try and Review: Preparar, Programar, Comprobar, Probar and Revisar.

The other icons are Lucide's, 16 px in the bar and 20 px in the tabs of a phone. A page keeps its icon everywhere: Inbox
`inbox`, Board `square-kanban`, History `history`, Automatic `repeat`, Brain `brain`, Performance `gauge`. The
plan is `timer`.

## The logo of a project

- A project is its logo wherever it is named: `ProjectMark`, 18 px, and 28 px where it heads two lines. One with none is its
  initial, `app-fg2` on `app-gray-soft`, all of them alike: the only colors of the bar are those of the logos. All the
  projects are `layers`.
- The logo is whole and centered in its square. One that is transparent or of a single color has a plate behind it, which
  kamar picks once, by what the image shows: `app-plate`, white, or `app-plate-dark` for a light one. The plate does not
  change with the theme, and a hairline of `app-ring` marks its edge in both. A logo that does not fill its square goes
  inside its plate with some room around; the icon of an app, which fills it but for its corners, takes all of it.
- It comes from the repositories of the project, by itself: the icon of the app, the favicon or the logo of the README, the
  squarest and then the largest of all of them. The icons that come with a template, the long ones, the badges and the logos
  of others, such as that of Apple beside a way to sign in, do not count. When none has one, Claude draws one, once for each
  project, and it stays until the user changes it. When Claude cannot, it is the initial.
- It changes with "Change logo", in the menu of the project in the bar, in that of the list of projects on a phone, with a
  long press, and beside its name in the settings. The window has "From the repository", off and with "It has no icon" when
  there is none, "Upload one" and "The letter", and under them "Have Claude draw it", with a field for what the user wants
  and four drawings, "Option 1" to "Option 4". Each is a tile with the logo over its name, and the edge of the one the project
  has is thicker. What is pressed is the logo at once, with nothing to save. Drawing again changes the four and not the
  logo: a drawing that is the logo stays after the new ones, picked, in the same row. The one Claude drew by itself is there
  too.
- The window says when the plan of the tasks is stopped, with its button off, and when a drawing failed, with why. The
  drawings of before stay.
- What Claude draws is flat: a background of one color, one mark of one to four shapes and two or three colors, to be
  understood at 16 px.

## The bar

- The pages go in the order of the day: Inbox, Board, History, Automatic, Brain and Performance. Only the inbox has its
  number in a box, `app-blue`: it is the only one that asks for something. The board says what runs, "5 running", in
  `app-mut`.
- Under the projects, "Right now" has what runs and what asks, of the project chosen, on every page: its state, its title and
  since when. What runs opens on the whole page, and closing it goes back to the page the user was at, also after a reload or
  after passing to another; made small, it is over the board. What asks opens in the inbox. With more than eight, the rest
  are "3 more", on the board. With nothing under way it is not there.
- On a phone the tabs are Inbox, Board, History and More.

## The inbox

- It is what kamar opens with, at `/`, and has all that waits for the user, whatever its kind and the day it is from: what a
  work asks, a key it lacks, a pull request to merge, a proposal, a work scheduled to ask first and what did not work out.
  The latest goes first. Nothing else in the app keeps that number.
- A pull request is there once its task ends. While that runs, stops or waits in the queue there is nothing to review yet: it
  is in Running on the board, and says what kamar does with it in the history. The same goes for one
  whose task goes on again, such as with the changes the user asked for: it leaves, and comes back once that ends.
- What such a pull request has to decide does wait, as its agent hears it while it works: as a question, "1 decision of PR
  214", and never as one ready to merge.
- A row has two lines: the project with the state on its corner, what is asked or the title, and under it what goes with it,
  such as the work of the question, how the pull request stands, "PR 214 · ready to merge", or why it did not work out.
  Never the same thing twice.
- Where its project has several repositories, a pull request starts that line with its own, "api · PR 214 · ready to merge".
  With only one, the project already says it and the row does not: what is open has it always.
- The list is 372 px wide and 310 px on a small window, and what is open takes the rest. Its text, at most 720 px wide,
  starts where its top does, and with no data at its side it ends where its foot does. The first one is open from the start,
  and `J` and `K` pass to the others. On a phone the list has the whole screen, and what is pressed comes over it.
- What is settled leaves at once and the next one opens by itself. It can be undone for 5 s, and comes back with why when
  kamar could not do it.
- Under what waits, "Settled today" has what the user did today with it and how, in `app-mut`: "Merged", "Answered",
  "Dropped"... Only what a person settled: what kamar merges alone is in the history. A row opens it to be read again.
  An accepted proposal is not there while it waits again. It goes in the day the last of its issues is created, or is taken
  off the inbox, and then says how many were "left uncreated".
- With nothing left it says "All caught up", over what was settled today.
- The project chosen in the bar filters the list. The number in the bar is of all.
- What did not work out has "Take it off the inbox", «Quitar de la Bandeja», which takes it off the inbox and the board and
  leaves it in the history. If its agent goes on and it ends so again, it is news.
- The row of one says in a line what happened, and never the error of a program, which is folded in what opens.

### What did not work out

- A work whose pull request merged worked out, though a try of kamar's own after the merge came to nothing: it is in no
  inbox, and the board, the history, Automatic and Performance count it as merged. Open, it says in one muted line that kamar
  tried something more and that there is nothing to do. What the user asked after the merge and did not work out waits for
  them, and says that the first part went in: "It went in, but not what you asked after". So does one whose merge may have
  broken its base.
- Open, it says in this order: what happened, in a sentence with none of kamar's own words such as worktree or verdict; "See
  the error", folded, with what the program said as it came; what kamar recommends, in a sentence that names the main button of
  the foot; and what each of its buttons does. What the reviewer sees or a point still to do is no error, and is read as it is.
- Each reason of `internal/reason/reasons.json` has its advice, in `ui/src/app/short.ts`: a new one that is not there is
  taken as a cut, with nothing to fix first. A disk that is full is known by its error, whatever the reason it comes with.
- The main button is never to merge what did not work out: that is beside it, for the user to choose.
- What was asked after the merge, when its agent can no longer go on, has "Ask for it apart", «Pedirlo aparte», which opens the
  panel of an issue with it already written.

## The board

- Five groups: Running, To review, Issues, Ideas and Finished today. A work is in one alone. A work that asks stays in Running,
  first, with "Asks you", and leads to the inbox; what did not work out today is in Finished today, with its pull request open
  or not. What else waits for the user is in the inbox alone.
- To review, «Por revisar», has the pull requests the inbox has, of a work or of a person, the latest first. One that goes in
  on its own, or waits for its turn to catch up with its base, waits for nobody: it is in Running. One whose work did not work
  out on another day says so, and why. They are cards and rows as the others, with no blue but that of a decision to take, and
  open over the board, to be read and merged there.
- It is a list as it comes, and columns if the user says so at the right of the header: each device keeps its own. On a phone
  it is one button. In columns they go as the work does: Ideas, Issues, Running, To review and Finished today.
- A row of the list is one line, 40 px high: its state, its reference, or its pull request with none, and its title. Each goes
  one under the other down the whole list. After the title goes what it is about, where at least 150 px are left for it, or
  what its agent does or why it waits; at the right, in columns, what it goes behind, its labels, its rounds, its risk
  unless kamar's reviewer approved it, its computer, its lines, its priority, how it stands or ended, its project, by its mark alone, and when. One to review runs
  nowhere: instead of its computer it says its repository, where its project has several, and who opened it if no work did, and
  the number of its pull request goes with how it stands, "PR 214 · Ready".
- On a phone a row has its title in up to four lines and, under it, its project, its reference, how it stands and when. What
  its agent does, or why it did not work out, goes between both.
- The heading of a group stays at the top while its rows go by, and folds it with a press, which each device keeps. An empty
  one says so in a line. Before its name it has only the arrow, which goes in the column of the states of its rows, and the
  name goes in that of their titles, as does the line of an empty one. The pull requests and the folders of the brain line up
  with their rows in the same way.
- A title keeps two fifths of its row at least, whatever goes with it: what does not fit beside it leaves whole, from the first.
- The narrower the list, the less a row says: up to 1010 px, neither its rounds, its computer nor its second label; up to 900
  px, neither its lines, its risk, its labels nor what it goes behind; and up to 600 px, only its state, its
  reference, its title, "Asks you", its priority, its project and when.
- The columns are all as wide, one with nothing in it too: 220 px at least, so that the five fit beside the bar at 1440 px, and
  340 px at most, which leaves the rest of a larger window empty. On a smaller one they go sideways, with the edge of the last
  one in sight at 1280 px, and on a phone each takes most of the screen, with that of the next one: only there one with
  nothing in it is half as wide, for the next to be seen and not an empty page.
- A card tells its work apart with no need to open it, also one with no reference, priority or labels. Over the title go its
  reference and its pull request, whole, and, at the end, how it stands or its priority: its icon always, and its words where
  all of them fit. Under it goes what it is about, in up to two lines: why it is asked or, once it ended, what it did, and of
  what did not work out, why, as the inbox says it. kamar cuts it out of the text of the work, up to 220 letters, without
  what several cards say alike. At its foot, its project by its mark and its name, its computer and when.
- Then what is known of it, each only if it is so, and nothing said twice:
  - an issue, what it goes behind by its title, its labels, how many points it has to meet, its open parts or what it is a part
    of, how many wait for it, its captures and who opened it unless it was the user;
  - a work under way, its steps, its round, its lines and the last thing its agent did;
  - one in the queue, why it waits, whole;
  - one to review, its risk unless kamar's reviewer approved it, its rounds, its lines, who opened it if no work did and, at its foot, its repository where its
    project has several;
  - what ended, its rounds, how long it took, how many files it changed and its lines.
- More to read is not more air: these go one after the other, in `text-app-sm`, and on as many lines as they need. The lines
  are always at the end.
- A title has neither its own reference, which goes beside it, nor what a commit begins by, such as `feat(cart):`: the same in
  the board, in what is open and in the history.
- A reference is never cut, in a card or in a row. What a narrow card has no room for goes whole, not cut in half.
- Ideas has what the user noted and is not work yet. Issues has kamar's own, those of GitHub and Linear with no work, and
  the work that has not started.
- An issue has the mark of where it lives: GitHub or Linear. One of kamar's own goes with none on the board, which is already
  kamar's. One of those that nobody has defined says "Not defined", and can start all the same.
- A label is its name in `app-mut`, in a border of `app-line`. It has no color of its own: it says no state.
- An idea dragged to Issues becomes one, and an issue dragged to Running starts. What kamar cannot know, such as the
  project of an idea with none or the repository of a project with several, it asks in a window with the choices, and
  with only one there it does not ask.
- Discarding is for ideas, issues of kamar's own and works that wait to start, in Issues or scheduled and waiting for the
  user's OK. It asks nothing first: it can be undone for 5 s. A discarded idea or issue is found and brought back in the
  search; a work is not, and is cancelled only once that time is over. If another waits for it, the notice names it, stays
  8 s, and that other one starts when the user says. One that started meanwhile is not stopped: it comes back and says so.
- A work that did not work out has "Try again" where its agent can go on, and "Start over", «Empezar de nuevo», where it
  cannot: another work that asks the same, from scratch. The one before stays where it is. One the user stopped or
  discarded, which is not on the board, has it in its panel. One whose pull request got in does not: what went in is not
  done again.
- What is pressed or dropped changes at once. If kamar refuses it, it goes back to its place and a notice says why. An
  answer can be undone for 5 s.
- A menu has only what can be done with that card. An issue behind another does not start: it stays and says which one.
- A work whose pull request could not be opened, or whose branch could not be pushed, is among what did not work out, whatever
  day it ended, with why and "Open the PR again" or "Push the branch again". Its menu has "Go on" when it was the branch: with
  a key in it, it never goes up. One a person has to look at for something else too keeps its "Try again" or "Start over"
  beside them. With its computer off, it says that it will do it once that is on; with one that is no longer connected to
  kamar, once it connects. Only with that computer on does it say that kamar is on it. When only the text of an open pull
  request could not be updated, it does not count.
- A pull request that goes in on its own waits for nobody: it is in Running, with "Goes in on its own once its checks end", and its menu
  takes it off. With a decision or a question of its work, it waits for that in the inbox.
- A pull request that waits for its turn to catch up with its base is in Running too, and says why and behind which one: in a card
  in as many lines as it takes, and in a row cut at its end. Its menu puts it next.
- A long list draws more as the user goes down it, with no button.

## A work

- A task and its pull request are one work, which opens at the right of the page the user is at, `app-aside` wide, with
  `?work=` and its id, or `owner/name/number` for someone else's pull request. The page gives it its list, its name and
  its address: the inbox all that waits, the board that of its group, and the history what it shows. `F` gives it the
  whole page, but in the inbox, where it already has the most of it; a phone always does.
  Its foot starts where its text does, with each button as wide as its words, whatever it is; on a phone they share its width.
  Its row or its card is marked, the card with an outline in `app-fg`, and comes into sight.
- Under its title goes a line in `app-mut` with its project, its repository and its number, "api · PR 214", its issue, its
  computer and when. A pull request has its button, "Open on GitHub", in the header, whoever opened it and once merged too.
  It is a small button with a border: the main one is that of the foot. On a phone it goes at the right of that line, says
  only "GitHub" and is 44 px high. It is also in its menu and in that of its row and its card.
- After what was happening and what was done, its figures go in one row between two lines: its checks, its reviewer, its risk
  and what it changed, each with its name under it. One whose last commit kamar's reviewer approved has no risk among them,
  not even "None seen", and no "Before merging": the other pull requests that touch its files go under "In other pull
  requests".
- With all of the page, its data go at its side with its rounds under them, the last one first, each in a line with how it
  ended and how long it took. A press opens them.
- A repository goes in short, without its owner, and with it only where another one kamar has shares its name. Whole, it is
  in the title that comes with the pointer. Among the data of a work it has a line of its own, and is never cut there.
- It is drawn whole from one answer. Its code and its session are asked for behind it, and so are the works beside it in
  its column, so that passing to them shows no wait.
- Its tabs are Summary, Proofs, Rounds, Changes, Conversation and Session, and only those with something come out. The first
  one starts where the title does, with its gray when it is the open one. All of them fit in the panel, and on a phone those
  that do not go out by its edges.
  Where they do not all fit, the open one is in the middle of its row.
- The Conversation is that of the pull request on GitHub: read it, comment, approve and ask for changes. One's own takes
  neither of the last two, and in one of kamar "Request changes" goes to its agent. What is written is kept until sent.
- The Summary of a pull request starts with "What happened", which made it needed, and "What was done", each name in
  `app-mut` over its short text, or at its left with all of the page. With no brief both are said in the words of its task:
  why it is asked, and how each point of what to do starts. A task that does not say what to do, or that did not work out,
  leaves that to what its description opens with. The last its agent said is folded at the end then, and in sight only
  where nothing else says what it does or it did not work out. When nobody gives the reason, nothing is said of it.
- Under them one line says where it comes from: "From", in the column of those names, and its issue, with where it lives,
  its reference, which opens it there, and its title when it is not the one the work already goes by. The text of one of
  kamar's own unfolds under the line, and so does what was asked of a work with no issue. When neither is known there is no
  line.
- Its Summary ends with the notes of the brain in it, each with the icon of its type and its title, which open in the same
  place. "What it already knew" has those its agent was given, five at first and "See the others". While it goes on it says
  "so far", since those of the files it touches are known only once it ends. A work that asks something or lacks a key has
  them under that.
- Once it ends, a report too, "What it has learned" goes before them: the notes it wrote, with "It changed it" on one the
  brain had, and folded, "2 it has not kept", each with why in words, or as kamar sent it when the app does not know the
  reason. Then, of those it knew, the ones that helped go first, and after them the ones that confused it, with why.
  Of a work from before kamar wrote down what came of each note, its proposals say it, and with none, whether the brain got
  the note after. A note that another work proposed too says what was decided of it there. One accepted that the brain could
  not take is among those not kept, with why, and so is one whose place on its note a fix or an archive of that note took.
- One that waits for the user says "Waits for you" and that kamar is told in a Claude Code session whether to keep it: no
  page decides it. It leads nowhere, and neither does a note that is gone, which has its title. With no notes there is no title, and nothing says that it knew or learned nothing: kamar may not
  have kept it.
- What can be done with it is at its foot, by its state, the main one first and in `app-primary`. What cannot be done is
  not there, not even turned off.
- A question says what the work is, what has happened and what each option does, the recommended one first. So does each
  decision a pull request took without asking, until the user settles it. One changed in someone else's pull request
  leaves a comment to check, and is settled once the user publishes it or drops it.
- A key is written in its field and goes to the secrets. The app neither keeps it nor shows it again. The agent can also go
  on without it.
- One button merges, "Merge", on the foot and in the menus. A draft is marked ready and merged with that press. One whose
  checks still run goes in once they pass: its foot and its row say so, and it can be taken off.
- Only the commit the user saw goes in. If another comes while it waits, a check fails, or GitHub does not let it in once
  they pass, for its conflicts, a review or its base, it goes back to its group with "Merge" again and says why it did not
  go in. A draft kamar marked ready for it is a draft again, also when the user takes it off. One kamar is to merge on its
  own still goes in once GitHub lets it: its row and its foot say when, and it can be merged now or taken off.
- Merging asks first only when the risk is high, which one kamar's reviewer approved does not have, or a check is red, and says which. When it cannot be, for its conflicts or
  a review GitHub asks for, it says why and leaves nothing half done.
- A line of code wraps. A long change is drawn in blocks as they come near.
- One that waits to start is changed in its panel, as an issue of kamar's own is: what it has to do where it is read, and
  beside it its computer, how it starts and what it goes behind, works or issues of kamar's own. One that waits for the
  user's OK does not say what it goes behind: that would take the OK away. If what it went behind did not get in, a box in
  `app-soft` says which one, and that it waits for the user.
- If it starts while the user writes, a notice says that it is running, or in the queue, and what was written is at the top
  of the panel, under "It started before this was saved", to tell it to its agent once it runs or leave it.
- Stopping it and moving it ask in a window 440 px wide, from the foot on a phone, with the main button first. The reason
  written to stop it is kept until it stops, also when the window closes.
- Each point of "Done when" has at its right one button for its captures and one for its texts, with how many when there is
  more than one: a point may have dozens. The captures open in the viewer, and the texts in a list.
- Its Session has the edges of the rest of the panel, and goes by between its tabs and its foot. Where its data do not fit
  at its side they are in the other tabs, and the line under its title says them in short. While it runs, what comes does
  not move what is being read: it follows the end only when the user is there. A step, with what it changed, and what a
  check printed open with a press.
- Its windows, its Session, its files and the questions of its pull request take the look from `look.ts`, and
  `design.test.ts` fails if one of them draws itself another way.

## An idea and an issue

- They open where a work does, beside the page the user is at: `work=idea:` with the id or `work=issue:` with the source and
  the reference, drawn whole from one answer. What they lead to opens beside that page too.
- An idea is its text and its captures, with its project and where it came from beside. Its foot has "Make it an issue"
  and "Discard".
- An issue of kamar's own reads from top to bottom: its title, why, what changes, when it is done, each point with how it
  is checked, what is left out and what is decided, what the user said apart from what the agent decided. Under it, what
  was written at first and the captures. Beside it, its priority, labels, project, repository, computer, whether it starts
  by itself, what it goes behind and the idea it comes from. Its foot starts it.
- All of it is edited where it is read: a press opens the text as a field, and leaving the field saves it. What kamar does
  not take comes back to its field, marked "Not saved yet".
- What the user writes and the captures they give stay on the device until kamar has them, also with the app closed while
  they were on their way. What was not taken is where it was written, marked, and is sent again or left with a press.
  What kamar did take is not marked, nor what another open tab is still sending. Of a text or a point changed twice, only
  the last one comes back.
- An idea or an issue that kamar does not take opens its panel again, and an issue created opens by itself, for who does
  nothing else on the board. Who is on another page, reads something else, searches or writes stays there: the notice
  has an "Open" that leads to it, as the one of an idea noted does.
- Undoing something taken out brings back only that, beside what was written since.
- An issue of GitHub or Linear opens in the same place, only to read, with the link to where it lives and its start. Its
  project and its repository are kamar's, the same its card has. One that has its task opens as that task's work.
- What kamar proposes is decided there too. The issues of a report say which report they come from, and each where it would
  be created, its labels and, folded, its text. All come marked: "Create the 5" and "Discard". When anyone will be able to
  read some of them, it says so on `app-amber-soft` before they are created.
- "Create" is done at once and "Discard" can be undone for 5 s. The proposal stops waiting as it is decided, and its
  issues are created after, one by one in sight. The panel stays, and says of each its link or why it was not created; "Try
  again" creates only those. One whose answer was lost may be there: it says so, and has a button of its own.
  In "Review" what is next takes its place, and a notice says what came of the issues.
- When an issue was not created, or kamar does not know, the accepted proposal waits again, as soon as that is known: in
  the inbox, its number and the summary of the day. Its row has the title of the first that is missing with the sign of what
  did not work out, how many are, "1 not created · 1 may be there", and when it failed. Its panel is headed "Not created",
  or "May be there" when that is all it is missing. While kamar creates them it is not there. Trying again takes it off and
  passes to the next, as accepting it does, and a notice says how it went. When kamar does not take either, the row and the
  number are back at once.
- "Take it off the inbox", in its panel and in the menu of its row, leaves those uncreated, as if they had been discarded,
  and can be undone for 5 s. If another device is trying them again, it stays and a notice says so.
- One decided on another device, or replaced by that of a new round, says so, and leads to the new one.
- A proposal of anything else is read, and can only be discarded.
- The setup kamar proposes for a repository opens in Settings, Projects, with the proposal or why there is none. Only in "Go
  through them" it has a panel, which leads there.
- A capture is pasted, dropped, chosen or, on a phone, taken with the camera.

## The history

It is a diary: the days at the left, and beside them one of them whole, what ended while the user was away, all the pull
requests, or what they look for.

### When a day starts

- A day goes from seven in the morning to seven of the next one, in the time zone of the settings: a night of work is of
  the day it began in, and what ended at 3:20 on Thursday is of Wednesday. In it things go as they came, those of the
  morning first and those of the night the last. The hour is the same for everybody, with no setting.
- It is the day of the history, its calendar, its texts and all its pull requests, of "Finished today" and "finished
  yesterday" on the board, which empties at seven, and of "Settled today" in the inbox. A week of the performance goes
  from Monday at seven to Monday at seven. So a work is of the same day on every page.
- Automatic, the brain, the hour of the daily summary and what kamar does at most in a day go by the calendar, from
  midnight: they tell of hours, and not of what the user did.
- kamar has the rule in one place, `workdayOf` and `workdayStart` in `internal/api/history.go`. The app calls today and
  yesterday the same days with `ui/src/data/workday.ts`, by the hour and the zone that come with the frame, wherever its
  browser is. What goes by the calendar uses `dateOf` and `startOf`, beside them.
- What an agent wrote while days went from midnight to midnight stays as it is. A work of the night it names goes to the
  day before with its title, its sentence and its topic, and no agent is asked again.

### The days

- The list is `w-76`, over a line of `app-line`, by weeks and then by months: this one, the last one and the name of
  each month. A day has its number, in 16 px and 600, and beside it how it is called, today, yesterday or its weekday,
  what it was about in one line, and under that the logos of its projects and, at the end, what it adds up to: the pull
  requests that went in, the reviews, the reports, the version and, in red, what did not work out. Each is an icon with
  its number, with its words under the pointer. A number that is 0 is not there.
- What a day was about is what its text says, or else the title of the work with the most changes. Four projects or more
  are two logos and "+2". With a project chosen there are none.
- A day with nothing is not in the list, but for today. It comes with the last two weeks, and more days, six weeks at a
  time, on going down.
- Before the days go "While you were away", when something ended or started to wait then, "To release", with how many
  wait and, where nothing waits, how much is left to do once deployed, and "All pull requests", with how many there are.
  With only something left to do the second is "Left to do". Today says in `app-blue` how many wait for the user, the same
  as the inbox.
- `calendar-days`, in the header, puts the month over the list. Each of its days is darker the more ended in it, from
  `app-heat-0`, nothing, to `app-heat-4`, beside the one with the most, and has a red dot when something did not work
  out. How many finished, and apart how many did not work out, are under the pointer. The arrows go to the months
  before, down to the first that has something. A day pressed opens.
- With something open beside the page, up to 760 px, the list leaves its room to the day.

### A day

- It opens on what is new to the user, and otherwise on the last day with something. The address of a day is its own,
  and the arrows at its top go to the days with something before and after it.
- From top to bottom: its date, in 20 px; what it was about, in some sentences; its figures, between two lines of
  `app-line`; what its reports say, in cards; up to five captures of what was made; and all that ended, in groups.
- What it was about is written by an agent at half past seven, once the day is over, in the language of the agents, with
  its topics and a title and a sentence for each work. It is told as it is written, and if it cannot be, why. A day with
  none says in a sentence how many pull requests went in and what did not work out, and "Write the summary" has it
  written, since it uses the plan. Today has none until it is over, and none is written by itself while kamar is paused.
  The full title of a work is under the pointer.
- The figures are of what there is: the pull requests, with how many went in alone, what did not work out, the reviews,
  the reports, the versions, the time of the agents, the lines and what it cost. If the cost of some is not known it
  says of how many, and never 0. That of each work is under the pointer, on what it took. A cost is in US$ and says that
  it is an estimate: with the plan it is not paid.
- A report is a card with what it answers. The page it published goes with it, behind "Open its page", and the two count
  once. A capture opens its work, and one whose file is gone is not there.
- The works go by topic, and those in none, or in a day nobody wrote of, by project, the one with the most first. After
  them go the reviews of other people's pull requests, the versions and what was automatic: the updates of a robot, the
  guards and the brain. A heading folds its rows, and `J` and `K` pass over what is folded. It says how many there are and,
  when they ended in more than one way, how many in each, what did not work out in `app-red`.
- A pull request reviewed and merged the same day has a row in each group. `J` and `K` stop at it once, and only the row
  that was pressed is marked as open.
- In each group what did not work out goes first and then they go as the day went, the earliest first.
- A row is one line: the icon of how it ended, its issue or its pull request, its title, what it did where there is room
  for some words, its rounds and what it took, its lines and the hour. A pull request with no task says who opened it,
  unless it is the user's, and a review what it asks for. Where works of several projects go together, each has its logo
  before the hour. One that went in alone has `bot` after its title.
- What did not work out has a second line, which says why, always, in the words of kamar when it has some, and whether
  it was done again and when that went in. That is the pull request of the same work, asked for again, merged after it:
  neither the next time of a scheduled task or a guard, nor one with no pull request.
- Up to 860 px wide a row leaves out its rounds; up to 640 px, as beside something open on a laptop, all but the hour.
- What only happened goes in quiet rows, with the mark of its project before the hour; the brain is of all of them, and
  has none. What the same guard did several times is one, with its hours, which unfolds. The updates of a robot go in
  one row in each project, which unfolds too.
- What counts as a work of a day goes by the same rule everywhere: neither the robots' nor what was cancelled counts.

### While the user was away

- It is what ended from when they left the history until they came back to it, "today, from 9:20 to 14:15", in any day.
  Who comes back within three hours had not left, and still has it as it was. Away for more than a week, it is what
  ended in a week. The first time, or on another device, there is none. Who opens one thing from a notification has not
  been at the history until they leave it, nor who only looks at the list of all the pull requests.
- First goes what waits for the user, as in the inbox and with the same number, in cards: up to eight, and four on a
  phone. "Go through the 12" opens the inbox. What is neither a work nor a pull request, as a repository to set up,
  opens there too.
- Then what ended goes by how it did, what did not work out first, and not by project: they have not seen it. The hour
  of what is not of the last of those days has its day.
- What it was about is said by kamar's rules and not by an agent: it has to be there at once.

### All the pull requests

- Every one kamar keeps, of anybody: the open ones first and then, by days, those that merged or closed, with how many
  there are in each. What a pull request asks of the user is in the inbox, and here it is only read, though the menu of
  a row merges it.
- Over them, all, open, merged and closed, each with its number of those that pass the rest of the filter, and at their
  right the project, or its repository, and whose they are. Where the page is narrow these go beside the title. Nobody
  who has none is among them. The words of the header look here for pull requests.
- The open ones go by when they were opened, the latest first, and those of robots last, in one line when they are
  several. A day has the merged and the closed as they came, the latest first.
- A row is that of the history, with its hour, or how long kamar has been at it, or, of an open one, its day. Where a
  project has several repositories it says which.
- An open one has a second line, always, with where it is: what kamar does with it, what it lacks to go in on its own,
  what the user asked of it, or what it does. What went wrong goes before, in `app-red`. A phone leaves out what it does,
  and says the rest. One that merged has that line only when it is undone.
- The filter lives in the address, and so does what is open. More days come on going down.
- An address of the page there was for them opens here, with its filter and what was open.

### Looking for something

- The words are in the header, and the button of the filter beside them opens all that there is by days, with its kinds:
  in production, to release, did not work out, reports and cancelled, each with its number and only with something in
  it, or while it is on. The repository goes at their right. On a phone the button of the header opens the words and the
  repository too.
- It looks in all the days. The heading of each opens it whole. A filter keeps in the address the day that was open, and
  taking it off goes back to it. Choosing a day leaves the filter.
- "To release" goes by repository in the place of the days: after which version and when that was out, how many wait and
  since when, its pull requests and what is left to do, marked as done with a press and undone for 5 s. What only
  production can show stays there after the release until it is marked, by its repository, which goes after those with
  something that waits and may have no versions. With only that in it, the filter is called "Left to do" too, with how
  much. The work says it as well, under "Once it is deployed", and marks it from when it merged.

### What opens

- Every row opens at the right of the page: a work or a pull request as on the board, a release with its notes and its
  pull requests, a page with its versions and comments, or what happened. `J` and `K` pass by all of them in the order
  they are seen, bringing the days before as the last one of a filter comes near. What has all the width gives it to the
  next one. A pull request opened from a release goes back to it on closing.
- The notes of a release are written only on a press, "Write the notes", since they use the plan. Each thing they say to
  watch has the number of its pull request, and none is of one kamar's reviewer approved.
- What ends while it is open comes in by itself. Once the user has gone down, the row being read stays where it is.
- Deleting a work asks first, in a window: it cannot be undone.

### On a phone

- The days are a page, and each day another, with the way back, how it is called and the arrows in its header. Going
  back leaves the list where it was.
- A row has its title, in the lines it needs, and under it how it ended, unless it is out or the filter says it, its issue
  or its pull request, its rounds, what it took, who opened it and its lines, with a dot between each and the next. What
  it did is in what opens.
- The captures go in one line that moves sideways.
- A page with its title at the top has the chosen project beside it, which opens the list of projects.

## What is automatic

- It is drawn from one answer: the next seven days, "At its time", the scheduled tasks, and "When something happens", the
  guards. The days and the hours are those of kamar's zone. At midnight today is the new day.
- The week has what comes due each day, with its hour. What already went today says how. What goes round in less than a day
  is there once a day, "every 6 h". What is off is not there, nor what was done by hand. With nothing on, there is no week.
- A row has its switch, pressed without opening it, its name, its projects or "all", "Asks you" or "Only tells" when it does
  not start on its own, and when it goes or what sets it off.
- Its last twelve times are bars, the latest at the right, and say how many of each under the pointer: `app-chart-green` went
  well, `app-mut` at 40 % had nothing to do, `app-on` was a one-off failure, `app-blue` is under way and `app-chart-red` did
  not work out.
- How a time went is said by what happened, the first sentence of its report or its pull request, and never by its task's id.
  Why one did not work out is said only in kamar's own words: the error of a program, as it came, is in its work.
- A guard kamar stopped says so in its row, in the place of what sets it off, and the icon of the page has a red dot,
  whichever the project; on a phone, "More" and its row have it. One that could not look this time says it with no dot.
  Open, it says what to do and where, by the name that place has in these settings, and pressing the place goes there.
- One opens at the right of the page, where a work does: its name, its switch and its next time, then what it says, and its
  last thirty times. Each opens its work in the same place, and closing that goes back. A long text comes cut, with "See it
  whole".
- All it says is changed there, with no button to save: a button or a day as it is pressed, and a text, an hour or a number
  as its field is left. Each change is sent alone, so two at once are kept both, and those of one field go in their order.
  The next time is seen as soon as when it goes changes.
- A guard is changed the same way, but for its kind. "All of them" is chosen apart: neither the last repository nor the last
  day of a week can be taken out, and pressing it says so. A stopped guard is tried again when its error tracker or its
  repositories change, and not when its name does.
- What kamar does not accept is as it was, and a notice says why in the user's words. So is a number that is not a whole one
  from 1, which is not sent, and in a new one also a number past the most there can be. A text it did not take, or anything
  written while kamar did not answer, stays in its field marked "Not saved yet". What cannot be empty has again what it had.
- "New" opens in the same place, at `work=new`. It asks first when it has to act, at its time or when something happens, and
  then has the same fields under it with what is usual already there, at `work=schedule:new` and `work=watch:new`: Mondays
  at 9:00, on its own, a pull request and the computer of the settings, or what kamar gives each kind of guard. Its hint for
  the name is the one it gets when nobody says: the first sentence of what it does, or its kind.
- It is not there until "Create it" is pressed, and then it is what is open. What was written of each sort stays on the
  device until then, also with the panel or the app closed, and "New" says which was left half written.
- "Do it now" says what came of it. While its task has not ended, how that is takes the place of the button and leads to it.
- Deleting one is undone for some seconds, so it does not ask first.
- With little room, as with one open, the names leave the week and how the last time went is left to the panel, and up to 480 px
  wide so are the bars, and the week goes sideways, each day as wide as its hour needs. A phone has the switch, the name,
  its projects, "Asks you" or "Only tells" and when, and its week goes sideways too. In the panel, each name goes over its
  field. In its header, the chosen project is only its mark.

## The brain

- It is what kamar knows, at `/brain`, and is gone through as a vault, in three parts: at the left, 288 px wide, the notes in
  folders with the search over them; in the middle the note that is open; and at the right the graph. It is drawn from one
  answer, and a note from another. Nothing in it waits for the user: no notice, no number in the bar and nothing to approve.
- Nothing is open on coming in, and the graph has all the room the folders leave. Opening a note puts it between the two:
  the graph steps aside to 36 % of the room, looks at the note, near enough to read those linked to it that are beside it, and lights them all. "See the whole graph", at the right of the title while a note is open, closes
  the note and goes back to the beginning. What is opened from a note, as its work, takes its place, and closing it goes back
  to the note. `F` gives a note the whole page, as anywhere.
- Up to 1279 px wide there is no room for the three: with a note open, the graph is behind a button with `waypoints`, at the
  right of the title, and takes the place of the note while it is on. Opening a note from it shows the note. On a phone the folders take the screen, a
  note opens over it all, and that button, at the top, puts the graph over the folders.
- The folders are "About you", each project and "Other", with how many notes each has. They are folded the first time, and
  each device remembers how they were left. What a folder is about and how many it has of each type are under the pointer.
  Inside, the latest notes go first, a hundred at a time as the user goes down. A note of several projects is in the folder of each.
- With a project in the bar there is only its folder, and in the graph only its notes, with what the project is about under
  the search when something says it.
- A note goes by a short name everywhere in the page: two to six words Claude writes once, and again when the note shares
  less than half of its words with what it said then. The note never has it in its text. Until it has one it goes by the
  first six words of its sentence, with "…". The whole sentence is under the pointer, in the lists and in the graph.
- An open note has that name as its title, and its whole sentence under it, with the look of its text, as its first
  paragraph. With no name yet the title is the whole sentence, and so it is when both say the same: it is never there
  twice. A note that is gone has them the same way while kamar has its name, which it lets go the next time it names the notes.
- The search is first, "What does it know about…?". Its results take the place of the folders, the one that answers best
  first and the archived ones folded at the end, and light up in the graph, also those still to come in the list.
- At the foot are how many notes there are and how many times work had them, with since when that is counted under the pointer.
- The types are the same everywhere, each with its icon and its color:

| Type | Icon | Color | English | Spanish |
| --- | --- | --- | --- | --- |
| `pitfall` | `triangle-alert` | `app-amber` | Watch out | Ojo con esto |
| `decision` | `scale` | `app-done` | Decisions | Decisiones |
| `preference` | `palette` | `app-blue` | How you like it | Cómo te gusta |
| `how` | `book-open` | `app-green` | How it works | Cómo funciona |

- The four go over the graph, at the bottom left, each with its icon, its color and its name, and how many there are under the
  pointer. Pressed, one goes out of the folders, of the lists and of the graph, and is dimmed; pressed again it is back. With
  all of them out, all are back. While the graph is not seen, on a phone or in a window with no room for the three, they go
  under the search, each with its number.
- At the top right of the graph, together and one under another, are nearer, farther and fit, with `plus`, `minus` and `maximize`. Fit sees
  all of the graph in the room it has, also with a note open, and goes on so until another note opens. The graph steps aside from them only as much as
  it takes for them to cover no note, and no name goes under them, nor under the types.

- In the graph each note is a point of the color of its type, larger the more links it has. The notes that link most among
  themselves make a group, and each group has a place of its own with clear room around it: with 1,500 notes it still reads as
  a map of subjects, never as a ball. The links inside a group are drawn whole and those between groups at 30 %. The graph
  takes the shape of all the room the folders leave, also when it is first drawn beside a note, and is laid out anew when the
  window takes another shape or a project is chosen, for its groups are near each other
  with its notes alone. While a note has the whole page it stays as it was. Those with no links, which are almost half, are smaller and at 34 %,
  spread evenly around the groups, near those of their folder and with clear room up to each group, never in a ring.
- The most linked note of each group, of those that show, says its name, under its point or over it, where it hides fewer others. The rest say it
  where it hides none, more of them the nearer it is looked at and the more room there is. No name is over another nor cut
  by the edge, and with a note open or pointed at, or a search, none hides another that is lit. One wider than 18 % of the graph, with 165 px at least, keeps its first words, with "…".
- It is dragged, brought nearer and farther with the wheel, two fingers or its buttons, and stays where the user leaves it. Pointing at a note lights its links and dims the rest, and pressing it opens it.
- The graph shows once it is laid out, coming up as any page does, and goes to a note with the curve and the time of `glide`. With reduced
  motion it goes at once. A note that comes in makes room for itself, and the others stay about where they were.
- The folders say all the graph does, for who does not see it: the canvas has a name that says so, and takes no focus.
- A button beside the search, with `arrow-down-wide-narrow`, puts a list in the place of the folders, each note with why it is there: "The
  most useful", by how many pieces of work each helped; "Not used", those no work has had
  in the weeks of the settings and those many had that helped none; "Failing", those that confused a piece of work or
  that its reviewer had to say again; and "What has changed". "Folders" goes back. A note may be both in "Not used" and "Failing".
- In a list or a search, "All the folders" chooses whose notes it has: those of one folder, or of all. An address with
  `about` has that folder alone, unfolded, and the same button leaves it.
- Each of the first three goes with the project, the folder, the types and the words, and says since when it counts, the same
  day as "used". It only tells: nothing in it archives or asks.
- A row of "Not used" says which of the two happens to it and how many times the user's sessions read it, under its
  name. One of "Failing" has the last time it failed: why, and its work under it, which opens beside the page. A
  note is there once however many times it failed.
- A note newer than those weeks, or only for the user's sessions, is not among those not used, for either reason. That the
  user's sessions read a note does not take it out: its row says how many times they did. What the works said of a note goes
  with it when it is renamed or moved.
- A row has the icon of its type and its name, and in a list or a search also how many pieces of work had it and whose it is.
  In a folder that number is under the pointer. With none, there is no 0. What comes in meanwhile does not move the row being read.
- On any other page a note opens at the right, where a work does, at `work=note:` and its path. It has whose it is, its type, its
  name, its sentence, its text, "Linked with", the files it comes out with, where it comes from, the work that used it, five at first and those that have
  it now before the others, how many times the user's sessions read it, and its changes, each of which unfolds with what it
  did. What else is known of it is folded in "More details", the only place with the name of its file:
  among it, how the sessions that read it came to it, and the notes that are much alike, as they share
  sources or tags.
- "Linked with" has the notes tied to it in both ways, those it links to and those that link to it, each with how it stands to
  this one, "It replaces this one", and whether it is archived. The links in its text are followed right there.
- At the foot of a note, always in sight, two buttons: "This is not so", with `pencil`, and "Forget it", with `trash-2`. An
  archived note has them too.
- "This is not so" opens "What is wrong?" under the text, and the foot becomes "Correct it" and "Cancel". Once pressed, what
  was said is on `app-soft` over the text of always, with how it goes: "Writing it again…"; "It will write it again once there
  is plan. The agents already read what you said."; or "It could not write it again", with "Try again". "Undo" is in all
  three, and brings the note back as it was. The new note comes in by itself. If what the agent wrote is undone in the history,
  it says that.
- The field takes the focus only when the user goes to it. One open by itself, for what was left in it, leaves J and K to the
  panel, and the keyboard of a phone down.
- Meanwhile the title, the sentence and the text are those of before, also in the search, where a note that is gone is named and in the
  questions of a pull request that cite it. What kamar puts in front of them is for the agents, and is only in the Markdown
  of "More details". The comment kamar drafts for the author of that pull request does not give it as the reason.
- A corrected note says under its title and its sentence "You corrected it on December 3", which unfolds what was said, with "Undo".
- "Forget it" takes the note out without asking, with "Forgotten" and "Undo" for five seconds, and the panel closes or goes
  back to what was under it. Nothing says that the agents no longer have it: until those seconds pass, they do.
- "Teach it something", at the right of the title and only "Teach" on a phone, where the graph has its button beside it,
  opens a panel with a field and "What it is about": "About you" or a project, the one of the bar at first. It and the panel of an idea are never open at once. Saved, the note opens in its place,
  as it was written, with its first sentence as its title until it has a name. Until an agent puts it in order it says how that goes, in the words
  of a correction. If kamar already had a note of the same, the panel passes to that one, corrected, which becomes a
  preference if it was of a type no work starts with. About the user, only their preferences take something in: what else
  kamar knows of them goes to no work, and stays so.
- What it is about, once chosen, stays with what is written and not saved. With nothing written it is forgotten on closing.
- Where a taught note comes from is "You taught it", with `user`.
- Something that looks like a password or a key is not saved anywhere, which the panel says in words under the field. It stays
  in its field only while the app is open, and not on this device.
- What is written and not saved stays in its field on this device, also when it closes, and follows a note that takes another
  path, before what was written of the one it goes into. If somebody deleted the note meanwhile, the panel says so, with what
  was written and "Teach it instead", which is about what the note was.
- When kamar does not take what was said and its panel is no longer open, a notice says why, and "Open" goes back to the field.
- A decision kamar took alone says so: "kamar decided it on its own in PR 209".
- A note leads to its work and a work to the notes it left, in the same place, and closing goes back to the other, also when
  the note was opened from that same work, and to the review when the user was going through what waits. A link to
  another note takes its place. When the path of a note is another by now, the address is put right with no step back.
- All of the page is in its address: `q`, the words; `kind`, the types that are on, of `pitfall`, `decision`, `preference` and `how`, with commas; `about`, the folder,
  `me`, a project or `other`; `by`, what the list is looked at by, `useful`, `unused` or `failing`; `view=changes`, what has
  changed, and `view=health`, how it stands; `work`; and `change`, the number of the one unfolded in the note.
  `/settings/performance?tab=notes` opens `by=useful`, `/settings/brain?view=history` and the addresses of the first web open
  `view=changes`, and one with a change opens its note with it unfolded.
- At the foot of the folders, a quiet line, "How it stands and how it is kept in order", leads to that view.

### What has changed

- "What has changed", in the menu beside the search, puts what happened to the notes in the place of the folders, with the
  search, the types and the graph as they are. It goes with the project, the folder and the types. Words in the
  search look for notes, so they leave it.
- It goes by day, the last one first: Today, Yesterday and then the date. More comes on going down. It has no notice, no
  number and no mark of what is new, and when there is nothing it says "Nothing has changed yet".
- A row has the icon of what happened, the name of the note, with its sentence under the pointer, what happened and who did
  it, in two lines if one is not enough, whose the note is and the hour.
  Who is the title of the work, the session with its computer, "the reviewer", "the pass of the night" or "you":

| What happened | Icon | Color | English | Spanish |
| --- | --- | --- | --- | --- |
| A work, a session or the user brought it | `plus` | `app-green` | Learned, Written down, Taught | Aprendida, Apuntada, Enseñada |
| The user said it was not so | `pencil` | `app-blue` | Corrected | Corregida |
| Somebody wrote it again | `layers` | `app-done` | Changed | Cambiada |
| It is out of the brain | `trash-2` | `app-red` | Forgotten, Deleted | Olvidada, Borrada |
| It is back | `undo-2` | `app-green` | Recovered | Recuperada |
| A change was turned back | `undo-2` | `app-mut` | Undone, Back to an older version | Deshecha, Vuelta a una versión de antes |
| It went in the archive or came out | `archive`, `archive-restore` | `app-amber` | Archived, Taken out of the archive | Archivada, Sacada del archivo |
| It has another place or name | `arrow-right-left`, `pencil` | `app-mut` | Moved, Given another name | Movida, Con otro nombre |
| The pass of the night | `moon` | `app-mut` | Put 14 notes in order | Ordenó 14 notas |
| The first upload of a computer | `upload` | `app-mut` | 340 notes uploaded from laptop | Subió 340 notas desde laptop |

- Two notes made one are two rows: the one that changed, and the one archived, which says where what it said is now.
- What only changes the index of a shelf or the map of a repository is not there.
- A night is one row, which opens its detail in the history while that keeps it. After that it unfolds in its place, on
  `app-soft`, with the notes it touched. So does undoing several notes at once. An upload does not open.
- A row opens its note at the right with that change unfolded, and J and K go from one change to the next. Unfolded, a change
  shows line by line what it took out, on `app-red-soft` with "−", and what it put in, on `app-green-soft` with "+", with two
  lines around each and the rest folded in "12 lines the same". The signs are read out as words.
- The last change of a note has "Undo", and those before, "Go back to this one", which gives the note the text and the name
  it had then, and leaves it on its shelf or in the archive. Neither asks first: what they do is one more change, with its own
  "Undo". A change that can no longer be undone has no button. Undone from its note, a change of several notes is undone in
  that one alone, but for a name, which goes back with the links of the others to it.
- A note that only linked to one that was forgotten, came back or has another name does not say that of itself: among its
  changes, it changed what it says or a link.
- Undoing a correction, or going back to before it, takes away what the user said, and stops the writing under way. Back at a
  version, the note has the correction it had then, if any, whatever its name or shelf now, and undoing that brings the last
  one back.
- When the note changes just as a button is pressed, nothing is undone: a notice says so and the new change shows.
  When another note has by now the name to go back to, the notice says that instead.
- The panel counts all the changes that are of one note, "7 of 86", also those the list has not brought yet.
- A note that is gone has its panel too, with since when, what it said, its changes, and "Bring it back", with `undo-2`,
  its one button.

### How it stands

- `/brain?view=health` takes the place of the notes, with "The notes" to go back. It is drawn from one answer, is of all of
  the brain whatever project the bar has, which its heading says when one is chosen, and has no search, card or type.
- First, how many notes agree with what they cite, "38 of 41", when that was looked at and "Check now". Before the first
  check it is "– of 41". When kamar does not check them on its own it says so, with a link to turn that on, and it can still
  be asked for. A check that did not finish says why, in `app-red`, until another one does.
- "Check now" and "Run it now" go on in kamar when the page closes. While they do, their button turns off and says so, also
  for who comes back or looks from another device.
- "Fixed by kamar in the last 7 days" has a row for each note, with the icon of its type, what was wrong in it, whose it is
  and when. It opens in its panel, and J and K go through them.
- The librarian says what it does, when it comes and the next time, or that it is due, and its last seven runs, with what it did
  on each shelf. One that wrote something has "Undo", and says "Undone" after. Off, it says so, and can still be run. With the
  check of the notes off it does not come either: it says that this is why, and its link leads to that setting.
- The skills of the computers say their name, what they do and where they come from. One with a copy in the brain unfolds it
  in its place, on `app-soft`, to be read. The rest do not open.
- A part with nothing says so in a dashed box. The settings of all this are in the window of the settings: the view only
  leads there, at its end.
- `/settings/brain` and the addresses of the first web open the page of the brain, and those of its health, its week and its
  skills open this view. So does the notice that the reviewer of the notes stopped.

## The performance

- It is drawn from one answer, a week at a time: that of today on opening, "so far", with arrows to those before and one
  press to come back. The week is in the address, and the charts have eight, up to today's or up to the chosen one when it
  is older. While another comes, what there is stays. On a phone the press to come back goes beside the title, a long
  week breaks in two beside the arrows and the repository goes under them: the lines over the curve are as high in every week, so
  that it stays under the finger that chose one.
- A piece of work counts in the week it ended, by the same rule as the history. What was cancelled, or closed on purpose,
  only counts in the cost.
- It goes in cards, 12 px apart, in three columns. First, two of them wide, the one figure that says how kamar does: the work
  that goes out without you stepping in, 44 px, over its curve of the eight weeks, in `app-chart` with the color fading under it.
  At its side, what slows it down. Then four smaller figures in a row, and then where a piece of work goes, two wide, beside the
  cost by project. Up to 860 px the cards go one under another, and the four figures two by two.
- The goals are: without you stepping in, 85 %; right the first time, 70 %; PRs that go in alone, 80 %; and from issue to
  production, 24 h or less, with the stretch that takes the longest. What a piece of work costs is the median, and has no goal.
  Each says of how many it comes, the week before, and "On target", in `app-green` with a tick, or its goal.
- At the right of its name, each says what it changed since the week before, `app-green` for the better and `app-red` for the
  worse: in an issue to production and in the cost, less is better. It is what goes from one figure to the other as they are
  seen, rounded, so that "14 h" and "14 h" are the same. On a phone the large one says only "+17", beside its figure, so that its
  name takes the same lines in every week. It says nothing when either week has fewer than five.
- The goal goes across each line in dashes of `app-line2`. A week pressed on a line is chosen, and its point is seen; on a phone
  only the large curve and the bars of the cost are pressed, since a week of a small line is too narrow for a finger. In less than
  350 px every other week has its date, and always the chosen one. The curve is
  flat at each week, so that it never goes over a value that is there.
- With fewer than five it says "3 of 4" and no goal, and its point is hollow. A week with nothing is a gap, never a 0.
- "PRs that go in alone" says "Off" only when no repository in sight has it on and none went in alone.
- "What slows it down that week" has up to four rows, the one with most works first: those that needed another round, those the
  user stepped in on, the PRs that did not go in alone and what did not work out. Each says how many, with a bar of `app-on` as
  long as that is to the first, and why in words, in one line. The number is of works and is that of those it shows; one may be
  in two rows, or count in two reasons, and nothing says they add up. There are no percentages or goals here.
- Pressed, a row shows its works in a card under the two, as wide as both, with the whole of why and "Close". The row stays
  marked with `app-sel`. One is open at a time, and it is in the address. Eight show, and "3 more" brings the rest. Each has its
  icon, its title, what the row says of it, its project and its cost; on a phone, or with a work open beside, what the row says
  goes under the title, and a phone leaves out the cost. "Close" gives the focus back to the row.
- A round only the user asked for is not in "another round" but in "you stepped in". What a PR lacked is said in the words of
  the list of the PRs, by the first thing it lacked as it merged. Those of a repository where merging alone is off go
  together, by its name, and those kamar kept nothing of are last, as "it is not known". The end of that row leads to the
  rule. A reason kamar has no words for is "another reason": the whole error is in the work. One that several works share is
  said without what is of each, as "the checks still fail", and each work says its own: "the checks still fail after 3 rounds".
- With no row it says "Nothing has slowed kamar down this week", and in a week with no work, "Nothing that week": the card is
  always there, so that the curve is as wide in every week and its points stay under the mouse. As the week, the project or the
  repository changes, the row stays unfolded if there still is one, and else it goes from the address.
- "Where a piece of work goes" has the minutes that preparing, building, checking, trying and reviewing took on average in the
  works of the week, in bars that stand, as high as each is to the longest. They are the minutes each was at it, in all the
  rounds, without what it waited for room or for the plan. One that did not keep them does not count, and it says how many do;
  with none, it says so in words, and never 0. With 600 px or less the bars lie, each beside its name.
- "Cost by project" has what the works of the week cost, in bars, the most first and those kamar no longer has last. One pressed
  is chosen, as in the table. With a project chosen it goes by repository, and is not there when it has only one.
- "The agents", after those cards, has a row for each: prepare, build, try, review, learn, notes and the summaries of
  the PRs, always in that order. Each has its icon, what it did that week in few words and its cost, "–" when there is none.
  One that did nothing is there and says so, and so does one that only worked on what was cancelled, which costs but does
  not count. They are there too when there is nothing to measure yet, under the box that says so.
- Pressed, "See" unfolds it in its place, on `app-soft`, one at a time and in the address, `agent`. Inside are its three
  figures, what it may touch in a sentence, the model and the effort it runs with now, which lead to their setting, and the
  last five things it did, each with what it did there. They open at the right.
- The numbers are of the works that ended in the week, as in the rest of the page, and the costs of all of them add up to the
  total. What the summaries cost has no date: their row is only in the week of today, with the open PRs and no cost.
- `/settings/agents?agent=<agent>` opens the page with that one unfolded and in sight, and `?view=week` opens the page.
- An open work is marked, and goes on with J and K, in the list it was opened from, which the address says too.
- "By project" chooses a project in the bar when one is pressed. With one chosen it goes by repository, and is not there when
  it has only one. A repository pressed stays in the address, marked beside the week with a cross that takes it off, and goes
  as another project, or none, is chosen. Those kamar no longer has are together, last.
- The estimated cost has the eight weeks in bars, the total and the median of the chosen one, where it goes in eight parts at
  most, and the five that cost the most, which open at the right as in the history and have its menu, without deleting.
  Reading how the plan is used is apart, in a line, with no project chosen.
- A phone leaves out of the table "right the first time" and the cost, and puts the figures two by two. So does the table up
  to 480 px wide, beside a panel, where every other week has its date and the parts of the cost have no bar.
- At the foot, a line leads to whether the notes of the brain serve: the most useful ones, in the page of the brain.

## The settings

A window over the page the user is at, which keeps its filter and what is open in it: the address is that of the page
with `settings=<section>`. The X, a press outside, `Esc` and Back close it.

- On a computer the sections are at the left, on `app-side`, 214 px wide, and one is always open. On a phone it takes the
  whole screen: first the list, and each section over it, with an arrow to go back.
- The nine sections go in three groups: You (General, Notifications, Devices), The work (Projects, Agents, What it does
  alone) and Where (Claude accounts, Computers, Connections).
- A setting is a row: its name, one sentence in `app-mut` and its control at the right, under them on a phone when it does
  not fit. A list of lines goes under them, as wide as the row. The sentence is its own in kamar's catalog, of 90
  letters at most: what it changes, as one would say it. A folded one has the first that kamar says of it.
- One that is not as kamar comes says what it comes with, by the name its list gives it. One that does nothing while another is off is dimmed.
- The control is a switch, a list to choose from, the few kinds to press or a field. A model is chosen among the usual
  ones, and "Other…" gives the field to write it; left with nothing written, it is the list again.
- A press is saved at once, and what is written once its field is left, also by closing the window. The first `Esc` in a
  field leaves it as it was, and the next one closes the window.
- What kamar does not take goes back to how it was, and a notice says why in the language of the app.
- What hardly anyone touches is folded at the end of its section, by groups. The fold says how many there are and how many
  are not as kamar comes.
- "Find a setting" has the results in the place of the section, by section: each its name and its sentence. Pressing one
  opens its section, unfolds it and marks its row with `app-sel` for a moment. The search of the app finds them too. A
  section or a setting that is asked for, in either, takes the place of the results and empties the field.
- What is no setting, such as a device, a key or an error tracker, is a row as well: its name with a mark of how it is, a
  sentence and its buttons at the right. What is written in it opens under it. Removing is undone from its notice, and so
  is what a setting keeps and never shows whole, as the webhook and its secret. What is written anew meanwhile takes its
  place once kamar takes it; refused, the old one is on its way out again, with its notice.
- **Notifications.** On top, whether this device gets them, with what can be done: turn them on, try one or turn them off.
  When it cannot, it says why and what to do, with no button. Then "At once", a switch for each of the six types; "Once a
  day", the morning summary, whose hour shows while it is on; and that the other devices keep quiet while the user looks at
  kamar, which is only read. The rest is folded.
- **Devices.** This one first. How to add another is always there, with the address to copy. The computers that work for kamar
  are in Computers.
- **Claude accounts.** Each account once, by its email, with the ring of its week and the two bars of the foot, the same
  pieces and colors, and on which computers it is. With no email, each folder is a row. Under them, which one the tasks of
  each computer use, chosen in a list that also has "The one with the most room"; a change counts from their next step, and
  it says so. The account of the sessions the user opens from the Claude app is folded.
- Signing in to another account asks on which computer, as buttons; one that is off, or whose kamar is old, is dimmed and says
  why. How it goes is on `app-soft` in the same row: Claude's page to open, the code, and why it failed, to try again. Closing
  the window does not cut it. The code is not kept on the device. It is said to be done only once kamar says that it ended
  well.
- **Computers.** kamar's server first, whose tasks at once are only read, and one row for each computer: its name, a mark of
  how it is, green only for one that is on, what it is doing and, under it, how many at once and the memory at most, each
  saved alone. It says which of the two were set there and which go by its own file. Once what was set is forgotten, the two are
  empty and it says that it goes back to its own file, until the computer answers. One that is off says that what is not set
  there is the last it said, and that what is set there counts once it is on, and one only for the user's sessions, that it
  takes no tasks. A problem with its memory goes on `app-amber-soft`, with the command that fixes it.
- Pausing opens under the row, on `app-soft`: a while, until a time or until it is started, and whether what it is doing ends or
  stops. Paused, the row says until when, and the button starts it again. A paused one is not one that is off, which is said
  beside what happens with what is automatic. In place of a zero in how many at once, a computer is paused.
- Then where what is new goes, the order of the computers, with two arrows in each, and the repositories each takes. "No
  repository", "Every repository" and nobody having said it are three sentences; for the server, the last is that it takes only
  what is sent to it. With only the server there is no order.
- To remove a computer says first what it is doing and how many wait for it, and its notice undoes it. In the desktop app, what it
  says of its own computer is in the row of that computer, also stopped, to have it work again there with the tasks at once of
  its own file, or another number written there; set in the settings, that number is not asked. It has a row of its own only
  while it is not in the list.
- **Connections.** One row each for GitHub, Linear and the error trackers, with how it is: green when it works, red when
  something is wrong, neutral when it is not connected or kamar does not know yet. With keys only for some owners, GitHub's
  is as one that works; how each is, it says inside. Pressing one opens it inside, at `settings=connections/<name>`, with an
  arrow to go back.
- An error tracker never says that it works: kamar only knows when a guard fails to read it, and then its row has that alert on
  `app-red-soft`, with what to do. It is saved whole, with a button, as half of one is of no use, and it says before saving
  which guards a new name leaves without it.
- A key is never shown, nor the address of the webhook, of which only the server is said. To change one it is written again,
  and what is written is not kept on the device. Another key of GitHub starts by whose it is, and never takes the place of
  one there is: that one is changed in its row.
- Projects has one in each row: its mark, its name, its repositories in mono, how many checks they pass and, at the right,
  whether what is theirs goes in alone, "goes in alone in 1 of 2" when not all do; without checks nothing does. What is
  wrong with a repository, or a proposal that waits, goes under it in `app-amber`. One an agent is still reading for, or
  could not make, waits for nobody: only the repository says it, on top, the first in `app-mut`.
- A project opens in the place of the list, with its mark and its name on top and an arrow to go back. With several
  repositories, the first thing is which one, as few names to press. Then, in this order: the proposal of an agent when
  there is one, Go in alone, Checks, Keys, Work, once for all of them the name of the project and who signs its commits,
  the fold and, last, taking the repository out. The address adds `settings-project=<name>` and
  `settings-repo=<owner/name>`, or its source when two have that name.
- The fold of a repository is that of the other sections, with four groups: The repository, The working copy, MCP servers
  and Production. The project counts among its settings and never among the changed ones, as no project is the one it
  comes with. What does nothing without the command that readies the copy is dimmed, and says so. With each merge shipping
  there is no next release: telling about it goes, and the sections and the files it shows are dimmed.
- A list of lines, such as the files that make the copy again, sends what was added and what was taken out. Emptied, those
  files are the ones kamar comes with again, and a notice says it.
- A proposal goes on `app-soft` with each part beside what there is, or under it on a phone: the command that readies the
  copy, how to try it and the checks. A check that would be lost says so in `app-amber` where it is, and all of them are
  named over the buttons. "Change it first" makes fields of what is proposed. It stays as it was left when kamar does not
  take it. With none, one is asked for in the fold, whose row stays and says how it goes: that it is being prepared, that
  it is on top, with a button that goes to it, or that it could not be made.
- Of an MCP server only the names of its headers or variables are shown. One is changed by writing it whole again, and
  those that are not written stay. A key it names that the repository does not have is said in `app-amber`. How it is
  reached, by its address or with a command, is chosen when it is added.
- "Add" shows, under the list, a field for an address and the repositories kamar finds, to press one or several. It asks
  GitHub, so only once it is pressed. Adding one opens it, and adding several leaves the list. With no project yet that is
  the whole section, and a button looks for them. What kamar does not take stays written, with why under it on
  `app-red-soft`.
- To take a repository out says before what goes with it: which keys are forgotten, which stay, and its project when it is
  the only one. It asks nothing, as the notice undoes it. A project left without repositories, by this or by moving the
  last one, takes who signs in it along: the next one of that name starts with nobody. Both rows name them before.
- A check, a key and an MCP server have two buttons in sight, to change them and to take them out, 44 px each on a phone.
  To change them unfolds their fields under their row. A new one, the value of a key and the headers or variables of a
  server have a button to save, as an error tracker has; half written, they go with the window.
- The value of a key is never shown. It stays in its field when kamar does not take it, and is not written on the device.
  Taking a key out of a project asks first, as its value cannot be seen again.
- Under the addresses of a key it says who gets its value without them, the agents, and with them, nobody. To leave without
  addresses a key that had them asks first, as its field may be empty only to write another.
- "Find a setting" has the settings of each project, by their name and that of the project, and says of which it is. The
  search of the app has them only when the project is named.
- A mistake in `kamar.yaml` is said at the top of the window, over all of it, on `app-red-soft`.

## The plan

- A ring is an account's week. From 60 % on, it and its bar turn from `app-meter` to `app-on`.
- At the foot, two accounts share a line when their names fit in it, and else each has its own: a name is not cut.
- The line across a bar is the time gone of that window. The bar past the line goes faster than the clock.
- A computer has a square for each slot, full while a task takes it, and says it in words: "1 of 3".

## kamar's alerts

- What kamar stopped trying, a key it cut and the queue when it is paused are one line at the foot of the bar, over the plan,
  with how many they are. On a phone it is under More, whose tab has a dot. With nothing to tell, there is no line.
- It opens as the plan does. Each says what happened, what to do and where, with a link there, and has one button: "Try it
  again", "I have seen it" for a key, or "Resume" for the queue.
- It never goes over the top of the window, whatever the foot holds under it: it scrolls inside. Of a long failure an alert
  says the start, and "See all of it" opens the rest as it came.
- They are not work: they are neither in the inbox nor in its number. Those of the guards and the error trackers are in
  Automatic and in Connections.
- A new sort of alert needs its words in `alertSays` and its place in `goesTo`: a test reads the sorts from the Go code.

## Loading

- A page asks kamar for one thing and is drawn whole: no skeleton, and no part that comes later.
- It opens with what the device kept of the last answer and changes by itself once kamar answers.
- The first one waits for the typeface, 0.4 s at most, so that nothing moves as its letters arrive.
- With nothing kept, kamar's mark turns in the place of the whole page, after 150 ms so that it does not flash.
- When kamar does not answer, or answers with an error, what is shown stays, and a line on top says that it may be old.
- With nothing to show, it says that it did not load in the words of the app, and the error under it as it came.
- When the frame has nothing to show and kamar answers with an error, a message says why, with a way to try again.

## Words

- Short, and as the user would say it: "Te espera", not "Pending"; "No ha salido", not "Failed".
- Of the thing and not of the machine: what happened, and then what can be done about it.
- A button says what it does, "Save the idea", and what follows says it is done, "Noted in Ideas".
- One thing has one word. What an agent does is work, «un trabajo», a piece of work where it is counted, and a task,
  «tarea», is only a scheduled one, «tarea programada». Doing again what did not work is "Try again", «Volver a intentarlo». What kamar passes over a
  change are its checks, «comprobaciones», never gates. Turning on and off are «Encender» and «Apagar».
  kamar is written in lower case, also at the start of a sentence, but for its app of Windows and the name the app is installed with, which are Kamar.
- A setting names its choices as its list does, «de bajo a máximo» and «nunca», and not as `kamar.yaml` writes them. A group
  of settings has another title than those in it.
- Numbers carry their noun when they stand alone: "3 things wait for you".
- Sentence case, no full stop in labels and buttons, no exclamation marks, no emoji.
- Every text is in English and Spanish, in `ui/src/strings/`. What the app of Windows says by itself, in the tray and before
  it reaches kamar, is in `app/words`, with the same words, in the language of Windows.
- A title or a question goes without the marks of Markdown, with `plain` of `ui/src/work/fold.ts`, wherever it is only read.
  What is edited is the text as it was written, and so is what two titles are compared by.
- How much a finding matters is said in words, the same in the rounds and in the session; one the app does not know, as it
  comes.
- What kamar asks on its own is asked in the language it writes in, and is saved so: the app does not translate it.
- What kamar told an agent on its own is a note of kamar's in the session, never a message of the user's. When it is not
  known who said it, it is the user's.

## The notices

- One tells only what needs the user, once: what ends well is on the board, and says nothing.
- It is understood without opening kamar. The title says what happened and in which project, "No ha salido · web"; the
  body, what it is about, why, and what is recommended, "Recomendada: Dejarlo así", each on its own line.
- Why a task stopped is said in kamar's own words. The error of a program is not sent: "Falló con un error: está en su
  página".
- It names the thing and never where it is listed: neither the Inbox nor the board.
- Pressing it opens that same thing: the task, the pull request, the proposal or the guard.
- A pull request tells when it waits for the user and kamar has nothing left to do on it, or after an hour, and then it says
  what it lacks.

## Keys

`/` searches, `C` notes an idea and `Esc` closes what is open. `Ctrl K` also searches and `Ctrl ,` opens the settings.
In the search, what comes later, as the issues of GitHub and Linear do, goes last: the chosen row does not move.

With a work open, `J` and `K` pass to the next and the previous of the inbox, of its group of the board, or of the list of the
history, what is automatic, the brain or what cost the most, `F` gives it the whole page and back, and `1` to `4` pick an
option of what its Summary asks. In a field, the first `Esc` leaves it.

What is open over something else takes `Esc` for itself: a question or a list over the settings closes, and they stay.
