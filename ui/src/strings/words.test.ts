import { expect, test } from "vitest";
import shared from "../i18n.ts?raw";
import * as auto from "./auto";
import * as board from "./board";
import * as brain from "./brain";
import * as computers from "./computers";
import * as connections from "./connections";
import * as detail from "./detail";
import * as frame from "./frame";
import * as history from "./history";
import * as knows from "./knows";
import * as own from "./own";
import * as pages from "./pages";
import * as perf from "./perf";
import * as performance from "./performance";
import * as prs from "./prs";
import * as pulls from "./pulls";
import * as schedules from "./schedules";
import * as set from "./set";
import * as settings from "./settings";
import * as timeline from "./timeline";
import * as turn from "./turn";
import * as work from "./work";

const files = [
  auto,
  board,
  brain,
  computers,
  connections,
  detail,
  frame,
  history,
  knows,
  own,
  pages,
  perf,
  performance,
  prs,
  pulls,
  schedules,
  set,
  settings,
  timeline,
  turn,
  work,
];

test("no word is in two files, where the last would change the other's pages", () => {
  for (const lang of ["en", "es"] as const) {
    const keys = files.flatMap((words) => Object.keys(words[lang]));
    expect(keys.filter((key, i) => keys.indexOf(key) !== i)).toEqual([]);
  }
});

// What the new app shows of its own, by the start of its keys.
const ofNewApp = /^(auto|board|detail|frame|history|knows|notify|own|perf|prs|set)\.|^inbox\.am\.no\./;

const wordsOf = (lang: "en" | "es") => files.flatMap((of) => Object.entries(of[lang] as Record<string, string>)).filter(([key]) => ofNewApp.test(key));

test("the new app says checks, and in Spanish comprobaciones", () => {
  for (const [key, says] of [...wordsOf("en"), ...wordsOf("es")]) expect(says, key).not.toMatch(/\bgates?\b/i);
  for (const [key, says] of wordsOf("es")) expect(says, key).not.toMatch(/\bchecks?\b/i);
});

// What a button or a heading says in English more than once has one word in Spanish too.
test.each([
  ["Try again", "Volver a intentarlo"],
  ["Turn on", "Encender"],
  ["Turn off", "Apagar"],
  ["Done when", "Hecho cuando"],
])("the new app has one way to say %s", (en, one) => {
  const es = new Map(wordsOf("es"));
  const said = wordsOf("en").filter(([, says]) => says === en);
  expect(said.length).toBeGreaterThan(1);
  for (const [key] of said) expect(es.get(key), key).toBe(one);
});

test("the new app never says Reintentar", () => {
  for (const [key, says] of wordsOf("es")) expect(says, key).not.toMatch(/reintentar/i);
});

// The files the new app is made of: its own and, from them, what it shares with the app of before.
const sources = import.meta.glob(["../**/*.{ts,tsx}", "!../**/*.test.*", "!../pages/**", "!../strings/**", "!../i18n.ts", "!../router.tsx"], {
  query: "?raw",
  import: "default",
  eager: true,
}) as Record<string, string>;

function filesOfNewApp(): string[] {
  const at = new Set<string>();
  const left = Object.keys(sources).filter((file) => file.startsWith("../app/"));
  for (let file = left.pop(); file; file = left.pop()) {
    if (at.has(file)) continue;
    at.add(file);
    for (const [, from] of sources[file].matchAll(/(?:from|import\() ?"([~.][^"]+)"/g)) {
      const base = new URL(from.replace(/^~\//, "/"), "file://" + file.replace("..", "")).pathname;
      left.push(...[".ts", ".tsx"].map((end) => ".." + base + end).filter((name) => name in sources));
    }
  }
  return [...at].map((file) => sources[file]);
}

// shownIn says whether some files show a text: by its key, by that of its plural when it is the one of one thing alone, by
// the shape of a key they put together as they run, such as `pd.stuck.${why}`, and each reason, whose key goes by its code.
function shownIn(code: string): (key: string) => boolean {
  const shapes = [...code.matchAll(/`(\w+\.(?:[\w.]|\$\{[^{}`]*\})*)`/g)].map(([, key]) => key).filter((key) => key.includes("${"));
  const made = new RegExp(`^(?:${shapes.map((key) => key.replaceAll(".", "\\.").replace(/\$\{[^{}]*\}/g, "[^.]+")).join("|")})$`);
  return (key) => {
    const whole = key.replace(/\.one$/, "");
    return key.startsWith("why.") || code.includes(`"${key}"`) || code.includes(`"${whole}"`) || made.test(whole);
  };
}

test("a text whose key is put together as it runs counts as shown", () => {
  const shown = shownIn('t(`pd.stuck.${why}`) + tn("own.count", n) + `${n} of ${all}`');
  expect(["pd.stuck.lost", "own.count", "own.count.one"].filter((key) => !shown(key))).toEqual([]);
  expect(["pd.stuck", "pd.stuck.lost.more", "own.counted"].filter(shown)).toEqual([]);
});

test("kamar is in lower case in what the new app shows, but for its app of Windows", () => {
  const shown = filesOfNewApp().join("\n");
  expect(shown).toContain('t("broken.text")');
  // Those of i18n.ts are not exported by language.
  const common = [...(shared as string).matchAll(/^ {2}"([\w.]+)": "(.*)",$/gm)].map(([, key, says]) => [key, says]);
  const texts = [...common, ...files.flatMap((of) => [...Object.entries(of.en), ...Object.entries(of.es)])];
  expect(texts.length).toBeGreaterThan(common.length * 2);
  const capital = texts.filter(([key, says]) => /\bKamar\b/.test(says) && key !== "set.windows" && key !== "app.updateStuck");
  expect(capital.length).toBeGreaterThan(0);
  expect(capital.filter(([key]) => shownIn(shown)(key))).toEqual([]);
  // Those whose key is put together as it runs go by how it starts: the reasons a work stopped for, too.
  for (const [key, says] of [...wordsOf("en"), ...wordsOf("es")]) if (key !== "set.windows" && !key.startsWith("notify.")) expect(says, key).not.toMatch(/\bKamar\b/);
});

test("the new app calls it work, and in Spanish trabajo: a task is only a scheduled one", () => {
  const shown = shownIn(filesOfNewApp().join("\n"));
  const said = (lang: "en" | "es", words: RegExp) =>
    files
      .flatMap((of) => Object.entries(of[lang] as Record<string, string>))
      .filter(([key, says]) => words.test(says.replace(/\{\w+\}|scheduled tasks?|tareas? programadas?/gi, "")) && (ofNewApp.test(key) || shown(key)))
      .map(([key, says]) => `${key}: ${says}`);
  expect(said("en", /\btasks?\b/i)).toEqual([]);
  expect(said("es", /\btareas?\b/i)).toEqual([]);
});

// The names the app of before gave its pages and its agent. In Spanish the tray of the system is a «bandeja» too, in
// lower case. The review of the inbox keeps its settings, under this heading, until it goes from the server.
const stays = "set.g.review";
const ofBefore = {
  en: /\bInbox\b|\bthe inbox\b|\bStrange\b|(Trust|Factory) ›|Settings › (Repositories|Agents)|\bold (app|one)\b|\bReview page\b/,
  es: /\bBandeja\b|\bla bandeja de kamar\b|\bStrange\b|(Confianza|Fábrica) ›|Ajustes › (Repositorios|Agentes)|\bapp de antes\b|\bla de antes\b/,
};

test("nothing the new app shows names a page of the app of before", () => {
  const shown = shownIn(filesOfNewApp().join("\n"));
  for (const lang of ["en", "es"] as const) {
    const says = files.flatMap((of) => Object.entries(of[lang] as Record<string, string>)).filter(([key]) => key !== stays && shown(key));
    expect(says.length).toBeGreaterThan(500);
    expect(says.filter(([, text]) => ofBefore[lang].test(text))).toEqual([]);
  }
});
