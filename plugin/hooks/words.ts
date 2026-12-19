// The words of kamar's mod, in English and in Spanish, and which of them the person reads.
import type { EngineInterface } from 'claude-code'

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
  // What a task's card says of where it stands.
  state: {
    backlog: 'Backlog',
    queued: 'Queued',
    running: 'Running',
    waiting: 'Waits for you',
    done: 'Done',
    not_done: 'Not done',
    needs_human: 'Needs a person',
    failed: 'Failed',
    cancelled: 'Cancelled',
  } as Record<string, string>,
  phase: { setup: 'Setup', work: 'Changes', gates: 'Checks', try: 'Try', review: 'Review' } as Record<string, string>,
  alone: 'starts on its own',
  byYou: 'you start it',
  after: (ids: string) => `after ${ids}`,
  place: (n: number) => `${n}${n === 1 ? 'st' : n === 2 ? 'nd' : n === 3 ? 'rd' : 'th'} in the backlog`,
  ahead: (n: number) => `${n} ahead`,
  round: (n: number) => `round ${n}`,
  server: 'server',
  anyMachine: 'any computer',
  minutes: (n: number) => (n < 1 ? 'just now' : n < 60 ? `${n} min` : `${Math.floor(n / 60)} h ${n % 60} min`),
  step: (i: number, n: number) => `${i} of ${n}`,
  startNow: 'Start now',
  seePR: 'See the PR',
  // What a pull request's card says.
  files: (n: number) => (n === 1 ? '1 file' : `${n} files`),
  decisions: (n: number) => (n === 1 ? '1 open decision' : `${n} open decisions`),
  overlaps: (n: number) => (n === 1 ? 'overlaps 1 PR' : `overlaps ${n} PRs`),
  mergesAlone: 'kamar merges it alone',
  pull: { open: 'Open', draft: 'Draft', merged: 'Merged', closed: 'Closed' } as Record<string, string>,
  decide: 'Decide',
  decideAsk: (pull: string) => `Let's go through the open decisions of ${pull}`,
  open: 'Open',
  // The one line under kamar's other tools.
  tasks: (n: number) => (n === 1 ? '1 task' : `${n} tasks`),
  pulls: (n: number) => (n === 1 ? '1 pull request' : `${n} pull requests`),
  nothingWaits: 'Nothing waits for you',
  // kamar's panel.
  now: 'Now',
  activity: 'Activity',
  allProjects: 'All projects',
  mine: 'From this conversation',
  waits: 'Waiting for you',
  pullsTitle: 'Pull requests',
  runs: 'Running',
  doneToday: 'Done today',
  tell: 'Tell it something without stopping it…',
  other: 'Or answer in your own words…',
  send: 'Send',
  sent: 'Sent to the task',
  nothingSub: 'When a task or a pull request needs something of you, it shows here and in the band.',
  paused: 'The factory is paused',
  held: (percent: number, window: 'five_hour' | 'week') =>
    `The plan holds the factory · it is at ${percent} % of ${window === 'week' ? 'the week' : 'the five hours'}`,
  queuedMore: (n: number) => `${n} queued`,
  review: 'Review in the chat',
  reviewAsk: (pull: string) => `Let's review pull request ${pull}`,
  ago: (min: number) => (min < 1 ? 'just now' : min < 60 ? `${min} min ago` : `${Math.floor(min / 60)} h ago`),
  released: (name: string) => `released ${name}`,
  loading: 'Reading kamar…',
  unread: (why: string) => `Cannot read kamar: ${why}`,
  secretHow: 'Give it in kamar\'s app, or with kamar secrets set in a terminal.',
  nothingToday: 'Nothing happened in the last day.',
  // What a task that waits for the person waits on, at the right of its row.
  kind: { question: 'question', decision: 'decision', secret: 'secret' },
}

export type Words = typeof en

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
  state: {
    backlog: 'En el backlog',
    queued: 'En cola',
    running: 'En marcha',
    waiting: 'Te espera',
    done: 'Hecha',
    not_done: 'No se pudo hacer',
    needs_human: 'Necesita a una persona',
    failed: 'Falló',
    cancelled: 'Cancelada',
  },
  phase: { setup: 'Preparar', work: 'Cambios', gates: 'Comprobaciones', try: 'Prueba', review: 'Revisor' },
  alone: 'arranca sola',
  byYou: 'la arrancas tú',
  after: ids => `detrás de ${ids}`,
  place: n => `${n}.ª del backlog`,
  ahead: n => (n === 1 ? '1 delante' : `${n} delante`),
  round: n => `ronda ${n}`,
  server: 'servidor',
  anyMachine: 'cualquier ordenador',
  minutes: n => (n < 1 ? 'ahora' : n < 60 ? `${n} min` : `${Math.floor(n / 60)} h ${n % 60} min`),
  step: (i, n) => `${i} de ${n}`,
  startNow: 'Arrancar ya',
  seePR: 'Ver el PR',
  files: n => (n === 1 ? '1 fichero' : `${n} ficheros`),
  decisions: n => (n === 1 ? '1 decisión abierta' : `${n} decisiones abiertas`),
  overlaps: n => (n === 1 ? 'solapa con 1 PR' : `solapa con ${n} PRs`),
  mergesAlone: 'kamar lo mergea solo',
  pull: { open: 'Abierto', draft: 'Borrador', merged: 'Mergeado', closed: 'Cerrado' },
  decide: 'Decidir',
  decideAsk: pull => `Vamos con las decisiones abiertas de ${pull}`,
  open: 'Abrir',
  tasks: n => (n === 1 ? '1 tarea' : `${n} tareas`),
  pulls: n => (n === 1 ? '1 PR' : `${n} PRs`),
  nothingWaits: 'Nada te espera',
  now: 'Ahora',
  activity: 'Actividad',
  allProjects: 'Todos los proyectos',
  mine: 'De esta conversación',
  waits: 'Te esperan',
  pullsTitle: 'PRs',
  runs: 'En marcha',
  doneToday: 'Hecho hoy',
  tell: 'Dile algo sin pararla…',
  other: 'O contesta con tus palabras…',
  send: 'Enviar',
  sent: 'Enviado a la tarea',
  nothingSub: 'Cuando una tarea o un PR necesite algo de ti, saldrá aquí y en la banda.',
  paused: 'Fábrica en pausa',
  held: (percent, window) => `El plan para la fábrica · va al ${percent} % de ${window === 'week' ? 'la semana' : 'las cinco horas'}`,
  queuedMore: n => `${n} en cola`,
  review: 'Revisar en el chat',
  reviewAsk: pull => `Revisemos el PR ${pull}`,
  ago: min => (min < 1 ? 'ahora' : min < 60 ? `hace ${min} min` : `hace ${Math.floor(min / 60)} h`),
  released: name => `publicada ${name}`,
  loading: 'Leyendo kamar…',
  unread: why => `No se puede leer kamar: ${why}`,
  secretHow: 'Dáselo en la app de kamar o con kamar secrets set en una terminal.',
  nothingToday: 'No ha pasado nada en el último día.',
  kind: { question: 'pregunta', decision: 'decisión', secret: 'secreto' },
}

export const english: Words = en
export const spanishWords: Words = es

// lang holds the words of the person's language, chosen as the session starts.
export const lang = { words: en }

// spanish says whether the person reads Spanish: the language they set in Claude Code, or else their locale.
export function spanish(language: string | undefined, locale: string | undefined): boolean {
  if (language) {
    return /^(es|spa|espa)/i.test(language.trim())
  }
  return /^es/i.test(locale ?? '')
}

// settingsLanguage reads the language the person set in Claude Code's settings.
async function settingsLanguage($: EngineInterface): Promise<string | undefined> {
  const dir = (await $.env.get('CLAUDE_CONFIG_DIR')) ?? `${(await $.env.get('HOME')) ?? ''}/.claude`
  try {
    const settings = JSON.parse(await $.fs.read(`${dir}/settings.json`)) as { language?: unknown }
    return typeof settings.language === 'string' ? settings.language : undefined
  } catch {
    return undefined
  }
}

// chooseWords sets the words of the language the person reads.
export async function chooseWords($: EngineInterface): Promise<void> {
  const locale = (await $.env.get('LC_ALL')) || (await $.env.get('LANG'))
  lang.words = spanish(await settingsLanguage($), locale) ? es : en
}
