import { expect, mock, test } from 'claude-code/testing'
import type { On } from 'claude-code'

import { cleanTitle, panelOf } from './panel'

const NOW = Date.parse('2026-12-19T12:00:00Z')
const ago = (min: number) => new Date(NOW - min * 60_000).toISOString()

const MINE = { id: 'm1', state: 'running', repo: 'kamar', task: 'Code from the chat', round: 2, phase: 'gates', machine: 'workstation', started: ago(14) }

const STATUS = {
  waiting_for_user: [
    {
      id: 'w1',
      state: 'waiting',
      repo: 'api',
      task: 'Notices on the phone',
      question: 'Also when a task ends well?',
      decision: {
        question: 'Also when a task ends well?',
        options: [
          { option: 1, label: 'Always' },
          { option: 2, label: 'Only if it waits or fails' },
        ],
        recommended: 2,
      },
    },
    { id: 'w2', state: 'waiting', repo: 'web', task: 'Shopify for members', question: 'Which role?' },
  ],
  running: [MINE, { id: 'r1', state: 'running', repo: 'api', task: 'Message cap', round: 1, phase: 'work', machine: 'laptop', started: ago(6) }],
  queued: [{ id: 'q1', state: 'queued' }],
  ended_last_day: [{ id: 'd1', state: 'done', repo: 'api', task: 'Weekly review', ended: ago(120) }],
  pending_merge: {
    open: 21,
    newest: [
      {
        pull: 'acme/kamar#213',
        title: 'feat(plugin): notices in the conversation',
        url: 'https://github.com/acme/kamar/pull/213',
        state: 'draft',
        brief: { summary: 'When a task ends, a notice and a line in the conversation.', high_risks: ['It runs a process in each session.'] },
      },
      { pull: 'acme/kamar#212', title: 'fix(chat): steps of the agent', url: 'https://github.com/acme/kamar/pull/212', state: 'open' },
      { pull: 'acme/kamar#211', title: 'Settings of the decisions', url: 'https://github.com/acme/kamar/pull/211', state: 'open' },
      { pull: 'acme/kamar#210', title: 'Older work', url: 'https://github.com/acme/kamar/pull/210', state: 'open' },
    ],
  },
  plan: { week_used_percent: 98 },
  queue_paused_since: ago(60),
  latest_releases: [{ repo: 'acme/api', name: 'v1.2.0', at: ago(30) }],
  repos: [
    { repo: 'acme/api', project: 'acme' },
    { repo: 'acme/kamar', project: 'kamar' },
  ],
}

const PANE = {
  plugin: 'kamar',
  component: 'Pane',
  requestId: 'kamar',
  props: { title: 'kamar', isFocused: false, bodyColumns: 60, placement: 'dock', scroll: { offset: 0, bodyRows: 60 }, view: {} },
} as const

// world stands for the engine beneath kamar's mod in a session a person attends: kamar's MCP server answers status
// and this conversation's tasks, the app opens and closes panes, and what the mod asked is kept.
function world(on: On, status: object = STATUS, store: Record<string, unknown> = {}, mine: object[] = [MINE]) {
  const seen = {
    calls: [] as { tool: string; args: Record<string, unknown> }[],
    told: [] as string[],
    commands: [] as string[],
    opened: 0,
    panes: [] as string[],
  }
  const clock = mock.clock(on, { now: NOW })
  mock.env(on, { HOME: '/home/u', LANG: 'es_ES.UTF-8' })
  on('store.get', (_, e) => ({ value: store[e.key] }))
  on('store.set', (_, e) => {
    store[e.key] = e.value
    return { value: undefined }
  })
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('process.hookEnv', () => ({ value: { CLAUDE_CODE_SESSION_ID: 's', CLAUDE_CODE_SESSION_ATTENDED: '1' } }))
  on('process.spawn', async function* () {
    yield { stream: 'stdout' as const, text: JSON.stringify({ kind: 'counts', waiting: 2, running: 2 }) + '\n' }
    return { value: { code: 0, signal: null } }
  })
  on('ui.log', () => ({ value: undefined }))
  on('ui.toast', () => ({ value: undefined }))
  on('command.register', (_, e) => {
    seen.commands.push(e.name)
    return { value: { command: e.name } }
  })
  on('ui.open', (_, e) => {
    seen.opened++
    if (!seen.panes.includes(e.id)) {
      seen.panes.push(e.id)
    }
    return { value: { isPlaced: true } }
  })
  on('ui.close', (_, e) => {
    seen.panes = seen.panes.filter(p => p !== e.id)
    return { value: undefined }
  })
  on('ui.panes', () => ({ value: seen.panes.map(id => ({ id, title: 'kamar', isShown: true, isFocused: false, isPlaced: true })) }))
  on('mcp.call', (_, e) => {
    seen.calls.push({ tool: e.tool, args: e.args })
    let answer: unknown = e.tool === 'list_tasks' ? mine : { id: e.args.id, state: 'running' }
    if (e.tool === 'list_pulls') {
      // As kamar does, list_pulls also lists the open pull requests of a repository kamar no longer has.
      answer = [
        ...(status as typeof STATUS).pending_merge.newest,
        { pull: 'acme/kamar#150', title: 'The oldest one', state: 'open' },
        { pull: 'acme/gone#5', title: 'Of a repository kamar no longer has', state: 'open' },
      ]
    }
    if (e.tool === 'status') {
      // As kamar does, a status of one project names only its repositories, and a project kamar lacks is refused.
      const project = e.args.project
      const repos = (status as typeof STATUS).repos ?? []
      if (typeof project === 'string' && project !== '' && !repos.some(r => r.project === project)) {
        return { value: { content: [{ type: 'text', text: `kamar has no project named "${project}"; its projects are acme, kamar` }], isError: true } }
      }
      answer = typeof project === 'string' && project !== '' ? { ...status, repos: repos.filter(r => r.project === project) } : status
    }
    return { value: { content: [{ type: 'text', text: JSON.stringify(answer) }], isError: false } }
  })
  on('prompt.submit', (_, e) => {
    seen.told.push(e.text)
    return { text: e.text }
  })
  return { seen, clock }
}

const start = { cwd: '/w', surface: 'desktop', isInteractive: true } as const

// KAMAR is /kamar as the person types it at the prompt.
const KAMAR = { command: 'kamar', args: '', origin: { kind: 'composer' }, presentation: { isFullscreen: false, columns: 120 } } as const

test('the panel opens as the session starts, and /kamar closes and opens it', async ($, on) => {
  const { seen, clock } = world(on)
  await $.session.start(start)
  await clock.settle()
  expect(seen.commands).toEqual(['kamar'])
  expect(seen.panes).toEqual(['kamar'])

  await $.command.run(KAMAR)
  expect(seen.panes).toEqual([])
  const asked = seen.calls.length
  await clock.advance(60_000)
  expect(seen.calls.length).toBe(asked)

  await $.command.run(KAMAR)
  expect(seen.panes).toEqual(['kamar'])
  await clock.settle()
  expect(seen.calls.length).toBeGreaterThan(asked)
})

test('Now shows what waits with the answer right there, then what runs and the PRs, one line each', async ($, on) => {
  const { seen, clock } = world(on)
  await $.session.start(start)
  await clock.settle()

  for (const surface of ['terminal', 'desktop', 'vscode', 'mobile'] as const) {
    const ui = await $.ui.mount({ ...PANE, surface })
    for (const text of ['Te esperan', 'Also when a task ends well?', 'En marcha', 'Code from the chat', 'Message cap', 'PRs', 'Fábrica en pausa']) {
      expect((await ui.find({ type: 'Text', text }))?.text).toBe(text)
    }
    expect(await ui.find({ type: 'Text', text: 'Which role?' })).toBeUndefined()
    expect(await ui.find({ type: 'Text', text: 'De esta conversación' })).toBeUndefined()
    expect(await ui.find({ type: 'Text', text: '21' })).toBeDefined()
    expect(await ui.find({ type: 'Text', text: '2 · 1 en cola' })).toBeDefined()
    // A pull request's row is its title, without the kind of change, and its number: no summary under it.
    expect(await ui.find({ type: 'Text', text: 'Notices in the conversation' })).toBeDefined()
    expect(await ui.find({ type: 'Text', text: 'When a task ends, a notice and a line in the conversation.' })).toBeUndefined()
    expect(await ui.find({ type: 'Text', text: '#213' })).toBeDefined()
    await ui.unmount()
  }

  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  const buttons = (await ui.findAll({ type: 'Button' })).map(b => b.key)
  expect(buttons.indexOf('w1-2')).toBeLessThan(buttons.indexOf('w1-1'))
  await ui.press({ key: 'w1-2' })
  expect(await ui.find({ key: 'w1-answer' })).toBeUndefined()
  await ui.press({ key: 'w1-own' })
  await ui.input({ key: 'w1-answer', text: 'Only when it fails' })
  expect(seen.calls.filter(c => c.tool === 'answer_task').map(c => c.args)).toEqual([
    { id: 'w1', option: 2 },
    { id: 'w1', answer: 'Only when it fails' },
  ])
  expect(await ui.find({ key: 'w1-answer' })).toBeUndefined()

  // A question with no options takes the answer in a field at once.
  await ui.press({ key: 'w2' })
  expect(await ui.find({ type: 'Text', text: 'Which role?' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'Also when a task ends well?' })).toBeUndefined()
  expect(await ui.find({ key: 'w2-answer' })).toBeDefined()
  await ui.unmount()
})

test('each mark of the panel is a letter on the terminal and a drawing elsewhere', async ($, on) => {
  const { clock } = world(on)
  await $.session.start(start)
  await clock.settle()
  // What waits, what runs, the three pull requests, and what was done with its chevron; minimized, what waits.
  for (const { placement, marks } of [
    { placement: 'dock', marks: ['!', '!', '◐', '◐', '⎇', '⎇', '⎇', '✓', '›'] },
    { placement: 'widget', marks: ['!'] },
  ] as const) {
    for (const surface of ['terminal', 'desktop', 'vscode', 'mobile'] as const) {
      const ui = await $.ui.mount({ ...PANE, props: { ...PANE.props, placement }, surface })
      const letters = (await ui.findAll({ type: 'Text' })).map(t => t.text).filter(t => /^[○◐✓!✕–⎇›⌄]$/.test(t))
      expect(letters).toEqual(surface === 'terminal' ? [...marks] : [])
      // Each letter is in a box of its own that does not shrink, so it keeps its column in a long row.
      const kept = (await ui.findAll({ type: 'Box' })).filter(b => b.props.flexShrink === 0 && /^[○◐✓!✕–⎇›⌄]$/.test(b.text))
      expect(kept.length).toBe(letters.length)
      expect((await ui.findAll({ type: 'Svg' })).length).toBe(surface === 'terminal' ? 0 : marks.length)
      await ui.unmount()
    }
  }
})

test('the PRs list the three newest, and all of them on asking', async ($, on) => {
  const { seen, clock } = world(on)
  await $.session.start(start)
  await clock.settle()
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: 'Settings of the decisions' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'Older work' })).toBeUndefined()
  expect(seen.calls.filter(c => c.tool === 'list_pulls')).toEqual([])

  expect((await ui.find({ key: 'pulls-all' }))?.text).toBe('Ver los 21')
  await ui.press({ key: 'pulls-all' })
  await clock.settle()
  expect(seen.calls.filter(c => c.tool === 'list_pulls').at(-1)?.args).toEqual({ state: 'open', limit: 100 })
  expect(await ui.find({ type: 'Text', text: 'Older work' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'The oldest one' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'Of a repository kamar no longer has' })).toBeUndefined()

  expect((await ui.find({ key: 'pulls-all' }))?.text).toBe('Ver menos')
  await ui.press({ key: 'pulls-all' })
  await clock.settle()
  expect(await ui.find({ type: 'Text', text: 'The oldest one' })).toBeUndefined()
  await ui.unmount()
})

test('pull requests of several repositories are named with their repository', async ($, on) => {
  const both = {
    ...STATUS,
    pending_merge: { open: 2, newest: [STATUS.pending_merge.newest[0], { pull: 'acme/api#7', title: 'Message cap', state: 'open' }] },
  }
  const { clock } = world(on, both)
  await $.session.start(start)
  await clock.settle()
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: 'kamar#213' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'api#7' })).toBeDefined()
  expect(await ui.find({ key: 'pulls-all' })).toBeUndefined()
  await ui.unmount()
})

test('a task of this conversation runs with a thin bar, and opens to its steps and a field that tells it something', async ($, on) => {
  const { seen, clock } = world(on)
  await $.session.start(start)
  await clock.settle()
  // The bar is a Box filled half way, as the task is on the third of its five steps.
  const bar = (boxes: { props: Record<string, unknown> }[]) => boxes.some(b => b.props.backgroundColor === 'claude' && b.props.width === '50%')

  const terminal = await $.ui.mount({ ...PANE, surface: 'terminal' })
  expect(bar(await terminal.findAll({ type: 'Box' }))).toBe(false)
  await terminal.unmount()

  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  expect(bar(await ui.findAll({ type: 'Box' }))).toBe(true)
  expect(await ui.find({ type: 'Text', text: '14 min' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'Comprobaciones' })).toBeUndefined()
  expect(await ui.find({ key: 'm1-tell' })).toBeUndefined()

  await ui.press({ key: 'm1' })
  expect(await ui.find({ type: 'Text', text: 'Comprobaciones' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'kamar · ronda 2 · workstation · 14 min' })).toBeDefined()
  await ui.input({ key: 'm1-tell', text: 'Keep the old flag' })
  expect(seen.calls.filter(c => c.tool === 'answer_task').map(c => c.args)).toEqual([{ id: 'm1', answer: 'Keep the old flag' }])
  expect(seen.calls.find(c => c.tool === 'list_tasks')?.args).toEqual({ followed: true, state: 'active', limit: 50 })

  await ui.press({ key: 'm1' })
  expect(await ui.find({ key: 'm1-tell' })).toBeUndefined()
  await ui.unmount()
})

test('a pull request opens to its brief, and Review asks Claude', async ($, on) => {
  const { seen, clock } = world(on)
  await $.session.start(start)
  await clock.settle()
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: 'It runs a process in each session.' })).toBeUndefined()
  await ui.press({ key: 'acme/kamar#213' })
  expect(await ui.find({ type: 'Text', text: 'It runs a process in each session.' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'When a task ends, a notice and a line in the conversation.' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'kamar#213 · borrador' })).toBeDefined()
  await ui.press({ key: 'acme/kamar#213-review' })
  expect(seen.told).toEqual(['Revisemos el PR kamar#213'])
  await ui.press({ key: 'acme/kamar#213' })
  expect(await ui.find({ type: 'Text', text: 'It runs a process in each session.' })).toBeUndefined()
  await ui.unmount()
})

test('opening a pull request leaves the waiting task that was open as it was', async ($, on) => {
  const { clock } = world(on)
  await $.session.start(start)
  await clock.settle()
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  await ui.press({ key: 'w2' })
  await ui.press({ key: 'acme/kamar#213' })
  expect(await ui.find({ type: 'Text', text: 'Which role?' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'It runs a process in each session.' })).toBeDefined()
  await ui.unmount()
})

test('the project filter reads one project, the folder remembers it, and it goes back to all of them', async ($, on) => {
  const store: Record<string, unknown> = { 'project:/w': 'acme' }
  const { seen, clock } = world(on, STATUS, store)
  await $.session.start(start)
  await clock.settle()
  expect(seen.calls.find(c => c.tool === 'status')?.args).toEqual({ project: 'acme' })

  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  const choices = (await ui.find({ key: 'project' }))?.props.options as { value: string }[]
  expect(choices.map(o => o.value)).toEqual(['', 'acme', 'kamar'])
  await ui.select({ key: 'project', value: 'kamar' })
  await clock.settle()
  expect(seen.calls.filter(c => c.tool === 'status').at(-1)?.args).toEqual({ project: 'kamar' })
  expect(store['project:/w']).toBe('kamar')

  await ui.select({ key: 'project', value: '' })
  await clock.settle()
  expect(seen.calls.filter(c => c.tool === 'status').at(-1)?.args).toEqual({})
  expect(store['project:/w']).toBe('')
  await ui.unmount()
})

test('a remembered project kamar no longer has gives way to all of them', async ($, on) => {
  const store: Record<string, unknown> = { 'project:/w': 'gone' }
  const { seen, clock } = world(on, STATUS, store)
  await $.session.start(start)
  await clock.settle()
  expect(seen.calls.filter(c => c.tool === 'status').at(-1)?.args).toEqual({})
  expect(store['project:/w']).toBe('')
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: 'Te esperan' })).toBeDefined()
  await ui.unmount()
})

test('the plan holding the factory is said apart from a pause', async ($, on) => {
  const held = { ...STATUS, queue_paused_since: undefined, plan: { week_used_percent: 98, week_pause_percent: 95, held_until: ago(-60 * 24) } }
  const { clock } = world(on, held)
  await $.session.start(start)
  await clock.settle()
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: 'Pausada por el plan · semana al 98 %' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'Fábrica en pausa' })).toBeUndefined()
  await ui.unmount()
})

test('Activity lists what happened in the last day, the newest first', async ($, on) => {
  const { clock } = world(on)
  await $.session.start(start)
  await clock.settle()
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  await ui.press({ key: 'tab-activity' })
  const texts = (await ui.findAll({ type: 'Text' })).map(t => t.text)
  expect(texts.indexOf('api v1.2.0')).toBeGreaterThan(-1)
  expect(texts.indexOf('api v1.2.0')).toBeLessThan(texts.indexOf('Weekly review'))
  expect(texts).toContain('hace 30 min')
  expect(texts).not.toContain('Te esperan')
  await ui.unmount()
})

test('with nothing waiting the panel says so in a line, and minimized it is a card of what waits', async ($, on) => {
  const { clock } = world(on, { ...STATUS, waiting_for_user: [] })
  await $.session.start(start)
  await clock.settle()
  let ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: 'Te esperan' })).toBeUndefined()
  expect(await ui.find({ type: 'Text', text: 'Nada te espera' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'Notices in the conversation' })).toBeDefined()
  await ui.unmount()

  ui = await $.ui.mount({ ...PANE, props: { ...PANE.props, placement: 'widget' }, surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: 'Nada te espera' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: '2 en marcha · 21 PRs' })).toBeDefined()
  await ui.unmount()
})

test('with nothing at all the panel is one quiet line, and so is its card', async ($, on) => {
  const empty = { repos: STATUS.repos, ended_last_day: STATUS.ended_last_day }
  const { clock } = world(on, empty, {}, [])
  await $.session.start(start)
  await clock.settle()
  let ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  const texts = (await ui.findAll({ type: 'Text' })).map(t => t.text)
  expect(texts).toContain('Nada te espera')
  expect(texts).toContain('Hecho hoy')
  for (const gone of ['Te esperan', 'En marcha', 'PRs']) {
    expect(texts).not.toContain(gone)
  }
  expect(await ui.find({ type: 'Text', text: 'Weekly review' })).toBeUndefined()
  await ui.press({ key: 'done-today' })
  expect(await ui.find({ type: 'Text', text: 'Weekly review' })).toBeDefined()
  await ui.unmount()

  ui = await $.ui.mount({ ...PANE, props: { ...PANE.props, placement: 'widget' }, surface: 'desktop' })
  expect((await ui.findAll({ type: 'Text' })).map(t => t.text)).toEqual(['Nada te espera'])
  await ui.unmount()
})

test("the band's See opens the panel", async ($, on) => {
  const { seen, clock } = world(on)
  await $.session.start(start)
  await clock.settle()
  await $.command.run(KAMAR)
  expect(seen.panes).toEqual([])
  const ui = await $.ui.mount({
    plugin: 'kamar',
    component: 'AbovePrompt',
    requestId: 'kamar',
    props: { hasSurvey: false, isCollapsed: false, isWorking: false, maxRows: 3, bodyColumns: 80, scroll: { offset: 0, bodyRows: 3 }, view: {} },
    surface: 'desktop',
  })
  await ui.press({ key: 'see' })
  expect(seen.panes).toEqual(['kamar'])
  expect(seen.told).toEqual([])
  await ui.unmount()
})

test('with the panel off nothing opens and there is no /kamar', { options: { panel: false } }, async ($, on) => {
  const { seen, clock } = world(on)
  await $.session.start(start)
  await clock.settle()
  expect(seen.commands).toEqual([])
  expect(seen.panes).toEqual([])
  expect(seen.calls.filter(c => c.tool === 'status')).toEqual([])
})

test("the panel keeps this conversation's tasks apart from the others that run", () => {
  const p = panelOf(STATUS, [MINE, { id: 'w1', state: 'waiting' }], NOW)
  expect(p.mine.map(t => t.id)).toEqual(['m1'])
  expect(p.running.map(t => t.id)).toEqual(['r1'])
  expect(p.waiting.map(t => t.options.map(o => o.option))).toEqual([[1, 2], []])
  expect(p.projects).toEqual(['acme', 'kamar'])
  expect(p.releases.map(r => r.name)).toEqual(['v1.2.0'])
  expect(panelOf({ ...STATUS, latest_releases: [{ repo: 'api', name: 'v1.1.0', at: ago(2 * 24 * 60) }] }, [], NOW).releases).toEqual([])
  expect(panelOf({ ...STATUS, queued: [{ id: 'q1', state: 'queued' }, { id: 'm1', state: 'queued' }] }, [{ ...MINE, state: 'queued' }], NOW).queued).toBe(1)
})

test("a pull request's title loses the kind of change and starts with a capital", () => {
  expect(cleanTitle('feat(plugin): notices in the conversation')).toBe('Notices in the conversation')
  expect(cleanTitle('fix!: él lo arregla')).toBe('Él lo arregla')
  expect(cleanTitle('Settings of the decisions')).toBe('Settings of the decisions')
  expect(cleanTitle('feature: not a kind of change')).toBe('Feature: not a kind of change')
})
