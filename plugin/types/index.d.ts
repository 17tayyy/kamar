// kamar's mod for the Claude Code app: the values it keeps in $.state.

// KamarCounts is how many of kamar's tasks wait for the user and how many run, as kamar feed last said.
export type KamarCounts = { waiting: number; running: number }

declare module 'claude-code' {
  interface PluginState {
    kamar: { counts: Shaped<KamarCounts | null> }
  }
}
