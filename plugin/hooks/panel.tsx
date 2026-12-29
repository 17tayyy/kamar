// kamar's panel in the Claude Code app, beside the chat: one quiet list with air between its rows, each row one line.
// "Now" shows what waits for the person, the first one open with the answer right there; what runs, this
// conversation's tasks first with a thin bar of how far their round is; the three newest pull requests, and all of them
// on asking; and what was done today, folded. "Activity" lists what happened in the last day. Whatever the person opens
// unfolds where it is, with no frame around it. A filter keeps one project, remembered for the folder. Minimized, it is
// a small card of what waits.
// Each part shows only while it has something. The panel reads kamar while it is shown: every fifteen seconds, and at
// once when kamar feed says something changed or the person acts in it.
import { atom, read, update } from 'claude-code'
import type { ElementTable, EngineInterface, RenderSurface } from 'claude-code'

import type { KamarPanel, KamarPull, KamarTask, KamarView } from '../types'
import { cut, list, mark, markOf, num, obj, payload, steps, str, taskOf, where } from './cards'
import { lang } from './words'
import type { Words } from './words'

export const PANE = 'kamar'

// panel is what the panel draws, as the mod last read it; null until it has.
const panel = atom({ plugin: 'kamar', key: 'panel' } as const, null as KamarPanel | null, { shape: 'panel-1' })

// view is how the person left the panel.
const view = atom(
  { plugin: 'kamar', key: 'view' } as const,
  { tab: 'now', open: '', pull: '', doneOpen: false, project: '', task: '', typing: '', allPulls: false } as KamarView,
  { shape: 'view-2' },
)

// The pull requests the panel lists before the person asks for all of them.
const FEW_PULLS = 3

// The steps of a task's round, in order, as its phase names them.
const PHASES = ['setup', 'work', 'gates', 'try', 'review']

// The names kamar's MCP server may have: the plugin's, or one the person added by hand. server is the one that
// answered.
const SERVERS = ['plugin_kamar_kamar', 'kamar']
let server = ''

// folder is the session's folder, which the project filter is remembered for.
let folder = ''

// known are all of kamar's projects. A status of one project names only that project's repositories, so the list comes
// from a status of all of them: the panel's own when it shows all, or one more call when it shows one.
let known: string[] = []

let wake: (() => void) | undefined

// pokePanel has the panel read kamar again now, if it is shown.
export function pokePanel() {
  wake?.()
}

// call calls one of kamar's tools and answers what it said, or throws what it answered when it refused.
async function call($: EngineInterface, tool: string, args: Record<string, unknown>): Promise<unknown> {
  let failure: unknown = new Error('no kamar MCP server')
  for (const s of server ? [server] : SERVERS) {
    let r
    try {
      r = await $.mcp.call(s, tool, args)
    } catch (err) {
      failure = err
      continue
    }
    server = s
    if (r.isError) {
      throw new Error(str(obj(r.content[0]).text) || `${tool} failed`)
    }
    return payload(r)
  }
  throw failure
}

// pullsOf are the pull requests of a list of kamar's, as the panel lists them.
export function pullsOf(v: unknown): KamarPull[] {
  return list(v).map(x => {
    const p = obj(x)
    const brief = obj(p.brief)
    return {
      pull: str(p.pull),
      title: str(p.title),
      url: str(p.url),
      summary: cut(str(brief.summary), 300),
      risks: list(brief.high_risks).map(str).filter(Boolean),
      state: str(p.state),
    }
  })
}

// panelOf is what the panel draws, from what kamar's status said and this conversation's active tasks.
export function panelOf(status: unknown, mine: unknown, now: number): KamarPanel {
  const s = obj(status)
  const tasks = (v: unknown) => list(v).flatMap(t => taskOf({}, t) ?? [])
  const ours = tasks(mine).filter(t => t.state === 'running' || t.state === 'queued')
  const isOurs = new Set(ours.map(t => t.id))
  const pending = obj(s.pending_merge)
  const pulls = pullsOf(pending.newest)
  const day = 24 * 60 * 60_000
  return {
    error: '',
    waiting: tasks(s.waiting_for_user),
    mine: ours,
    running: tasks(s.running).filter(t => !isOurs.has(t.id)),
    queued: list(s.queued).filter(t => !isOurs.has(str(obj(t).id))).length,
    done: tasks(s.ended_last_day).sort((a, b) => b.ended - a.ended),
    pulls,
    openPulls: num(pending.open) || pulls.length,
    paused: str(s.queue_paused_since) !== '',
    held: heldBy(obj(s.plan), now),
    releases: list(s.latest_releases)
      .map(v => ({ repo: str(obj(v).repo), name: str(obj(v).name), at: Date.parse(str(obj(v).at)) }))
      .filter(r => Number.isFinite(r.at) && now - r.at < day)
      .sort((a, b) => b.at - a.at),
    projects: projectsOf(s),
  }
}

function projectsOf(status: Record<string, unknown>): string[] {
  return [...new Set(list(status.repos).map(r => str(obj(r).project)).filter(Boolean))].sort()
}

// heldBy is the window of the plan that holds the queue, the five hours before the week as kamar weighs them, while
// one does.
function heldBy(plan: Record<string, unknown>, now: number): KamarPanel['held'] {
  const until = Date.parse(str(plan.held_until))
  if (!Number.isFinite(until) || until <= now) {
    return null
  }
  const five = num(plan.five_hour_pause_percent)
  if (five > 0 && num(plan.five_hour_used_percent) >= five) {
    return { window: 'five_hour', percent: num(plan.five_hour_used_percent) }
  }
  return { window: 'week', percent: num(plan.week_used_percent) }
}

// readPanel reads kamar for the panel and keeps what it said, written only when something changed. While the person
// asked for all the pull requests, it lists them whole, as status names only the newest.
export async function readPanel($: EngineInterface): Promise<void> {
  const { project, allPulls } = await read($, view)
  const scope = project ? { project } : {}
  let now: KamarPanel
  try {
    const status = await call($, 'status', scope)
    if (!project) {
      known = projectsOf(obj(status))
    } else if (known.length === 0) {
      known = projectsOf(obj(await call($, 'status', {})))
    }
    const mine = await call($, 'list_tasks', { followed: true, state: 'active', limit: 50 }).catch(() => [])
    now = { ...panelOf(status, mine, await $.clock.now()), projects: known }
    if (allPulls) {
      // list_pulls also lists the open pull requests of repositories kamar no longer has, which status leaves out.
      const repos = new Set(list(obj(status).repos).map(r => str(obj(r).repo)).filter(Boolean))
      const all = await call($, 'list_pulls', { ...scope, state: 'open', limit: 100 }).catch(() => null)
      if (Array.isArray(all)) {
        now.pulls = pullsOf(all).filter(p => repos.size === 0 || repos.has(p.pull.replace(/#.*$/, '')))
      }
    }
  } catch (err) {
    // A project kamar no longer has, remembered from an earlier session, gives way to all of them.
    if (project && /has no project named/.test(String(err))) {
      await choose($, '')
      return readPanel($)
    }
    const was = await read($, panel)
    now = { ...(was ?? panelOf({}, [], 0)), error: err instanceof Error ? err.message : String(err) }
  }
  if (JSON.stringify(await read($, panel)) !== JSON.stringify(now)) {
    const kept = now
    await update($, panel, () => kept)
  }
}

// followPanel reads kamar for the panel while it is shown, every fifteen seconds or when poked, for as long as the
// mod is loaded.
export async function followPanel($: EngineInterface): Promise<void> {
  for (;;) {
    const panes = await $.ui.panes()
    if (panes.some(p => p.id === PANE && p.isShown)) {
      await readPanel($)
    }
    await Promise.race([
      $.clock.sleep(15_000),
      new Promise<void>(resolve => {
        wake = resolve
      }),
    ])
    wake = undefined
  }
}

// rememberProject takes the project the session's folder last showed.
export async function rememberProject($: EngineInterface, cwd: string): Promise<void> {
  folder = cwd
  known = []
  const project = await $.store.get(`project:${cwd}`)
  if (typeof project === 'string' && project !== '') {
    await update($, view, v => ({ ...v, project }))
  }
}

// openPanel opens the panel, or closes it when open says so, and reads kamar for it.
export async function openPanel($: EngineInterface, open = true): Promise<void> {
  if (!open) {
    await $.ui.close({ id: PANE })
    return
  }
  await $.ui.open({ id: PANE, title: 'kamar' })
  pokePanel()
}

// isOpen says whether the panel is open.
export async function isOpen($: EngineInterface): Promise<boolean> {
  return (await $.ui.panes()).some(p => p.id === PANE)
}

async function choose($: EngineInterface, project: string) {
  await update($, view, v => ({ ...v, project, open: '', pull: '', allPulls: false }))
  if (folder) {
    await $.store.set(`project:${folder}`, project)
  }
  pokePanel()
}

async function answer($: EngineInterface, id: string, with_: { option: number } | { answer: string }) {
  try {
    await call($, 'answer_task', { id, ...with_ })
    $.ui.toast(lang.words.sent, { timeoutMs: 4000 })
    await update($, view, v => (v.typing === id ? { ...v, typing: '' } : v))
  } catch (err) {
    $.ui.toast(err instanceof Error ? err.message : String(err), { timeoutMs: 8000 })
  }
  pokePanel()
}

// tell sends what the person typed in a field to a task, when they typed something.
function tell($: EngineInterface, id: string, text: string) {
  if (text.trim()) {
    void answer($, id, { answer: text.trim() })
  }
}

// cleanTitle is a pull request's title as the panel shows it: without the kind of change of a conventional commit
// (fix(panel): …), and starting with a capital.
export function cleanTitle(title: string): string {
  const t = title.replace(/^(feat|fix|docs|chore|refactor|test|perf|build|ci|style|revert)(\([^)]*\))?!?:\s+/i, '').trim()
  return t ? t.charAt(0).toLocaleUpperCase() + t.slice(1) : title
}

// The panel's own quiet marks, gray: a pull request, what was done, and the chevron of what folds.
type Quiet = 'pull' | 'done' | 'right' | 'down'

const GRAY = '#8A8A8A'

function quietSvg(q: Quiet, size: number): string {
  const body: Record<Quiet, string> = {
    pull:
      `<g fill="none" stroke="${GRAY}" stroke-width="1.5" stroke-linecap="round"><circle cx="4.5" cy="3.5" r="1.7"/>` +
      '<circle cx="4.5" cy="12.5" r="1.7"/><circle cx="11.5" cy="12.5" r="1.7"/><path d="M4.5 5.2v5.6M11.5 10.8V7.5a2.5 2.5 0 0 0-2.5-2.5H7"/></g>',
    done:
      `<circle cx="8" cy="8" r="7" fill="${GRAY}"/>` +
      '<path d="M5 8.2l2 2 4-4.2" fill="none" stroke="#fff" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>',
    right: `<path d="M6 4l4 4-4 4" fill="none" stroke="${GRAY}" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/>`,
    down: `<path d="M4 6l4 4 4-4" fill="none" stroke="${GRAY}" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/>`,
  }
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 16 16">${body[q]}</svg>`
}

const QUIET_LETTER: Record<Quiet, string> = { pull: '⎇', done: '✓', right: '›', down: '⌄' }

function quiet(ui: ElementTable, q: Quiet, size = 16) {
  if ('Svg' in ui && ui.Svg) {
    return <ui.Svg source={quietSvg(q, size)} alt="" />
  }
  return (
    <ui.Box flexShrink={0}>
      <ui.Text dimColor>{QUIET_LETTER[q]}</ui.Text>
    </ui.Box>
  )
}

// section draws a part's title and its count, small and dim.
function section(ui: ElementTable, title: string, count: string) {
  const { Box, Text } = ui
  return (
    <Box flexDirection="row" justifyContent="space-between">
      <Text size="footnote" dimColor weight="medium">
        {title}
      </Text>
      <Text size="footnote" dimColor tabular>
        {count}
      </Text>
    </Box>
  )
}

// right draws what goes at the right of a row: a dim word or number, and a chevron when the row folds.
function right(ui: ElementTable, text: string, fold?: 'right' | 'down') {
  const { Box, Text } = ui
  if (!text && !fold) {
    return null
  }
  return (
    <Box flexDirection="row" gap="xs" alignItems="center" flexShrink={0}>
      {text ? (
        <Text size="footnote" dimColor tabular>
          {text}
        </Text>
      ) : null}
      {fold ? quiet(ui, fold, 14) : null}
    </Box>
  )
}

// row draws one line of a list: its mark, its title cut to one line, and a word at its right; pressable when it opens.
function row(ui: ElementTable, key: string, m: JSX.Element, title: string, at: JSX.Element | null, press?: () => void) {
  const { Box, Text, Button } = ui
  const body = (
    <Box flexDirection="row" gap="sm" alignItems="center" paddingY="sm">
      {m}
      <Box flexDirection="column" flexGrow={1} flexShrink={1}>
        <Text maxLines={1}>{title}</Text>
      </Box>
      {at}
    </Box>
  )
  return press ? (
    <Button key={key} plain onPress={press}>
      {body}
    </Button>
  ) : (
    <Box key={key}>{body}</Box>
  )
}

// ghost draws a small dim button that reads as a word, such as "See all 21".
function ghost(ui: ElementTable, key: string, label: string, press: () => void) {
  const { Box, Button, Text } = ui
  return (
    <Button key={key} plain label={label} onPress={press}>
      <Box paddingY="xs">
        <Text size="footnote" dimColor>
          {label}
        </Text>
      </Box>
    </Button>
  )
}

// opened lays out a row that unfolded: its mark, and beside it what it holds, each part under the one before, so all
// of it starts where the row's title starts. The row's own key stays for the Button that folds it again.
function opened(ui: ElementTable, key: string, m: JSX.Element, parts: (JSX.Element | null)[]) {
  const { Box } = ui
  return (
    <Box key={`${key}-open`} flexDirection="row" gap="sm" alignItems="flex-start" paddingY="sm">
      {m}
      <Box flexDirection="column" gap="sm" flexGrow={1} flexShrink={1}>
        {parts}
      </Box>
    </Box>
  )
}

// headline draws an opened row's first line: its title, and a word at its right.
function headline(ui: ElementTable, title: string, word: string, lines = 2) {
  const { Box, Text } = ui
  return (
    <Box flexDirection="row" gap="sm" alignItems="flex-start">
      <Box flexGrow={1} flexShrink={1}>
        <Text weight="medium" maxLines={lines}>
          {title}
        </Text>
      </Box>
      {word ? (
        <Box flexShrink={0}>
          <Text size="footnote" dimColor>
            {word}
          </Text>
        </Box>
      ) : null}
    </Box>
  )
}

function minutes(t: KamarTask, now: number, w: Words): string {
  return t.started > 0 ? w.minutes(Math.max(0, Math.floor((now - t.started) / 60_000))) : ''
}

// level draws a thin bar of how far a running task's round is; nothing on the terminal, where a row is too tall for it.
function level(ui: ElementTable, surface: RenderSurface, t: KamarTask) {
  const at = PHASES.indexOf(t.phase)
  if (t.state !== 'running' || at < 0 || surface === 'terminal') {
    return null
  }
  const { Box } = ui
  const percent = Math.round(((at + 0.5) / PHASES.length) * 100)
  return (
    <Box backgroundColor="promptBorder" height={0.3} width="100%">
      <Box backgroundColor="claude" height={0.3} width={`${percent}%`} />
    </Box>
  )
}

// waitingTask draws a task that waits for the person, opened: its question and the options to answer it right there,
// a word to answer in one's own words instead, or the secret it needs.
function waitingTask(ui: ElementTable, $: EngineInterface, t: KamarTask, v: KamarView, w: Words) {
  const { Box, Text, Button, Input } = ui
  const options = [...t.options].sort((a, b) => (a.option === t.recommended ? -1 : b.option === t.recommended ? 1 : 0))
  const field = (
    <Input
      key={`${t.id}-answer`}
      placeholder={w.yourAnswer}
      submitLabel={w.send}
      onSubmit={text => tell($, t.id, text)}
    />
  )
  let answerIt: JSX.Element | null = null
  if (t.secret) {
    answerIt = (
      <Text size="footnote" dimColor>
        {w.secretHow}
      </Text>
    )
  } else if (options.length === 0 || v.typing === t.id) {
    answerIt = field
  } else {
    answerIt = ghost(ui, `${t.id}-own`, w.ownWords, () => void update($, view, was => ({ ...was, typing: t.id })))
  }
  return opened(ui, t.id, mark(ui, 'waiting'), [
    headline(ui, cut(t.task, 140) || t.id, t.repo),
    <Text key={`${t.id}-ask`}>{t.secret ? w.secret(t.secret) : t.question}</Text>,
    options.length > 0 ? (
      <Box key={`${t.id}-options`} flexDirection="row" flexWrap="wrap" gap="sm">
        {options.map(o => (
          <Button
            key={`${t.id}-${o.option}`}
            label={o.label}
            variant={o.option === t.recommended ? 'primary' : 'secondary'}
            onPress={() => void answer($, t.id, { option: o.option })}
          />
        ))}
      </Box>
    ) : null,
    answerIt,
  ])
}

// runningTask draws a task that runs or waits in the queue: one line and, for this conversation's, a thin bar of its
// round. A task of this conversation opens to where it stands, its steps, and a field to tell its agent something
// without stopping it.
function runningTask(ui: ElementTable, surface: RenderSurface, $: EngineInterface, t: KamarTask, v: KamarView, w: Words, now: number, ours: boolean) {
  const { Box, Button, Input, Text } = ui
  const at = t.state === 'queued' ? (w.state.queued ?? '').toLowerCase() : minutes(t, now, w)
  const title = cut(t.task, 140) || t.id
  if (!ours) {
    return row(ui, t.id, mark(ui, markOf(t.state)), title, right(ui, at))
  }
  const toggle = () => void update($, view, was => ({ ...was, task: was.task === t.id ? '' : t.id }))
  if (v.task !== t.id) {
    return (
      <Button key={t.id} plain onPress={toggle}>
        <Box flexDirection="row" gap="sm" alignItems="flex-start" paddingY="sm">
          {mark(ui, markOf(t.state))}
          <Box flexDirection="column" gap="sm" flexGrow={1} flexShrink={1}>
            <Box flexDirection="row" gap="sm" alignItems="center">
              <Box flexGrow={1} flexShrink={1}>
                <Text maxLines={1}>{title}</Text>
              </Box>
              {right(ui, at)}
            </Box>
            {level(ui, surface, t)}
          </Box>
        </Box>
      </Button>
    )
  }
  return opened(ui, t.id, mark(ui, markOf(t.state)), [
    <Button key={t.id} plain onPress={toggle}>
      {headline(ui, title, at)}
    </Button>,
    <Text key={`${t.id}-where`} size="footnote" dimColor>
      {[t.repo, where(t, w, now)].filter(Boolean).join(' · ')}
    </Text>,
    t.state === 'running' ? steps(ui, t, w) : null,
    <Input key={`${t.id}-tell`} placeholder={w.tell} submitLabel={w.send} onSubmit={text => tell($, t.id, text)} />,
  ])
}

// pullName is how a pull request is named at the right of its row: its number alone while all the listed ones are of
// one repository, else its repository and number.
function pullName(p: KamarPull, oneRepo: boolean): string {
  const name = p.pull.replace(/^[^/]+\//, '')
  return oneRepo ? name.replace(/^[^#]+/, '') : name
}

// pullRow draws a pull request waiting for a merge: a line, or, opened, its brief and what to do with it.
function pullRow(ui: ElementTable, $: EngineInterface, p: KamarPull, w: Words, isOpen: boolean, oneRepo: boolean) {
  const { Box, Text, Button, Link } = ui
  const name = p.pull.replace(/^[^/]+\//, '')
  const title = cleanTitle(p.title) || name
  const toggle = () => void update($, view, v => ({ ...v, pull: v.pull === p.pull ? '' : p.pull }))
  if (!isOpen) {
    return row(ui, p.pull, quiet(ui, 'pull'), title, right(ui, pullName(p, oneRepo)), toggle)
  }
  const state = (w.pull[p.state] ?? '').toLowerCase()
  return opened(ui, p.pull, quiet(ui, 'pull'), [
    <Button key={p.pull} plain onPress={toggle}>
      {headline(ui, title, '', 3)}
    </Button>,
    <Text key={`${p.pull}-name`} size="footnote" dimColor>
      {[name, state].filter(Boolean).join(' · ')}
    </Text>,
    p.summary ? <Text key={`${p.pull}-summary`}>{p.summary}</Text> : null,
    ...p.risks.map((r, i) => (
      <Text key={`${p.pull}-risk-${i}`} size="footnote" color="warning">
        {cut(r, 160)}
      </Text>
    )),
    <Box key={`${p.pull}-do`} flexDirection="row" gap="md" alignItems="center">
      <Button
        key={`${p.pull}-review`}
        label={w.review}
        variant="primary"
        onPress={() => $.prompt.submit({ text: w.reviewAsk(name), asUser: true, consent: "Pressed Review in the chat on kamar's panel" })}
      />
      {p.url ? <Link href={p.url}>{w.open}</Link> : null}
    </Box>,
  ])
}

// tab draws one of the panel's two tabs, a word: strong when it is the one shown, dim when not.
function tab(ui: ElementTable, $: EngineInterface, v: KamarView, id: KamarView['tab'], label: string) {
  const { Box, Button, Text } = ui
  const on = v.tab === id
  return (
    <Button key={`tab-${id}`} plain label={label} onPress={() => void update($, view, was => ({ ...was, tab: id }))}>
      <Box>
        <Text weight={on ? 'semibold' : 'regular'} dimColor={!on}>
          {label}
        </Text>
      </Box>
    </Button>
  )
}

// head draws the panel's head: its two tabs, and the project filter while kamar has more than one project.
function head(ui: ElementTable, $: EngineInterface, p: KamarPanel, v: KamarView, w: Words) {
  const { Box, Select } = ui
  return (
    <Box flexDirection="row" gap="lg" alignItems="center">
      {tab(ui, $, v, 'now', w.now)}
      {tab(ui, $, v, 'activity', w.activity)}
      <Box flexGrow={1} />
      {p.projects.length > 1 || v.project !== '' ? (
        <Select
          key="project"
          value={v.project}
          options={[
            { value: '', label: w.allProjects },
            ...[...new Set([...p.projects, v.project].filter(Boolean))].sort().map(project => ({ value: project, label: project })),
          ]}
          onSelect={project => void choose($, project)}
        />
      ) : null}
    </Box>
  )
}

// nowTab draws what goes on now: each part only while it has something.
function nowTab(ui: ElementTable, surface: RenderSurface, $: EngineInterface, p: KamarPanel, v: KamarView, w: Words, now: number) {
  const { Box, Text } = ui
  const opening = p.waiting.find(t => t.id === v.open)?.id ?? p.waiting[0]?.id ?? ''
  const runs = p.mine.length + p.running.length
  const pulls = v.allPulls ? p.pulls : p.pulls.slice(0, FEW_PULLS)
  const oneRepo = new Set(p.pulls.map(x => x.pull.replace(/#.*$/, ''))).size <= 1
  const nothing = p.waiting.length === 0 && runs === 0 && p.queued === 0 && p.pulls.length === 0
  const doneToggle = () => void update($, view, was => ({ ...was, doneOpen: !was.doneOpen }))
  const parts: JSX.Element[] = []
  if (nothing) {
    parts.push(
      <Box key="nothing" flexDirection="column" alignItems="center" gap="sm" paddingY="xl">
        {quiet(ui, 'done', 22)}
        <Text weight="semibold">{w.nothingWaits}</Text>
      </Box>,
    )
  } else if (p.waiting.length === 0) {
    parts.push(row(ui, 'nothing', quiet(ui, 'done'), w.nothingWaits, null))
  } else {
    parts.push(
      <Box key="waiting" flexDirection="column">
        {section(ui, w.waits, String(p.waiting.length))}
        {p.waiting.map(t =>
          t.id === opening
            ? waitingTask(ui, $, t, v, w)
            : row(ui, t.id, mark(ui, 'waiting'), cut(t.task, 100) || t.id, right(ui, t.secret ? w.kind.secret : t.options.length > 0 ? w.kind.decision : w.kind.question), () =>
                void update($, view, was => ({ ...was, open: t.id })),
              ),
        )}
      </Box>,
    )
  }
  if (runs > 0 || p.queued > 0) {
    parts.push(
      <Box key="running" flexDirection="column">
        {section(ui, w.runs, [runs > 0 ? String(runs) : '', p.queued > 0 ? w.queuedMore(p.queued) : ''].filter(Boolean).join(' · '))}
        {p.mine.map(t => runningTask(ui, surface, $, t, v, w, now, true))}
        {p.running.map(t => runningTask(ui, surface, $, t, v, w, now, false))}
      </Box>,
    )
  }
  if (p.pulls.length > 0) {
    parts.push(
      <Box key="pulls" flexDirection="column">
        {section(ui, w.pullsTitle, String(p.openPulls))}
        {pulls.map(pull => pullRow(ui, $, pull, w, v.pull === pull.pull, oneRepo))}
        {p.openPulls > FEW_PULLS
          ? ghost(ui, 'pulls-all', v.allPulls ? w.fewer : w.seeAll(p.openPulls), () => {
              void update($, view, was => ({ ...was, allPulls: !was.allPulls })).then(pokePanel)
            })
          : null}
      </Box>,
    )
  }
  const tail: JSX.Element[] = []
  if (p.done.length > 0) {
    tail.push(row(ui, 'done-today', quiet(ui, 'done'), w.doneToday, right(ui, String(p.done.length), v.doneOpen ? 'down' : 'right'), doneToggle))
    if (v.doneOpen) {
      for (const t of p.done) {
        tail.push(row(ui, t.id, mark(ui, markOf(t.state)), cut(t.task, 100) || t.id, right(ui, w.ago(Math.max(0, Math.floor((now - t.ended) / 60_000))))))
      }
    }
  }
  const note = p.held ? w.held(p.held.percent, p.held.window) : p.paused ? w.paused : ''
  if (note) {
    tail.push(
      <Box key="note" flexDirection="row" justifyContent="center" paddingY="sm">
        <Text size="footnote" dimColor>
          {note}
        </Text>
      </Box>,
    )
  }
  if (tail.length > 0) {
    parts.push(
      <Box key="tail" flexDirection="column">
        {tail}
      </Box>,
    )
  }
  return (
    <Box flexDirection="column" gap="lg">
      {parts}
    </Box>
  )
}

// activityTab lists what happened in the last day, the newest first, one line each: the tasks that ended and the
// releases.
function activityTab(ui: ElementTable, p: KamarPanel, w: Words, now: number) {
  const { Box, Text } = ui
  const ago = (at: number) => right(ui, w.ago(Math.max(0, Math.floor((now - at) / 60_000))))
  const items = [
    ...p.done.map(t => ({ at: t.ended, el: row(ui, t.id, mark(ui, markOf(t.state)), cut(t.task, 100) || t.id, ago(t.ended)) })),
    ...p.releases.map(r => ({ at: r.at, el: row(ui, `${r.repo}-${r.name}`, quiet(ui, 'done'), w.released(r.repo.replace(/^[^/]+\//, ''), r.name), ago(r.at)) })),
  ].sort((a, b) => b.at - a.at)
  if (items.length === 0) {
    return (
      <Box flexDirection="row" justifyContent="center" paddingY="xl">
        <Text size="footnote" dimColor>
          {w.nothingToday}
        </Text>
      </Box>
    )
  }
  return <Box flexDirection="column">{items.map(i => i.el)}</Box>
}

// widget draws the panel minimized: what waits, and how many run and how many pull requests wait, at a glance.
function widget(ui: ElementTable, p: KamarPanel, w: Words) {
  const { Box, Text } = ui
  const runs = p.mine.length + p.running.length
  const line = [runs > 0 ? w.running(runs) : '', p.openPulls > 0 ? w.pulls(p.openPulls) : ''].filter(Boolean).join(' · ')
  return (
    <Box flexDirection="column" gap="xs" paddingX="sm" paddingY="xs">
      <Box flexDirection="row" gap="sm" alignItems="center">
        {p.waiting.length > 0 ? mark(ui, 'waiting', 14) : quiet(ui, 'done', 14)}
        <Text weight="semibold">{p.waiting.length > 0 ? w.waiting(p.waiting.length) : w.nothingWaits}</Text>
      </Box>
      {line ? (
        <Text size="footnote" dimColor>
          {line}
        </Text>
      ) : null}
    </Box>
  )
}

// drawPanel draws kamar's panel for the seat the surface gave it.
export async function drawPanel($: EngineInterface, ui: ElementTable, placement: string, surface: RenderSurface) {
  const w = lang.words
  const p = await read($, panel)
  const { Box, Text } = ui
  if (!p) {
    pokePanel()
    return (
      <Text size="footnote" dimColor>
        {w.loading}
      </Text>
    )
  }
  const now = await $.clock.now()
  if (placement === 'widget') {
    return widget(ui, p, w)
  }
  const v = await read($, view)
  return (
    <Box flexDirection="column" gap="lg">
      {head(ui, $, p, v, w)}
      {p.error ? (
        <Text size="footnote" color="error">
          {w.unread(p.error)}
        </Text>
      ) : null}
      {v.tab === 'activity' ? activityTab(ui, p, w, now) : nowTab(ui, surface, $, p, v, w, now)}
    </Box>
  )
}
