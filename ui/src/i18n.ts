import { en as boardEn, es as boardEs } from "./strings/board";
import { en as detailEn, es as detailEs } from "./strings/detail";
import { en as brainEn, es as brainEs } from "./strings/brain";
import { en as computersEn, es as computersEs } from "./strings/computers";
import { en as connectionsEn, es as connectionsEs } from "./strings/connections";
import { en as frameEn, es as frameEs } from "./strings/frame";
import { en as autoEn, es as autoEs } from "./strings/auto";
import { en as historyEn, es as historyEs } from "./strings/history";
import { en as inboxEn, es as inboxEs } from "./strings/inbox";
import { en as knowsEn, es as knowsEs } from "./strings/knows";
import { en as logoEn, es as logoEs } from "./strings/logo";
import { en as ownEn, es as ownEs } from "./strings/own";
import { en as performanceEn, es as performanceEs } from "./strings/performance";
import { en as perfEn, es as perfEs } from "./strings/perf";
import { en as pagesEn, es as pagesEs } from "./strings/pages";
import { en as prsEn, es as prsEs } from "./strings/prs";
import { en as schedulesEn, es as schedulesEs } from "./strings/schedules";
import { en as setEn, es as setEs } from "./strings/set";
import { en as settingsEn, es as settingsEs } from "./strings/settings";
import { en as shortEn, es as shortEs } from "./strings/short";
import { en as workEn, es as workEs } from "./strings/work";

const en = {
  ...workEn,
  ...brainEn,
  ...computersEn,
  ...connectionsEn,
  ...boardEn,
  ...ownEn,
  ...logoEn,
  ...detailEn,
  ...frameEn,
  ...autoEn,
  ...historyEn,
  ...inboxEn,
  ...shortEn,
  ...knowsEn,
  ...performanceEn,
  ...perfEn,
  ...prsEn,
  ...schedulesEn,
  ...setEn,
  ...settingsEn,
  ...pagesEn,
  "nav.schedules": "Scheduled",
  "nav.guards": "Guards",
  "nav.memory": "Brain",
  "nav.settings": "Settings",
  "nav.search": "Search",
  "model.default": "Default model",
  "effort.title": "Effort",
  "effort.default": "Default effort",
  "effort.low": "Low",
  "effort.medium": "Medium",
  "effort.high": "High",
  "effort.xhigh": "Very high",
  "effort.max": "Maximum",
  "computers.title": "Computers",
  "computers.server": "kamar's server",
  "theme.title": "Theme",
  "theme.system": "System",
  "theme.light": "Light",
  "theme.dark": "Dark",
  "page.notFound": "There is no such page",
  "page.notFoundText": "The address may be old, or have a typo.",
  "page.board": "Go to the Board",
  "live.off": "No connection with kamar: what you see may be old.",
  "live.signedOut": "Your sign-in ended: what you see may be old.",
  "gate.unreachableTitle": "kamar does not answer",
  "gate.unreachable": "Check that kamar serve is running, and try again.",
  "gate.retry": "Try again",
  "gate.away": "This needs kamar to answer, and it does not now. It comes by itself once it does.",
  "gate.signedOutTitle": "Your sign-in ended",
  "gate.signedOut": "To reach kamar you have to sign in again. What this device kept stays.",
  "gate.signIn": "Sign in",
  "gate.failed": "kamar answered with the error {status}",
  "version.new": "kamar was updated",
  "version.newSub": "The page loads the new version once you leave what you are writing.",
  "broken.title": "This page did not load",
  "broken.text": "kamar may have updated itself since the app opened: load it again.",
  "broken.reload": "Reload",
};

type Key = keyof typeof en;

const es: Record<Key, string> = {
  ...workEs,
  ...brainEs,
  ...computersEs,
  ...connectionsEs,
  ...boardEs,
  ...ownEs,
  ...logoEs,
  ...detailEs,
  ...frameEs,
  ...autoEs,
  ...historyEs,
  ...inboxEs,
  ...shortEs,
  ...knowsEs,
  ...performanceEs,
  ...perfEs,
  ...prsEs,
  ...schedulesEs,
  ...setEs,
  ...settingsEs,
  ...pagesEs,
  "nav.schedules": "Programadas",
  "nav.guards": "Guardias",
  "nav.memory": "Cerebro",
  "nav.settings": "Ajustes",
  "nav.search": "Buscar",
  "model.default": "Modelo por defecto",
  "effort.title": "Esfuerzo",
  "effort.default": "Esfuerzo por defecto",
  "effort.low": "Bajo",
  "effort.medium": "Medio",
  "effort.high": "Alto",
  "effort.xhigh": "Muy alto",
  "effort.max": "Máximo",
  "computers.title": "Ordenadores",
  "computers.server": "Servidor de kamar",
  "theme.title": "Tema",
  "theme.system": "Sistema",
  "theme.light": "Claro",
  "theme.dark": "Oscuro",
  "page.notFound": "Esta página no existe",
  "page.notFoundText": "Puede que la dirección sea antigua o tenga una errata.",
  "page.board": "Ir al Tablero",
  "live.off": "Sin conexión con kamar: lo que ves puede ser antiguo.",
  "live.signedOut": "Tu entrada ha caducado: lo que ves puede ser antiguo.",
  "gate.unreachableTitle": "kamar no responde",
  "gate.unreachable": "Comprueba que kamar serve está en marcha y vuelve a intentarlo.",
  "gate.retry": "Volver a intentarlo",
  "gate.away": "Para ver esto hace falta que kamar conteste, y ahora no lo hace. Saldrá solo en cuanto conteste.",
  "gate.signedOutTitle": "Tu entrada ha caducado",
  "gate.signedOut": "Para llegar a kamar tienes que volver a entrar. Lo guardado en este dispositivo sigue aquí.",
  "gate.signIn": "Entrar",
  "gate.failed": "kamar ha respondido con el error {status}",
  "version.new": "kamar se ha actualizado",
  "version.newSub": "La página cargará la versión nueva cuando dejes lo que estás escribiendo.",
  "broken.title": "Esta página no se ha cargado",
  "broken.text": "Puede que kamar se haya actualizado desde que abriste la app: vuelve a cargarla.",
  "broken.reload": "Recargar",
};

export const locale = navigator.language || "en";
const spanish = locale.toLowerCase().startsWith("es");
export type { Key };
const strings = spanish ? es : en;
document.documentElement.lang = spanish ? "es" : "en";

// t is the words of a key; a key made from what kamar answers may have none, and shows as it is.
export function t(key: Key, vars: Record<string, string | number> = {}): string {
  return fill(strings[key] ?? key, vars);
}

// fill puts vars in a text's {name}, and leaves ${name}, which the text says as it is, such as a variable of a shell.
export function fill(text: string, vars: Record<string, string | number>): string {
  return text.replace(/(?<!\$)\{(\w+)\}/g, (_, name) => String(vars[name] ?? ""));
}

// tn is t for a number of things, with the words for one when there are any.
export function tn(key: Key, n: number, vars: Record<string, string | number> = {}): string {
  const one = (key + ".one") as Key;
  return t(n === 1 && one in en ? one : key, { n, ...vars });
}
