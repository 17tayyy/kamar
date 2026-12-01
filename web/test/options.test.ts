import assert from "node:assert/strict";
import { test } from "node:test";
import type { SettingOption } from "../src/api.ts";
import { anchor, defaultOf, search, shown } from "../src/options.ts";

const words = { on: "On", off: "Off", none: "None" };

function option(key: string, en: string, es: string, more: Partial<SettingOption> = {}): SettingOption {
  return { key, page: "brain", en: { label: en, desc: en + " does this." }, es: { label: es, desc: es + " hace esto." }, default: 1, ...more };
}

const options = [
  option("learn", "Learn from each task", "Aprender de cada tarea", { default: true }),
  option("librarian.on", "Librarian", "Bibliotecario", { default: true }),
  option("librarian.idle_weeks", "Archive after weeks unused", "Archivar tras semanas sin uso", { default: 8, advanced: true }),
  option("prompt_notes.best_share", "Share of the best note's score", "Parte de la puntuación de la mejor nota", { default: 0.8, percent: true }),
];
options[2].en.unit = "weeks";
options[2].es.unit = "semanas";

test("a default reads as the page shows it", () => {
  assert.equal(defaultOf(options[0], "en", words), "On");
  assert.equal(defaultOf(options[2], "es", words), "8 semanas");
  assert.equal(defaultOf(options[3], "en", words), "80 %");
  const machine = option("machine", "New tasks run on", "Las tareas nuevas van a", { default: "" });
  assert.equal(defaultOf(machine, "en", words), "None");
  machine.en.default = "kamar's server";
  assert.equal(defaultOf(machine, "en", words), "kamar's server");
  assert.equal(shown(machine, ["a", "b"], "en", words), "a, b");
  assert.equal(shown(machine, [], "en", words), "None");
});

test("the search finds a setting by any of its words, without accents, its name first", () => {
  const pages = [
    { id: "brain", label: "Brain" },
    { id: "chat", label: "Chat" },
  ];
  assert.deepEqual(
    search(options, pages, "puntuacion", "es").options.map((o) => o.key),
    ["prompt_notes.best_share"],
  );
  assert.deepEqual(
    search(options, pages, "librarian", "en").options.map((o) => o.key),
    ["librarian.on", "librarian.idle_weeks"],
  );
  assert.deepEqual(
    search(options, pages, "idle weeks", "es").options.map((o) => o.key),
    ["librarian.idle_weeks"],
  );
  assert.deepEqual(search(options, pages, "brain", "en").pages, ["brain"]);
  assert.deepEqual(search(options, pages, "  ", "en"), { options: [], pages: [] });
});

test("a setting's row has an id a link can point at", () => {
  assert.equal(anchor("notify.release.day"), "opt-notify-release-day");
});
