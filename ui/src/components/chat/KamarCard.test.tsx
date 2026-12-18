import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test } from "vitest";
import { KamarCard } from "./KamarCard";

async function draw(node: React.ReactNode): Promise<HTMLElement> {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const box = document.body.appendChild(document.createElement("div"));
  await act(async () => createRoot(box).render(node));
  return box;
}

test("a visual is drawn in a frame that runs none of its scripts", async () => {
  const box = await draw(<KamarCard card={{ type: "visual", html: "<script>parent.x=1</script><b>Plan</b>", title: "Plan" }} />);
  const frame = box.querySelector("iframe")!;
  expect(frame.getAttribute("sandbox")).toBe("");
  expect(frame.getAttribute("srcdoc")).toContain("default-src 'none'");
  expect(box.querySelector("figcaption")?.textContent).toBe("Plan");
});

test("what waits for the user lists its tasks, each linking to its page", async () => {
  const box = await draw(<KamarCard card={{ type: "waiting", tasks: [{ id: "t1", state: "waiting", repo: "app", task: "Fix the login" }] }} />);
  const a = box.querySelector<HTMLAnchorElement>('[data-card="waiting"] a')!;
  expect(a.textContent).toContain("Fix the login");
  expect(a.getAttribute("href")).toMatch(/\/tasks\/t1$/);
});

test("a view opened in the main area moves there once a call, not each time the thread is drawn again", async () => {
  localStorage.clear();
  const card = { type: "view", view: "section", id: "pulls", place: "main" } as const;
  history.replaceState(null, "", "/next/chat/c1");
  const now = new Date().toISOString();
  await draw(<KamarCard at={now} call="toolu_1" card={card} live />);
  expect(location.pathname).toMatch(/\/pulls$/);
  history.replaceState(null, "", "/next/chat/c1");
  await draw(<KamarCard at={now} call="toolu_1" card={card} live />);
  expect(location.pathname).toBe("/next/chat/c1");
  await draw(<KamarCard at={now} call="toolu_2" card={{ ...card, place: "panel" }} live />);
  expect(location.pathname).toBe("/next/chat/c1");
  // A call made before the page opened, as when the user comes back to a turn that waits for them, moves nothing.
  await draw(<KamarCard at={new Date(Date.now() - 60_000).toISOString()} call="toolu_3" card={card} live />);
  expect(location.pathname).toBe("/next/chat/c1");
});
