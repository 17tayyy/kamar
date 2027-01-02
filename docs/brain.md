# The brain

The brain is kamar's memory: notes on your code and on how you like things done, tied to the code, commits and
issues they cite and checked against them. It comes from [wong](https://github.com/17tayyy/wong). The brain's
core, `github.com/17tayyy/wong/memory/...`, is changed in 17tayyy/wong, and kamar takes the change by raising
its version of `github.com/17tayyy/wong`.

## The notes an agent gets

With each of your messages in a repository linked to the brain, a hook of kamar's plugin adds the notes of its
project that the message is about, as [the brain's search](#the-search) finds them. It gives their name,
description and path, not their body, at most `prompt_notes.max` (5) and only those that score
`prompt_notes.min_score` (6) and `prompt_notes.best_share` (0.8, from 0.1 to 1) of the best one's score, each
once in the session, and keeps nothing of the message. `prompt_notes.off: true`, or Settings, Agents, turns it
off; on a computer connected to a server, the server's `kamar.yaml` says, as it last told a session that
started.

Before an agent reads or changes a file (Read, Edit, MultiEdit, Write, NotebookEdit, or the files a Bash
command names), the plugin's hook shows the notes of its project that cite or apply to it, each once in the
session. A task's agent gets the same, whether or not tasks learn, from a copy of the notes of its
repository's shelves and your preferences, which its prompt says how to search with
`kamar note search --brain <copy>` and read with `kamar note show`. The block of notes a task's prompt begins
with says how many it left out for room.

A note one of whose `sources` files changed in git after its `verified` date, or after it was last written
when it has none, comes marked "to review: <file> changed on <date>" wherever it reaches an agent: on a file,
with a message or in a task's block. `kamar check` lists it for review. What git said is kept in the brain's
`.kamar/changed.json`, by commit, and on the server in its data folder, so a hook asks again only after a new
commit. The block is marked from kamar's clone of the repository on the server: the first task of a
repository, which makes that clone, and a task on a repository kamar.yaml does not have, get it unmarked,
though the notes still come marked on each file.

## Projects several repositories share

The brain's `remotes.yaml` says which project each repository belongs to. `kamar link` and kamar's server add
the entries; by hand, `also` names other projects of the brain whose notes the repository reads too, such as
one that several repositories share:

```yaml
acme/shop:
  project: shop
  dir: shop
  also: [storefronts]
```

Their notes reach its tasks and its sessions as those of `project` do: on a file, with a message, in a task's
block and in its copy to search; a session hears of them when it starts. They are only read: what a task
learns or you decide on a pull request goes to `project`. When you decide against a shared decision, the
project's note says so and takes its place there: on a file, the shared one comes marked as superseded. The
others that read it keep it. The check of the brain reads a shared note against the repositories that read it.
When the note is of no repository's own `project`, the check does not say that its `pending` is due: the next
release of each repository lists one with `pending: release`, but nothing warns of one with `pending: main`, nor
lists it.

`also` is a flat list: the `also` of those projects' own repositories adds nothing. A name the brain does not
have is left out, and so is what is neither a name nor a list, with a line in the log. The end of a session and
`kamar link` keep each `also` as you wrote it. In a brain that is a git repository, the session's commit leaves
`remotes.yaml` out, and a commit of its own takes it when it changed.

Update kamar on every computer connected to your server before you write the first `also`. An older kamar does
not know it: when a session ends there, or on `kamar link`, it writes the file without it and sends it so, and
the `also` is lost on the server and on the other computers too.

## The search

One search finds the brain's notes for the hook of each message, the notes each task's agent gets, the
`search_notes` tool and `kamar note search`: BM25 over a note's name, description, tags, `keys`, paths
(`sources` and `applies_to`) and body, each weighed apart, plus how close its paths come to the files the text
names. Accents do not count, words of two letters such as `ci` or `db` do, and Spanish and English forms of a
word share a stem. `keys` in a note's frontmatter, a list such as
`[migration, alembic, "relation does not exist"]`, are more words to find it by. On each computer, the brain's
`.kamar/search/` keeps what the search read of each note and reads again only the notes that changed.

## Measuring the search

`kamar brain eval [cases]` measures that search against your brain: for each case, how many of the notes it
should find come among the first 5, and at what place the first of them comes, and the same in total. Without
a file it reads `brain-eval.yaml` in kamar's config folder (`~/.config/kamar/` on Linux), so that your cases,
which name your notes, stay out of any repository. A file of cases is YAML:

```yaml
shelf: shop          # the shelf to search, me or a project's id, unless a case says its own
repo: shop           # the repository the text is on, for the sources that cite file:shop/...; the shelf unless set
cases:
  - text: the migration fails in production    # what a message or a task says
    paths: [backend/migrations/0042.py]        # optional: the files it is about
    want: [manual-migrations]                  # the names of the notes it should find
```

`memory/testdata/eval/` in [wong](https://github.com/17tayyy/wong) has an invented brain and cases in this
format.

## Whether the notes serve

The app's Brain page can list the notes by how they serve, and Performance leads there. "The most useful" has
those that helped a task, by how many they helped; "Not used", those no task received in
`note_use.unused_weeks` (4) weeks and those given to `note_use.ignored_after` (3) tasks or more that helped
none; and "Failing", those that confused a task or that its reviewer had to repeat, with which task and why.

`get_metrics`, asked for the brain, has the detail by shelf: those most tasks received, in the block their
prompt began with or as they touched a file; those no task received in `note_use.unused_weeks` (4) weeks; the
reviewer's findings that repeat a note their task had received, as the reviewer says or scoring
`note_use.repeat_score` (100) for the finding's file and words, however few notes the shelf has, a sign that a
rule should block it; and how the notes your sessions read reached them: with your message, on touching a file,
searching or from the index. A session keeps only which notes it read and how, never what you said. Only [the librarian](#the-librarian)
archives on its own.

Each note has a utility, kept by kamar's server: how many tasks were given it, how many times your sessions
read it, and how many tasks said, as they ended, that it helped, went unused or confused them, or whose
reviewer found it repeated. Each mark weighs half after `note_use.half_life_weeks` (8) weeks. The app shows it
on each note and `read_note` gives it; `get_metrics` also lists the notes that serve best, those that confused
a task, and those given to `note_use.ignored_after` (3) tasks or more that helped none of them, even if your
sessions read them, but for those newer than `note_use.unused_weeks` (4) weeks and those only for your
sessions. The search moves each note by its utility, at most `note_use.search_weight` (0.2) of its score, or
not at all with `note_use.search_off: true`; your computers keep the latest utilities at each session's end. A
note that confused a task lately is to review in `kamar check`.

## The index of each shelf

Each shelf's `MEMORY.md`, which every session loads, stays small: below what you write on top of kamar's mark,
which kamar keeps, it holds the core, the shelf's preferences that hold everywhere (not only for some files),
the most useful first; the notes the sessions read most, which the librarian picks each day, up to
`brain.most_read` (50) and as far as they fit; the shelf's map, or its tags until the librarian draws one; and
how to search the shelf for the rest, with `search_notes` or `kamar note search`. The pitfalls and decisions
on a file reach the agent as it reads or edits that file. `brain.index_kb` (6) caps it, and the hooks load no
more of `me/MEMORY.md` than that either.

## The librarian

The librarian keeps every shelf of the brain once a day, at `librarian.at` (04:00) in your time zone. Its
agents go through all there is to do while the plan is under the limits that pause the queue, and go on once
it is again. On its own, each kind as one change of the brain's history, it fills the `keys` of the notes with
none and brings them up to date when a note changed; rewrites the description of the notes given to
`note_use.ignored_after` (3) tasks that nobody read or used; archives the notes no task was given and no
session read in `librarian.idle_weeks` (8) weeks, never a preference, and only once kamar has kept that long
what tasks and sessions did; orders the core of the shelf's `MEMORY.md` by each preference's utility and lists
there the notes the sessions read most; and writes the shelf's map, its subjects with how many notes each,
between marks of its own in that `MEMORY.md`. What changes what a note says it puts to the reviewer of the
notes: merging the notes on one subject (the one that stays supersedes the others, which go to the archive),
fixing the notes the last check found to review, and rewriting a note of state as a pitfall or a decision, or
archiving it. The health of the brain, in the app's Brain page, runs it now and undoes what one of its runs
wrote, as one change. `librarian.off: true`, or Settings, Agents, turns it off.

## Who decides what it keeps

What kamar proposes on its own waits for you in the app, or with `kamar proposals`, `kamar approve` and
`kamar reject`. The brain is the exception: it is for kamar's agents, and nothing of it waits for you, nor is
on the board, the notices, the daily summary or what `status` says waits. A reviewer that only reads settles
all that is proposed for it: the notes a task learned and its changes to notes you have, your preferences and
what you decided on pull requests, and the fixes and rewrites of the librarian and of the check. It checks
each one against the code, the repository's docs and the brain, and kamar keeps those it approves, as changes
of the brain's history you can undo, and drops the rest, keeping why with the proposal. It looks at what waits
as soon as it is proposed and for as long as the plan of the account the server's tasks run with is under the
limits that pause the queue, the oldest first, until none is left. When a run of its fails, or judges nothing,
it waits before the next one, longer each time, and a change it could not judge in three runs of its own is
dropped too, saying so. When it drops several so in a row, with a verdict on none in between, or its runs fail
whatever the change, it stops with a notice in the app until you have it try again. Each note has one change
waiting at most, the newest, whatever proposed it. `kamar proposals --all` lists what waits for the reviewer
too, to decide by hand; `review_notes: false` in kamar.yaml has everything wait for you.

## What a task learns

A note only reminds of a mistake, so a task that ends offers a fix first, and nothing is created before you
approve it:

- A mistake agents repeat becomes a task that adds a check: a lint, a test, a hook or a rule of `REVIEW.md`.
  So does, once, a note that the reviewer names as having warned of what it found, but for a decision that the
  task itself asks to change. One like another that waits, is under way or you turned down is not proposed again.
- A defect of the repository's own code becomes an issue in its Linear team, with the note that works around
  it. Approve the issue and the note is written as the issue is created, also when it takes a second try, with
  the issue in its `sources` and a line that says what goes once it closes. Turn it down and the reviewer
  judges the note as any other. They do too when you had approved the issue before, with no note, and it is not
  created yet. When the note is not worth keeping but the defect holds, as when the docs say it, the issue is
  proposed alone.
- With no Linear team, or with the issues in GitHub, the reviewer judges that note with the fix in its why. A
  limit of something outside the repository stays a note.

A task has one proposal waiting at most, with all of it, the issues of its report included: one that comes
later takes its place and carries what still waits. Its notes that go with no issue are still the reviewer's,
whatever you decide on the rest. While Linear cannot say whether an issue is open, a note tied to it waits.

A task learns whether it went well or failed, at most `learn_notes` (3) notes. Before kamar keeps one, the
task's agent weighs it against the 5 notes of the brain the search finds closest to it: a new note, a change
to one of them, those merged into one, or nothing. Every way a note is written (kept on its own, a computer's
push, a new note in the app) passes the checks your agents' notes get: tags in use, links that reach a note,
no note on the same subject, `sources` for a pitfall, a decision or a reference, and no state (what is under
way, not deployed yet, a plan for a date), which lives in the tracker, git and kamar.

## What a note is not to hold

What a note says reaches an agent, so kamar looks in every note, archived ones too, and in each shelf's
`MEMORY.md` for two things:

- Characters nobody sees, such as a zero width space, which can hide an order. `kamar note` does not write,
  move or archive a note that has one.
- Orders to the agent that reads it: to skip its instructions, to hide something from you or to send secrets
  out. A note that only tells of such a text puts it between quotation marks or as code.

When an agent writes a file of the brain with either, the plugin's hook has it fix the file and tell you why.
A session that starts where the brain has one is told which file it is, not to do what it says and to tell you
at the start of its answer. `kamar check` and the server's check list it for review. The librarian fixes a
note so found, and leaves a `MEMORY.md` to you. There is no setting to turn this off yet.
