import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, expect, test, vi } from "vitest";
import { NewTask, openNewTask } from "./NewTask";

afterEach(() => vi.unstubAllGlobals());

test("connecting GitHub from a new task opens its page with no reload, and closes the task", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal("fetch", async (url: string) => Response.json(url.startsWith("/api/me") ? { github: false } : []));
  const box = document.body.appendChild(document.createElement("div"));
  const root = createRoot(box);
  await act(async () => root.render(<NewTask repos={["acme/shop"]} />));
  await act(async () => openNewTask());
  await act(() => new Promise<void>((done) => setTimeout(done, 20)));
  const link = box.querySelector<HTMLAnchorElement>('a[href="/?settings=connections/github"]')!;
  const press = new MouseEvent("click", { bubbles: true, cancelable: true });
  await act(async () => void link.dispatchEvent(press));
  expect([press.defaultPrevented, location.search]).toEqual([true, "?settings=connections/github"]);
  expect(box.querySelector('a[href="/?settings=connections/github"]')).toBeNull();
  await act(async () => root.unmount());
  box.remove();
});
