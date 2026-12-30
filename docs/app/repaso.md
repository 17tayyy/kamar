# The last look at the new app, screen by screen

What was wrong in each page, panel and window, and what was done about it. The rules are those of [`DESIGN.md`](DESIGN.md).
What was decided to do later is at the end. It is of before the app was redrawn: the colors, sizes and corners it names, and the
bars of the history, are those of then.

The pictures come from `verify-kamar shots` (`.claude/skills/verify-kamar/features/review.md`), and are named here as it
names them; the one of before has `before-` in front. They are evidence of a change and are not kept in the repository.

**How far this goes.** The code of each screen was read against `DESIGN.md`, and 284 pictures of before and of after, each
with its parts, were taken from the same demo data. Those of a screen that did not work, that runs or that lacks a key,
GitHub opened from the settings, the empty ones and the long ones have answers made for the picture. Safari, a real phone
and the real GitHub, Linear and Claude are not in it.

They were looked at one by one, at their real size. The last ones, which had been looked at only in sheets or in one
language, are what is further down in the panels in dark and in English, the two themes of the empty and the long pages,
and the settings once they are changed. This is what came out of those:

- The box of a history with nothing began 28 px lower than that of the other pages: fixed, `history-empty-light`,
  `history-empty-phone`.
- With numbers of five digits, the facts of a row of the history are no longer in one column with those of the others,
  since each row gives its own the room they need: left so, `history-long-light`. With those of the demo they are in line.
- On a computer, what is said in the session of a work begins 4 px to the left of the rest of the panel, and its text is
  14 px: that piece is of the app of before, and goes with it, `panel-ready-session-dark-2`.
- "Model of Strange" and "Effort of Strange", and the notifier that «los trabajadores» show: names of the inside of kamar
  in the settings hardly anyone touches. They go with the settings that name the app of before,
  `state-changed-agents-phone-6`, `state-changed-notices-phone-4`.

The rest of them have nothing to fix.

Using it, from the browser and with a work of the demo's worker, showed five things more that no picture had, all fixed:

- The card of the queue, once open, mixed its dashes with the edge of the one chosen: `state-queued-open-light`,
  `state-queued-open-dark`.
- With no week over them, as when there are guards and no scheduled task, the lists of what is automatic began 28 px
  lower than the other pages: `state-auto-guards-light`, `state-auto-guards-phone`.
- With nothing in two weeks the history has no bars, and its filters began 22 px lower: `state-history-older-light`,
  `state-history-older-phone`.
- On a phone, "Try again" left half the row to what did not come, and an error as long as those of GitHub went down in a
  thin column. The button goes under it, in the conversation of a pull request and in the changes of a note:
  `state-talk-failed-phone`, now with an error of that length.
- The notices that reach a phone or a webhook wrote kamar with a capital, and put one on the name of a computer:
  «Verify-worker no responde». They, and why a work stopped, still said «cancelada» and «mientras la ejecutaba» of a
  «trabajo». They go out of the app, so they have no picture; tests hold them.

## In more than one place

| What was wrong | Where | What was done | Picture |
| --- | --- | --- | --- |
| With a panel open, what a row says took all the room and its title was left with none | The list of the board, also one that goes in on its own; the pull requests, the history, what is automatic, the brain | The title keeps its part of the row and the facts leave first, by the width of the list. In the board's list it is at least 40 % | `board-list-beside-light`, `board-list-beside-mid`, and the same of `prs`, `history`, `auto` and `brain` |
| With a panel open in a small window, a page kept the margin of the whole one, 32 px at each side, and its titles were left with four letters | The history, what is automatic, the brain and the performance | The margin of a phone up to 544 px. A test holds it | `history-beside-mid`, `auto-beside-mid`, `brain-beside-mid`, `performance-beside-mid` |
| Corners of 4, 4.5, 5, 8 and 10 px written by hand beside those of the tokens | Chips, keys, bars of a day, fields, the columns of the board, the boxes of what is marked as done | All by their token: 4.5, 6, 7 and 11 px. A test holds it | `board-columns-light`, `window-idea-light` |
| The title of what is open was 22 px on the whole page in a work and an issue, and 18 px in the rest | A note, a scheduled task, a guard, a release | One look for all of them, 18 px and 22 px on the whole page | `panel-note-wide-light`, `panel-schedule-wide-light`, `panel-guard-wide-light` |
| "Try again" was «Volver a probar», «Probar otra vez», «Intentarlo otra vez», «Reintentar» and «Volver a intentarlo» | A guard, a note that could not be fixed, the accounts, the older pull requests and a page that did not come | «Volver a intentarlo», which the connections already said, held by a test | `state-guard-stopped-light`, `state-account-failed-light`, `state-older-failed-light`, `state-page-failed-light`, `state-note-failed-light` |
| Counts dimmed over a color that has just the contrast it needs: 3.1 and 3.5 in light, where text needs 4.5 | The tabs of the board on a phone, the filters of the history and of the brain | No longer dimmed in the filters, and less in the tabs: 4.8 or more in light | `board-columns-phone`, `history-light`, `brain-light` |
| The menu of a work, the lists of the fields, the notices and the buttons of an error had the look of the app of before: other grays, corners of 8 px and text of 14 px, seen through in part | Every page and panel, and the settings | The card, the rows and the buttons of the new app. A test holds that it takes no color of the one before | `window-menu-light`, `window-menu-phone`, `window-menu-dark` |
| The text of an agent was 14 px, between lines of 13 px on a computer and of 15 px on a phone | A work, a pull request and an issue | It has the size of what is around it | `panel-ready-light`, `panel-issue-light`, `panel-asks-phone` |
| What is 0 was said | "0 running" in the header of the board, "0" in a note that no work has had, "0 notes" in an empty brain | It is left out | `board-columns-empty-light`, `brain-light`, `brain-empty-light` |
| "gates" and "setups" in the texts of the settings | The most rounds of a task, the memory of the server and what Linux stops first | «Comprobaciones» and «preparaciones», and "checks" and "preparations" | `settings-agents-light`, `settings-computers-light-2` |
| What did not come was said only as the server said it: `github: reading …: 404 {"message":"Not Found",…}` | The conversation and the changes of a pull request, the changes of a note, and the panel of a work or of a note | "This did not load", «Esto no se ha cargado», and under it the error, as a page that did not come has it. A test holds it | `state-talk-failed-phone` |
| The empty bars of the risk were not seen on the row that is open | The list of the board and the pull requests | They are darker there | `prs-beside-light` |
| kamar with a capital in the middle of a sentence, or at the start of one | The projects, the notices, the connections, a note that waits for its reviewer, a page that broke, the new version, and why a work stopped or did not go in | In lower case everywhere but in the name of its app of Windows. A test holds it over all that the new app shows, also the reasons and what is said of only one. The tab of the browser says it so too; the name the app is installed with stays, Kamar | `state-proposal-ready-light`, `state-notices-off-light`, `state-page-failed-light`, `state-github-opened-light` |
| One thing was «tarea» and «trabajo»: «Su tarea es la siguiente de la cola» in what is automatic, and «trabajo» in the brain and the performance | What is automatic, the settings, the notices, the reasons and the options of a work that stopped | «Trabajo», "work", wherever the user reads of one, and «tarea» only in «tarea programada». Two tests hold it, also for the texts whose key is put together as it runs. The texts that the app of before shares say it there too; the rest of that app, the terminal and the tools of a session still say "task" | `settings-agents-light`, `settings-computers-light`, `panel-guard-light` |
| In light, the muted gray and the amber had a contrast of 4.4 and 4.2 on the row that is open, and of 4.0 and 3.9 over a quiet surface, where text needs 4.5 | Every page | `app-mut` is `#64646d` and `app-amber` `#9f4a08`, 4.5 or more on all of them. It changes the gray of the whole app | `board-list-beside-light`, `prs-beside-light`, `panel-asks-light` |
| The headings of the sections were 14 px on a phone, and 15 px those of Finished; the rows under them are 15.5 | The board, the history, the brain, the performance, every panel and the settings | 15.5 px, `text-app-touch`, all of them. A test holds it | `board-columns-phone`, `panel-issue-phone`, `settings-general-phone` |
| What was drawn moved as the typeface arrived, whose letters are not as wide as those shown until then: 0.24 in the history of a phone and 0.25 in its performance, where 0.1 is already much | The first page opened with nothing kept by the browser. 37 of the pictures of before moved | The first page waits for it, 0.4 s at most, held by a test. Only one still moves, for another reason: the conversation of a work on a phone, below | `history-phone`, `performance-phone-dark` |
| Words of kamar.yaml in Spanish texts: «de low a max», «u off» | The effort of each agent, the morning summary | «De bajo a máximo» and «o nunca», the names their lists have, held by a test | `settings-agents-light-3`, `settings-notices-light-3` |

## Pages

| Screen | What was found | What was done | Picture |
| --- | --- | --- | --- |
| Board, columns | The corners and the counts of above. With five digits, the lines of a running card went out of it and its computer was lost. At 1440×900 the column of what is finished was cut and there was a bar to go sideways | As above. The foot of the card goes on in another line. The columns are 230 px at least and not 246, so the five fit at 1440, and go sideways only in a smaller window or beside a panel. A test holds it. The computer of a running card stays beside its lines, and with those of the demo all of its foot fits in one line | `board-columns-light`, `board-columns-phone`, `board-columns-long-light` |
| Board, list | The titles of above. The open row had the color of the pointer and not that of the one chosen. The words of one that goes in on its own took their whole width whatever the room. "Go through them" was 8 px to the left of what is under it, and a row with no reference had a double space | The titles as above, the color of the one chosen, and those words go beside the title, whole where there is room. The two, in line | `board-list-beside-light`, `board-list-beside-mid` |
| Pull requests | The titles of above. The headings of its groups were 12 px, and 13 px in the board's list; its empty box had another border and another height; "Go through them" had another look than on the board. Why one does not go in alone spoke of gates and checks in Spanish, and called the pull request «la». On a phone, a merged one was cut before it said whether it is out. The lines of a merged one with no risk were 27 px to the right of the others | The headings and those words, as on the board, and the empty box of the other pages. «Comprobaciones» and «lo». Out or not goes first on a phone. One with no risk keeps the place of it, here and in the board's list, held by a test | `prs-light`, `prs-empty-light`, `prs-beside-light`, `prs-phone-2` |
| History | The titles and the counts of above. A box of its own, the same as the shared one. With large numbers, the rounds, the lines, the time and the cost of a row ran over each other, and so did the dates of the bars beside a panel | As above, and the shared box. The columns grow with what they say, and beside a panel one in four days has its date. Up to 800 px, of the totals of more than three digits only today's is over its bar, and the others are in what each bar says, held by a test: on a phone two side by side ran over each other | `history-light`, `history-beside-mid`, `history-long-light`, `history-long-phone`, `history-empty-light` |
| Automatic | The titles of above: the bars of the last times took their room. Beside a panel at 1024, the hours and the days of the week went out of their column, «comprobaciones» was broken in two and the headings ran together | The bars leave up to 480 px; they are in the panel. There the week goes sideways, as on a phone, with each day whole; the row has less margin and the headings wrap | `auto-beside-mid` |
| Brain | The titles and the counts of above: "helped 12 works" took their room. What its notes are looked at by opened a menu of the app of before | Up to 480 px it is the number, and the whole of it for who listens and under the pointer. The menu, as above. The hint of the search was cut by the numbers beside it, which leave | `brain-light`, `brain-beside-mid` |
| Performance | Beside a panel its table of the projects had six columns where a phone has four, the dates of the cost ran over each other, and a part of it had its name under its bar. With a cost of five digits, that of each part went out of its box | Up to 480 px it leaves out the same two columns as on a phone, every other date and the bars of the parts. The column of the cost grows with what it says | `performance-beside-mid`, `performance-long-light-2` |

## Settings

| Section | What was found | What was done | Picture |
| --- | --- | --- | --- |
| General | The headings on a phone, as above. "Review of the Inbox" goes with the app of before | As above | `settings-general-light` and its parts |
| Notices | The notices of a device were turned on with «Activar» and shown as «Encendidos». «Webhook» and «Notificaciones del sistema» came twice, as the title of a group and as its only setting | «Encender» and «Apagar», held by a test. One group for the two, «Por otras vías» | `state-notices-off-light`, `state-notices-on-light`, `settings-notices-light-4` |
| Devices | Nothing | | |
| Projects | The capital of above, in the proposal and when one is taken out, and the corner of a box when adding one | As above | `state-proposal-ready-light`, `state-proposal-failed-light` |
| Agents | The lists of its fields, "gates" and «de low a max», as above. Three texts name a page of the app of before, and go with it. Once a model or an effort is changed, what it came with was said as kamar.yaml has it, «De fábrica: medium» and `claude-opus-5-5`, under a list that says «Medio» and Opus 5.5; and in every section some began with a capital and others not | As above. It is said by the name of its list, and the rest in lower case, held by a test | `settings-agents-light`, `settings-agents-light-3`, `state-changed-agents-light`, `state-changed-notices-light-2` |
| Automatic | Nothing | | |
| Accounts | "Try again", as above. A chip that says no state had other colors than in the rest of the app | As above, and the neutral chip of the rest | `state-account-failed-light` |
| Computers | The neutral chip of a paused one, as in the accounts, and "gates" and "setups", as above | As there | `settings-computers-light-2` |
| Connections | The lists of its fields and, once GitHub is opened from there, the capital, as above. One that fails is right | As above | `state-connection-failed-light`, `state-github-opened-light` |

## Panels

| Panel | What was found | What was done | Picture |
| --- | --- | --- | --- |
| Idea | The corner of its field was 8 px and not 7 | The one of the fields | `panel-idea-light` |
| Issue | «Hecha cuando» over the list that a work heads with «Hecho cuando». What waits for the user was "in the inbox", which the new app has not | «Hecho cuando», and "Decide it", «Decidirlo» | `panel-issue-light` |
| Running | Its first line was 2 px to the right of the others | In line | `panel-running-light` |
| Asks | The question came twice, with the mark that agents end with: the seed put it in what the agent said, which kamar never does | Out of the seed, and a test holds it | `panel-asks-light` |
| Lacks a key | Nothing | | |
| Pull request to review, and its tabs | "It touches the same files" beside "Touches the same files" on the page of the pull requests, in English | "Touches the same files" | `panel-ready-phone-en` when two overlap |
| The tabs of a work | On a phone, the open one stayed out of sight when its address opened it: Conversation and Session showed no tab as open | It comes to the middle of the row, with those beside it. In Conversation the field to comment still goes down once, 142 px and 0.05, as what was said arrives from GitHub: left so, since how much there is to say is not known before | `panel-ready-talk-phone`, `panel-ready-session-phone` |
| The facts of a work | What «Dónde» says began 2 px before the others, by the size of its icon | In line | `panel-ready-light-2`, `panel-merged-dark-2` |
| Did not work out | Nothing | | |
| Merged | Nothing | | |
| Someone else's | Nothing | | |
| Note | "Try again" and its title on the whole page, as above. The margin under the title was another. On the whole page its foot was as narrow as its text, with buttons as wide as they could be | As above, and that of the rest. The foot goes across, with its buttons at the end, held by a test | `panel-note-light`, `panel-note-wide-light`, `state-note-failed-light` |
| Scheduled task | Its title on the whole page, as above | As above | `panel-schedule-wide-light` |
| Guard | "Try again" and its title on the whole page, as above. On a phone, in English, where it is was cut with no sign of it | As above. It ends in dots | `state-guard-stopped-light`, `panel-guard-phone-en`, `panel-guard-wide-light` |

## Windows

| Window | What was found | What was done | Picture |
| --- | --- | --- | --- |
| Search | The corner of its key was 4 px, and 4.5 px in the rest. On a phone its window was as high as what it found, so it jumped as it was written in, as much as 0.68 | That of a key. On a phone it has one height, whatever it finds | `window-search-light`, `window-search-phone` |
| Note an idea | The corner of its field, as in the panel of an idea | As there | `window-idea-light` |
| New scheduled task | Nothing | | |
| New guard | Nothing | | |
| Use of the plan | Nothing | | |
| Menu of a work | It was the menu of the app of before, as above | As above | `window-menu-light` |

## Decided, for later

None of this is changed yet, and none of it is a question any more.

With the app of before, when it goes away:

- **The settings that name its pages.** "Review of the Inbox" in the general ones and «Bandeja» in five texts,
  «Confianza › Notas» in two and «Fábrica › Avanzado» in two: the new app has none of the three. The texts are the same in
  the two apps, and in the one before they are right. They change, and the group of the inbox goes away. "Strange" and the
  «trabajadores» of the notifier change with them.
- **What is decided on one of its pages.** "Decide it", in what waits for the user, opens the proposals of kamar there. It
  stays until that page has its place in the new app, which is new work.
- **The window that is still its own.** Writing a new task is its piece, with text of 14 px and its corners, and it is left
  so. The others it had, to stop a work and to move it, its session, its files and the questions of its pull request, have
  the look of the new app. Starting one at a time is no longer in it, only in the pages of before.

In a change of its own:

- **What was scheduled before the zone changes.** Changing the zone in the settings leaves the next time of what is already
  scheduled where it was: "Every Monday at 9:00" says that the next is at 10:00, and goes then. After that time it is right.
  The next time is worked out again as the zone changes, which is how it works and not how it looks.
