import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "vitest";
import type { Alert } from "~/data/work";
import { settingsOver, settingsMoved } from "~/data/settingsAt";
import { alertSays, goesTo } from "./notices";

// The sorts of alert are read from the Go that raises them, so that a new one cannot come without its words here.
const go = readFileSync(join(process.cwd(), "../internal/store/alerts.go"), "utf8");
const kinds = [...go.matchAll(/^\s*Alert\w+\s*=\s*"(\w+)"$/gm)].map(([, kind]) => kind);

const alert = (kind: string, more: Partial<Alert> = {}) =>
  ({
    key: kind + ":x",
    kind,
    name: "acme/shop#7",
    source: "/src/shop",
    machine: "desk",
    fix: "retry",
    why: "it broke",
    times: 3,
    since: "2026-12-26T18:00:00Z",
    at: "2026-12-26T19:00:00Z",
    ...more,
  }) as Alert;

test("every sort of alert has its own words, and a place in the new app to see to it", () => {
  expect(kinds).toContain("guard");
  expect(kinds.length).toBeGreaterThan(7);
  const asGuard = alertSays(alert("no such kind"), true).title;
  for (const kind of kinds) {
    const said = alertSays(alert(kind), true);
    if (kind !== "guard") expect(said.title, `${kind} is told as a guard: give it its words in alertSays`).not.toBe(asGuard);
    expect(said.title + said.what + said.steps.join(""), kind).not.toMatch(/alert\.|\{\w+\}/);
    const goes = goesTo(alert(kind));
    expect(goes?.says, `${kind} goes nowhere: give it its place in goesTo`).toBeTruthy();
    const to = goes!.where ? settingsOver("/", goes!.where.section, goes!.where.row, goes!.where.inside) : goes!.to!;
    expect(to, kind).toMatch(/^\/(\?settings=|pulls|tasks|guards)/);
    // It opens there and not where the app of before has it.
    expect(settingsMoved(to), kind).toBeUndefined();
  }
});

test("a secret that kamar cut leads to its work, or to the keys of the repository whose setup sent it", () => {
  expect(goesTo(alert("secret_leak", { ref: "t1" }))!.to).toBe("/tasks/t1");
  expect(goesTo(alert("secret_leak"))!.where).toMatchObject({ section: "projects", row: "keys", inside: { repo: "/src/shop" } });
});

test("nothing of the new app leads to the inbox of the app of before", () => {
  const under = (dir: string): string[] =>
    readdirSync(dir, { withFileTypes: true }).flatMap((f) => (f.isDirectory() ? under(join(dir, f.name)) : /(?<!\.test)\.tsx?$/.test(f.name) ? [join(dir, f.name)] : []));
  // What stays: the marks and the review kamar's API has there, the page the app of before opens for an address of this
  // one, and where the old addresses of the inbox go.
  const stays = [/"\/inbox\/(marks|review)"/, /return item\.is === "wait" \? "\/inbox\?open="/, /^const inboxOf = /, /"\/review", "\/inbox"\]\.includes/];
  const leads = [...under(join(process.cwd(), "src/app")), ...under(join(process.cwd(), "src/data")), join(process.cwd(), "src/work/notices.ts")].flatMap((file) =>
    readFileSync(file, "utf8")
      .split("\n")
      .filter((line) => /\/inbox|inboxPath|view=(waits|notices|alone)/.test(line) && !stays.some((s) => s.test(line)))
      .map((line) => `${file}: ${line.trim()}`),
  );
  expect(leads).toEqual([]);
});
