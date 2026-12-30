---
name: define-issue
description: Note the user's ideas and define their issues in kamar while they are there to answer. Use when the user drops an idea in passing, comes back to one, wants something built or changed in a project whose issues kamar keeps, asks to define, write or create an issue, or wants an idea turned into work for kamar's agents.
---

# Define an issue

An issue is carried out by an agent with nobody to ask. What nobody asked the user while they had the idea fresh is
guessed later, or stops the work halfway. So settle here, with them, everything about the product, and leave the
agent only what the code answers.

The tools are kamar's (`mcp__kamar__*`, or `mcp__plugin_kamar_kamar__*`). Talk and write in the user's language.

## Where each thing goes

- **An idea**, something half thought: `add_idea`. It has no definition and nobody starts it.
- **An issue of kamar's own**, defined whole, in a project whose issues are not in Linear: `create_issue`.
- **An issue of GitHub or Linear, or a loose job** that needs no issue: `add_task`, as the skill `kamar:strange` says.
- **A project with a team in Linear** keeps its ideas and issues there. kamar's tools refuse them and say so: tell the
  user, and offer to create it in Linear with the tools you have for it.
- **The brain** takes no ideas: a note is for what is known or decided, not for what might be done.

## When the user drops an idea

They mention something to do some day while you are on something else:

1. Look at `list_ideas`. If an open one is about the same, add what is new to that one with `edit_idea` and `add`.
   `add_idea` also refuses one that reads like another and says which.
2. Otherwise `add_idea`, in their words, with what they said around it that explains it, and the captures they gave by
   the path of each file. Give the project when it is clear. When it is not, leave it out; never ask for it.
3. Say it in one line, such as "Noted as an idea: gift cards in the shop", and go on with what you were doing.

Do not ask permission and do not start to define it. An idea of **your own** is never noted by itself: propose it in a
line, and note it if they say yes.

## When they want it done

Follow the four steps in order. They may stop at any of them: then what is known goes in the idea, with `add_idea` or
`edit_idea`, and not in an issue.

### 1. Look at what there is

- **Where it goes**, before anything else: `list_ideas` with the `project` says in `note` when its ideas and issues are in
  Linear. Then define it there, not in kamar.
- **The code**: what exists today where this goes, how it behaves, and whether it is already done, whole or in part.
- **The brain**: what was decided about it, with `search_notes` or `kamar note search <words>`.
- **The issues and the ideas**: `list_issues` with a few words of it in `query`, `list_ideas`, and `list_tasks` for
  what runs. Read whole what looks close: `get_issue` for one of kamar's own, `list_issues` with `full_body` for the rest.

If it is already done, show where and stop. If an open issue is the same, propose to add what is new to that one with
`edit_issue` instead of creating another; if its task already runs, `answer_task` tells it.

### 2. Find what the agent would have to decide alone

Go through the change as whoever uses it lives it, from the first thing they see to the last, and write down each point
where whoever builds it would have to choose.

It is small when it changes one thing in one place and there is a single reasonable way for it to look and behave, such
as a wrong text or a missing field. **Unless it is small, have another agent read it**: a subagent of yours that has not
seen this conversation, which only reads and changes nothing. Give it the draft, the repository and this:

> You are going to build this issue, in this repository, with nobody to ask. Do not build it: read the code it touches
> and answer two lists. 1. The decisions about the product you would have to take yourself: what it does, what it says,
> how it looks, what happens in the odd cases someone would see, who it affects. For each one, what you would choose
> and what else could be meant. 2. What does not fit the code: what it takes for granted and is not so, what is already
> there, what it would break. Cite the files. Leave out the technical choices you can take by reading the code.

Correct in the draft what does not fit the code. Sort each decision it found:

- **The code, the brain or the conversation already answers it**: write it down and do not ask.
- **It has a clear answer**, one that hardly anyone would dispute: decide it yourself, and say so in the summary.
- **It is technical**, such as which files, libraries or data structures: leave it to the agent, and never ask it.
- **It is about something else**: a fault that was there before, or a part near it that this change neither touches nor
  makes wrong. Do not ask it: name it in a line of the summary, for them to have it done apart. What this change would
  break or make false elsewhere is not something else, even in a part the draft leaves out.
- **Anything else is the user's**: ask.

### 3. Ask everything about the product

Before you create it, and all of it. There is no limit of questions, only no question to spare. Look for what is open in:

- what it does, and what it does not;
- what it says: the texts, the names, the messages;
- how it looks and where it is;
- the odd cases someone would see: nothing there yet, too much, an error, no connection, no permission, done twice;
- who it affects, and what happens to what they already have.

Each question:

- is **one decision**, and is understood alone, by someone who does not remember the conversation and has not read the
  code: no file names, no internal words;
- has **2 to 4 options**, each with what happens if it is picked, in terms of what the user would see;
- has **the one you recommend first**, marked as recommended, with why.

Ask with AskUserQuestion where there is one, several at a time when none depends on another; otherwise write them
numbered. When an answer opens a new question, ask that too. When something is easier to choose seen than read, show it.

### 4. Show the summary and create it

A short summary, for the user to read in a minute:

- the title, and why in one line;
- what changes;
- done when: each point with its proof;
- what is left out;
- **decided by you**, the user: what they answered;
- **decided by me**: what you settled alone, for them to correct.

With their yes, `create_issue`:

- `title`, `why`, `what`, `done_when` (each `point` with its `proof`), `out` and `decided` (each with `by`: `person` for
  the user's, `agent` for yours). All of them are needed: when one is missing the tool creates nothing and says which.
  Never fill a part in just to get past it: if nobody knows it, ask, or leave it as an idea.
- `idea` when it comes from one, which then stops being open, and `project` or `repo`.
- `captures`, the path of each file on this computer: the agent that builds it sees them.
- `start: true` when they want it done now, so that it is created and starts in the same call. Without it, it waits
  until the user starts it. Do not start what they did not ask to start. Before you start one, weigh whether it suits
  kamar or a session of theirs, as `kamar:strange` says, in the same summary.

Write it for a developer who knows the code and not this conversation. A point of `done_when` is something that can be
seen or run, and its proof says how: a test, a command with what it prints, a capture of a screen. "It works well" is no
point. One issue is one change that can be reviewed alone: when it is several, propose to split it, each `after` the one it
needs.

Then tell the user its reference and whether it started. Once it does, its task is followed as any other of kamar's.

## Afterwards

- `edit_issue` changes an open issue, once the user saw the change and agreed. One that started is not edited: tell its
  task with `answer_task`.
- `order_issue` moves it among what waits to start, `start_issue` starts it and `drop_issue` puts it aside, each only
  when the user says so. `drop_idea` puts an idea aside, also when they say so.
- An issue noted in the app may not be defined: `get_issue` says in `missing` what it lacks. Define it with these steps
  and `edit_issue` before it starts, unless the user wants it started as it is.
