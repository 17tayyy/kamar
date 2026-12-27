import { expect, test } from "vitest";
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
