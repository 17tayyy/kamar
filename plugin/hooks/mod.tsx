// kamar's mod for the Claude Code app. It runs kamar feed for the session and, from what it says:
//   - a notice for each change of a task the session queued or follows that asks something of the user (done, waiting
//     for them, stopped short, cancelled): a toast for the user and the line kamar watch would print for Claude, which
//     wakes the session as kamar watch under Monitor does;
//   - a band above the prompt while something of kamar waits for the user: how many wait and how many run.
// Each part can be turned off in the plugin's options.
import { atom, read, update } from 'claude-code'
import type { EngineInterface, Register } from 'claude-code'

import type { KamarCounts } from '../types'

// counts is what kamar feed last said waits and runs; null until it says.
const counts = atom({ plugin: 'kamar', key: 'counts' } as const, null as KamarCounts | null, { shape: 'counts-1' })

// A task as kamar feed tells it.
type FeedTask = {
  id: string
  state: string
  repo: string
  task: string
  pr: string
  secret: string
  back_in_queue: boolean
}

type FeedLine = { kind: 'news'; line: string; task: FeedTask } | { kind: 'counts'; waiting: number; running: number }

const en = {
  waiting: (n: number) => (n === 1 ? '1 waits for you' : `${n} wait for you`),
  running: (n: number) => `${n} running`,
  see: 'See',
  ask: 'What waits for me in kamar?',
  done: 'done',
  ready: (pr: string) => `done · ${pr} ready to review`,
  asks: 'asks you something',
  secret: (name: string) => `waits for the secret ${name}`,
  not_done: 'not done',
  needs_human: 'needs a person',
  failed: 'failed',
  cancelled: 'cancelled',
  again: 'back in the queue',
}

type Words = typeof en

const es: Words = {
  waiting: n => (n === 1 ? '1 te espera' : `${n} te esperan`),
  running: n => `${n} en marcha`,
  see: 'Ver',
  ask: '¿Qué me espera en kamar?',
  done: 'hecha',
  ready: pr => `hecha · ${pr} listo para revisar`,
  asks: 'te pregunta algo',
  secret: name => `espera el secreto ${name}`,
  not_done: 'no se pudo hacer',
  needs_human: 'necesita a una persona',
  failed: 'falló',
  cancelled: 'cancelada',
  again: 'vuelve a la cola',
}

// spanish says whether the person reads Spanish: the language they set in Claude Code, or else their locale.
export function spanish(language: string | undefined, locale: string | undefined): boolean {
  if (language) {
    return /^(es|spa|espa)/i.test(language.trim())
  }
  return /^es/i.test(locale ?? '')
}

// short names a pull request by its repository and number: https://github.com/acme/api/pull/7 is api#7.
export function short(pr: string): string {
  const m = /\/([^/]+)\/pull\/(\d+)\/?$/.exec(pr)
  return m ? `${m[1]}#${m[2]}` : pr
}

// toast is the user's one line for a change of a task: what it asked, cut, and what came of it.
export function toast(t: FeedTask, w: Words): string {
  const what = t.task.split('\n')[0]!.trim()
  const title = what.length > 80 ? `${what.slice(0, 79)}…` : what
  let came: string
  switch (t.state) {
    case 'done':
      came = t.pr ? w.ready(short(t.pr)) : w.done
      break
    case 'waiting':
      came = t.secret ? w.secret(t.secret) : w.asks
      break
    case 'not_done':
    case 'needs_human':
    case 'failed':
    case 'cancelled':
      came = w[t.state]
      break
    default:
      came = t.back_in_queue ? w.again : t.state
  }
  return `${title} · ${came}`
}

// A drawing of the band's sign: the circle with an exclamation of what waits.
const WAITS =
  '<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16"><circle cx="8" cy="8" r="7" fill="#C27C0E"/><path d="M8 4.6v4" stroke="#fff" stroke-width="1.8" stroke-linecap="round"/><circle cx="8" cy="11.3" r="1" fill="#fff"/></svg>'

// words are the person's language, read as the session starts.
let words: Words = en

// take acts on one line of kamar feed.
async function take($: EngineInterface, raw: string) {
  let line: FeedLine
  try {
    line = JSON.parse(raw) as FeedLine
  } catch {
    return
  }
  if (line.kind === 'counts') {
    const now: KamarCounts = { waiting: line.waiting ?? 0, running: line.running ?? 0 }
    await update($, counts, () => now)
    return
  }
  if (line.kind !== 'news' || !line.task) {
    return
  }
  $.ui.toast(toast(line.task, words), { timeoutMs: 8000 })
  await $.prompt.submit({ text: line.line, wait: false })
}

// follow runs kamar feed for the session as long as the mod is loaded, and runs it again when it ends, waiting
// longer each time it ends at once, as when this computer's kamar is too old to have it.
async function follow($: EngineInterface, notices: boolean, env: Record<string, string>) {
  const home = await $.env.get('HOME')
  const argv = [home ? `${home}/.local/bin/kamar` : 'kamar', 'feed', ...(notices ? [] : ['--counts'])]
  let wait = 1000
  for (;;) {
    const began = await $.clock.now()
    let rest = ''
    try {
      for await (const piece of $.process.spawn({ argv, env })) {
        if (piece.stream === 'stderr') {
          $.ui.log(piece.text, { to: 'debug' })
          continue
        }
        rest += piece.text
        for (let at = rest.indexOf('\n'); at >= 0; at = rest.indexOf('\n')) {
          const raw = rest.slice(0, at)
          rest = rest.slice(at + 1)
          await take($, raw)
        }
      }
    } catch (err) {
      $.ui.log(`kamar feed: ${String(err)}`, { to: 'debug' })
    }
    if ((await $.clock.now()) - began > 60_000) {
      wait = 1000
    }
    await $.clock.sleep(wait)
    wait = Math.min(wait * 2, 60_000)
  }
}

// language reads the language the person set in Claude Code's settings.
async function language($: EngineInterface): Promise<string | undefined> {
  const dir = (await $.env.get('CLAUDE_CONFIG_DIR')) ?? `${(await $.env.get('HOME')) ?? ''}/.claude`
  try {
    const settings = JSON.parse(await $.fs.read(`${dir}/settings.json`)) as { language?: unknown }
    return typeof settings.language === 'string' ? settings.language : undefined
  } catch {
    return undefined
  }
}

export const register: Register = (on, options) => {
  const notices = options.notices !== false
  const band = options.band !== false

  on('session.start', async ($, e, next) => {
    const started = await next(e)
    words = spanish(await language($), (await $.env.get('LC_ALL')) || (await $.env.get('LANG'))) ? es : en
    // Only a session a person attends: never the agents kamar runs, nor its own app's conversations, which kamar
    // tells by itself.
    const env = await $.process.hookEnv()
    if ((notices || band) && env.CLAUDE_CODE_SESSION_ATTENDED === '1' && !(await $.env.get('KAMAR_CHAT'))) {
      void follow($, notices, env).catch(() => {})
    }
    return started
  })

  on('ui.render', { component: 'AbovePrompt' }, async ($, e, next) => {
    const now = band ? await read($, counts) : null
    if (!now || now.waiting === 0 || e.props.hasSurvey) {
      return next(e)
    }
    const ui = $.ui.resolve(e)
    const { Box, Text, Button } = ui
    const sign = 'Svg' in ui && ui.Svg ? <ui.Svg source={WAITS} alt="" /> : <Text color="warning">!</Text>
    return (
      <Box flexDirection="row" alignItems="center" gap="sm">
        {sign}
        <Text>
          <Text bold>{words.waiting(now.waiting)}</Text>
          {now.running > 0 ? ` · ${words.running(now.running)}` : ''}
        </Text>
        <Box flexGrow={1} />
        <Button
          key="see"
          label={words.see}
          onPress={() => $.prompt.submit({ text: words.ask, asUser: true, consent: 'Pressed See on the band of kamar' })}
        />
      </Box>
    )
  })
}
