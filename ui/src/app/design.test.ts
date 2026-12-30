import { readFileSync } from "node:fs";
import { expect, test } from "vitest";

const css = readFileSync("src/index.css", "utf8");
const design = readFileSync("../docs/app/DESIGN.md", "utf8");

test("DESIGN.md has the colors of index.css, in light and dark", () => {
  const [light, dark] = css.split("color-scheme: dark;");
  const colors = (part: string) => new Map([...part.matchAll(/^ +--(app-[a-z0-9-]+): ([^;]+);/gm)].map(([, name, value]) => [name, value]));
  const [inLight, inDark] = [colors(light), colors(dark)];
  const wanted = [...inLight].map(([name, value]) => [name, value, inDark.get(name) ?? value]);
  const said = [...design.matchAll(/^\| `(app-[a-z0-9-]+)` \| `([^`]+)` \| `([^`]+)` \|/gm)].map((m) => m.slice(1, 4));
  expect(said.length).toBeGreaterThan(30);
  expect(said).toEqual(wanted);
});

const files = import.meta.glob("./*.{ts,tsx}", { query: "?raw", import: "default", eager: true }) as Record<string, string>;

test("the scrollbar of the new app is said once, where a component can still hide its own", () => {
  const base = css.slice(css.indexOf("@layer base {"), css.indexOf("\n}\n", css.indexOf("@layer base {")));
  expect(base).toMatch(/\[data-app="new"\],\s+\[data-app="new"\] \* \{\s+scrollbar-width: thin;\s+scrollbar-color: var\(--app-track\) transparent;/);
  for (const [file, text] of Object.entries(files)) {
    if (file.includes(".test.")) continue;
    expect(text.match(/scrollbar-color|scrollbar-width:(?!none)|::-webkit-scrollbar/g), file).toBeNull();
  }
});

test("the new app writes no color of its own", () => {
  for (const [file, text] of Object.entries(files)) {
    if (file.includes(".test.")) continue;
    expect(text.match(/#[0-9a-f]{3,8}\b|\brgba?\(|\boklch\(|\b(?:bg|text|border)-(?:zinc|neutral|red|amber|green|blue|violet)-\d+/gi), file).toBeNull();
  }
});

test("the new app takes no color of the one before", () => {
  for (const [file, text] of Object.entries(files)) {
    if (file.includes(".test.")) continue;
    expect(text.match(/\b(?:bg|text|border|ring)-(?:accent|background|border|card|destructive|foreground|input|muted|popover|primary|secondary)\b/g), file).toBeNull();
  }
});

const others = import.meta.glob("../{components,pages}/**/*.tsx", { query: "?raw", import: "default", eager: true }) as Record<string, string>;

// shared are the pieces of the app that are out of its folder.
const shared = [
  ...["KamarMark", "Lost", "PageBoundary", "Toast", "pages/PageView"],
  ...["ContextMenu", "Evidence", "HiddenSecret", "highlight", "MachinePicker", "Markdown", "MoveTask", "People", "PullDecision", "Select", "StopTask", "TaskSession", "Viewer"].map(
    (name) => "work/" + name,
  ),
].map((name) => `../components/${name}.tsx`);

// noLook are the rest it takes something to draw from: the mark of GitHub.
const noLook = ["work/RepoChooser"];

const before = [
  // Its colors, with a class or as a variable.
  /\b(?:bg|text|border|ring|outline|fill|stroke|divide|from|to)-(?:accent|background|border|card|code|destructive|foreground|info|input|merged|muted|popover|primary|ring|secondary|success|warning)(?:-foreground)?\b(?!-)/g,
  /var\(--(?!app-|color-app-)(?:[a-z]+-)?(?:accent|background|border|card|destructive|foreground|info|input|merged|muted|popover|primary|ring|secondary|success|warning)\b/g,
  // Its sizes of text, its corners and its glass. The 18 px of a title are of both.
  /\btext-(?:xs|sm|base|xl|2xl)\b/g,
  /\brounded-(?:sm|md|lg|xl|2xl|3xl)\b/g,
  /\b(?:dialog-glass|dialog-backdrop|dropdown-glass)\b/g,
];

test.each([...shared, "../pages/Message.tsx"])("%s has nothing of the look of before, for the new app draws it", (file) => {
  expect(others[file], file).toBeTruthy();
  expect(before.flatMap((look) => others[file].match(look) ?? [])).toEqual([]);
});

test("what the app draws from out of its folder is one of those held to its look", () => {
  const drawn = Object.entries(files)
    .filter(([file]) => !file.includes(".test."))
    .flatMap(([, text]) => [...text.matchAll(/import (?:\{([^}]+)\}|\w+) from "~\/components\/([\w/]+)";/g)])
    .filter(([, names, from]) => !from.startsWith("ui/") && (names ?? "Default").split(",").some((n) => /^\s*[A-Z][a-z]\w*\s*$/.test(n)))
    .map(([, , from]) => `../components/${from}.tsx`);
  const known = [...shared, ...noLook.map((name) => `../components/${name}.tsx`)];
  expect([...new Set(drawn)].filter((file) => !known.includes(file))).toEqual([]);
});

test("a component names its corners by the tokens, but for the few pixels of a bar", () => {
  for (const [file, text] of Object.entries(files)) {
    if (file.includes(".test.")) continue;
    const own = [...text.matchAll(/\brounded-\[([\d.]+)px\]|\brounded-(sm|md|lg|xl|2xl|3xl)\b/g)].filter(([, px]) => !px || Number(px) > 3).map(([all]) => all);
    expect(own, file).toEqual([]);
  }
});

test("beside something open, the facts of a row leave before its title does", () => {
  const row = files["./BoardRow.tsx"];
  // The title has its part of the row whatever goes with it, and what goes with it leaves whole.
  expect(row).toContain("min-w-[40cqw] flex-1 flex-wrap");
  expect(row).toContain("min-w-0 flex-row-reverse flex-wrap");
  expect(row).toMatch(/const facts = "contents @max-\[600px\]:hidden"/);
  // What a work is about or does are the most words: they go by the title, and leave as the rest.
  expect(row).toContain('<Beside className="min-w-0 flex-[1_1_150px] truncate text-app-mut text-app-sm leading-5 @max-[600px]:hidden"');
});

test("beside something open, the week goes sideways before what it says goes out of its day", () => {
  const auto = files["./Auto.tsx"];
  expect(auto).toContain("@max-[480px]:flex @max-[480px]:overflow-x-auto");
  expect(auto).toContain("@max-[480px]:shrink-0 @max-[480px]:basis-20");
});

test("beside something open on a small window, a page has the margin of a phone and leaves the rest to its titles", () => {
  for (const name of ["Auto", "Performance"]) {
    const page = files[`./${name}.tsx`];
    // The margin goes by the width of what the page is in, and what is in the page by that of the page.
    expect(page, name).toContain('className="@container relative flex min-h-0 flex-1 flex-col overflow-y-auto');
    expect(page, name).toContain("@container mx-auto w-full max-w-270 px-8 @max-[544px]:px-4");
  }
});

test("the curve of what glides on a canvas is that of the page", async () => {
  expect(css).toContain("--ease-app: cubic-bezier(0.22, 0.9, 0.24, 1);");
  const { glide, glideEase, glideTime } = await import("./look");
  expect(glide).toContain(`duration-${glideTime} ease-app`);
  expect([glideEase(0) < 0.001, glideEase(1)]).toEqual([true, 1]);
  // At a fifth of the time it is already past half of the way.
  expect(glideEase(0.2)).toBeGreaterThan(0.55);
});

test("the history takes all the width, with the margin of the rows of the board", () => {
  const [row, page, drawing] = ["BoardRow", "History", "HistoryDrawing"].map((name) => files[`./${name}.tsx`]);
  expect(page).toContain("@container relative flex min-h-0 flex-1 flex-col overflow-y-auto");
  expect(page).not.toContain("max-w-270");
  for (const text of [row, page, drawing]) expect(text).toMatch(/\bpx-4\.5 [^"]*phone:px-4\b/);
  // What does not fit goes sideways.
  expect(drawing.match(/min-w-(182|160)\b/g)).toEqual(["min-w-182", "min-w-160"]);
});

test("on a phone, the headings of the sections are as large as the rows under them", () => {
  for (const [file, text] of Object.entries(files)) {
    if (file.includes(".test.")) continue;
    const headings = [...text.matchAll(/"[^"\n]*\bfont-semibold\b[^"\n]*"/g)].map(([all]) => all);
    // They go by their token, not by a size of their own.
    expect(
      headings.filter((c) => /\bphone:text-sm\b|\stext-\[15px\]/.test(c) && !c.includes("tabular-nums")),
      file,
    ).toEqual([]);
  }
});

test("the four columns of the board fit at 1280 px beside the bar", () => {
  // 1280 less the bar and the edges of the page leaves 1020 px, and what goes round the columns takes 32 of them.
  expect(files["./Board.tsx"]).toContain("min-w-59 max-w-120.5");
  expect(59 * 4 * 4 + 32).toBeLessThan(1020);
});

test("a row with no risk or no reference keeps the place of it, for the lines of all to be in one column", () => {
  expect(files["./Prs.tsx"]).toMatch(/className=\{?(?:cn\()?"flex min-w-3\.25/);
  // On the board the risk goes before them.
  const row = files["./BoardRow.tsx"];
  expect(row).toContain('isNow(placed) || placed.column === "ended" ? "min-w-18.5"');
  expect(row).toContain('"flex min-w-22 shrink-0 justify-end"');
});

test("on the whole page, the foot of what is open goes across it with its buttons at the end", () => {
  for (const name of ["AutoPanel", "ItemPanel", "NotePanel"]) expect(files[`./${name}.tsx`], name).toContain('"justify-end [&>*]:min-w-30 [&>*]:flex-none"');
});
