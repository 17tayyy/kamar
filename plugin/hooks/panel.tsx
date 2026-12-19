// kamar's panel in the Claude Code app, beside the chat. "Now" shows what waits for the person, with the answer right
// there; this conversation's tasks, alive, with a field to tell one something without stopping it; the pull requests
// waiting for a merge; what else runs; and what was done today, folded. "Activity" lists what happened in the last day.
// A filter keeps one project, remembered for the folder. Minimized, it is a small card of what waits.
// Each part shows only while it has something. The panel reads kamar while it is shown: every fifteen seconds, and at
// once when kamar feed says something changed or the person acts in it.
import { atom, read, update } from 'claude-code'
import type { ElementTable, EngineInterface } from 'claude-code'

import type { KamarPanel, KamarPull, KamarTask, KamarView } from '../types'
import { cut, list, mark, markOf, num, obj, payload, steps, str, taskOf, where } from './cards'
import { lang } from './words'
import type { Words } from './words'

export const PANE = 'kamar'

// panel is what the panel draws, as the mod last read it; null until it has.
const panel = atom({ plugin: 'kamar', key: 'panel' } as const, null as KamarPanel | null, { shape: 'panel-1' })

// view is how the person left the panel.
const view = atom({ plugin: 'kamar', key: 'view' } as const, { tab: 'now', open: '', pull: '', doneOpen: false, project: '' } as KamarView, {
  shape: 'view-1',
})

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

// panelOf is what the panel draws, from what kamar's status said and this conversation's active tasks.
export function panelOf(status: unknown, mine: unknown, now: number): KamarPanel {
  const s = obj(status)
  const tasks = (v: unknown) => list(v).flatMap(t => taskOf({}, t) ?? [])
  const ours = tasks(mine).filter(t => t.state === 'running' || t.state === 'queued')
  const isOurs = new Set(ours.map(t => t.id))
  const pending = obj(s.pending_merge)
  const pulls: KamarPull[] = list(pending.newest).map(v => {
    const p = obj(v)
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
  const day = 24 * 60 * 60_000
  return {
    error: '',
    waiting: tasks(s.waiting_for_user),
    mine: ours,
    running: tasks(s.running).filter(t => !isOurs.has(t.id)),
    queued: list(s.queued).length,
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

// readPanel reads kamar for the panel and keeps what it said, written only when something changed.
export async function readPanel($: EngineInterface): Promise<void> {
  const { project } = await read($, view)
  let now: KamarPanel
  try {
    const status = await call($, 'status', project ? { project } : {})
    if (!project) {
      known = projectsOf(obj(status))
    } else if (known.length === 0) {
      known = projectsOf(obj(await call($, 'status', {})))
    }
    const mine = await call($, 'list_tasks', { followed: true, state: 'active', limit: 50 }).catch(() => [])
    now = { ...panelOf(status, mine, await $.clock.now()), projects: known }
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
  await update($, view, v => ({ ...v, project, open: '', pull: '' }))
  if (folder) {
    await $.store.set(`project:${folder}`, project)
  }
  pokePanel()
}

async function answer($: EngineInterface, id: string, with_: { option: number } | { answer: string }) {
  try {
    await call($, 'answer_task', { id, ...with_ })
    $.ui.toast(lang.words.sent, { timeoutMs: 4000 })
  } catch (err) {
    $.ui.toast(err instanceof Error ? err.message : String(err), { timeoutMs: 8000 })
  }
  pokePanel()
}

// section draws a part's title and its count.
function section(ui: ElementTable, title: string, count: number | string) {
  const { Box, Text } = ui
  return (
    <Box flexDirection="row" justifyContent="space-between" marginTop="sm">
      <Text size="footnote" dimColor weight="medium">
        {title}
      </Text>
      <Text size="footnote" dimColor tabular>
        {String(count)}
      </Text>
    </Box>
  )
}

// row draws one line of a list: its mark, its title and what goes under, and something at its right.
function row(ui: ElementTable, key: string, m: Parameters<typeof mark>[1], title: string, sub: string, right: string, press?: () => void) {
  const { Box, Text, Button } = ui
  const body = (
    <Box flexDirection="row" gap="sm" alignItems="flex-start">
      {mark(ui, m)}
      <Box flexDirection="column" flexGrow={1} flexShrink={1}>
        <Text maxLines={1}>{title}</Text>
        {sub ? (
          <Text size="footnote" dimColor maxLines={1}>
            {sub}
          </Text>
        ) : null}
      </Box>
      {right ? (
        <Text size="footnote" dimColor>
          {right}
        </Text>
      ) : null}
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

function minutes(t: KamarTask, now: number, w: Words): string {
  return t.started > 0 ? w.minutes(Math.max(0, Math.floor((now - t.started) / 60_000))) : ''
}

// waitingTask draws a task that waits for the person, opened: its question and the options to answer it right there,
// or the secret it needs.
function waitingTask(ui: ElementTable, $: EngineInterface, t: KamarTask, w: Words) {
  const { Box, Text, Button, Input } = ui
  const options = [...t.options].sort((a, b) => (a.option === t.recommended ? -1 : b.option === t.recommended ? 1 : 0))
  return (
    <Box key={t.id} flexDirection="column" gap="sm" borderStyle="round" borderColor="promptBorder" paddingX="md" paddingY="sm">
      <Box flexDirection="row" gap="sm" alignItems="flex-start">
        {mark(ui, 'waiting')}
        <Box flexDirection="column" flexGrow={1} flexShrink={1}>
          <Text weight="medium" maxLines={2}>
            {cut(t.task, 140) || t.id}
          </Text>
          <Text size="footnote" dimColor>
            {t.repo}
          </Text>
        </Box>
      </Box>
      {t.secret ? (
        <Text>
          {w.secret(t.secret)}. {w.secretHow}
        </Text>
      ) : (
        <Text>{t.question}</Text>
      )}
      {options.length > 0 ? (
        <Box flexDirection="row" flexWrap="wrap" gap="sm">
          {options.map(o => (
            <Button
              key={`${t.id}-${o.option}`}
              label={o.label}
              variant={o.option === t.recommended ? 'primary' : 'secondary'}
              onPress={() => void answer($, t.id, { option: o.option })}
            />
          ))}
        </Box>
      ) : null}
      {t.secret ? null : (
        <Input
          key={`${t.id}-answer`}
          placeholder={options.length > 0 ? w.other : `${w.send}…`}
          submitLabel={w.send}
          onSubmit={text => {
            if (text.trim()) {
              void answer($, t.id, { answer: text.trim() })
            }
          }}
        />
      )}
    </Box>
  )
}

// mineTask draws a task of this conversation, alive: where it stands, its steps while it runs, and a field to tell its
// agent something without stopping it.
function mineTask(ui: ElementTable, $: EngineInterface, t: KamarTask, w: Words, now: number) {
  const { Box, Text, Input } = ui
  return (
    <Box key={t.id} flexDirection="column" gap="sm" borderStyle="round" borderColor="promptBorder" paddingX="md" paddingY="sm">
      <Box flexDirection="row" gap="sm" alignItems="flex-start">
        {mark(ui, markOf(t.state))}
        <Box flexDirection="column" flexGrow={1} flexShrink={1}>
          <Text weight="medium" maxLines={2}>
            {cut(t.task, 140) || t.id}
          </Text>
          <Text size="footnote" dimColor>
            {[t.repo, where(t, w, now)].filter(Boolean).join(' · ')}
          </Text>
        </Box>
      </Box>
      {t.state === 'running' ? steps(ui, t, w) : null}
      <Input
        key={`${t.id}-tell`}
        placeholder={w.tell}
        submitLabel={w.send}
        onSubmit={text => {
          if (text.trim()) {
            void answer($, t.id, { answer: text.trim() })
          }
        }}
      />
    </Box>
  )
}

// pullRow draws a pull request waiting for a merge: a line, or, opened, its brief and what to do with it.
function pullRow(ui: ElementTable, $: EngineInterface, p: KamarPull, w: Words, isOpen: boolean) {
  const { Box, Text, Button, Link } = ui
  const name = p.pull.replace(/^[^/]+\//, '')
  const toggle = () => void update($, view, v => ({ ...v, pull: v.pull === p.pull ? '' : p.pull }))
  if (!isOpen) {
    return row(ui, p.pull, 'pull', p.title || name, [name, p.summary].filter(Boolean).join(' · '), '', toggle)
  }
  return (
    <Box key={p.pull} flexDirection="column" gap="sm" borderStyle="round" borderColor="promptBorder" paddingX="md" paddingY="sm">
      {row(ui, `${p.pull}-head`, 'pull', p.title || name, name, '', toggle)}
      {p.summary ? <Text>{p.summary}</Text> : null}
      {p.risks.length > 0 ? (
        <Box flexDirection="column">
          {p.risks.map((r, i) => (
            <Text key={`${p.pull}-risk-${i}`} size="footnote" color="warning">
              {cut(r, 160)}
            </Text>
          ))}
        </Box>
      ) : null}
      <Box flexDirection="row" gap="md" alignItems="center">
        <Button
          key={`${p.pull}-review`}
          label={w.review}
          variant="primary"
          onPress={() =>
            $.prompt.submit({ text: w.reviewAsk(name), asUser: true, consent: 'Pressed Review in the chat on kamar\'s panel' })
          }
        />
        {p.url ? <Link href={p.url}>{w.open}</Link> : null}
      </Box>
    </Box>
  )
}

// head draws the panel's head: its two tabs, and the project filter while kamar has more than one project.
function head(ui: ElementTable, $: EngineInterface, p: KamarPanel, v: KamarView, w: Words) {
  const { Box, Button, Select } = ui
  const tab = (id: KamarView['tab'], label: string) => (
    <Button
      key={`tab-${id}`}
      label={label}
      variant={v.tab === id ? 'primary' : 'secondary'}
      onPress={() => void update($, view, was => ({ ...was, tab: id }))}
    />
  )
  return (
    <Box flexDirection="row" gap="sm" alignItems="center" flexWrap="wrap">
      {tab('now', w.now)}
      {tab('activity', w.activity)}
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
function nowTab(ui: ElementTable, $: EngineInterface, p: KamarPanel, v: KamarView, w: Words, now: number) {
  const { Box, Text } = ui
  const opened = p.waiting.find(t => t.id === v.open)?.id ?? p.waiting[0]?.id ?? ''
  const doneToggle = () => void update($, view, was => ({ ...was, doneOpen: !was.doneOpen }))
  return (
    <Box flexDirection="column" gap="xs">
      {p.mine.length > 0 ? section(ui, w.mine, p.mine.length) : null}
      {p.mine.map(t => mineTask(ui, $, t, w, now))}
      {p.waiting.length > 0 ? section(ui, w.waits, p.waiting.length) : null}
      {p.waiting.map(t =>
        t.id === opened
          ? waitingTask(ui, $, t, w)
          : row(ui, t.id, 'waiting', cut(t.task, 100) || t.id, t.repo, t.secret ? w.kind.secret : t.options.length > 0 ? w.kind.decision : w.kind.question, () =>
              void update($, view, was => ({ ...was, open: t.id })),
            ),
      )}
      {p.waiting.length === 0 && p.mine.length === 0 ? (
        <Box flexDirection="column" alignItems="center" gap="xs" paddingY="md" borderStyle="round" borderColor="promptBorder">
          {mark(ui, 'done')}
          <Text weight="semibold">{w.nothingWaits}</Text>
          <Text size="footnote" dimColor>
            {w.nothingSub}
          </Text>
        </Box>
      ) : null}
      {p.pulls.length > 0 ? section(ui, w.pullsTitle, p.openPulls) : null}
      {p.pulls.map(pull => pullRow(ui, $, pull, w, v.pull === pull.pull))}
      {p.running.length > 0 || p.queued > 0 ? section(ui, w.runs, p.running.length) : null}
      {p.running.map(t => row(ui, t.id, 'running', cut(t.task, 100) || t.id, [t.repo, where(t, w, now)].filter(Boolean).join(' · '), minutes(t, now, w)))}
      {p.queued > 0 ? (
        <Text size="footnote" dimColor>
          {w.queuedMore(p.queued)}
        </Text>
      ) : null}
      {p.done.length > 0 ? row(ui, 'done-today', 'done', w.doneToday, '', String(p.done.length), doneToggle) : null}
      {v.doneOpen ? p.done.map(t => row(ui, t.id, markOf(t.state), cut(t.task, 100) || t.id, [t.repo, w.state[t.state] ?? t.state].filter(Boolean).join(' · '), '')) : null}
      {p.paused ? (
        <Text size="footnote" dimColor>
          {w.paused}
        </Text>
      ) : null}
      {p.held ? (
        <Text size="footnote" dimColor>
          {w.held(p.held.percent, p.held.window)}
        </Text>
      ) : null}
    </Box>
  )
}

// activityTab lists what happened in the last day, the newest first: the tasks that ended and the releases.
function activityTab(ui: ElementTable, p: KamarPanel, w: Words, now: number) {
  const { Box, Text } = ui
  const ago = (at: number) => w.ago(Math.max(0, Math.floor((now - at) / 60_000)))
  const items = [
    ...p.done.map(t => ({ at: t.ended, el: row(ui, t.id, markOf(t.state), cut(t.task, 100) || t.id, [t.repo, w.state[t.state] ?? t.state].filter(Boolean).join(' · '), ago(t.ended)) })),
    ...p.releases.map(r => ({ at: r.at, el: row(ui, `${r.repo}-${r.name}`, 'done', w.released(r.name), r.repo, ago(r.at)) })),
  ].sort((a, b) => b.at - a.at)
  return (
    <Box flexDirection="column" gap="xs">
      {items.length === 0 ? (
        <Text size="footnote" dimColor>
          {w.nothingToday}
        </Text>
      ) : (
        items.map(i => i.el)
      )}
    </Box>
  )
}

// widget draws the panel minimized: what waits, what runs and how many pull requests wait, at a glance.
function widget(ui: ElementTable, p: KamarPanel, w: Words) {
  const { Box, Text } = ui
  return (
    <Box flexDirection="column" gap="xs" paddingX="sm" paddingY="xs">
      <Box flexDirection="row" gap="sm" alignItems="center">
        {mark(ui, p.waiting.length > 0 ? 'waiting' : 'done', 14)}
        <Text weight="semibold">{p.waiting.length > 0 ? w.waiting(p.waiting.length) : w.nothingWaits}</Text>
      </Box>
      <Text size="footnote" dimColor>
        {[w.running(p.mine.length + p.running.length), w.pulls(p.openPulls)].join(' · ')}
      </Text>
    </Box>
  )
}

// drawPanel draws kamar's panel for the seat the surface gave it.
export async function drawPanel($: EngineInterface, ui: ElementTable, placement: string) {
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
    <Box flexDirection="column" gap="sm">
      {head(ui, $, p, v, w)}
      {p.error ? (
        <Text size="footnote" color="error">
          {w.unread(p.error)}
        </Text>
      ) : null}
      {v.tab === 'activity' ? activityTab(ui, p, w, now) : nowTab(ui, $, p, v, w, now)}
    </Box>
  )
}
