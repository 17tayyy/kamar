// The cards kamar's mod draws under kamar's tools in the transcript:
//   - a task's card under the tools that queue, start, read or change a task: its state, what it asks, its repository
//     and where it stands, with a button to start it from the backlog and a link to its pull request;
//   - the same card alive while the task is queued or runs: it reads the task again every few seconds, and shows its
//     round's steps and how far along they are;
//   - a pull request's card under get_pull: its size, its open decisions and the button to go through them;
//   - one line under status, list_tasks and list_pulls, and nothing under the rest.
// They go under the call's own row, or under the one line of the group the transcript folds the call into.
import { atom, read, update } from 'claude-code'
import type { ElementTable, EngineInterface, RenderSurface } from 'claude-code'

import type { KamarTask } from '../types'
import { lang } from './words'
import type { Words } from './words'

// A kamar tool as the engine names it: mcp__plugin_kamar_kamar__get_task for the plugin's server, mcp__kamar__get_task
// for a server the person added by hand. The middle is the server, as $.mcp.call takes it.
const TOOL = /^mcp__((?:plugin_kamar_)?kamar)__([a-z_]+)$/

export type KamarTool = { server: string; name: string }

// ToolCall is a tool's call as the transcript draws it: in a row of its own or folded into a group's line.
export type ToolCall = {
  tool: string
  input: unknown
  output?: unknown
  isRunning: boolean
  isErrored: boolean
  isInterrupted: boolean
}

export function kamarTool(tool: string): KamarTool | null {
  const m = TOOL.exec(tool)
  return m ? { server: m[1]!, name: m[2]! } : null
}

// The tools whose call is about one task, which its card shows.
const TASK_TOOLS = new Set([
  'add_task',
  'start_task',
  'get_task',
  'answer_task',
  'cancel_task',
  'edit_task',
  'set_start',
  'unqueue_task',
  'set_machine',
  'publish_task',
])

// The states a task leaves on its own, while its card keeps reading it.
const LIVE = new Set(['queued', 'running'])

// The steps of a task's round, in order, as its phase names them.
const PHASES = ['setup', 'work', 'gates', 'try', 'review']

type Json = Record<string, unknown>

export function obj(v: unknown): Json {
  return v && typeof v === 'object' && !Array.isArray(v) ? (v as Json) : {}
}

export function str(v: unknown): string {
  return typeof v === 'string' ? v : ''
}

export function num(v: unknown): number {
  return typeof v === 'number' && Number.isFinite(v) ? v : 0
}

export function list(v: unknown): unknown[] {
  return Array.isArray(v) ? v : []
}

// payload is the JSON a kamar tool answered, from its result as the transcript keeps it: the MCP result, its content
// blocks, the text of the last one, or that JSON already read.
export function payload(output: unknown): unknown {
  let v = output
  if (v && typeof v === 'object' && !Array.isArray(v) && Array.isArray((v as Json).content)) {
    v = (v as Json).content
  }
  if (Array.isArray(v)) {
    const texts = v.filter(b => obj(b).type === 'text' && typeof obj(b).text === 'string')
    if (texts.length === 0) {
      return v
    }
    v = obj(texts[texts.length - 1]).text
  }
  if (typeof v === 'string') {
    try {
      return JSON.parse(v) as unknown
    } catch {
      return null
    }
  }
  return v ?? null
}

// taskOf is the task a kamar tool's call is about, from its input and what it answered; null when it names none.
export function taskOf(input: unknown, answer: unknown, minute = 0): KamarTask | null {
  const i = obj(input)
  const a = obj(answer)
  const id = str(a.id) || str(i.id)
  if (!id) {
    return null
  }
  const started = Date.parse(str(a.started))
  const ended = Date.parse(str(a.ended))
  const decision = obj(a.decision)
  return {
    id,
    state: str(a.state),
    repo: str(a.repo) || str(i.repo),
    task: str(a.task) || str(i.task),
    pr: str(a.pr) || str(a.url),
    prState: str(a.pr_state),
    round: num(a.round),
    phase: str(a.phase),
    started: Number.isFinite(started) ? started : 0,
    machine: str(a.machine),
    startsAlone: a.starts_alone === true,
    after: list(a.after).filter((x): x is string => typeof x === 'string'),
    ahead: num(a.queued_ahead),
    question: str(a.question),
    secret: str(a.secret),
    why: str(a.why),
    options: list(decision.options)
      .map(o => ({ option: num(obj(o).option), label: str(obj(o).label) }))
      .filter(o => o.option > 0 && o.label !== ''),
    recommended: num(decision.recommended),
    ended: Number.isFinite(ended) ? ended : 0,
    minute,
  }
}

// TASK is each task's latest state, by its id, as the mod last read it from kamar.
const TASK = { plugin: 'kamar', key: 'task' } as const

// tracked are the tasks whose cards are drawn and may still change, with the server to ask of each; given up are the
// ones kamar would not say, which are not asked again.
const tracked = new Map<string, string>()
const givenUp = new Set<string>()
let wake: (() => void) | undefined

function track(id: string, server: string) {
  if (!tracked.has(id) && !givenUp.has(id)) {
    tracked.set(id, server)
    wake?.()
  }
}

// readTask asks kamar where a task stands now and keeps it for its cards, which redraw. It goes on reading it only
// while it is queued or runs.
// A card gives up on its task only when kamar says it has no such task. Any other failure, such as kamar's server
// restarting or the network dropping, leaves the task followed, and it is read again on the next round.
const GONE = /no such task/i

export async function readTask($: EngineInterface, id: string, server: string): Promise<void> {
  let now: KamarTask | null
  try {
    const r = await $.mcp.call(server, 'get_task', { id, short: true })
    if (r.isError) {
      const why = String(obj(r.content[0]).text ?? '')
      if (GONE.test(why)) {
        tracked.delete(id)
        givenUp.add(id)
        return
      }
      $.ui.log(`kamar card of ${id}: ${why}`, { to: 'debug' })
      return
    }
    now = taskOf({ id }, payload(r), Math.floor((await $.clock.now()) / 60_000))
  } catch (err) {
    $.ui.log(`kamar card of ${id}: ${String(err)}`, { to: 'debug' })
    return
  }
  if (!now) {
    $.ui.log(`kamar card of ${id}: kamar's answer has no task`, { to: 'debug' })
    return
  }
  if (LIVE.has(now.state)) {
    // A task that comes alive, such as one of the backlog the person just started, wakes the loop that follows it.
    track(id, server)
  } else {
    tracked.delete(id)
  }
  // Only a change is written, so a card redraws when its task moved, or each minute while it runs.
  const ref = atom({ ...TASK, id }, null as KamarTask | null, { shape: 'task-3' })
  if (JSON.stringify(await read($, ref)) !== JSON.stringify(now)) {
    const kept = now
    await update($, ref, () => kept)
  }
}

// followCards reads again, every ten seconds, each task whose card is drawn while it may change, for as long as the
// mod is loaded.
export async function followCards($: EngineInterface): Promise<void> {
  for (;;) {
    if (tracked.size === 0) {
      await new Promise<void>(resolve => {
        wake = resolve
      })
      wake = undefined
    }
    for (const [id, server] of [...tracked]) {
      await readTask($, id, server)
    }
    await $.clock.sleep(10_000)
  }
}

// startNow starts a task of the backlog, as the person asked by pressing its card's button, and reads it again.
export async function startNow($: EngineInterface, id: string, server: string): Promise<void> {
  try {
    const r = await $.mcp.call(server, 'start_task', { id })
    if (r.isError) {
      $.ui.toast(String(obj(r.content[0]).text ?? 'kamar could not start the task'), { timeoutMs: 8000 })
      return
    }
  } catch (err) {
    $.ui.toast(String(err), { timeoutMs: 8000 })
    return
  }
  givenUp.delete(id)
  track(id, server)
  await readTask($, id, server)
}

// drawable is a surface's table with no Svg on the terminal, which draws nothing for one: the engine fills each table
// with the elements of every surface, so the table alone does not say it.
export function drawable(ui: ElementTable, surface: RenderSurface): ElementTable {
  if (surface !== 'terminal' || !('Svg' in ui)) {
    return ui
  }
  const { Svg: _, ...rest } = ui
  return rest as ElementTable<'terminal'>
}

// The marks of a task's state, and of a pull request, drawn as an Svg where the surface has one and as a letter on the
// terminal.
type Mark = 'queued' | 'running' | 'done' | 'waiting' | 'stopped' | 'cancelled' | 'pull'

const GRAY = '#8A8A8A'

function svg(mark: Mark, size: number): string {
  const body: Record<Mark, string> = {
    queued: `<circle cx="8" cy="8" r="6" fill="none" stroke="${GRAY}" stroke-width="1.6" stroke-dasharray="2.4 2.2"/>`,
    running:
      `<circle cx="8" cy="8" r="6" fill="none" stroke="${GRAY}" stroke-opacity=".35" stroke-width="1.8"/>` +
      '<path d="M8 2a6 6 0 0 1 6 6" fill="none" stroke="#D97757" stroke-width="1.8" stroke-linecap="round"/>',
    done:
      '<circle cx="8" cy="8" r="7" fill="#3F9C5A"/>' +
      '<path d="M5 8.2l2 2 4-4.2" fill="none" stroke="#fff" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>',
    waiting:
      '<circle cx="8" cy="8" r="7" fill="#C27C0E"/><path d="M8 4.6v4" stroke="#fff" stroke-width="1.8" stroke-linecap="round"/>' +
      '<circle cx="8" cy="11.3" r="1" fill="#fff"/>',
    stopped:
      '<circle cx="8" cy="8" r="7" fill="#D14B4B"/>' +
      '<path d="M5.6 5.6l4.8 4.8M10.4 5.6l-4.8 4.8" stroke="#fff" stroke-width="1.8" stroke-linecap="round"/>',
    cancelled: `<circle cx="8" cy="8" r="6" fill="none" stroke="${GRAY}" stroke-width="1.6"/><path d="M4 12L12 4" stroke="${GRAY}" stroke-width="1.6"/>`,
    pull:
      '<g fill="none" stroke="#3F9C5A" stroke-width="1.5" stroke-linecap="round"><circle cx="4.5" cy="3.5" r="1.7"/>' +
      '<circle cx="4.5" cy="12.5" r="1.7"/><circle cx="11.5" cy="12.5" r="1.7"/><path d="M4.5 5.2v5.6M11.5 10.8V7.5a2.5 2.5 0 0 0-2.5-2.5H7"/></g>',
  }
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 16 16">${body[mark]}</svg>`
}

const LETTER: Record<Mark, [string, string]> = {
  queued: ['○', 'subtle'],
  running: ['◐', 'claude'],
  done: ['✓', 'success'],
  waiting: ['!', 'warning'],
  stopped: ['✕', 'error'],
  cancelled: ['–', 'subtle'],
  pull: ['⎇', 'success'],
}

export function mark(ui: ElementTable, m: Mark, size = 16) {
  if ('Svg' in ui && ui.Svg) {
    return <ui.Svg source={svg(m, size)} alt="" />
  }
  const [letter, color] = LETTER[m]
  // The box keeps the letter's column in a row too long for its place, which would shrink it to nothing.
  return (
    <ui.Box flexShrink={0}>
      <ui.Text color={color}>{letter}</ui.Text>
    </ui.Box>
  )
}

export function markOf(state: string): Mark {
  switch (state) {
    case 'running':
    case 'done':
    case 'waiting':
    case 'cancelled':
      return state
    case 'failed':
    case 'not_done':
    case 'needs_human':
      return 'stopped'
    default:
      return 'queued'
  }
}

export function tone(state: string): string {
  switch (state) {
    case 'running':
      return 'claude'
    case 'done':
      return 'success'
    case 'waiting':
      return 'warning'
    case 'failed':
    case 'not_done':
    case 'needs_human':
      return 'error'
    default:
      return 'subtle'
  }
}

// cut keeps the first line of a text, and cuts it at n characters.
export function cut(text: string, n: number): string {
  const line = text.split('\n')[0]!.trim()
  return line.length > n ? `${line.slice(0, n - 1)}…` : line
}

// short names a pull request by its repository and number: https://github.com/acme/api/pull/7 is api#7.
export function short(pr: string): string {
  const m = /\/([^/]+)\/pull\/(\d+)\/?$/.exec(pr)
  return m ? `${m[1]}#${m[2]}` : pr
}

function machineOf(m: string, w: Words): string {
  return m === '' ? w.server : m === 'any' ? w.anyMachine : m
}

// where says where a task stands, in a line under its title.
export function where(t: KamarTask, w: Words, now: number): string {
  let parts: string[]
  switch (t.state) {
    case 'backlog':
      parts = [
        t.repo,
        t.after.length > 0 ? w.after(t.after.map(id => id.slice(0, 8)).join(', ')) : '',
        t.startsAlone ? w.alone : w.byYou,
      ]
      break
    case 'queued':
      parts = [t.repo, t.ahead > 0 ? w.ahead(t.ahead) : '', machineOf(t.machine, w)]
      break
    case 'running':
      parts = [
        t.round > 0 ? w.round(t.round) : t.repo,
        machineOf(t.machine, w),
        t.started > 0 ? w.minutes(Math.max(0, Math.floor((now - t.started) / 60_000))) : '',
      ]
      break
    case 'waiting':
      parts = [t.repo, t.secret ? w.secret(t.secret) : cut(t.question, 120)]
      break
    case 'done':
      parts = [t.repo, t.pr ? short(t.pr) + (w.pull[t.prState] ? ` · ${w.pull[t.prState]!.toLowerCase()}` : '') : '']
      break
    default:
      parts = [t.repo, cut(t.why, 120)]
  }
  return parts.filter(Boolean).join(' · ')
}

// FRAME is a card's border where the card draws its own; on mobile the Box that holds the tool's row and the card
// carries the border instead, which the app draws as a card under the row.
const FRAME = { borderStyle: 'round', borderColor: 'promptBorder', paddingX: 'md', paddingY: 'sm' } as const

function frame(surface: RenderSurface) {
  return surface === 'mobile' ? {} : FRAME
}

// keyOf names a card's button, apart from the same button of another card in the same tree when the card has an id.
function keyOf(button: string, id: string): string {
  return id ? `${button}-${id}` : button
}

// steps draws the round of a running task: each step, done, under way or to come, and a bar of how far it is.
export function steps(ui: ElementTable, t: KamarTask, w: Words) {
  const at = PHASES.indexOf(t.phase)
  if (at < 0) {
    return null
  }
  const { Box, Text } = ui
  return (
    <Box flexDirection="column" gap="xs">
      <Box flexDirection="row" flexWrap="wrap" columnGap="md" rowGap="xs">
        {PHASES.map((p, i) => (
          <Box key={p} flexDirection="row" gap="xs" alignItems="center">
            {mark(ui, i < at ? 'done' : i === at ? 'running' : 'queued', 12)}
            <Text size="footnote" dimColor={i > at}>
              {w.phase[p] ?? p}
            </Text>
          </Box>
        ))}
      </Box>
      {'Progress' in ui && ui.Progress ? (
        <ui.Progress
          label={w.phase[t.phase] ?? t.phase}
          value={at + 0.5}
          max={PHASES.length}
          valueText={w.step(at + 1, PHASES.length)}
          color="claude"
        />
      ) : null}
    </Box>
  )
}

// taskCard draws a task's card: its mark, what it asks, where it stands and its state; its steps while it runs; and a
// button to start it from the backlog, or the link to its pull request. id, when given, tells its button from those of the
// other cards of its group.
export function taskCard(ui: ElementTable, surface: RenderSurface, t: KamarTask, w: Words, now: number, start: () => void, id = '') {
  const { Box, Text, Button, Link } = ui
  const sub = where(t, w, now)
  const label = w.state[t.state]
  return (
    <Box {...frame(surface)} flexDirection="column" gap="sm">
      <Box flexDirection="row" gap="sm" alignItems="flex-start">
        {mark(ui, markOf(t.state))}
        <Box flexDirection="column" flexGrow={1} flexShrink={1}>
          <Text weight="medium" maxLines={2}>
            {cut(t.task, 140) || t.id}
          </Text>
          {sub ? (
            <Text dimColor size="footnote">
              {sub}
            </Text>
          ) : null}
        </Box>
        {label && surface !== 'mobile' ? (
          <Text size="footnote" color={tone(t.state)}>
            {label}
          </Text>
        ) : null}
      </Box>
      {t.state === 'running' ? steps(ui, t, w) : null}
      {t.state === 'backlog' ? (
        <Box flexDirection="row" gap="md">
          <Button key={keyOf('start', id)} label={w.startNow} onPress={start} />
        </Box>
      ) : t.pr ? (
        <Box flexDirection="row" gap="md">
          <Link href={t.pr}>{w.seePR}</Link>
        </Box>
      ) : null}
    </Box>
  )
}

// pullCard draws a pull request's card: its title, size, open decisions and overlaps, the button to go through its
// decisions and the link to it. id is as in taskCard.
export function pullCard(ui: ElementTable, surface: RenderSurface, p: Json, w: Words, decide: () => void, id = '') {
  const { Box, Text, Button, Link } = ui
  const name = str(p.pull).replace(/^[^/]+\//, '')
  const open = list(p.decisions).filter(d => obj(d).open === true).length
  const overlaps = list(p.overlaps_with).length
  const auto = obj(p.automerge)
  const alone = auto.ready === true && str(auto.mode) !== '' && str(auto.mode) !== 'off'
  const state = w.pull[str(p.state)]
  const sub = [name, `+${num(p.additions)} −${num(p.deletions)}`, w.files(num(p.files))].join(' · ')
  return (
    <Box {...frame(surface)} flexDirection="column" gap="sm">
      <Box flexDirection="row" gap="sm" alignItems="flex-start">
        {mark(ui, 'pull')}
        <Box flexDirection="column" flexGrow={1} flexShrink={1}>
          <Text weight="medium" maxLines={3}>
            {str(p.title) || name}
          </Text>
          <Text dimColor size="footnote">
            {sub}
          </Text>
        </Box>
        {state && surface !== 'mobile' ? (
          <Text size="footnote" dimColor>
            {state}
          </Text>
        ) : null}
      </Box>
      {open > 0 || overlaps > 0 || alone ? (
        <Box flexDirection="row" flexWrap="wrap" gap="sm">
          {open > 0 ? (
            <Text size="footnote" color="warning">
              {w.decisions(open)}
            </Text>
          ) : null}
          {overlaps > 0 ? (
            <Text size="footnote" dimColor>
              {w.overlaps(overlaps)}
            </Text>
          ) : null}
          {alone ? (
            <Text size="footnote" color="success">
              {w.mergesAlone}
            </Text>
          ) : null}
        </Box>
      ) : null}
      <Box flexDirection="row" gap="md" alignItems="center">
        {open > 0 ? <Button key={keyOf('decide', id)} label={w.decide} variant="primary" onPress={decide} /> : null}
        {str(p.url) ? <Link href={str(p.url)}>{w.open}</Link> : null}
      </Box>
    </Box>
  )
}

// lineOf is the one line under kamar's tools that only answer: what waits and runs, or how many tasks or pull requests
// came; empty under the rest.
export function lineOf(name: string, answer: unknown, w: Words): { line: string; waits: boolean } | null {
  const counted = (tasks: unknown[]) => {
    const waiting = tasks.filter(t => obj(t).state === 'waiting').length
    const running = tasks.filter(t => obj(t).state === 'running').length
    return [waiting > 0 ? w.waiting(waiting) : '', running > 0 ? w.running(running) : ''].filter(Boolean)
  }
  switch (name) {
    case 'status': {
      const s = obj(answer)
      const waiting = list(s.waiting_for_user).length
      const running = list(s.running).length
      return {
        line: [waiting > 0 ? w.waiting(waiting) : w.nothingWaits, running > 0 ? w.running(running) : ''].filter(Boolean).join(' · '),
        waits: waiting > 0,
      }
    }
    case 'list_tasks': {
      const tasks = list(answer)
      return { line: [w.tasks(tasks.length), ...counted(tasks)].join(' · '), waits: tasks.some(t => obj(t).state === 'waiting') }
    }
    case 'list_pulls':
      return { line: w.pulls(list(answer).length), waits: false }
    default:
      return null
  }
}

// Shown is what goes under a call of a kamar tool: a card, or a line.
export type Shown = { body: ReturnType<typeof taskCard>; card: boolean }

// cardOf draws what goes under a call of a kamar tool that ended well, or null for nothing. Under a task's tool it reads
// the task again the first time its card is drawn on screen, and from then on while it is queued or runs.
export async function cardOf(
  $: EngineInterface,
  call: ToolCall,
  onScreen: boolean,
  ui: ElementTable,
  surface: RenderSurface,
  id = '',
): Promise<Shown | null> {
  const at = kamarTool(call.tool)
  if (!at || call.isRunning || call.isErrored || call.isInterrupted) {
    return null
  }
  const w = lang.words
  const answer = payload(call.output)
  if (TASK_TOOLS.has(at.name)) {
    const said = taskOf(call.input, answer)
    if (!said) {
      return null
    }
    const kept = await read($, atom({ ...TASK, id: said.id }, null as KamarTask | null, { shape: 'task-3' }))
    const t = kept ?? said
    if (onScreen && (!kept || LIVE.has(kept.state))) {
      track(said.id, at.server)
    }
    const start = () => void startNow($, said.id, at.server)
    return { body: taskCard(ui, surface, t, w, await $.clock.now(), start, id), card: true }
  }
  if (at.name === 'get_pull') {
    const p = obj(answer)
    if (!str(p.pull) && !str(p.title)) {
      return null
    }
    const name = str(p.pull).replace(/^[^/]+\//, '')
    const decide = () =>
      $.prompt.submit({ text: w.decideAsk(name), asUser: true, consent: 'Pressed Decide on the card of a pull request of kamar' })
    return { body: pullCard(ui, surface, p, w, decide, id), card: true }
  }
  const l = lineOf(at.name, answer, w)
  if (!l) {
    return null
  }
  const { Box, Text } = ui
  const body = (
    <Box flexDirection="row" gap="sm" alignItems="center">
      {mark(ui, l.waits ? 'waiting' : 'done', 14)}
      <Text dimColor size="footnote">
        {l.line}
      </Text>
    </Box>
  )
  return { body, card: false }
}

// under draws a row of the transcript with what its calls of kamar's tools show below it. On mobile a card shares the
// row's border, which the app draws as a card under the row.
export function under(ui: ElementTable, surface: RenderSurface, row: JSX.Element, shown: Shown[]) {
  const { Box } = ui
  if (surface === 'mobile' && shown.some(s => s.card)) {
    return (
      <Box flexDirection="column" gap="sm" borderStyle="round">
        {row}
        {shown.map(s => s.body)}
      </Box>
    )
  }
  return (
    <Box flexDirection="column" gap="xs">
      {row}
      {shown.map(s => s.body)}
    </Box>
  )
}
