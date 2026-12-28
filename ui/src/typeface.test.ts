import { readFileSync } from "node:fs";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { typefaceReady, typefaceWait } from "./typeface";

const load = vi.fn<(font: string) => Promise<unknown>>();
const fonts = (value: unknown) => Object.defineProperty(document, "fonts", { value, configurable: true });

beforeEach(() => {
  vi.useFakeTimers();
  fonts({ load });
});
afterEach(() => {
  vi.useRealTimers();
  Reflect.deleteProperty(document, "fonts");
});

// drawn says whether the page is drawn after some milliseconds.
async function drawn(after: number): Promise<boolean> {
  const done = vi.fn();
  void typefaceReady().then(done);
  await vi.advanceTimersByTimeAsync(after);
  return done.mock.calls.length === 1;
}

test("the first page is drawn as soon as its typeface comes, the one the styles name", async () => {
  load.mockResolvedValue([]);
  expect(await drawn(0)).toBe(true);
  const [, name] = /"(.+)"/.exec(load.mock.calls[0][0])!;
  expect(readFileSync("src/index.css", "utf8")).toContain(`"${name}"`);
});

test("a typeface that does not come holds the first page up to its limit and no more", async () => {
  load.mockReturnValue(new Promise(() => {}));
  expect(await drawn(typefaceWait - 1)).toBe(false);
  expect(await drawn(typefaceWait)).toBe(true);
});

test("the first page is drawn with no wait when the typeface fails or the browser does not say", async () => {
  load.mockRejectedValue(new Error("no network"));
  expect(await drawn(0)).toBe(true);
  fonts(undefined);
  expect(await drawn(0)).toBe(true);
});
