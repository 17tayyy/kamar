import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test } from "vitest";
import { Viewer } from "./Viewer";

test("the viewer takes the keys as it opens: the arrows pass the files and Escape closes it", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  document.body.innerHTML = '<div id="root"></div>';
  const root = createRoot(document.getElementById("root")!);
  let closed = false;
  const items = ["a.png", "b.png"].map((name) => ({ name, kind: "image" as const }));
  await act(async () => root.render(<Viewer items={items as never} start={0} url={(name: string) => "/" + name} onClose={() => (closed = true)} />));
  const press = (key: string) => act(async () => void document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true })));
  await press("ArrowRight");
  expect(document.querySelector("[role=dialog]")!.textContent).toContain("2 / 2");
  // Without it a phone's browser keeps the swipes and pinches for itself.
  expect(document.querySelector("[role=dialog]")!.classList).toContain("touch-none");
  await press("Escape");
  expect(closed).toBe(true);
  await act(async () => root.unmount());
});
