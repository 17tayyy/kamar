# The last look at the new app, screen by screen

What was wrong in each page, panel and window, and what was done about it. The rules are those of [`DESIGN.md`](DESIGN.md).
What asks for a decision is at the end, with the option recommended.

The pictures come from `verify-kamar shots` (`.claude/skills/verify-kamar/features/new-review.md`), and are named here as it
names them; the one of before has `before-` in front. They are evidence of a change and are not kept in the repository.

**How far this goes.** The code of each screen was read against `DESIGN.md`, and 251 pictures of before and of after, each
with its parts, were taken from the same demo data. Those of a screen that did not work, that runs or that lacks a key, the
empty ones and the long ones have answers made for the picture.

They were looked at one by one, at their real size: all the settings, in light, in dark and on a phone in the two
languages; what did not work; every page in light, on a phone, at 1024 and beside a panel, and most in dark; every
panel in light with its tabs and on the whole page; every window; every panel in dark and in English on a phone; and
the empty and the long pages on a phone and, in light or in dark, on a computer. The rest were looked at only in part
one by one, and otherwise in sheets, several at a time, with what the script measures in each: what is further down in
the panels in dark and in English, and the other theme of the empty and the long pages. Safari, a real phone and the
real GitHub, Linear and Claude are not in it.

Using the app afterwards showed two more, which no picture had: what a setting came with, once it is changed, and a
conversation that GitHub does not give. The script takes them since, 21 pictures more, and the first ones were looked at
in Spanish and in light.

## In more than one place

| What was wrong | Where | What was done | Picture |
| --- | --- | --- | --- |
| With a panel open, what a row says took all the room and its title was left with none | The list of the board, also one that goes in on its own; the pull requests, the history, what is automatic, the brain | The title keeps its part of the row and the facts leave first, by the width of the list. In the board's list it is at least 40 % | `board-list-beside-light`, `board-list-beside-mid`, and the same of `prs`, `history`, `auto` and `brain` |
| With a panel open in a small window, a page kept the margin of the whole one, 32 px at each side, and its titles were left with four letters | The history, what is automatic, the brain and the performance | The margin of a phone up to 544 px. A test holds it | `history-beside-mid`, `auto-beside-mid`, `brain-beside-mid`, `performance-beside-mid` |
| Corners of 4, 4.5, 5, 8 and 10 px written by hand beside those of the tokens | Chips, keys, bars of a day, fields, the columns of the board, the boxes of what is marked as done | All by their token: 4.5, 6, 7 and 11 px. A test holds it | `board-columns-light`, `window-idea-light` |
| The title of what is open was 22 px on the whole page in a work and an issue, and 18 px in the rest | A note, a scheduled task, a guard, a release | One look for all of them, 18 px and 22 px on the whole page | `panel-note-wide-light`, `panel-schedule-wide-light`, `panel-guard-wide-light` |
| "Try again" was «Volver a probar», «Probar otra vez», «Intentarlo otra vez», «Reintentar» and «Volver a intentarlo» | A guard, a note that could not be fixed, the accounts, the older pull requests and a page that did not come | «Volver a intentarlo», which the connections already said, held by a test | `state-guard-stopped-light`, `state-account-failed-light`, `state-older-failed-light`, `state-page-failed-light`. That of a note has none |
| Counts dimmed over a color that has just the contrast it needs: 3.1 and 3.5 in light, where text needs 4.5 | The tabs of the board on a phone, the filters of the history and of the brain | No longer dimmed in the filters, and less in the tabs: 4.8 or more in light | `board-columns-phone`, `history-light`, `brain-light` |
| The menu of a work, the lists of the fields, the notices and the buttons of an error had the look of the app of before: other grays, corners of 8 px and text of 14 px, seen through in part | Every page and panel, and the settings | The card, the rows and the buttons of the new app. A test holds that it takes no color of the one before | `window-menu-light`, `window-menu-phone`, `window-menu-dark` |
| The text of an agent was 14 px, between lines of 13 px on a computer and of 15 px on a phone | A work, a pull request and an issue | It has the size of what is around it | `panel-ready-light`, `panel-issue-light`, `panel-asks-phone` |
| What is 0 was said | "0 running" in the header of the board, "0" in a note that no work has had, "0 notes" in an empty brain | It is left out | `board-columns-empty-light`, `brain-light`, `brain-empty-light` |
| "gates" and "setups" in the texts of the settings | The most rounds of a task, the memory of the server and what Linux stops first | «Comprobaciones» and «preparaciones», and "checks" and "preparations" | `settings-agents-light`, `settings-computers-light-2` |
| What did not come was said only as the server said it: `github: reading …: 404 {"message":"Not Found",…}` | The conversation and the changes of a pull request, the changes of a note, and the panel of a work or of a note | "This did not load", «Esto no se ha cargado», and under it the error, as a page that did not come has it. A test holds it | `state-talk-failed-phone` |
| The empty bars of the risk were not seen on the row that is open | The list of the board and the pull requests | They are darker there | `prs-beside-light` |
| kamar with a capital in the middle of a sentence, or at the start of one | The projects, the notices, the connections, a note that waits for its reviewer, a page that broke, the new version | In lower case everywhere but in the name of its app of Windows. A test holds it over all that the new app shows | `state-proposal-ready-light`, `state-notices-off-light`, `state-page-failed-light` |
| Words of kamar.yaml in Spanish texts: «de low a max», «u off» | The effort of each agent, the morning summary | «De bajo a máximo» and «o nunca», the names their lists have, held by a test | `settings-agents-light-3`, `settings-notices-light-3` |

## Pages

| Screen | What was found | What was done | Picture |
| --- | --- | --- | --- |
| Board, columns | The corners and the counts of above. With five digits, the lines of a running card went out of it and its computer was lost. At 1440×900 the column of what is finished is cut and there is a bar to go sideways | As above. The foot of the card goes on in another line. The cut is question 8 | `board-columns-light`, `board-columns-phone`, `board-columns-long-light` |
| Board, list | The titles of above. The open row had the color of the pointer and not that of the one chosen. The words of one that goes in on its own took their whole width whatever the room. "Go through them" was 8 px to the left of what is under it, and a row with no reference had a double space | The titles as above, the color of the one chosen, and those words go beside the title, whole where there is room. The two, in line | `board-list-beside-light`, `board-list-beside-mid` |
| Pull requests | The titles of above. The headings of its groups were 12 px, and 13 px in the board's list; its empty box had another border and another height; "Go through them" had another look than on the board. Why one does not go in alone spoke of gates and checks in Spanish, and called the pull request «la». On a phone, a merged one was cut before it said whether it is out | The headings and those words, as on the board, and the empty box of the other pages. «Comprobaciones» and «lo». Out or not goes first on a phone | `prs-light`, `prs-empty-light`, `prs-beside-light`, `prs-phone-2` |
| History | The titles and the counts of above. A box of its own, the same as the shared one. With large numbers, the rounds, the lines, the time and the cost of a row ran over each other, and so did the dates of the bars beside a panel | As above, and the shared box. The columns grow with what they say, and beside a panel one in four days has its date. On a phone, two totals of five digits side by side still touch over their bars: no day has so many | `history-light`, `history-beside-mid`, `history-long-light` |
| Automatic | The titles of above: the bars of the last times took their room. Beside a panel at 1024, the hours and the days of the week went out of their column, «comprobaciones» was broken in two and the headings ran together | The bars leave up to 480 px; they are in the panel. There the week goes sideways, as on a phone, with each day whole; the row has less margin and the headings wrap | `auto-beside-mid` |
| Brain | The titles and the counts of above: "helped 12 works" took their room. What its notes are looked at by opened a menu of the app of before | Up to 480 px it is the number, and the whole of it for who listens and under the pointer. The menu, as above. The hint of the search was cut by the numbers beside it, which leave | `brain-light`, `brain-beside-mid` |
| Performance | Beside a panel its table of the projects had six columns where a phone has four, the dates of the cost ran over each other, and a part of it had its name under its bar. With a cost of five digits, that of each part went out of its box | Up to 480 px it leaves out the same two columns as on a phone, every other date and the bars of the parts. The column of the cost grows with what it says | `performance-beside-mid`, `performance-long-light-2` |

## Settings

| Section | What was found | What was done | Picture |
| --- | --- | --- | --- |
| General | Nothing to fix. "Review of the Inbox" is question 2 | | `settings-general-light` and its parts |
| Notices | The notices of a device were turned on with «Activar» and shown as «Encendidos». «Webhook» and «Notificaciones del sistema» came twice, as the title of a group and as its only setting | «Encender» and «Apagar», held by a test. One group for the two, «Por otras vías» | `state-notices-off-light`, `state-notices-on-light`, `settings-notices-light-4` |
| Devices | Nothing | | |
| Projects | The capital of above, in the proposal and when one is taken out, and the corner of a box when adding one | As above | `state-proposal-ready-light`, `state-proposal-failed-light` |
| Agents | The lists of its fields, "gates" and «de low a max», as above. Three texts name a page of the app of before: question 2. Once a model or an effort is changed, what it came with was said as kamar.yaml has it, «De fábrica: medium» and `claude-opus-5-5`, under a list that says «Medio» and Opus 5.5; and in every section some began with a capital and others not | As above. It is said by the name of its list, and the rest in lower case, held by a test | `settings-agents-light`, `settings-agents-light-3`, `state-changed-agents-light`, `state-changed-notices-light-2` |
| Automatic | Nothing | | |
| Accounts | "Try again", as above. A chip that says no state had other colors than in the rest of the app | As above, and the neutral chip of the rest | `state-account-failed-light` |
| Computers | The neutral chip of a paused one, as in the accounts, and "gates" and "setups", as above | As there | `settings-computers-light-2` |
| Connections | The lists of its fields and, once GitHub is opened from there, the capital, as above. One that fails is right | As above | `state-connection-failed-light`. The capital has none |

## Panels

| Panel | What was found | What was done | Picture |
| --- | --- | --- | --- |
| Idea | The corner of its field was 8 px and not 7 | The one of the fields | `panel-idea-light` |
| Issue | «Hecha cuando» over the list that a work heads with «Hecho cuando». What waits for the user was "in the inbox", which the new app has not | «Hecho cuando», and "Decide it", «Decidirlo» | `panel-issue-light` |
| Running | Its first line was 2 px to the right of the others | In line | `panel-running-light` |
| Asks | The question came twice, with the mark that agents end with: the seed put it in what the agent said, which kamar never does | Out of the seed, and a test holds it | `panel-asks-light` |
| Lacks a key | Nothing | | |
| Pull request to review, and its tabs | "It touches the same files" beside "Touches the same files" on the page of the pull requests, in English | "Touches the same files" | `panel-ready-phone-en` when two overlap |
| The tabs of a work | On a phone, the open one stayed out of sight when its address opened it: Conversation and Session showed no tab as open | It comes to the middle of the row, with those beside it | `panel-ready-talk-phone`, `panel-ready-session-phone` |
| Did not work out | Nothing | | |
| Merged | Nothing | | |
| Someone else's | Nothing | | |
| Note | "Try again" and its title on the whole page, as above. The margin under the title was another. On the whole page its foot was as narrow as its text, with buttons as wide as they could be | As above, and that of the rest. The foot goes across, with its buttons at the end, held by a test | `panel-note-light`, `panel-note-wide-light` |
| Scheduled task | Its title on the whole page, as above | As above | `panel-schedule-wide-light` |
| Guard | "Try again" and its title on the whole page, as above. On a phone, in English, where it is was cut with no sign of it | As above. It ends in dots | `state-guard-stopped-light`, `panel-guard-phone-en`, `panel-guard-wide-light` |

## Windows

| Window | What was found | What was done | Picture |
| --- | --- | --- | --- |
| Search | The corner of its key was 4 px, and 4.5 px in the rest | That of a key | `window-search-light` |
| Note an idea | The corner of its field, as in the panel of an idea | As there | `window-idea-light` |
| New scheduled task | Nothing | | |
| New guard | Nothing | | |
| Use of the plan | Nothing | | |
| Menu of a work | It was the menu of the app of before, as above | As above | `window-menu-light` |

## To decide

Nothing of this was changed.

1. **«Tarea» or «trabajo».** The new app says both of one thing: «Su tarea es la siguiente de la cola» in what is
   automatic, and «trabajo» in the brain, the performance and most of the settings. Recommended: «trabajo», "work",
   wherever the user reads of one, and «tarea» only in «tarea programada», which is another thing.
2. **Settings that name pages of the app of before.** "Review of the Inbox" in the general ones and «Bandeja» in five
   texts, «Confianza › Notas» in two and «Fábrica › Avanzado» in two: the new app has none of the three. The texts are the
   same in the two apps, and in the one before they are right. Recommended: they change, and the group of the inbox goes
   away, together with the app of before.
3. **The muted gray and the amber on the row that is open, in light.** `app-mut` on `app-sel` has a contrast of 4.4 and
   `app-amber` of 4.2, under the 4.5 text needs; over `app-soft`, 4.0 and 3.9. Dark is fine. Recommended: `app-mut` at
   `#64646d` and `app-amber` at `#9f4a08` in light, which pass on all of them. It changes the gray of the whole app.
4. **Headings of 14 and 15 px.** Those of the sections of a panel and of the settings are 14 px on a phone, and those of
   Finished on a phone 15 px. `DESIGN.md` has neither size. Recommended: 15.5 px, `text-app-touch`, for all of them, as
   the rows under them.
5. **What is decided on a page of before.** "Decide it", in what waits for the user, still opens the proposals of kamar
   there. Recommended: leave it until that page has its place in the new app, which is new work.
6. **The windows that are still those of before.** Stopping a task, moving it to another computer, starting it at a time and
   writing one, the session of a work, the files it left and the questions of a pull request inside its panel, are the
   pieces of the app of before, with text of 14 px and its corners. Recommended: draw them again with the pieces of the
   new app, in a change of its own.
7. **What was scheduled before the zone changes.** Changing the zone in the settings leaves the next time of what is already
   scheduled where it was: "Every Monday at 9:00" says that the next is at 10:00, and goes then. After that time it is right.
   Recommended: work out the next time again as the zone changes, which is how it works and not how it looks.
8. **The board at 1440×900 cuts the last column.** Its five columns are 246 px wide at least, the width they have in the
   mockup, and beside the bar there is room for five of 231: «Terminado» is cut at its right and a bar goes under them all.
   Recommended: 230 px at least, so that the five fit at 1440, and go sideways only on a smaller window. The other way is
   to leave the 246 and the bar, as now. It is seen in `board-columns-light`.
