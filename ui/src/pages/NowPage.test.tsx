import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";
import { App } from "~/App";
import { navigate } from "~/router";

test("the notice of a proposal opens it in the inbox of the app of before, with the app closed until then", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
      addEventListener() {}
    },
  );
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  const proposal = (id: string, why: string) => ({ id, why, items: [{ kind: "task", repo: "acme/api", task: why }], state: "pending", created: "2026-01-02T10:00:00Z" });
  const proposals = [proposal("p1", "Add a cache"), proposal("p2", "Add a farewell")];
  vi.stubGlobal("fetch", async (url: string) => {
    if (url.startsWith("/api/status"))
      return Response.json({ running: [], waiting_for_user: [], ended_last_day: [], repos: [{ repo: "acme/api" }], proposals_waiting: proposals, pending_merge: {} });
    if (url.startsWith("/api/proposals")) return Response.json(proposals);
    return Response.json(url === "/api/me" || url === "/api/inbox/marks" ? {} : []);
  });
  navigate("/?work=wait:proposal:p2");
  const box = document.body.appendChild(document.createElement("div"));
  const root = createRoot(box);
  await act(async () => root.render(<App />));
  const picked = () => box.querySelector('main [aria-current="true"], main [data-picked], main [aria-selected="true"]:not([role=tab])');
  for (let i = 0; i < 150 && !picked()?.textContent?.includes("Add a farewell"); i++) await act(() => new Promise<void>((done) => setTimeout(done, 20)));
  expect(picked()?.textContent).toContain("Add a farewell");
  expect(location.pathname + location.search).toBe("/inbox?open=proposal:p2");
  act(() => root.unmount());
  box.remove();
});
