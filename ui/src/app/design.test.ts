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

// token is the value of one of index.css, and px that many pixels as it writes them.
const token = (name: string, from = css) => from.match(new RegExp(`^ +--${name}: ([^;]+);`, "m"))?.[1];
const px = (value?: string) => (value?.endsWith("rem") ? parseFloat(value) * 16 : parseFloat(/[\d.]+px/.exec(value ?? "")?.[0] ?? ""));

test("over the page, a phone paints its own bar in the color of the page", () => {
  const html = readFileSync("index.html", "utf8");
  const over = (scheme: string) => new RegExp(`name="theme-color" content="([^"]+)" media="\\(prefers-color-scheme: ${scheme}\\)"`).exec(html)?.[1];
  const [light, dark] = [...css.matchAll(/--app-bg: ([^;]+);/g)].map((m) => m[1]);
  expect([over("light"), over("dark")]).toEqual([light, dark]);
});

test("text can be read in every color, on what it goes over and in a row that is chosen", () => {
  type Color = [number, number, number, number];
  const parse = (value: string): Color => {
    if (value.startsWith("#")) {
      const hex = value.length === 4 ? value.replace(/[^#]/g, "$&$&") : value;
      return [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)).concat(1) as Color;
    }
    const [r, g, b, a] = value.match(/[\d.]+/g)!.map(Number);
    return [r, g, b, a / 100];
  };
  const over = (under: Color, [r, g, b, a]: Color) => [r, g, b].map((c, i) => c * a + under[i] * (1 - a)).concat(1) as Color;
  const light = (color: Color) => {
    const [r, g, b] = color.slice(0, 3).map((c) => (c / 255 <= 0.03928 ? c / 255 / 12.92 : ((c / 255 + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const between = (a: Color, b: Color) => {
    const [most, least] = [light(a), light(b)].sort((x, y) => y - x);
    return (most + 0.05) / (least + 0.05);
  };
  const rows = [...design.matchAll(/^\| `app-([a-z0-9-]+)` \| `([^`]+)` \| `([^`]+)` \|/gm)];
  for (const theme of [2, 3]) {
    const color = (name: string) => parse(rows.find((r) => r[1] === name)![theme]);
    for (const page of ["bg", "card"])
      for (const under of [color(page), over(color(page), color("sel"))]) {
        for (const name of ["fg", "fg2", "mut", "done"]) expect(between(color(name), under), `${name} on ${page}`).toBeGreaterThanOrEqual(4.5);
        for (const name of ["amber", "green", "blue", "red"])
          for (const on of [under, over(under, color(name + "-soft"))]) expect(between(color(name), on), `${name} on ${page}`).toBeGreaterThanOrEqual(4.5);
      }
  }
});

test("DESIGN.md has the sizes of the text of index.css, on a computer and on a phone", () => {
  const phone = css.slice(css.indexOf("@variant phone {"));
  const names = [...css.matchAll(/^ +--(text-app(?:-[a-z0-9]+)?): /gm)].map(([, name]) => name);
  const wanted = names.map((name) => {
    const [, of] = /^var\(--(.+)\)$/.exec(token(name)!) ?? [];
    return of ? [name, px(token(of)), px(token(of, phone))] : [name, px(token(name)), px(token(name))];
  });
  const said = [...design.matchAll(/^\| `(text-app[a-z0-9-]*)` \| ([\d.]+) px \| ([\d.]+) px \|/gm)].map(([, name, computer, onPhone]) => [
    name,
    Number(computer),
    Number(onPhone),
  ]);
  expect(said).toEqual(wanted);
});

test("DESIGN.md has the measures and the corners of index.css", () => {
  const wanted = [...css.matchAll(/^ +--(spacing|radius)-(app-[a-z-]+): ([^;]+);/gm)].map(([, of, name, value]) => [of === "radius" ? "rounded-" + name : name, px(value)]);
  const said = [...design.matchAll(/^\| `((?:rounded-)?app-[a-z-]+)` \| ([\d.]+) px/gm)].map(([, name, value]) => [name, Number(value)]);
  expect(said.length).toBeGreaterThan(12);
  expect(said.toSorted()).toEqual(wanted.toSorted());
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

// drawn are the files of the app with a look of their own: those of its folder and the shared ones.
const drawn = [...Object.entries(files).filter(([file]) => !file.includes(".test.")), ...shared.map((file) => [file, others[file]] as const)];

test("the text has the sizes of the scale and three weights, and a phone needs none of its own", () => {
  for (const [file, text] of drawn) {
    const own = [
      // A field is 16 px on a phone, or the browser zooms into it.
      ...text.matchAll(/(?<!phone:)\btext-(?:2xs|xs|sm|base|lg|xl|[2-9]xl)\b/g),
      ...text.matchAll(/\bphone:text-(?:app\b[\w-]*|2xs|xs|sm|lg|xl|[2-9]xl)/g),
      ...text.matchAll(/\btext-\[[\d.]+(?:px|r?em)\]/g),
      ...text.matchAll(/\bfont-(?:thin|extralight|light|bold|extrabold|black|\[[^\]]+\])/g),
      ...text.matchAll(/(?<![\w:-])uppercase\b/g),
    ].map(([all]) => all);
    // The day of a calendar is as large as what is read, since it is pressed.
    expect(
      own.filter((c) => !(file === "./HistoryDays.tsx" && c === "phone:text-app")),
      file,
    ).toEqual([]);
  }
});

test("what is named by a token has it in index.css", () => {
  const named =
    /(?<![\w-])(?:bg|text|border|ring|outline|fill|stroke|from|via|to|shadow|rounded|animate|ease|[wh]|size|min-[wh]|max-[wh]|basis|[pm][xytbse]?|gap|inset|start|end|top|bottom)(?:-[setrblxy]{1,2})?-(app(?:-[a-z0-9]+)*)(?![\w-])/g;
  const has = new Set([...css.matchAll(/^ +--(?:color|text|spacing|radius|shadow|animate|ease)-(app(?:-[a-z0-9]+)*): /gm)].map(([, name]) => name));
  for (const [file, text] of drawn)
    expect(
      [...new Set([...text.matchAll(named)].map(([, name]) => name))].filter((name) => !has.has(name)),
      file,
    ).toEqual([]);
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
  expect(row).toMatch(/flex-row-reverse [^"]*@max-\[900px\]:hidden" data-facts/);
  // What a work is about or does are the most words: they go by the title, and leave as the rest.
  expect(row).toContain('<Beside className="min-w-0 flex-[1_1_150px] truncate text-app-md text-app-mut leading-5 @max-[600px]:hidden"');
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

test("what is on a page starts where its title does, 20 px from the edge, and 16 px on a phone", () => {
  // A page leaves 8 px and a row 12, so that the gray under it goes out of its text.
  expect(files["./NewShell.tsx"]).toContain("h-app-top shrink-0 items-center gap-2 border-app-line border-b ps-5 pe-3");
  expect(files["./History.tsx"]).toContain("overflow-y-auto px-2 pb-10 text-app phone:pb-6");
  expect(files["./HistoryRows.tsx"]).toMatch(/const line = cn\("[^"]*\bphone:px-2\b/);
  for (const name of ["BoardRow", "HistoryRows"]) expect(files[`./${name}.tsx`], name).toMatch(/\bgap-2\.5 (?:rounded-app-row )?px-3\b/);
});

test("a row of the board and one of the history are as high, and their headings too", () => {
  for (const name of ["BoardRow", "HistoryRows"]) expect(files[`./${name}.tsx`], name).toContain('"h-10 items-center');
  for (const name of ["Board", "HistoryRows"]) expect(files[`./${name}.tsx`], name).toMatch(/\b(?:min-)?h-9 [^"]*bg-app-band|bg-app-band [^"]*\b(?:min-)?h-9\b/);
});

test("beside something open, a row of the history gives its room to its title", () => {
  const rows = files["./HistoryRows.tsx"];
  const least = Number(/min-w-\[(\d+)cqw\] flex-1 flex-wrap/.exec(rows)?.[1]) / 100;
  expect(least).toBeGreaterThan(0.25);
  const facts = rows.slice(rows.indexOf("function Facts("), rows.indexOf("function Meta("));
  // With all that shows at a width, and an hour of twelve, a row does not go out of the page by its right.
  // The repository is the one that is cut when there is no more room.
  const columns = [...facts.matchAll(/min-w-(\d+) (?:max-w-(\d+) )?(shrink )?[^"]*@max-\[(\d+)px\]:hidden/g)].map(([, min, max, cut, from]) => ({
    wide: 4 * Number(cut ? min : (max ?? min)),
    from: Number(from),
  }));
  expect(columns).toHaveLength(3);
  for (const { from } of columns) {
    const shown = columns.filter((c) => c.from <= from);
    // The edges, the icon, the reference and the gaps; then the logo and the hour.
    const fixed = 24 + 16 + 60 + 30 + 8 + 18 + 14 + 56;
    expect(fixed + shown.reduce((sum, c) => sum + c.wide + 14, 0) + least * from, `${from} px`).toBeLessThanOrEqual(from);
  }
  // All of its columns leave but the hour.
  expect(facts.match(/cn\(column, "[^"]*"\)/g)?.every((c) => /@max-\[\d+px\]:hidden/.test(c))).toBe(true);
});

test("at 1440 px, with the days beside, a row of the history has its lines and what it took, with its cost", () => {
  // 1440 less the bar, the edges of the page, the days and the sides of the list.
  const list = 1440 - 248 - 9 - 304 - 16;
  expect(files["./HistoryDays.tsx"]).toContain("not-phone:w-76");
  const rows = files["./HistoryRows.tsx"];
  const facts = rows.slice(rows.indexOf("function Facts("), rows.indexOf("function Meta("));
  for (const what of ["<Lines ", "data-cost="]) {
    const column = facts.slice(0, facts.indexOf(what)).split("cn(column,").at(-1)!;
    expect(Number(column.match(/@max-\[(\d+)px\]:hidden/)![1]), what).toBeLessThan(list);
  }
});

test("on a phone, what a work is gone through by and the days of the month are as high as a finger needs", () => {
  expect(files["./WorkPanel.tsx"]).toMatch(/"group flex [^"]*phone:h-app-touch"[^>]*data-work-tab/s);
  expect(files["./HistoryDays.tsx"]).toMatch(/"relative grid h-7\.5 [^"]*phone:h-app-touch /);
  expect(files["./HistoryDays.tsx"]).toMatch(/"flex h-9 [^"]*phone:h-app-touch [^"]*", entry\)\} data-place/);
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

test("the five columns of the board fit at 1440 px beside the bar, and at 1280 px the last one is in sight", () => {
  // The window less the bar and the edges of the page, and what goes before and between the columns.
  const [least, page, edge] = [55 * 4, (window: number) => window - 258, 12];
  expect(files["./Board.tsx"]).toContain("min-w-55 max-w-85");
  expect(least * 5 + edge * 6).toBeLessThanOrEqual(page(1440));
  expect(page(1280) - (least * 4 + edge * 5)).toBeGreaterThan(60);
});

test("a row with no risk or no reference keeps the place of it, for the lines of all to be in one column", () => {
  // In the history, the rounds, the lines and the repository of those that say it.
  for (const least of ["min-w-34", "min-w-25", "min-w-12"]) expect(files["./HistoryRows.tsx"]).toContain(least);
  // On the board the reference goes before the title, and the risk before the lines.
  const row = files["./BoardRow.tsx"];
  expect(row).toContain('"min-w-14.5 shrink-0 text-app-mut text-app-sm"');
  expect(row).toContain('"flex min-w-20.5 shrink-0 justify-end"');
});

test("the foot of what is open is the same whatever it is", () => {
  for (const name of ["AutoPanel", "ItemPanel", "NotePanel", "WorkPanel"]) {
    const panel = files[`./${name}.tsx`];
    expect(panel, name).toContain("<PanelFoot");
    expect(panel, name).toContain("footRow");
    expect(panel, name).not.toContain("<footer");
  }
});
