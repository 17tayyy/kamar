import { expect, test, vi } from "vitest";
import { chordOf, keyLabels, Shortcuts } from "./shortcuts";

function press(key: string, more: Partial<KeyboardEvent> = {}) {
  return { key, metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, target: null, isComposing: false, defaultPrevented: false, preventDefault: vi.fn(), ...more };
}

function setup() {
  const clock = { now: 0 };
  const page = { blocked: false };
  const ran: string[] = [];
  const keys = new Shortcuts(
    () => page.blocked,
    () => clock.now,
  );
  const bind = (...list: string[]) => keys.bind(list.map((k) => ({ keys: k, run: () => ran.push(k), everywhere: k.startsWith("mod") })));
  return { keys, bind, clock, page, ran };
}

test("G and a letter jump, and the letter alone does what it does", () => {
  const { keys, bind, ran } = setup();
  bind("c", "g t", "g g");
  for (const k of ["g", "t", "c", "g", "g", "t"]) keys.handle(press(k));
  expect(ran).toEqual(["g t", "c", "g g"]);
});

test("a letter that completes nothing after G is spent, and a late one starts over", () => {
  const { keys, bind, clock, ran } = setup();
  bind("c", "g t");
  keys.handle(press("g"));
  keys.handle(press("c"));
  expect(ran).toEqual([]);
  keys.handle(press("g"));
  clock.now += 1_000;
  keys.handle(press("c"));
  expect(ran).toEqual(["c"]);
});

test("while the user types or a dialog is open, only the keys that work everywhere do", () => {
  const { keys, bind, page, ran } = setup();
  bind("c", "mod+k");
  const input = document.createElement("input");
  keys.handle(press("c", { target: input }));
  keys.handle(press("k", { target: input, ctrlKey: true }));
  page.blocked = true;
  keys.handle(press("c"));
  keys.handle(press("k", { metaKey: true }));
  expect(ran).toEqual(["mod+k", "mod+k"]);
});

test("what a page binds wins while it is open", () => {
  const { keys, bind } = setup();
  const said: string[] = [];
  keys.bind([{ keys: "e", run: () => said.push("app") }]);
  const close = keys.bind([{ keys: "e", run: () => said.push("page") }]);
  keys.handle(press("e"));
  close();
  keys.handle(press("e"));
  expect(said).toEqual(["page", "app"]);
  bind("e");
});

test("keys are written the same whatever the keyboard, and named as it names them", () => {
  expect(chordOf(press("K", { ctrlKey: true, shiftKey: true }))).toBe("mod+shift+k");
  expect(chordOf(press("?", { shiftKey: true }))).toBe("?");
  expect(chordOf(press("Shift", { shiftKey: true }))).toBe("");
  expect(keyLabels("mod+k", true)).toEqual(["⌘", "K"]);
  expect(keyLabels("mod+k", false)).toEqual(["Ctrl", "K"]);
  expect(keyLabels("g t", false)).toEqual(["G", "T"]);
});
