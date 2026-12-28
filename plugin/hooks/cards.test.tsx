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

// group is a run of calls of kamar's tools as the transcript folds it into one line, each ended as call has it.
function group(calls: ReturnType<typeof call>[], over: { isExpanded?: boolean; isRunning?: boolean; isErrored?: boolean } = {}) {
  const { isExpanded = false, ...ended } = over
  return {
    plugin: 'kamar',
    component: 'ToolGroup',
    requestId: 'group-1',
    props: {
      calls: calls.map((c, i) => ({ ...c.props, ...ended, tool_use_id: `call-${i}` })),
      isActive: false,
      isExpanded,
    },
  } as const
}

// engineRow stands for the row the engine draws itself, which the mod's hook has to keep above the card.
function engineRow(on: On) {
  on('ui.render', ($, e) => {
    const { Text } = $.ui.resolve(e)
    return <Text>engine row</Text>
  })
}

const SURFACES = ['terminal', 'desktop', 'vscode', 'mobile'] as const

test('a task queued to the backlog has its card, and its button starts it and follows it', async ($, on) => {
  let state = 'backlog'
  const { seen, clock } = world(on, {
    get_task: () => ({ id: 't1', state, repo: 'api', task: 'Fix the pager', position: 435, starts_alone: true, phase: 'work', round: 1 }),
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
    // Its position only orders the backlog, so the card does not say it as its place there.
    expect(await ui.find({ type: 'Text', text: 'api · arranca sola' })).toBeDefined()
    expect(await ui.find({ type: 'Text', text: /435/ })).toBeUndefined()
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

test('under the line of a folded group goes the card or the line of each of its calls, on every surface', async ($, on) => {
  engineRow(on)
  const tasks: Record<string, object> = {
    t1: { id: 't1', state: 'done', task: 'Fix the pager', repo: 'api' },
    t2: { id: 't2', state: 'done', task: 'Fix the docs', repo: 'web' },
  }
  const { clock } = world(on, { get_task: args => tasks[String(args.id)] })
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  const folded = group([
    call('get_task', { id: 't1' }, tasks.t1),
    call('status', {}, { waiting_for_user: [{ id: 'a' }], running: [] }),
    call('Read', { file_path: '/w/a.go' }, 'package a', 'Read'),
    call('get_task', { id: 't2' }, tasks.t2),
  ])
  for (const surface of SURFACES) {
    const ui = await $.ui.mount({ ...folded, surface })
    await clock.settle()
    const texts = (await ui.findAll({ type: 'Text' })).map(t => t.text)
    const said = texts.filter(t => ['engine row', 'Fix the pager', '1 te espera', 'Fix the docs'].includes(t))
    expect(said).toEqual(['engine row', 'Fix the pager', '1 te espera', 'Fix the docs'])
    // On mobile the line and its cards share one border; elsewhere each card has its own.
    const borders = (await ui.findAll({ type: 'Box' })).filter(b => b.props.borderStyle === 'round').length
    expect(borders).toBe(surface === 'mobile' ? 1 : 2)
    await ui.unmount()
  }
})

test('each mark of the cards is a letter on the terminal and a drawing elsewhere', async ($, on) => {
  const tasks: Record<string, object> = {
    done: { id: 'done', state: 'done', task: 'Fix the pager', repo: 'api' },
    waiting: { id: 'waiting', state: 'waiting', task: 'Fix the docs', repo: 'web', question: 'Which ones?' },
    failed: { id: 'failed', state: 'failed', task: 'Fix the feed', repo: 'blog' },
    running: { id: 'running', state: 'running', task: 'Fix the cache', repo: 'api', phase: 'work', round: 1 },
  }
  const { clock } = world(on, { get_task: args => tasks[String(args.id)] })
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  const read = (id: string) => call('get_task', { id }, tasks[id])
  const cases = [
    { drawn: read('done'), marks: [['✓', 'success']] },
    { drawn: read('waiting'), marks: [['!', 'warning']] },
    { drawn: read('failed'), marks: [['✕', 'error']] },
    // The running task's own mark, then those of its five steps.
    { drawn: read('running'), marks: [['◐', 'claude'], ['✓', 'success'], ['◐', 'claude'], ['○', 'subtle'], ['○', 'subtle'], ['○', 'subtle']] },
    { drawn: call('get_pull', { number: 7 }, { pull: 'acme/api#7', title: 'Keep the page', state: 'open' }), marks: [['⎇', 'success']] },
    { drawn: call('status', {}, { waiting_for_user: [{ id: 'a' }], running: [] }), marks: [['!', 'warning']] },
    { drawn: call('list_pulls', {}, []), marks: [['✓', 'success']] },
    { drawn: group([read('done'), read('waiting')]), marks: [['✓', 'success'], ['!', 'warning']] },
  ]
  for (const { drawn, marks } of cases) {
    for (const surface of SURFACES) {
      const ui = await $.ui.mount({ ...drawn, surface })
      await clock.settle()
      const letters = (await ui.findAll({ type: 'Text' })).filter(t => /^[○◐✓!✕–⎇]$/.test(t.text)).map(t => [t.text, t.props.color])
      expect(letters).toEqual(surface === 'terminal' ? marks : [])
      // Each letter is in a box of its own that does not shrink, so it keeps its column in a long row.
      const kept = (await ui.findAll({ type: 'Box' })).filter(b => b.props.flexShrink === 0 && /^[○◐✓!✕–⎇]$/.test(b.text))
      expect(kept.length).toBe(letters.length)
      expect((await ui.findAll({ type: 'Svg' })).length).toBe(surface === 'terminal' ? 0 : marks.length)
      await ui.unmount()
    }
  }
})

test('unfolded, a group leaves the cards to the rows of its calls', async ($, on) => {
  engineRow(on)
  const { seen, clock } = world(on, { get_task: () => ({ id: 't1', state: 'done', task: 'Fix the pager', repo: 'api' }) })
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  const read = call('get_task', { id: 't1' }, { id: 't1', state: 'done', task: 'Fix the pager', repo: 'api' })
  const ui = await $.ui.mount({ ...group([read], { isExpanded: true }), surface: 'terminal' })
  await clock.settle()
  expect((await ui.findAll({ type: 'Text' })).map(t => t.text)).toEqual(['engine row'])
  expect(seen.calls).toEqual([])
  await ui.unmount()
})

test('a call that runs or failed adds nothing under the line of its group', async ($, on) => {
  engineRow(on)
  const { seen, clock } = world(on, {})
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  const read = call('get_task', { id: 't1' }, { id: 't1', state: 'running', task: 'Fix the pager', repo: 'api' })
  for (const over of [{ isRunning: true }, { isErrored: true }]) {
    const ui = await $.ui.mount({ ...group([read], over), surface: 'terminal' })
    await clock.settle()
    expect((await ui.findAll({ type: 'Text' })).map(t => t.text)).toEqual(['engine row'])
    await ui.unmount()
  }
  expect(seen.calls).toEqual([])
})

test('two tasks of the backlog in a group each start with their own button', async ($, on) => {
  const { seen, clock } = world(on, {
    get_task: args => ({ id: args.id, state: 'backlog', task: `Task ${args.id}`, repo: 'api' }),
    start_task: args => ({ id: args.id, state: 'queued' }),
  })
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  const read = (id: string) => call('get_task', { id }, { id, state: 'backlog', task: `Task ${id}`, repo: 'api' })
  const ui = await $.ui.mount({ ...group([read('t1'), read('t2')]), surface: 'desktop' })
  await clock.settle()
  await ui.press({ key: 'start-call-1' })
  await clock.settle()
  expect(seen.calls.filter(c => c.tool === 'start_task').map(c => c.args.id)).toEqual(['t2'])
  await ui.unmount()
})

test('a call folded into a compact row of its own, with no group, has its card once', async ($, on) => {
  engineRow(on)
  const { clock } = world(on, { get_task: () => ({ id: 't1', state: 'done', task: 'Fix the pager', repo: 'api' }) })
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  const read = call('get_task', { id: 't1' }, { id: 't1', state: 'done', task: 'Fix the pager', repo: 'api' })
  for (const isExpanded of [false, true]) {
    const ui = await $.ui.mount({ ...read, props: { ...read.props, isExpanded }, surface: 'desktop' })
    await clock.settle()
    const texts = (await ui.findAll({ type: 'Text' })).map(t => t.text)
    expect(texts.filter(t => t === 'engine row' || t === 'Fix the pager')).toEqual(['engine row', 'Fix the pager'])
    await ui.unmount()
  }
})

test('with cards off a kamar tool has no card', { options: { cards: false } }, async ($, on) => {
  const { seen, clock } = world(on, { get_task: () => ({ id: 't1', state: 'running', task: 'Fix the pager' }) })
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  const ui = await $.ui.mount({ ...call('get_task', { id: 't1' }, { id: 't1', state: 'running', task: 'Fix the pager' }), surface: 'desktop' })
  await clock.settle()
  expect(await ui.find({ type: 'Text', text: 'Fix the pager' })).toBeUndefined()
  await ui.unmount()

  const read = call('get_task', { id: 't1' }, { id: 't1', state: 'running', task: 'Fix the pager' })
  const folded = await $.ui.mount({ ...group([read]), surface: 'desktop' })
  await clock.settle()
  expect(await folded.find({ type: 'Text', text: 'Fix the pager' })).toBeUndefined()
  expect(seen.calls).toEqual([])
  await folded.unmount()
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
