import { expect, mock, test } from 'claude-code/testing'
import type { On } from 'claude-code'

import { KAMAR, short, spanish, toast } from './mod'
import { english, spanishWords } from './words'

const BAND = {
  plugin: 'kamar',
  component: 'AbovePrompt',
  requestId: 'kamar',
  props: { hasSurvey: false, isCollapsed: false, isWorking: false, maxRows: 3, bodyColumns: 80, scroll: { offset: 0, bodyRows: 3 }, view: {} },
} as const

const waits = {
  kind: 'news',
  line: 'kamar task t1 asks the user (api): Which pager?',
  task: { id: 't1', state: 'waiting', repo: 'api', task: 'Fix the pager', pr: '', secret: '', back_in_queue: false },
}

// world stands for the engine beneath kamar's mod: a session whose kamar feed writes lines, and what the mod did with
// them. The feed's child ends after its lines, and the mod's wait before running it again is held by the clock. The
// first prompts the mod submits, as many as refused, fail.
function world(on: On, lines: object[], env: Record<string, string> = { HOME: '/home/u', LANG: 'es_ES.UTF-8' }, attended = '1', refused = 0) {
  const seen = { argv: [] as string[][], toasts: [] as string[], told: [] as { text: string; asUser?: boolean }[], commands: [] as string[] }
  const clock = mock.clock(on)
  mock.env(on, env)
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('process.hookEnv', () => ({ value: { CLAUDE_CODE_SESSION_ID: 's', CLAUDE_CODE_SESSION_ATTENDED: attended } }))
  on('process.spawn', async function* (_, e) {
    seen.argv.push([...e.argv])
    yield { stream: 'stdout' as const, text: lines.map(l => JSON.stringify(l) + '\n').join('') }
    return { value: { code: 0, signal: null } }
  })
  on('ui.toast', (_, e) => {
    seen.toasts.push(String(e.text))
    return { value: undefined }
  })
  on('ui.log', () => ({ value: undefined }))
  mock.store(on)
  on('command.register', (_, e) => {
    seen.commands.push(e.description)
    return { value: { command: e.name } }
  })
  let isOpen = false
  on('ui.open', () => {
    isOpen = true
    return { value: { isPlaced: true } }
  })
  on('ui.close', () => {
    isOpen = false
    return { value: undefined }
  })
  on('ui.panes', () => ({ value: isOpen ? [{ id: 'kamar', title: 'kamar', isShown: true, isFocused: false, isPlaced: true }] : [] }))
  on('mcp.call', () => ({ value: { content: [{ type: 'text', text: 'no kamar here' }], isError: true } }))
  on('prompt.submit', (_, e) => {
    if (refused-- > 0) {
      throw new Error('the session takes no prompt now')
    }
    seen.told.push({ text: e.text })
    return { text: e.text }
  })
  return { seen, clock }
}

test('a task of the session that waits shows a toast and tells Claude its line', async ($, on) => {
  const { seen, clock } = world(on, [waits, { kind: 'counts', waiting: 1, running: 0 }])
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  await clock.settle()

  expect(seen.argv[0]).toEqual(['/bin/sh', '-c', KAMAR, 'kamar', 'feed'])
  expect(seen.toasts).toEqual(['Fix the pager · te pregunta algo'])
  expect(seen.told.map(t => t.text)).toEqual([waits.line])
})

// failed is a line of kamar feed for a task that failed, with more news of the same look after it, if it says so.
const failed = (id: string, more?: number) => ({
  kind: 'news',
  line: `kamar task ${id} failed (api): it broke`,
  task: { id, state: 'failed', repo: 'api', task: `Fix ${id}`, pr: '', secret: '', back_in_queue: false },
  ...(more ? { more } : {}),
})

for (const { what, lines, told } of [
  { what: 'three news of one look reach Claude in one message', lines: [failed('a', 2), failed('b', 1), failed('c')], told: [['a', 'b', 'c']] },
  { what: 'news of two looks reach Claude in a message each', lines: [failed('a', 1), failed('b'), failed('c')], told: [['a', 'b'], ['c']] },
  { what: 'news of a kamar that does not say how many are left reach Claude one by one', lines: [failed('a'), failed('b')], told: [['a'], ['b']] },
  { what: 'news of a feed cut halfway through a look reach Claude all the same', lines: [failed('a', 2), failed('b', 1)], told: [['a', 'b']] },
]) {
  test(what, async ($, on) => {
    const { seen, clock } = world(on, lines)
    await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
    await clock.settle()

    expect(seen.told.map(t => t.text)).toEqual(told.map(ids => ids.map(id => failed(id).line).join('\n')))
    expect(seen.toasts.length).toBe(lines.length)
  })
}

test('a feed cut halfway through a look runs again though its news did not reach Claude', async ($, on) => {
  const { seen, clock } = world(on, [failed('a', 2)], undefined, '1', 1)
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  await clock.settle()
  expect(seen.argv.length).toBe(1)
  expect(seen.told).toEqual([])

  await clock.advance(1000)
  await clock.settle()
  expect(seen.argv.length).toBe(2)
  expect(seen.told.map(t => t.text)).toEqual([failed('a').line])
})

test('the band says what waits and runs, on every surface, and without the panel its button asks Claude', { options: { panel: false } }, async ($, on) => {
  const { seen, clock } = world(on, [{ kind: 'counts', waiting: 2, running: 3 }])
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  await clock.settle()

  for (const surface of ['terminal', 'desktop', 'vscode', 'mobile'] as const) {
    const ui = await $.ui.mount({ ...BAND, surface })
    expect((await ui.find({ type: 'Text', text: /2 te esperan/ }))?.text).toContain('3 en marcha')
    // Its mark is a letter on the terminal, which draws no Svg, and a drawing elsewhere.
    expect((await ui.find({ type: 'Text', text: '!' }))?.props.color).toBe(surface === 'terminal' ? 'warning' : undefined)
    expect((await ui.findAll({ type: 'Svg' })).length).toBe(surface === 'terminal' ? 0 : 1)
    await ui.unmount()
  }
  const ui = await $.ui.mount({ ...BAND, surface: 'desktop' })
  await ui.press({ key: 'see' })
  expect(seen.told.map(t => t.text)).toEqual(['¿Qué me espera en kamar?'])
  await ui.unmount()
})

test('with nothing waiting there is no band', async ($, on) => {
  on('ui.render', ($, e) => {
    const { Text } = $.ui.resolve(e)
    return <Text>engine</Text>
  })
  const { clock } = world(on, [{ kind: 'counts', waiting: 0, running: 4 }])
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  await clock.settle()

  const ui = await $.ui.mount({ ...BAND, surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: /en marcha/ })).toBeUndefined()
  await ui.unmount()
})

test('with notices off the feed only counts, and nothing is told', { options: { notices: false } }, async ($, on) => {
  const { seen, clock } = world(on, [{ kind: 'counts', waiting: 1, running: 0 }])
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  await clock.settle()

  expect(seen.argv[0]).toEqual(['/bin/sh', '-c', KAMAR, 'kamar', 'feed', '--counts'])
  expect(seen.toasts).toEqual([])
})

test('a session nobody attends runs no feed', async ($, on) => {
  const { seen, clock } = world(on, [waits], { HOME: '/home/u' }, '0')
  await $.session.start({ cwd: '/', surface: null, isInteractive: false })
  await clock.settle()
  expect(seen.argv).toEqual([])
})

test('with the band off there is no band', { options: { band: false } }, async ($, on) => {
  on('ui.render', ($, e) => {
    const { Text } = $.ui.resolve(e)
    return <Text>engine</Text>
  })
  const { clock } = world(on, [{ kind: 'counts', waiting: 2, running: 0 }])
  await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
  await clock.settle()

  const ui = await $.ui.mount({ ...BAND, surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: /te esperan/ })).toBeUndefined()
  await ui.unmount()
})

for (const { locale, about, closed, opened } of [
  { locale: 'es_ES.UTF-8', about: 'Abre o cierra el panel de kamar', closed: 'Panel de kamar cerrado.', opened: 'Panel de kamar abierto.' },
  { locale: 'en_US.UTF-8', about: "Open or close kamar's panel", closed: "kamar's panel closed.", opened: "kamar's panel opened." },
]) {
  test(`/kamar answers in the person's language, with ${locale}`, async ($, on) => {
    const { seen, clock } = world(on, [{ kind: 'counts', waiting: 0, running: 0 }], { HOME: '/home/u', LANG: locale })
    await $.session.start({ cwd: '/', surface: 'desktop', isInteractive: true })
    await clock.settle()
    expect(seen.commands).toEqual([about])
    const typed = { command: 'kamar', args: '', origin: { kind: 'composer' }, presentation: { isFullscreen: false, columns: 120 } } as const
    expect((await $.command.run(typed)).text).toBe(closed)
    expect((await $.command.run(typed)).text).toBe(opened)
  })
}

test('the toast says what came of each task, in the person language', async () => {
  const task = { id: 't', state: 'done', repo: 'api', task: 'Fix the pager\nand its test', pr: 'https://github.com/acme/api/pull/7', secret: '', back_in_queue: false }
  const en = english
  expect(toast(task, en)).toBe('Fix the pager · done · api#7 ready to review')
  expect(toast({ ...task, state: 'waiting', secret: 'TOKEN' }, en)).toBe('Fix the pager · waits for the secret TOKEN')
  expect(toast({ ...task, state: 'queued', back_in_queue: true }, en)).toBe('Fix the pager · back in the queue')
  expect(toast({ ...task, state: 'queued' }, spanishWords)).toBe('Fix the pager · en cola')
  expect(toast({ ...task, state: 'unheard_of' }, spanishWords)).toBe('Fix the pager')
  expect(short('https://github.com/acme/api/pull/7')).toBe('api#7')
  expect(spanish('Español', 'en_US.UTF-8')).toBe(true)
  expect(spanish('English', 'es_ES.UTF-8')).toBe(false)
  expect(spanish(undefined, 'es_ES.UTF-8')).toBe(true)
  expect(spanish(undefined, undefined)).toBe(false)
})
