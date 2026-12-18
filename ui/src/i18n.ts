import { en as brainEn, es as brainEs } from "./strings/brain";
import { en as connectionsEn, es as connectionsEs } from "./strings/connections";
import { en as performanceEn, es as performanceEs } from "./strings/performance";
import { en as pullsEn, es as pullsEs } from "./strings/pulls";
import { en as schedulesEn, es as schedulesEs } from "./strings/schedules";
import { en as settingsEn, es as settingsEs } from "./strings/settings";
import { en as workEn, es as workEs } from "./strings/work";

const en = {
  ...workEn,
  ...brainEn,
  ...connectionsEn,
  ...performanceEn,
  ...pullsEn,
  ...schedulesEn,
  ...settingsEn,
  "nav.now": "Now",
  "nav.tasks": "Work",
  "nav.pulls": "Pull requests",
  "nav.schedules": "Scheduled",
  "nav.guards": "Guards",
  "nav.memory": "Brain",
  "nav.settings": "Settings",
  "nav.search": "Search",
  "nav.newChat": "New conversation",
  "nav.open": "Open the sidebar",
  "count.now": "{n} waiting for you",
  "count.tasks": "{n} running",
  "count.pulls": "{n} waiting for a merge",
  "count.schedules": "{n} on",
  "count.guards": "{n} on",
  "project.all": "All projects",
  "project.choose": "Project",
  "chats.title": "Chats",
  "chats.view": "How to list the chats",
  "chats.recent": "Pinned and recent",
  "chats.byProject": "By project",
  "chats.pinned": "Pinned",
  "chats.today": "Today",
  "chats.yesterday": "Yesterday",
  "chats.week": "Last 7 days",
  "chats.earlier": "Earlier",
  "chats.noProject": "No project",
  "chats.none": "No conversations yet.",
  "chats.noneIn": "No conversations in {project}.",
  "chats.failed": "The conversations did not load: {why}",
  "chats.untitled": "Untitled conversation",
  "chat.running": "Running",
  "chat.runningTool": "Running: {tool}",
  "chat.waits": "Waits for you",
  "chat.waitsShort": "Waits",
  "chat.quiet": "Quiet",
  "chat.loading": "Loading the conversation",
  "chat.failed": "The conversation did not load",
  "computers.title": "Computers",
  "computers.server": "kamar's server",
  "computers.running": "{n} tasks",
  "computers.running.one": "1 task",
  "computers.idle": "idle",
  "computers.offline": "offline",
  "plan.title": "Plan usage",
  "plan.fiveHours": "5 hours",
  "plan.week": "Week",
  "plan.tasks": "Tasks",
  "plan.chats": "Chats",
  "plan.noData": "No data",
  "plan.old": "No recent data",
  "time.now": "now",
  "time.minutes": "{n}m",
  "time.hours": "{n}h",
  "time.days": "{n}d",
  "palette.placeholder": "Search chats, sections and actions…",
  "palette.nothing": "Nothing matches “{q}”.",
  "palette.actions": "Actions",
  "palette.goTo": "Go to",
  "palette.move": "Move",
  "palette.pick": "Open",
  "theme.title": "Theme",
  "theme.system": "System",
  "theme.light": "Light",
  "theme.dark": "Dark",
  "theme.use.system": "Use the system's theme",
  "theme.use.light": "Use the light theme",
  "theme.use.dark": "Use the dark theme",
  "soon.newChat": "You will write to Claude here, with your projects, your tasks and your pull requests at hand.",
  "soon.chat": "The thread of this conversation will be here, with the box to go on with it.",
  "soon.today": "Open in the current web",
  "page.notFound": "There is no such page",
  "page.notFoundText": "The address may be old, or have a typo.",
  "page.home": "Go to Now",
  "live.off": "No connection with kamar: what you see may be old.",
  "gate.unreachableTitle": "kamar does not answer",
  "gate.unreachable": "Check that kamar serve is running, and try again.",
  "gate.retry": "Try again",
};

type Key = keyof typeof en;

const es: Record<Key, string> = {
  ...workEs,
  ...brainEs,
  ...connectionsEs,
  ...performanceEs,
  ...pullsEs,
  ...schedulesEs,
  ...settingsEs,
  "nav.now": "Ahora",
  "nav.tasks": "Trabajos",
  "nav.pulls": "PRs",
  "nav.schedules": "Programadas",
  "nav.guards": "Guardias",
  "nav.memory": "Cerebro",
  "nav.settings": "Ajustes",
  "nav.search": "Buscar",
  "nav.newChat": "Nueva conversación",
  "nav.open": "Abrir la barra lateral",
  "count.now": "{n} te esperan",
  "count.tasks": "{n} en marcha",
  "count.pulls": "{n} esperan merge",
  "count.schedules": "{n} activas",
  "count.guards": "{n} activas",
  "project.all": "Todos los proyectos",
  "project.choose": "Proyecto",
  "chats.title": "Chats",
  "chats.view": "Cómo ordenar los chats",
  "chats.recent": "Fijados y recientes",
  "chats.byProject": "Por proyecto",
  "chats.pinned": "Fijados",
  "chats.today": "Hoy",
  "chats.yesterday": "Ayer",
  "chats.week": "Últimos 7 días",
  "chats.earlier": "Antes",
  "chats.noProject": "Sin proyecto",
  "chats.none": "Todavía no hay conversaciones.",
  "chats.noneIn": "No hay conversaciones en {project}.",
  "chats.failed": "No se han podido cargar las conversaciones: {why}",
  "chats.untitled": "Conversación sin título",
  "chat.running": "En marcha",
  "chat.runningTool": "En marcha: {tool}",
  "chat.waits": "Te espera",
  "chat.waitsShort": "Te espera",
  "chat.quiet": "Quieto",
  "chat.loading": "Cargando la conversación",
  "chat.failed": "No se ha podido cargar la conversación",
  "computers.title": "Ordenadores",
  "computers.server": "Servidor de kamar",
  "computers.running": "{n} tareas",
  "computers.running.one": "1 tarea",
  "computers.idle": "libre",
  "computers.offline": "apagado",
  "plan.title": "Uso del plan",
  "plan.fiveHours": "5 horas",
  "plan.week": "Semana",
  "plan.tasks": "Tareas",
  "plan.chats": "Chats",
  "plan.noData": "Sin datos",
  "plan.old": "Sin datos recientes",
  "time.now": "ahora",
  "time.minutes": "{n} min",
  "time.hours": "{n} h",
  "time.days": "{n} d",
  "palette.placeholder": "Busca chats, secciones y acciones…",
  "palette.nothing": "Nada coincide con «{q}».",
  "palette.actions": "Acciones",
  "palette.goTo": "Ir a",
  "palette.move": "Moverse",
  "palette.pick": "Abrir",
  "theme.title": "Tema",
  "theme.system": "Sistema",
  "theme.light": "Claro",
  "theme.dark": "Oscuro",
  "theme.use.system": "Usar el tema del sistema",
  "theme.use.light": "Usar el tema claro",
  "theme.use.dark": "Usar el tema oscuro",
  "soon.newChat": "Aquí escribirás a Claude, con tus proyectos, tus tareas y tus PRs a mano.",
  "soon.chat": "Aquí estará el hilo de esta conversación, con la caja para seguirla.",
  "soon.today": "Abrir en la web actual",
  "page.notFound": "Esta página no existe",
  "page.notFoundText": "Puede que la dirección sea antigua o tenga una errata.",
  "page.home": "Ir a Ahora",
  "live.off": "Sin conexión con kamar: lo que ves puede ser antiguo.",
  "gate.unreachableTitle": "kamar no responde",
  "gate.unreachable": "Comprueba que kamar serve está en marcha y vuelve a intentarlo.",
  "gate.retry": "Reintentar",
};

export const locale = navigator.language || "en";
const spanish = locale.toLowerCase().startsWith("es");
export type { Key };
const strings = spanish ? es : en;
document.documentElement.lang = spanish ? "es" : "en";

// t is the words of a key; a key made from what kamar answers may have none, and shows as it is.
export function t(key: Key, vars: Record<string, string | number> = {}): string {
  return (strings[key] ?? key).replace(/\{(\w+)\}/g, (_, name) => String(vars[name] ?? ""));
}

// tn is t for a number of things, with the words for one when there are any.
export function tn(key: Key, n: number, vars: Record<string, string | number> = {}): string {
  const one = (key + ".one") as Key;
  return t(n === 1 && one in en ? one : key, { n, ...vars });
}

// ago is how long ago something was, as short as a row of the sidebar needs.
export function ago(at: string, now: number): string {
  const minutes = Math.floor((now - Date.parse(at)) / 60_000);
  if (minutes < 1) return t("time.now");
  if (minutes < 60) return t("time.minutes", { n: minutes });
  if (minutes < 24 * 60) return t("time.hours", { n: Math.floor(minutes / 60) });
  if (minutes < 7 * 24 * 60) return t("time.days", { n: Math.floor(minutes / (24 * 60)) });
  return new Date(at).toLocaleDateString(locale, { day: "numeric", month: "short" });
}
