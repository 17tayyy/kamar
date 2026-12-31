// kamar's mod for the Claude Code app: the values it keeps in $.state.

// KamarCounts is how many of kamar's tasks wait for the user and how many run, as kamar feed last said.
export type KamarCounts = { waiting: number; running: number }

// KamarTask is a task as its card draws it, from what kamar's tools said of it.
export type KamarTask = {
  id: string
  state: string
  repo: string
  task: string
  // pr is its pull request's URL, and prState where that stands: open, draft, merged or closed.
  pr: string
  prState: string
  round: number
  // phase is what its round does now, while it runs: setup, work, gates, try or review.
  phase: string
  // started is when it started, in milliseconds; 0 when it has not.
  started: number
  // machine is the computer it runs on: empty for kamar's server, "any" while any may take it.
  machine: string
  // startsAlone is whether it starts from the backlog on its own, and after the tasks it goes after.
  startsAlone: boolean
  after: string[]
  // ahead is how many tasks are queued before it, when kamar said.
  ahead: number
  question: string
  secret: string
  why: string
  // options are the choices of the decision it waits on, numbered from 1, and recommended the one recommended.
  options: { option: number; label: string }[]
  recommended: number
  // ended is when it ended, in milliseconds; 0 while it has not.
  ended: number
  // minute is the minute kamar was last asked of it, so the card of a running task redraws its time.
  minute: number
}

// KamarPull is a pull request waiting for a merge, as the panel lists it.
export type KamarPull = {
  pull: string
  title: string
  url: string
  // summary is the first line of its brief, and risks its high risks, none on one kamar's reviewer approved.
  summary: string
  risks: string[]
  state: string
}

// KamarPanel is what kamar's panel draws, as the mod last read it from kamar.
export type KamarPanel = {
  // error is why kamar could not be read, the last time it could not.
  error: string
  waiting: KamarTask[]
  // mine are the tasks this conversation queued or follows that are queued or run; running the others that run.
  mine: KamarTask[]
  running: KamarTask[]
  queued: number
  done: KamarTask[]
  pulls: KamarPull[]
  openPulls: number
  // paused says the queue is paused, by hand or while kamar updates itself.
  paused: boolean
  // held is the window of the plan that holds the queue, while one does, and how much of it is used, in percent.
  held: { window: 'five_hour' | 'week'; percent: number } | null
  releases: { repo: string; name: string; at: number }[]
  projects: string[]
}

// KamarView is how the person left the panel: its tab, the waiting task and the pull request they opened, whether what
// was done today is unfolded, and the project it shows, empty for all; the task of this conversation they opened, the
// waiting task they chose to answer in their own words, and whether they asked for all the pull requests.
export type KamarView = {
  tab: 'now' | 'activity'
  open: string
  pull: string
  doneOpen: boolean
  project: string
  task: string
  typing: string
  allPulls: boolean
}

declare module 'claude-code' {
  interface PluginState {
    kamar: {
      counts: Shaped<KamarCounts | null>
      // task is each task's latest state, by its id, as the mod last read it.
      task: StateFamily<Shaped<KamarTask | null>>
      panel: Shaped<KamarPanel | null>
      view: Shaped<KamarView>
    }
  }
}
