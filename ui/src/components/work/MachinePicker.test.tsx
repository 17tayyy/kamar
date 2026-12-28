import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";
import { MachinePicker } from "./MachinePicker";

test("the list of where something runs is drawn out of the dialog, whose blur would misplace it, and picks", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal("fetch", async (url: string) => Response.json(url === "/api/machines" ? [{ name: "desk", slots: 1, online: true, running: 0, waiting: 0 }] : []));
  const picked: string[] = [];
  const box = document.body.appendChild(document.createElement("div"));
  const root = createRoot(box);
  await act(async () =>
    root.render(
      <div role="dialog">
        <MachinePicker value="" onChange={(m) => picked.push(m)} />
      </div>,
    ),
  );
  await act(async () => document.querySelector<HTMLElement>('[aria-haspopup="listbox"]')!.click());
  const any = [...document.querySelectorAll<HTMLElement>('[role="option"]')].find((o) => o.textContent!.startsWith("Any computer"))!;
  expect(any.closest('[role="dialog"]')).toBeNull();
  await act(async () => {
    any.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    any.click();
  });
  expect(picked).toEqual(["any"]);
  expect(document.querySelector('[role="listbox"]')).toBeNull();
  await act(async () => root.unmount());
  box.remove();
  vi.unstubAllGlobals();
});
