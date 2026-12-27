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
