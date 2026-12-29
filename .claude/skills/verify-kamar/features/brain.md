# The brain

The page at `/brain`: what kamar knows, gone through as a vault, with its folders, the open note and the graph. It is drawn
from one answer, `GET /api/brain/vault`; a search or a list, from `GET /api/brain` besides; and a note, which opens beside any page of the app, from
`GET /api/brain/note`.

## Sub-features

- `brain-vault`: `GET /api/brain/vault`, whole or with `project=<name>`: every live note in `items`, the latest first, with its `title`,
  its `short` name once it has one, its `kind` and, in `in`, the places in `cards` of its folders; and `links`, the pairs of items tied.
- `brain-names`: the short name Claude gives each note, of six words at most, once, and again when the note changes a lot. The
  note itself does not change: `short` is only in what the server answers.
- `brain-page`, `GET /api/brain`: how many notes there are and how many times tasks were given them, since which day; a card for the user's
  own, one for each project with notes and `others`, each with its types and what it is about; how many of each type; and the
  rows by day, those that came as a computer was connected at the end, with `before`.
- `brain-filters`: `project=<name>`, `card=me|others|<project>`, `kind=pitfall|decision|preference|other`, or several with commas, and `limit`: `notes` and
  `used` are of what meets them; `kinds`, of what meets the others whatever the type; and `cards`, all those of the project
  asked for, whatever else is. `after=<next>` gives the rows that follow.
- `brain-search`: `q=<words>`, the rows by how well they answer and how many they are, the paths of all of them in `matches`, and the archived ones in `archived`, whose
  following rows are asked for with `archived=1&after=<archived.next>`.
- `brain-note`: `ref=<path, name, or a path or a name it had>`: what it says, who it is given to, where it comes from, the tasks that had it
  and what they said, how many times sessions read it, its changes and the notes around. One that is gone says `gone`.

- `brain-look`: the folders, folded the first time, the four types, the search and the menu beside it, and the graph; `kind=how` in its
  address is `other` for the server, and `about` is the folder.
- `brain-graph`: all the room with no note open, at the right of one, behind a button up to 1279 px wide with a note open and
  on a phone; dragged, brought nearer, pointed at and pressed.
- `brain-panel`: a note in the middle of the page, or at the right of any other, with `J`, `K`, `F` and `Esc`; from it to its work or its pull request, and back on closing.
- `brain-lists`: `by=useful|unused|failing`, along with the project, the card, the type and the words: `rows` with `helped`, with
  `unused` (`not_given` or `ignored`) and `read`, or with `fails`, the last time each failed; `weeks`, those of `note_use`.
- `work-notes`: `notes` in `GET /api/work/<id>`: `knew`, with `so_far` while it goes on, and `learned`; in the page, in the summary
  of a work.
- `brain-past`: `view=changes`, along with the project, the card, the type, `limit` and `after`: `past`, the days with their
  `rows`, each with `what` happened, `by` whom and the `seq` of the change, or with `count` when it is of several notes, a night,
  an upload or an undoing; and `changes`, how many are of one note, also those that follow. In the page, «What has changed».
- `brain-change`: `GET /api/brain/change/<seq>`: the `lines` a change took out and put in, and what it `can` be turned back with, `undo`
  or `back`; `POST /api/brain/change/<seq>/undo|back`. In a note, each of its changes unfolded.
- `brain-health`: `view=health`, from `GET /api/brain/health` alone: how many notes agree with what they cite and «Check now»
  (`POST /api/brain/health/check`, which goes on by itself), what kamar fixed in 7 days, the librarian with «Run it now» and «Undo», and
  the skills of the computers. It is of all of the brain.
- `brain-moved`: `/settings/brain?view=notes`, with `note=` or `find=`, and `/memory` open here, and so do
  `/settings/brain?view=history`, with `change=` or not, and `/memory/changes/<seq>`, at what has changed, and
  `/settings/brain?view=health` and `/memory/week`, at how it stands.

## How to get to it (user POV)

- «Brain» in the bar, or its tab on a phone.
- A note in the search, or the line at the foot of the performance.
- «What it has learned» and «What it already knew», in the summary of a work.
- The button beside the search, for the lists and «What has changed».
- The button at the top, on a phone, for the graph.

## Driving it with verify-kamar

Preconditions: `$V launch`, or `$V launch --no-web` for what the server answers alone, and `$V doctor` with no `FAIL`. For the
page, as in [the board](./board.md), `ON=("goto=/" "wait=[data-inbox]")`. The seed has a few notes of the shelf `demo`, those its tasks
were given and what they said of them, but few of each type and no `remotes.yaml`. Until it has one, `demo` is of the project for its
name alone: `$V api GET "/brain/note?ref=greeting-comments-say-hola"` has the repository in `given.repos` without `start`.

- **Several of each type.** They come as a computer brings them, with the shelf tied to the repository:

  ```sh
  python3 -I - > /tmp/brain-push.json <<'PY'
  import base64, json
  def note(shelf, name, kind, description, body, more=""):
      folder = "me" if shelf == "me" else "projects/" + shelf
      text = f"---\nname: {name}\ndescription: {description}\nkind: {kind}\n{more}---\n\n{body}\n"
      return folder + "/" + name + ".md", text
  src = "sources:\n  - file:demo/%s\n"
  files = [
      ("remotes.yaml", "verify-kamar-seed/demo: {project: demo}\nverify-kamar-seed/gone: {project: gone}\n"),
      note("demo", "locale-falls-back", "pitfall", "LANG unset greets in English", "An empty LANG is English. It never fails.", src % "greet.sh"),
      note("demo", "quotes-in-names", "pitfall", "A name with quotes breaks the output", "Quote the argument in `demo/greet.sh`. See [[locale-falls-back]].", src % "greet.sh"),
      note("demo", "one-binary", "decision", "Everything ships as one script", "No installer is needed.", src % "test.sh"),
      note("demo", "exit-codes", "decision", "Errors leave with code 2", "Code 1 belongs to the shell.", src % "test.sh"),
      note("demo", "shell-map", "reference", "Where each function lives", "Each function has its file.", src % "greet.sh"),
      note("demo", "support-hours", "reference", "When the support team answers", "On weekdays, until six.", src % "test.sh"),
      note("me", "plain-words", "preference", "Plain words in every text", "No jargon. Short sentences."),
      note("me", "dark-screens", "preference", "Screenshots of both themes", "Light and dark, side by side.", "audience: sessions\n"),
      note("gone", "queue-order", "pitfall", "The queue keeps no order", "Two workers swap messages.", "sources:\n  - file:gone/queue.sh\n"),
  ]
  print(json.dumps({"uploads": [{"path": p, "content": base64.b64encode(c.encode()).decode()} for p, c in files]}))
  PY
  $V api POST /brain/push "$(cat /tmp/brain-push.json)"
  ```

  No result has an `error`.
- The handles: `[data-vault-side]`, the folders with what is over and under them, and `[data-brain]`, what scrolls in it;
  `[data-brain-search]`, a field, and `[data-brain-count]`; `[data-folder=me|<project>|other]`, with its button, which has `aria-expanded`; `[data-own]` with
  a project in the bar that a map says the subjects of, which the seed lacks; `[data-brain-kind=pitfall|decision|preference|how]`, each on or off by `aria-pressed`, over the graph
  or, where it is not seen, under the search;
  `[data-about=all|<folder>]`, a button in a list or a search, with `[data-about-choice=<the same>]`; `[data-brain-health]`; `[data-graph-side=whole|beside|hidden]`, with
  `[data-graph=<how many notes it draws>]`, its `canvas[data-graph-ready]`, `[data-graph-open="<path>"]`, `[data-graph-found=<n>]` and `[data-graph-all]`; `[data-graph-button]`; `[data-found]` in a search and
  `[data-archived]` with its button; in what has changed, `[data-group="<day>"]`; `[data-row="<path>"]`; `[data-empty]`; `[data-panel=work][data-work="note:<path>"]`, with
  `[data-body]`, `[data-files]`, `[data-origin=task|pull|computer|user|none]`, `[data-note-task=<id>]`, `[data-tasks-more]`,
  `[data-reads]`, `[data-change=<seq>]`, `[data-more]`, `[data-linked=<n>]`, `[data-around="<path>"]` and `[data-markdown]` in it; `[data-gone]` and `[data-find]` for one that
  is not there; `[data-learned="<path>"]`, `[data-not-kept]`, a button, `[data-knew="<path>"]`, with
  `[data-said=helped|confused]`, and `[data-knew-more]` in the summary of a work, the path empty for one that leads nowhere; `[data-brain-by=recent|useful|unused|failing|changes]`, a button, with
  `[data-by-choice=<the same>]`; `[data-list=useful|unused|failing]`, with `[data-counted="<day>"]`, `[data-helped=<n>]`, `[data-unused=not_given|ignored]`,
  `[data-fails=confused|repeated]` and `[data-fail-task=<id>]` in it.
- **One request.** `$V browse brain "${ON[@]}" "click=[data-page=brain]" "wait=canvas[data-graph-ready]"`: of the page, the server
  is only asked for `/api/brain/vault`, and for `/api/brain/note` once a note opens.
- **The vault, from end to end.** `"click=[data-page=brain]" "wait=[data-graph-side=whole] canvas[data-graph-ready]" "click=[data-folder=demo] button"
  "click=[data-row=\"projects/demo/quotes-in-names.md\"]" "wait=[data-graph-side=beside]" "wait=[data-linked]" "click=[data-body] a"
  "url=/brain?work=note:projects/demo/locale-falls-back.md" "click=[data-graph-all]" "gone=[data-panel=work]" "wait=[data-graph-side=whole]"`. Reloaded, the folder is still unfolded.
- **The short names.** The agents' double names each note after the first three words of its sentence, a minute after they are pushed at most:
  until then `[data-row]` begins as its sentence. `$V api GET /brain/vault` has `short` in each item. An open note has the same
  name in its `h2` and its sentence in `[data-sentence]`, which is not there while the `h2` is the sentence; left open while
  the name comes, it changes with the folders.
- **The sizes.** `VK_SIZE=1500x900`, the three parts; `1100x800`, `"click=[data-folder=demo] button" "click=[data-row] >> nth=0" "gone=canvas[data-graph-ready]"
  "click=[data-graph-button]" "wait=[data-graph-side=beside]" press=Escape "click=[data-teach]" "wait=[data-panel=teach]" "gone=canvas[data-graph-ready]"`,
  where what is taught has the room of a note; and `390x844` with `VK_TOUCH=1`, `"click=[data-graph-button]" "wait=canvas[data-graph-ready]"`.
- **A large brain.** 1,500 notes and 3,000 links. Pushed, most stay out, for the checks of the brain want sources, links to notes that
  exist and a subject of its own in each: write them in the `brain_files` and `brain_history` of `$RUN/server/data/kamar.db`, as
  `internal/api/brainspeed_test.go` does. From the click on `[data-page=brain]` to `canvas[data-graph-ready]` there is less than a
  second, and so from loading `/brain`, also while the notes are being named; and dragging the canvas with the mouse, with the time
  of each `requestAnimationFrame` written down meanwhile, goes at 50 frames a second or more. Give them some forty subjects, each
  a main note with ten to forty that link to it and among themselves, and one link in seven to another subject; then nine large
  subjects with almost half of the links across; then links at random; and then the links of a real brain. Whole, in light, dark
  and on a phone, the notes make groups with clear room around each and
  its main note named, no name is over another or cut by the edge, and those with no links make no ring. The same with
  `"click=[data-project=demo]"` after seeing it whole, whose groups are near each other and not scattered as among all the others, and
  with all of them again.
- **The room of the graph.** At `1440x900`, `"goto=/brain?work=note:<path>" "wait=[data-graph-side=beside] canvas[data-graph-ready]" "click=[data-graph-all]"
  "wait=[data-graph-side=whole]" sleep=900 shot=whole`: it fills the room as when coming in by `/brain`, and is not a tall column. With the large
  brain, which takes several turns to lay out, a `shot` before that press has the note in the middle, and so has the first press on
  `[data-graph-button]` at `1100x800`. The buttons
  are in `[data-graph-zoom]`, at the top right, over no note once it is all seen and never over a name, and the types over its foot;
  one whose main notes are off still names its groups. With a note open, `"click=[data-graph-zoom] button >> nth=2"` sees it all, also
  after `"click=[data-graph] [data-brain-kind=how]"`, and dragged, `press=f` twice leaves it where it was.
- **How it stands.** `"click=[data-brain-health]" "wait=[data-brain-health-page]"`, with `[data-sound]`, its `[data-value]`,
  `[data-checked]` and `[data-failed]`; `[data-fixed] [data-row="<path>"]`; `[data-librarian]`, its `[data-when]`,
  `[data-run=<when>]` and `[data-undo]`; `[data-skill=<name>]` and `[data-skill-text]`. `"click=[data-check]"`, then leave with
  `"goto=/"` and come back: until it ends the button is off, and `$V api GET /brain/health` has `checking`; after, `at` is
  newer. `"click=[data-run-now]" "wait=[data-run]"`, and `"click=[data-undo]" "wait=[data-undone]"` for a run that wrote.
- **Search, filter and the keyboard.** `"fill=[data-brain-search]::quotes" "wait=[data-found]" "fill=[data-brain-search]::"
  "wait=[data-folders]" "click=[data-folder=demo] button" "click=[data-brain-kind=pitfall]" "url=/brain" "click=[data-row] >> nth=0" "wait=[data-panel=work]" press=j press=k
  press=f "wait=[data-wide]" press=f press=Escape "gone=[data-panel=work]"`.
- **A note, its work and back.** `"goto=/brain?work=note:projects/demo/greeting-comments-say-hola.md" "click=[data-note-task] >> nth=0"
  "wait=[data-work-body]" press=Escape "wait=[data-work^=\"note:\"]" press=Escape "gone=[data-panel=work]"`.
- **A work, one of its notes and back.** The seed's done tasks were given notes. `$V browse work-notes "${ON[@]}" "goto=/tasks?work=<id of one>"
  "wait=[data-knew]" "click=[data-knew] >> nth=0" "wait=[data-work^=\"note:\"]" press=Escape "wait=[data-knew]"`. For one that goes on and one that learned
  something, the task of «A task from its start to its end» below, while it waits and once it is `done`; `[data-not-kept]` is there when the
  reviewer of the notes turned one down. With `$V api POST /settings '{"review_notes":false}'`, a second task that says `[learn]` has one that waits
  for the user, which leads nowhere, and folds the other, whose name the first task took, as already in the brain: `$V mcp decide decide_proposal '{"id":"<its proposal>","decision":"approve"}'` settles it. An answer
  given on the web goes 5 s later, for it can be undone: `sleep=5500` before the journey ends. A flag `learned:<id>` written with `sqlite3`, with the server stopped, gives any task the ones it needs. With that flag deleted while a note waits, the
  task is as one of before kamar wrote it down: once its proposal is approved it still shows the note, with its link. For one whose place a fix
  takes, end `projects/demo/tests-run-offline.md` with a link to a note that does not exist and `$V api POST /brain/check`; a task that says `[learn]` has a change to it
  that waits, and after `$V api POST /brain/fix '{"path":"projects/demo/tests-run-offline.md"}'` that one is folded, as another proposal on that note took its place.
  Edit the note before its change is approved instead, and it is folded as one that fails the checks, and waits again once the task is asked for changes and ends.
- **Correct, undo, forget and teach.** The handles: `[data-note-foot]` with `[data-fix]` and `[data-forget]`, or, while the field
  `[data-fixing] textarea` is open, `[data-fix-send]`; `[data-said=rewriting|plan|failed|undone|done]` with `[data-undo-fix]` and
  `[data-rewrite]`; `[data-teach]`, the button, and `[data-panel=teach]` with `[data-teach-text]` and `[data-teach-save]`; and
  `[data-gone-written]` with `[data-teach-instead]`. `touch $RUN/agent/hold` keeps a note at `rewriting`, and `rm` lets it go.
  - Correct and undo: `"goto=/brain?work=note:projects/demo/greeting-comments-say-hola.md" "click=[data-fix]"
    "fill=[data-fixing] textarea::The greeting says bye" "click=[data-fix-send]" "wait=[data-said=rewriting]"`, let it go,
    `"wait=[data-said=done]" "click=[data-said=done] button" "click=[data-undo-fix]" "gone=[data-said]"`.
  - Without plan and failing: `[unclear]` in the words leaves it at `failed`. For `plan`, before correcting,
    `$V api POST /worker/usage '{"Status":"allowed","FiveHour":{"Utilization":0.99,"ResetsAt":"<in two hours>"}}'`. With it at `0.12`
    again, the note is written with nothing pressed.
  - Forget: `"click=[data-forget]" "gone=[data-panel=work]"`, and `sleep=5500` before the journey ends, or kamar never hears of
    it. `'click=button:has-text("Undo")'` before that leaves the note as it was.
  - Teach something new: `"goto=/brain" "click=[data-teach]" "fill=[data-teach-text]::Prices are shown with taxes"
    'click=[data-panel=teach] button:has-text("demo")' "click=[data-teach-save]" "wait=[data-origin=user]"`. The double puts it in
    order, as a decision with the tag `taught`, and then `"gone=[data-said]"`; one about you stays a preference.
  - Teach something known: the first line of the words, whole, has to be in a note of that project, as its description is, and
    the rest goes in another: `$'fill=[data-teach-text]::test.sh runs offline: it reaches no network\nNor the time.'`. The double then
    says that it is of the same, `"gone=[data-origin=user]" "wait=[data-said=done]"`: the panel is at that note, corrected.
    Undoing it there brings back both, and the panel goes to the one taught, at `[data-said=undone]`.
  - What kamar refuses: a token in the words leaves them in the field, with why under it, and nothing of them in `localStorage`.
    With the panel closed before kamar answers, a notice says why, and its "Open" goes back to the field.
  - While a corrected note waits, `/` finds it by its title of before, and so does the work that knew it once the note is deleted.
  - With `VK_SIZE=390x844 VK_TOUCH=1`, the same.
- **The lists.** `"click=[data-page=brain]" "click=[data-brain-by]" "click=[data-by-choice=useful]" "wait=[data-list=useful] [data-helped]"
  "click=[data-brain-by]" "click=[data-by-choice=failing]" "click=[data-fail-task] >> nth=0" "wait=[data-work-body]" press=Escape
  "click=[data-brain-by]" "click=[data-by-choice=unused]" "wait=[data-list=unused]"`. «Not used» has the two of the seed of two months ago, `releases-go-by-tags` and `old-greeting-was-bash`,
  which sessions did read, and none of those pushed today, however many tasks had them; a task after `remotes.yaml` is pushed is given both, and
  they leave it until three have had them and they helped none: then they are back as `ignored`, with their reads. One that failed is
  there too when it helped none. Empty,
  `"answer=/brain::<file>"` and then `"goto=/brain?by=useful"`, each list with its own, with the JSON of an empty list: `{"today":"2026-01-31","by":"useful","notes":0,"used":0,"cards":[{"place":"me","notes":1,"kinds":{"pitfall":0,"decision":0,"preference":1,"other":0}}],"kinds":{"pitfall":0,"decision":0,"preference":0,"other":0},"rows":[]}`.
- **From the performance.** `"goto=/settings/performance?tab=notes" "wait=[data-list=useful]"`.
- **What has changed.** The handles: `[data-brain-past]`, the list, with `[data-past=<what>]` in each row, `night`, `upload` and
  `undone_all` those of several notes, `[data-title]`, `[data-did]`, and `[data-past-notes]` with `[data-past-note="<path>"]` in one
  that unfolds; and in a note, `[data-change=<seq>]`, a button, `[data-unfolded=<seq>]`, `[data-op=added|removed|same]`,
  `[data-fold]`, `[data-turn=undo|back]`, and `[data-recover]` when it is gone. Give the list something first: a note of the push
  edited in another, since more than 20 at once are one row; `/wong/notes/archive`, `rename` and `delete`; and a correction.
  - Look and unfold: `"goto=/brain" "click=[data-brain-by]" "click=[data-by-choice=changes]" "wait=[data-brain-past]" "click=[data-past=changed] >> nth=0"
    "wait=[data-unfolded] [data-op=added]" sleep=400 shot=changed`. The address has `view=changes`, `work` and `change`.
  - Undo and undo that: `"click=[data-turn=undo]" "wait=[data-past=undone]"`. The change it makes is the first of the note, and its
    own `[data-turn=undo]` leaves the note as it was.
  - Go back: with a note changed twice, `"click=[data-change] >> nth=1" "click=[data-turn=back]" "wait=[data-past=restored]"`. One
    from before a correction takes `[data-said]` away too, also once the note has another name or is on another shelf, by
    `/wong/notes/rename` or `move`; from between two corrections, it has the first one, and undoing that brings the second back.
    It is so whatever was done in between: corrected, undone, edited, back at the corrected one and then at the edited one, it has none.
    A correction stays with its note: corrected, renamed, and the corrected version restored where it was, by `/wong/changes/<seq>/restore`
    with an empty `base`, the renamed one still has `[data-said]` and what was restored has not, and is
    `[data-past=recovered]` in the list.
  - Bring back: `"click=[data-past=forgotten] >> nth=0" "wait=[data-gone] [data-body]" "click=[data-recover]" "gone=[data-gone]"
    "wait=[data-note-foot]"`. With `[data-gone]` no change has a `[data-turn]`.
  - A night: with the shelf of [the librarian](./librarian.md), `$V api POST /brain/librarian '{}'`. `"click=[data-past=night]"` opens it
    in the history. For how it looks once that lets it go, `answer=/brain::<file>` with the JSON of `$V api GET "/brain?view=changes"` without its
    `history` and `history_day`, and with the `notes` it lists: the row unfolds in its place.
  - Meanwhile: with a change open, edit the note from outside just before `"click=[data-turn=undo]"`: a notice says that it changed, nothing is
    undone and the new change is the first one.
  - With nothing: `answer=/brain::<file>` with `{"today":"2026-01-31","learns":true,"notes":0,"used":0,"cards":[],"kinds":{"pitfall":0,"decision":0,"preference":0,"other":0},"past":[]}`
    and `"goto=/brain?view=changes" "wait=[data-empty]"`.
  - `$V api GET "/brain?view=changes&project=demo&kind=decision&limit=1"` has one row and `next`, and `&after=<next>` the ones that follow.
    `$V api GET /brain/change/<seq>` has the `lines` and what it `can`; `$V api POST /brain/change/<seq>/undo '{}'` answers the `path` the note has after, and
    409 when that change is not the last one or can no longer be undone, with the `code` `taken` when another note has its name.
  - A name and its links: with a note that links to it, `/wong/notes/rename` one, undo that, undo the undoing and go back to its first
    version: each time the link of the other says the name the note has, and among the changes of the other there is only «Changed a link».
    With a new note at its old name, by `/wong/notes/new`, the renaming has no `[data-turn]`; made just as it is pressed, a notice says that
    another note has the name.
- **The addresses.** `"goto=/settings/brain?view=notes&find=plain-words" "wait=[data-work=\"note:me/plain-words.md\"]"`;
  `"goto=/settings/brain?view=history" "wait=[data-brain-past]"`, and with `&change=<seq>`, or at `/memory/changes/<seq>`,
  `"wait=[data-unfolded=<seq>]"`.
- **On a phone.** `VK_SIZE=390x844 VK_TOUCH=1`, with `[aria-label="Back"]` to close a note.
- **A folder of hundreds.** With the large brain above, a folder draws its notes a hundred at a time: `"click=[data-folder=demo] button"
  "wait=[data-row] >> nth=99" "gone=[data-row] >> nth=100" "glide=[data-brain]::100" "wait=[data-row] >> nth=100"`, where `glide` says how it scrolls.
- **Beside the mockup.** `VK_LOCALE=es-ES`, at `1440x900` and `390x844`, in `VK_SCHEME=light` and `dark`: the page, with a project,
  searching, `"fill=[data-brain-search]::zzz"` with nothing found, and a note open. Those in dark go with no other journey at the same
  time, for the browser is one and another in light may turn them light, with `"wait=html[data-theme=dark]"` before each `shot`.
  With no notes, `"answer=/brain/vault::<file>"` before the first `goto` and `"wait=[data-empty]"`, with the JSON of an empty brain:
  `{"vault":true,"today":"2026-01-31","learns":true,"notes":0,"used":0,"cards":[],"kinds":{"pitfall":0,"decision":0,"preference":0,"other":0},"items":[],"links":[]}`.
  The seed has no subjects on its cards: for how those look, `answer=/brain/vault::<file>` too, with the JSON of
  `$V api GET "/brain/vault?project=demo"` given an `about` in its card, `["Prices","The cart"]`, and `"click=[data-project=demo]" "wait=[data-own]"`.
  A phone chooses the project in the board: `goto=/board "click=button[aria-expanded]:has-text(\"Todos\")" "click=button[aria-pressed=false]:has-text(\"demo\")" goto=/brain`.
- **The page, as the server answers it.** `$V api GET /brain | python3 -m json.tool`: a card `me`, one of the project `demo` and one `others`, with
  `queue-order`; `notes` is what `kinds` adds up to and what the cards do; `since` is the day of the first task that was given one; the rows
  are under today, but the two of the seed of two months ago.
- **A filter.** `$V api GET "/brain?project=demo&kind=decision&limit=1"`: `notes` is all the decisions of `demo`, with one row, and
  `next`. `$V api GET "/brain?project=demo&kind=decision&limit=1&after=<next>"` gives another.
- **While a note comes in.** Between those two, `$V api POST /wong/notes/new '{"shelf":"demo","name":"tabs-not-spaces","description":"Scripts
  are indented with tabs","kind":"decision","body":"As the shell folds them.","sources":["file:demo/greet.sh"]}'`: no row comes twice.
- **A search.** `$V api GET "/brain?q=quotes"`: `quotes-in-names` first, with no `days`. After
  `$V api POST /wong/notes/archive '{"path":"projects/demo/quotes-in-names.md"}'` it is in `archived`, and `$V api GET /brain` has one note less.
- **A note.** `$V api GET "/brain/note?ref=greeting-comments-say-hola"`: `tasks` has the seeded ones it was given to, with what each said,
  one with `repeated`; `reads` has `file` and `prompt`; `given` has `verify-kamar-seed/demo` in `repos`, now with `start`, and `greet.sh` among its files.
  `$V api GET "/brain/note?ref=dark-screens"` is given to `nobody`, with `sessions`. The origin of `plain-words` is a computer.
- **Who gets a note, with more repositories.** Clone `$RUN/src/demo` to `$RUN/src/web` and `$RUN/src/tools`, each with its origin at
  `https://github.com/verify-kamar-seed/<name>.git`, and add both to the run's `kamar.yaml`, with their `github`, `web` with `project: demo`.
  Push a note on a shelf `web`, tied in `remotes.yaml`, and one on `tools`, tied to nothing. `given.repos` of the first is `web` alone, with `start`,
  and not `demo`, of the same project; of the second, `tools` without `start`. A task with `[ask]` on each has in its prompt just those that
  say so, and `$RUN/server/data/task-brain/<id>` has the one of `tools`.
- **A shelf of two projects.** With `verify-kamar-seed/tools` tied to the shelf `demo` in `remotes.yaml`, `$V api GET /brain` counts its notes in
  the cards of both projects, and `$V api GET "/brain?project=tools"` has the card of `tools` alone, with as many notes as `notes`.
- **A path of before.** After the archiving, `$V api GET "/brain/note?ref=projects/demo/quotes-in-names.md"` gives it in the archive, with
  `archived` and `created` in its `changes`.
- **One that is gone.** `$V api POST /wong/notes/delete '{"path":"projects/demo/exit-codes.md"}'` and
  `$V api GET "/brain/note?ref=exit-codes"`: `gone`, with its title. A name nobody ever had answers 404.
- **A name that is not that of the file.** `$V api POST /wong/notes/new` with a `name` with spaces, `The big box`, which goes in
  `the-big-box.md`; then `/wong/notes/rename` to `The old box`, and `/wong/notes/delete`. After each, `$V api GET "/brain/note?ref=The%20big%20box"`
  finds it: at its path, at the new one, and `gone` with its title.
- **A task from its start to its end.** With learning on, `$V api POST /settings '{"learn":true}'`, and the two notes of
  note-utility.md, queue a task that says `[ask] [learn] [notes-used] [repeat-note]`. While it waits, `$RUN/agent/prompt-1` has
  just the notes of `me` and `demo` whose `given` has `start`, and each has the task in `tasks`, `running`. Once answered and `done`, each has
  what it said of it, and `$V api GET "/brain/note?ref=greet-says-hello-twice"` comes from the task. After
  `$V api POST /tasks/<id>/delete '{}'` that origin is `gone`, and what the task said stays.
- **One of a pull request.** With learning on, `$V api POST /wong/notes/delete '{"path":"projects/demo/greetings-stay-lowercase.md"}'`, or the
  decision goes in that note, and answer the one of #8 on uppercase with `$V mcp decide answer_pull_decision`, `option` 1. In a couple of
  minutes `$V api GET "/brain/note?ref=the-greeting-is-written-in-uppercase"` comes from the pull request, `by` the `user`, and `says` what
  was turned down with its label.
- **As before.** `$V api GET /wong/library` and `$V api GET "/wong/note?path=one-binary"` still answer.

## Gotchas

- More than 20 new notes of one computer within a minute are its first upload: they have no day, and go last under `before`.
- A shelf is of the repositories whose tasks get its notes, not of a whole project: those `remotes.yaml` ties to it, and one it
  ties to none when the shelf is named after its project, whose tasks get them only on their files and as they search.
- `used` counts tasks, once each and those that go on now with them; how many times sessions read a note is only in `reads`.
- Pushing a note on the subject of another is refused, with an `error` in its result, and the rest go in.
- What only changes `MEMORY.md` or the map of a repository is not among what has changed.
- What each origin says is in `internal/api/brainpage_test.go`, and each thing that happens to a note in `brainpast_test.go`; how fast it answers, with a thousand notes, in `brainspeed_test.go`, with
  `KAMAR_SPEED=1`.
