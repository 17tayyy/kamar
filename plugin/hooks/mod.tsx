// kamar's mod for the Claude Code app. It runs kamar feed for the session and, from what it says:
//   - a notice for each change of a task the session queued or follows that asks something of the user (done, waiting
//     for them, stopped short, cancelled): a toast for the user and the line kamar watch would print for Claude, which
//     wakes the session as kamar watch under Monitor does, once for all that one look at the tasks found;
//   - a band above the prompt while something of kamar waits for the user: how many wait and how many run.
// It also draws a card under each call of kamar's tools (cards.tsx), and kamar's panel beside the chat (panel.tsx), which
// /kamar opens and closes. Each part can be turned off in the plugin's options.
import { atom, read, update } from 'claude-code'
import type { EngineInterface, Register } from 'claude-code'

import type { KamarCounts } from '../types'
import { cardOf, drawable, followCards, short, under } from './cards'
import type { Shown } from './cards'
import { PANE, drawPanel, followPanel, isOpen, openPanel, pokePanel, rememberProject } from './panel'
import { chooseWords, lang } from './words'
import type { Words } from './words'

export { short } from './cards'
export { spanish } from './words'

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

// more is how many news of the same look come after this one; a kamar too old to say it leaves it out.
type FeedLine = { kind: 'news'; line: string; task: FeedTask; more?: number } | { kind: 'counts'; waiting: number; running: number }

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
      came = t.back_in_queue ? w.again : (w.state[t.state] ?? '').toLowerCase()
  }
  return came ? `${title} · ${came}` : title
}

// A drawing of the band's sign: the circle with an exclamation of what waits.
const WAITS =
  '<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16"><circle cx="8" cy="8" r="7" fill="#C27C0E"/><path d="M8 4.6v4" stroke="#fff" stroke-width="1.8" stroke-linecap="round"/><circle cx="8" cy="11.3" r="1" fill="#fff"/></svg>'

// tell gives Claude the lines held in news as one message, and leaves none held.
async function tell($: EngineInterface, news: string[]) {
  if (news.length > 0) {
    await $.prompt.submit({ text: news.splice(0).join('\n'), wait: false })
  }
}

// take acts on one line of kamar feed, holding in news the lines for Claude until the last one of their look.
async function take($: EngineInterface, raw: string, news: string[]) {
  let line: FeedLine
  try {
    line = JSON.parse(raw) as FeedLine
  } catch {
    return
  }
  pokePanel()
  if (line.kind === 'counts') {
    const now: KamarCounts = { waiting: line.waiting ?? 0, running: line.running ?? 0 }
    await update($, counts, () => now)
    return
  }
  if (line.kind !== 'news' || !line.task) {
    return
  }
  $.ui.toast(toast(line.task, lang.words), { timeoutMs: 8000 })
  news.push(line.line)
  if (!line.more) {
    await tell($, news)
  }
}

// KAMAR runs the kamar of this computer, wherever it is, as kamar.sh does for the hooks.
export const KAMAR =
  'k=$(cat "${XDG_STATE_HOME:-$HOME/.local/state}/kamar/program" 2>/dev/null); [ -f "$k" ] && [ -x "$k" ] || k=$(command -v kamar) || k=$HOME/.local/bin/kamar; exec "$k" "$@"'

// follow runs kamar feed for the session as long as the mod is loaded, and runs it again when it ends, waiting
// longer each time it ends at once, as when this computer's kamar is too old to have it.
async function follow($: EngineInterface, notices: boolean, env: Record<string, string>) {
  const argv = ['/bin/sh', '-c', KAMAR, 'kamar', 'feed', ...(notices ? [] : ['--counts'])]
  let wait = 1000
  for (;;) {
    const began = await $.clock.now()
    let rest = ''
    const news: string[] = []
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
          await take($, raw, news)
        }
      }
    } catch (err) {
      $.ui.log(`kamar feed: ${String(err)}`, { to: 'debug' })
    }
    // kamar does not tell again what a feed cut halfway through a look wrote.
    try {
      await tell($, news)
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

export const register: Register = (on, options) => {
  const notices = options.notices !== false
  const band = options.band !== false
  const cards = options.cards !== false
  const panel = options.panel !== false

  on('session.start', async ($, e, next) => {
    const started = await next(e)
    await chooseWords($)
    // Only a session a person attends: never the agents kamar runs.
    const env = await $.process.hookEnv()
    const attended = env.CLAUDE_CODE_SESSION_ATTENDED === '1'
    if ((notices || band) && attended) {
      void follow($, notices, env).catch(() => {})
    }
    if (cards) {
      void followCards($).catch(() => {})
    }
    if (panel && attended) {
      await $.command.register({ name: 'kamar', description: lang.words.command })
      await rememberProject($, e.cwd)
      void followPanel($).catch(() => {})
      void openPanel($).catch(() => {})
    }
    return started
  })

  on('ui.render', { component: 'AbovePrompt' }, async ($, e, next) => {
    const now = band ? await read($, counts) : null
    if (!now || now.waiting === 0 || e.props.hasSurvey) {
      return next(e)
    }
    const ui = drawable($.ui.resolve(e), e.surface)
    const { Box, Text, Button } = ui
    const sign = 'Svg' in ui && ui.Svg ? <ui.Svg source={WAITS} alt="" /> : <Text color="warning">!</Text>
    return (
      <Box flexDirection="row" alignItems="center" gap="sm">
        {sign}
        <Text>
          <Text bold>{lang.words.waiting(now.waiting)}</Text>
          {now.running > 0 ? ` · ${lang.words.running(now.running)}` : ''}
        </Text>
        <Box flexGrow={1} />
        <Button
          key="see"
          label={lang.words.see}
          onPress={() =>
            panel
              ? openPanel($)
              : $.prompt.submit({ text: lang.words.ask, asUser: true, consent: 'Pressed See on the band of kamar' })
          }
        />
      </Box>
    )
  })

  on('command.run', { command: 'kamar' }, async $ => {
    const open = await isOpen($)
    await openPanel($, !open)
    return { text: open ? lang.words.closed : lang.words.opened }
  })

  on('ui.render', { component: 'Pane', requestId: 'kamar' }, async ($, e) => drawPanel($, drawable($.ui.resolve(e), e.surface), e.props.placement, e.surface))

  on('ui.render', { component: 'ToolUse' }, async ($, e, next) => {
    if (!cards) {
      return next(e)
    }
    const ui = drawable($.ui.resolve(e), e.surface)
    const shown = await cardOf($, e.props, e.props.onScreen !== null, ui, e.surface)
    return shown ? under(ui, e.surface, await next(e), [shown]) : next(e)
  })

  // Unfolded, each call of the group has a row of its own, a ToolUse, with its card.
  on('ui.render', { component: 'ToolGroup' }, async ($, e, next) => {
    if (!cards || e.props.isExpanded) {
      return next(e)
    }
    const ui = drawable($.ui.resolve(e), e.surface)
    const shown: Shown[] = []
    for (const [i, call] of e.props.calls.entries()) {
      const one = await cardOf($, call, e.props.onScreen !== null, ui, e.surface, call.tool_use_id ?? String(i))
      if (one) {
        shown.push(one)
      }
    }
    return shown.length > 0 ? under(ui, e.surface, await next(e), shown) : next(e)
  })
}
