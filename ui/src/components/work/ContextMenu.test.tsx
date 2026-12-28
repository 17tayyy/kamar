import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { closeMenu, contextMenu, ContextMenuHost } from "./ContextMenu";

let root: Root;
let opened: string[];

const $ = (sel: string) => document.querySelector<HTMLElement>(sel);
const send = (sel: string, type: string, y = 20) =>
  act(async () => {
    const e = new MouseEvent(type, { bubbles: true, cancelable: true, clientX: 20, clientY: y });
    $(sel)!.dispatchEvent(type === "touchstart" ? Object.assign(e, { touches: [{ clientX: 20, clientY: y }] }) : e);
  });
const longPress = async (sel: string) => {
  await send(sel, "touchstart");
  await act(async () => void (await vi.advanceTimersByTimeAsync(500)));
  await send(sel, "touchend");
};

beforeEach(async () => {
  vi.useFakeTimers();
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  opened = [];
  document.body.innerHTML = '<div id="root"></div>';
  root = createRoot($("#root")!);
  const row = (id: string) => (
    <button id={id} onClick={() => opened.push(id)} type="button" {...contextMenu(() => <i data-menu={id} />)}>
      {id}
    </button>
  );
  await act(async () =>
    root.render(
      <>
        {row("one")}
        {row("two")}
        <ContextMenuHost />
      </>,
    ),
  );
});

afterEach(async () => {
  await act(async () => closeMenu());
  await act(async () => root.unmount());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("a long press keeps its menu when the list moves under the finger, and opens nothing", async () => {
  await longPress("#one");
  expect($("[data-menu]")?.dataset.menu).toBe("one");
  // The list took a new row meanwhile: what the browser sends as the finger lifts lands on another one.
  await send("#two", "mousedown");
  await send("#two", "click");
  expect($("[data-menu]")?.dataset.menu).toBe("one");
  expect(opened).toEqual([]);
});

test("a press anywhere else closes the menu", async () => {
  await longPress("#one");
  await send("#two", "mousedown", 90);
  expect($("[data-menu]")).toBeNull();
  await longPress("#one");
  await send("#two", "touchstart");
  expect($("[data-menu]")).toBeNull();
});
