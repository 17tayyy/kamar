import { existsSync, readFileSync } from "node:fs";
import { expect, test } from "vitest";

const read = (glob: Record<string, unknown>) => glob as Record<string, string>;
const sources = read(import.meta.glob(["./**/*.{ts,tsx,css,json}", "!./**/*.test.*"], { query: "?raw", import: "default", eager: true }));

// What only the tests use, besides themselves.
const ofTests = ["./app/endTimers.ts", "./app/settingsDouble.ts"];

// reachedFrom are the files that one brings, by what each imports: as it starts, as it is used or by its address.
function reachedFrom(first: string): Set<string> {
  const at = new Set<string>();
  const left = [first];
  for (let file = left.pop(); file; file = left.pop()) {
    if (at.has(file)) continue;
    at.add(file);
    for (const [, from] of sources[file].matchAll(/(?:\bfrom|\bimport|\bimport\(|\bnew URL\() ?"([~.][^"?]+)/g)) {
      const path = "." + new URL(from.replace(/^~\//, "/"), "file://" + file.slice(1)).pathname;
      const found = ["", ".ts", ".tsx"].map((end) => path + end).find((name) => name in sources);
      if (found) left.push(found);
    }
  }
  return at;
}

const app = reachedFrom("./main.tsx");

test("every file is of the app, or of its tests", () => {
  expect(app.size).toBeGreaterThan(100);
  expect(Object.keys(sources).filter((file) => !app.has(file) && !ofTests.includes(file))).toEqual([]);
  expect(ofTests.filter((file) => !(file in sources) || app.has(file))).toEqual([]);
});

const texts = (file: string) => [...sources[file].matchAll(/^ {2}"([\w.-]+)":/gm)].map(([, key]) => key);
const files = Object.keys(sources).filter((file) => file.startsWith("./strings/"));

// usedIn says whether some code uses a text: by its key, by that of its plural when it is the one of one thing alone, or by
// the shape of a key it puts together as it runs, as `pd.stuck.${why}`, "pd.kind." + kind or `${own}.slots`. What goes in a
// shape has no dots, unless it says one of its own or is where the key starts, and is a word the code says somewhere, but
// where it answers for any key with "as Key", for what comes from kamar.
function usedIn(code: string): (key: string) => boolean {
  const part = /\$\{((?:[^{}`]|`[^`]*`)*)\}/g;
  const plain = (text: string) => text.replaceAll(".", "\\.");
  const said = new Set([...code.matchAll(/"([\w-]+)"|\b(\w+)\??:/g)].map(([, text, name]) => text ?? name));
  const shapes = [...code.matchAll(/`((?:[\w.-]|\$\{(?:[^{}`]|`[^`]*`)*\})*)`( as Key)?/g)]
    .filter(([, shape]) => /\$\{/.test(shape) && /[a-z]\.|\.[a-z]/i.test(shape.replace(part, "")))
    .map(([, shape, any]) => {
      const says = [...shape.matchAll(part)].map(({ index, 1: made }) => (index === 0 ? ".+" : /"\./.test(made) ? ".*" : any ? "[^.]+" : "([^.]+)"));
      const texts = shape.replace(part, "\0").split("\0");
      return texts.map((text, i) => (i ? says[i - 1] : "") + plain(text)).join("");
    });
  const starts = [...code.matchAll(/"([\w-]+\.(?:[\w-]+\.)*)" \+/g)].map(([, start]) => plain(start) + "[^.]+");
  const made = [...new Set([...shapes, ...starts])].map((shape) => new RegExp(`^${shape}$`));
  return (key) => {
    const whole = key.replace(/\.one$/, "");
    if ([key, whole].some((k) => code.includes(`"${k}"`))) return true;
    return made.some((shape) =>
      shape
        .exec(whole)
        ?.slice(1)
        .every((word) => said.has(word) || /^\d+$/.test(word)),
    );
  };
}

test("a text whose key is put together as it runs is used", () => {
  const code =
    'const all = ["lost", "ci"]; t(`pd.stuck.${why}`) + t(("pd.kind." + kind) as Key) + tn("own.count", n) + t(`${own}.slots`) + t(`auto.${kind}${on ? ".on" : ""}`) + t(`no.${code}` as Key)';
  const used = usedIn(code);
  expect(["pd.stuck.lost", "pd.kind.name", "own.count.one", "set.m.slots", "auto.ci.on", "no.any"].filter((key) => !used(key))).toEqual([]);
  expect(["pd.stuck", "pd.stuck.found", "pd.stuck.lost.more", "pd.kind.a.b", "own.counted", "auto"].filter(used)).toEqual([]);
});

test("every text is used", () => {
  const code = [...app]
    .filter((file) => !files.includes(file) && /\.tsx?$/.test(file))
    .map((file) => (file === "./i18n.ts" ? sources[file].replace(/^ {2}"[\w.-]+":.*$/gm, "") : sources[file]));
  const used = usedIn(code.join("\n"));
  const all = [...files, "./i18n.ts"].flatMap(texts);
  expect(all.length).toBeGreaterThan(1000);
  // The reasons a work stops for are held to the list of kamar's in work/reasons.test.ts.
  expect([...new Set(all)].filter((key) => !key.startsWith("why.") && !used(key))).toEqual([]);
});

test("NOTICE names files that there are", () => {
  const named = [...readFileSync("../NOTICE", "utf8").matchAll(/^ {2}((?:[\w.-]+\/)+[\w.-]+)|see ((?:[\w-]+\/)+[A-Z]+)/gm)].map(([, file, license]) => file ?? license);
  expect(named).toContain("ui/src/index.css");
  expect(named).toContain("third_party/t3code/LICENSE");
  expect(named.filter((file) => !existsSync("../" + file))).toEqual([]);
});
