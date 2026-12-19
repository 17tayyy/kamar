import { expect, mock, test } from 'claude-code/testing'
import type { On } from 'claude-code'

import { payload, taskOf } from './cards'

const NOW = Date.parse('2026-12-19T12:00:00Z')

// world stands for the engine beneath kamar's mod in a session that draws: kamar's MCP server answers each tool from
// answers, and what the mod asked it and Claude is kept.
function world(on: On, answers: Record<string, (args: Record<string, unknown>) => unknown>) {
  const seen = { calls: [] as { tool: string; args: Record<string, unknown> }[], told: [] as string[] }
  const clock = mock.clock(on, { now: NOW })
  mock.env(on, { HOME: '/home/u', LANG: 'es_ES.UTF-8' })
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('process.hookEnv', () => ({ value: { CLAUDE_CODE_SESSION_ID: 's', CLAUDE_CODE_SESSION_ATTENDED: '0' } }))
  on('ui.log', () => ({ value: undefined }))
  on('mcp.call', (_, e) => {
    seen.calls.push({ tool: e.tool, args: e.args })
    const answer = answers[e.tool]
    if (!answer) {
      return { value: { content: [{ type: 'text', text: `no ${e.tool}` }], isError: true } }
    }
    const said = answer(e.args)
    // An answer { refused } stands for kamar refusing the call, with that text.
    const refused = (said as { refused?: string } | null)?.refused
    if (refused) {
      return { value: { content: [{ type: 'text', text: refused }], isError: true } }
    }
    return { value: { content: [{ type: 'text', text: JSON.stringify(said) }], isError: false } }
  })
  on('prompt.submit', (_, e) => {
    seen.told.push(e.text)
    return { text: e.text }
  })
  return { seen, clock }
}

// call is a call of a kamar tool as the transcript draws it, with the result kamar answered.
function call(name: string, input: object, answer: unknown, tool = `mcp__plugin_kamar_kamar__${name}`) {
  return {
    plugin: 'kamar',
    component: 'ToolUse',
    requestId: 'call-1',
    props: {
      tool_use_id: 'call-1',
      tool,
      input,
      isRunning: false,
      isErrored: false,
      isInterrupted: false,
      output: [{ type: 'text', text: JSON.stringify(answer) }],
    },
  } as const
}

const SURFACES = ['terminal', 'desktop', 'vscode', 'mobile'] as const

test('a task queued to the backlog has its card, and its button starts it and follows it', async ($, on) => {
  let state = 'backlog'
  const { seen, clock } = world(on, {
    get_task: () => ({ id: 't1', state, repo: 'api', task: 'Fix the pager', position: 2, starts_alone: true, phase: 'work', round: 1 }),
    start_task: () => {
      state = 'queued'
      return { id: 't1', state: 'queued', machine: '' }
    },
  })
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  const added = call('add_task', { repo: 'api', task: 'Fix the pager\nwith its test' }, { id: 't1', state: 'backlog', repo: 'api', after: [] })

  for (const surface of SURFACES) {
    const ui = await $.ui.mount({ ...added, surface })
    await clock.settle()
    expect((await ui.find({ type: 'Text', text: 'Fix the pager' }))?.text).toBe('Fix the pager')
    expect((await ui.find({ type: 'Text', text: /api · 2\.ª del backlog · arranca sola/ }))?.text).toBeDefined()
    expect(await ui.find({ key: 'start' })).toBeDefined()
    await ui.unmount()
  }

  // Nothing of the backlog is read again: the cards' loop goes to sleep until a card has a task that may change.
  await clock.advance(30_000)
  const before = seen.calls.length
  const ui = await $.ui.mount({ ...added, surface: 'desktop' })
  expect(seen.calls.length).toBe(before)
  await ui.press({ key: 'start' })
  await clock.settle()
  expect(seen.calls.filter(c => c.tool === 'start_task')).toEqual([{ tool: 'start_task', args: { id: 't1' } }])
  expect(await ui.find({ type: 'Text', text: 'En cola' })).toBeDefined()
  expect(await ui.find({ key: 'start' })).toBeUndefined()

  state = 'running'
  await clock.advance(10_000)
  expect(await ui.find({ type: 'Text', text: 'En marcha' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'Cambios' })).toBeDefined()
  await ui.unmount()
})

test('a card that cannot read its task for a while keeps following it, and gives up only on a task kamar does not know', async ($, on) => {
  let reads = 0
  const { seen, clock } = world(on, {
    get_task: args => {
      if (args.id === 'gone') {
        return { refused: 'no such task' }
      }
      reads++
      if (reads === 2) {
        return { refused: 'kamar mcp: cannot reach the server' }
      }
      return { id: 't3', state: reads < 3 ? 'running' : 'done', repo: 'api', task: 'Fix the pager', phase: 'gates' }
    },
  })
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })

  const ui = await $.ui.mount({ ...call('get_task', { id: 't3' }, { id: 't3', state: 'running', task: 'Fix the pager' }), surface: 'desktop' })
  await clock.settle()
  await clock.advance(10_000)
  expect(await ui.find({ type: 'Text', text: 'En marcha' })).toBeDefined()
  await clock.advance(10_000)
  expect(await ui.find({ type: 'Text', text: 'Hecha' })).toBeDefined()
  await ui.unmount()

  const gone = await $.ui.mount({ ...call('get_task', { id: 'gone' }, { id: 'gone', state: 'running', task: 'Fix the docs' }), surface: 'desktop' })
  await clock.settle()
  await clock.advance(60_000)
  expect(seen.calls.filter(c => c.args.id === 'gone').length).toBe(1)
  await gone.unmount()
})

test('the card of a running task follows it: its steps as it goes, then its pull request', async ($, on) => {
  const running = {
    id: 't2',
    state: 'running',
    repo: 'api',
    task: 'Code from the chat',
    round: 2,
    phase: 'gates',
    machine: 'workstation',
    started: new Date(NOW - 14 * 60_000).toISOString(),
  }
  const done = { id: 't2', state: 'done', repo: 'api', task: 'Code from the chat', pr: 'https://github.com/acme/api/pull/7', pr_state: 'draft' }
  let reads = 0
  const { seen, clock } = world(on, { get_task: () => (++reads <= 2 ? running : done) })
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })

  const ui = await $.ui.mount({ ...call('get_task', { id: 't2' }, running), surface: 'desktop' })
  await clock.settle()
  expect(await ui.find({ type: 'Text', text: 'ronda 2 · workstation · 14 min' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'Comprobaciones' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'En marcha' })).toBeDefined()

  await clock.advance(10_000)
  expect(await ui.find({ type: 'Text', text: 'En marcha' })).toBeDefined()
  await clock.advance(10_000)
  expect(reads).toBe(3)
  expect(await ui.find({ type: 'Text', text: 'Hecha' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'api · api#7 · borrador' })).toBeDefined()
  expect((await ui.find({ type: 'Link' }))?.props.href).toBe('https://github.com/acme/api/pull/7')

  const asked = seen.calls.length
  await clock.advance(60_000)
  expect(seen.calls.length).toBe(asked)
  await ui.unmount()
})

test('a pull request has its card, and Decide asks Claude to go through its open decisions', async ($, on) => {
  const { seen, clock } = world(on, {})
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  const pull = {
    pull: 'acme/api#7',
    title: 'fix(pager): keep the page',
    state: 'open',
    url: 'https://github.com/acme/api/pull/7',
    files: 5,
    additions: 238,
    deletions: 107,
    overlaps_with: [3, 4],
    decisions: [{ id: 'd1', open: true }, { id: 'd2', open: false }],
  }
  for (const surface of SURFACES) {
    const ui = await $.ui.mount({ ...call('get_pull', { repo: 'api', number: 7 }, pull), surface })
    await clock.settle()
    expect(await ui.find({ type: 'Text', text: 'api#7 · +238 −107 · 5 ficheros' })).toBeDefined()
    expect(await ui.find({ type: 'Text', text: '1 decisión abierta' })).toBeDefined()
    expect(await ui.find({ type: 'Text', text: 'solapa con 2 PRs' })).toBeDefined()
    await ui.unmount()
  }
  const ui = await $.ui.mount({ ...call('get_pull', { number: 7 }, pull), surface: 'desktop' })
  await ui.press({ key: 'decide' })
  expect(seen.told).toEqual(['Vamos con las decisiones abiertas de api#7'])
  await ui.unmount()
})

test('kamar status has one line of what waits and runs, and a tool of no one else has a card', async ($, on) => {
  const { clock } = world(on, {})
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  const status = { waiting_for_user: [{ id: 'a' }], running: [{ id: 'b' }, { id: 'c' }], queued: [] }

  let ui = await $.ui.mount({ ...call('status', {}, status), surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: '1 te espera · 2 en marcha' })).toBeDefined()
  await ui.unmount()

  ui = await $.ui.mount({ ...call('get_task', { id: 't1' }, { id: 't1', state: 'done', task: 'Fix the pager' }, 'mcp__other__get_task'), surface: 'desktop' })
  await clock.settle()
  expect(await ui.find({ type: 'Text', text: 'Fix the pager' })).toBeUndefined()
  await ui.unmount()
})

test('on mobile the row and its card share one border, which the app draws as a card', async ($, on) => {
  const { clock } = world(on, { get_task: () => ({ id: 't1', state: 'done', task: 'Fix the pager', repo: 'api' }) })
  await $.session.start({ cwd: '/', surface: 'mobile', isInteractive: true })
  const done = call('get_task', { id: 't1' }, { id: 't1', state: 'done', task: 'Fix the pager', repo: 'api' })
  for (const surface of ['mobile', 'desktop'] as const) {
    const ui = await $.ui.mount({ ...done, surface })
    await clock.settle()
    const boxes = await ui.findAll({ type: 'Box' })
    expect(boxes.filter(b => b.props.borderStyle === 'round').length).toBe(1)
    expect(boxes.some(b => b.props.paddingX === 'md')).toBe(surface === 'desktop')
    await ui.unmount()
  }
})

test('with cards off a kamar tool has no card', { options: { cards: false } }, async ($, on) => {
  const { seen, clock } = world(on, { get_task: () => ({ id: 't1', state: 'running', task: 'Fix the pager' }) })
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  const ui = await $.ui.mount({ ...call('get_task', { id: 't1' }, { id: 't1', state: 'running', task: 'Fix the pager' }), surface: 'desktop' })
  await clock.settle()
  expect(await ui.find({ type: 'Text', text: 'Fix the pager' })).toBeUndefined()
  expect(seen.calls).toEqual([])
  await ui.unmount()
})

test('what a kamar tool answered is read from the result as the transcript keeps it', () => {
  const task = { id: 't1', state: 'queued', queued_ahead: 2 }
  for (const output of [
    JSON.stringify(task),
    [{ type: 'text', text: JSON.stringify(task) }],
    { content: [{ type: 'text', text: JSON.stringify(task) }], isError: false },
    task,
  ]) {
    expect(payload(output)).toEqual(task)
  }
  expect(payload([{ id: 'a' }, { id: 'b' }])).toEqual([{ id: 'a' }, { id: 'b' }])
  expect(payload('not json')).toBeNull()
  expect(taskOf({ repo: 'api', task: 'Fix the pager' }, task)).toMatchObject({ id: 't1', repo: 'api', task: 'Fix the pager', ahead: 2 })
  expect(taskOf({}, { state: 'done' })).toBeNull()
})
