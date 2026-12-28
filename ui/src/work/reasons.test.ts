import { readFileSync } from "node:fs";
import { afterEach, expect, test, vi } from "vitest";
import type { MetricsTask } from "~/data/metrics";
import { en, es } from "~/strings/work";
import { filtered } from "./goals";
import list from "./reasons.json";
import { reasonsOf } from "./reasons";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});

const cases = JSON.parse(readFileSync("../internal/reason/testdata/cases.json", "utf8")) as {
  text: string;
  reasons: { code?: string; args?: Record<string, string> }[];
}[];

test("the app reads each reason as kamar does", () => {
  for (const c of cases) expect(reasonsOf(c.text), c.text).toEqual(c.reasons.map((r) => ({ ...r, args: r.args || {} })));
});

const argsOf = (text: string) => [...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1]);

test("each reason is said in both languages, with arguments it has", () => {
  for (const r of list.reasons)
    for (const strings of [en, es] as Record<string, string>[]) {
      const said = strings["why." + r.code];
      expect(said, r.code).toBeTruthy();
      expect(argsOf(r.text), r.code).toEqual(expect.arrayContaining(argsOf(said)));
      expect(argsOf(said), r.code).not.toContain("what");
    }
});

// inSpanish imports the module that says the reasons, of the app open in Spanish.
async function inSpanish() {
  vi.resetModules();
  vi.stubGlobal("navigator", { ...navigator, language: "es-ES" });
  return import("./format");
}

test("a reason is said in the app's language, with what is particular to the task after it", async () => {
  const { whyText, whysText, stopText } = await inSpanish();
  expect(whyText("the gates still fail after 3 rounds")).toBe("las comprobaciones siguen fallando tras 3 rondas");
  expect(whyText("the gates still fail after 3 rounds: lint, test")).toBe("las comprobaciones siguen fallando tras 3 rondas: lint, test");
  expect(whyText("the agent stopped: error_max_turns, in round 2")).toBe("el agente se paró en la ronda 2: error_max_turns");
  expect(whyText("the agent stopped: error_max_turns")).toBe("el agente se paró: error_max_turns");
  expect(whyText("the planner gave no answer kamar can use: it ended without one")).toBe("el planificador no dio una respuesta que kamar pueda usar: it ended without one");
  expect(whyText("the planner stopped: error_max_turns")).toBe("el planificador no dio una respuesta que kamar pueda usar: error_max_turns");
  expect(whyText("the MCP server docs of this repository needs this secret")).toBe("Lo necesita el servidor MCP docs de este repositorio.");
  expect(whyText("the reviewer changed files, which kamar undid; publishing: github is down")).toBe(
    "el revisor cambió archivos y Kamar los deshizo; no se pudo abrir su pull request: github is down",
  );
  expect(whyText("It broke: badly")).toBe("It broke: badly");
  expect(whyText()).toBe("");
  expect(whysText("gates", "the gates still fail after N rounds")).toBe("las comprobaciones siguen fallando tras N rondas");
  expect(whysText("It broke", "It broke")).toBe("It broke");
  expect(stopText({ state: "cancelled", why: "stopped on request" })).toBe(stopText({ state: "cancelled" }));
});

test("the tasks of a cause are those the metrics count with its code, whatever their text says", () => {
  const tasks = [
    { id: "a", state: "needs_human", why: "the gates still fail after 3 rounds: lint", why_code: "gates" },
    { id: "b", state: "needs_human", why: "the checks do not pass: test", why_code: "gates" },
    { id: "c", state: "failed", why: "the gates still fail after 3 rounds", why_code: "gates" },
    { id: "d", state: "needs_human", why: "the gates still fail after 3 rounds", why_code: "reviewer" },
  ] as MetricsTask[];
  expect(filtered(tasks, { kind: "why", code: "gates", why: "", state: "needs_human" }).map((x) => x.id)).toEqual(["a", "b"]);
});

test("the app reads a reason whose text changed, and the text it had before", async () => {
  vi.resetModules();
  const reworded = list.reasons.map((r) => ({
    ...r,
    text: `in other words ${r.code} of ${(r.text.match(/\{\w+\}/g) || []).join(" and ")}!`,
    was: [...(r.was || []), r.text],
  }));
  vi.doMock("./reasons.json", () => ({ default: { ...list, reasons: reworded } }));
  const { reasonsOf } = await import("./reasons");
  vi.doUnmock("./reasons.json");
  for (const c of cases) expect(reasonsOf(c.text), c.text).toEqual(c.reasons.map((r) => ({ ...r, args: r.args || {} })));
  expect(reasonsOf("in other words gates of 3!: lint; in other words publishing of !: it is down")).toEqual([
    { code: "gates", args: { n: "3", what: "lint" } },
    { code: "publishing", args: { what: "it is down" } },
  ]);
});
