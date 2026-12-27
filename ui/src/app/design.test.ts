import { readFileSync } from "node:fs";
import { expect, test } from "vitest";

const css = readFileSync("src/index.css", "utf8");
const design = readFileSync("../docs/app/DESIGN.md", "utf8");

test("DESIGN.md has the colors of index.css, in light and dark", () => {
  const [light, dark] = css.split("color-scheme: dark;");
  const colors = (part: string) => new Map([...part.matchAll(/^ +--(app-[a-z0-9-]+): ([^;]+);/gm)].map(([, name, value]) => [name, value]));
  const [inLight, inDark] = [colors(light), colors(dark)];
  const wanted = [...inLight].filter(([name]) => !name.startsWith("app-scrollbar")).map(([name, value]) => [name, value, inDark.get(name) ?? value]);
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

test("a component names its corners by the tokens, but for the few pixels of a bar", () => {
  for (const [file, text] of Object.entries(files)) {
    if (file.includes(".test.")) continue;
    const own = [...text.matchAll(/\brounded-\[([\d.]+)px\]|\brounded-(sm|md|lg|xl|2xl|3xl)\b/g)].filter(([, px]) => !px || Number(px) > 3).map(([all]) => all);
    expect(own, file).toEqual([]);
  }
});

test("beside something open, the facts of a row leave before its title does", () => {
  const row = files["./BoardRow.tsx"];
  // The title has its part of the row whatever goes with it, and what goes with it may be cut or leave.
  expect(row).toContain("grid-cols-[auto_minmax(40%,1fr)_auto]");
  expect(row).toMatch(/const facts = "contents @max-\[600px\]:hidden"/);
  // The words of a pull request that goes in on its own are the longest: they go by the title, and leave as the rest.
  expect(row).toContain('<span className="min-w-20 flex-1 truncate text-app-mut text-app-sm @max-[600px]:hidden" title={t("prs.waits")}>');
});

test("beside something open, the week goes sideways before what it says goes out of its day", () => {
  const auto = files["./Auto.tsx"];
  expect(auto).toContain("@max-[480px]:flex @max-[480px]:overflow-x-auto");
  expect(auto).toContain("@max-[480px]:shrink-0 @max-[480px]:basis-20");
});

test("beside something open on a small window, a page has the margin of a phone and leaves the rest to its titles", () => {
  for (const name of ["Auto", "Brain", "History", "Performance"]) {
    const page = files[`./${name}.tsx`];
    // The margin goes by the width of what the page is in, and what is in the page by that of the page.
    expect(page, name).toContain('className="@container relative flex min-h-0 flex-1 flex-col overflow-y-auto');
    expect(page, name).toContain("@container mx-auto w-full max-w-270 px-8 @max-[544px]:px-4");
  }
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

test("the five columns of the board fit at 1440 px beside the bar", () => {
  // 1440 less the bar and the edges of the page leaves 1180 px, and what goes round the columns takes 24 of them.
  expect(files["./Board.tsx"]).toContain("min-w-57.5 max-w-110");
  expect(57.5 * 4 * 5 + 24).toBeLessThan(1180);
});

test("a row with no risk keeps the place of it, for the lines of all to be in one column", () => {
  for (const name of ["Prs", "BoardRow"]) expect(files[`./${name}.tsx`], name).toMatch(/className=\{?(?:cn\()?"flex min-w-3\.25/);
});

test("on the whole page, the foot of what is open goes across it with its buttons at the end", () => {
  for (const name of ["AutoPanel", "ItemPanel", "NotePanel"]) expect(files[`./${name}.tsx`], name).toContain('"justify-end [&>*]:min-w-30 [&>*]:flex-none"');
});
