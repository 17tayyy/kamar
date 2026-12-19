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
  // position is its place in the backlog, startsAlone whether it starts on its own, and after the tasks it goes after.
  position: number
  startsAlone: boolean
  after: string[]
  // ahead is how many tasks are queued before it, when kamar said.
  ahead: number
  question: string
  secret: string
  why: string
  // minute is the minute kamar was last asked of it, so the card of a running task redraws its time.
  minute: number
}

declare module 'claude-code' {
  interface PluginState {
    kamar: {
      counts: Shaped<KamarCounts | null>
      // task is each task's latest state, by its id, as the mod last read it.
      task: StateFamily<Shaped<KamarTask | null>>
    }
  }
}
