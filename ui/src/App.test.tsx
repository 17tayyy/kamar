import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";
import { App } from "./App";
import { t } from "./i18n";
import { navigate } from "./router";

// jsdom lays nothing out, and the box asks where its caret is to scroll to it.
Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
Range.prototype.getBoundingClientRect = () => new DOMRect();

test("a conversation that does not start has its page, its row in the sidebar and a notice on the other pages", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  let answer = (_: Response) => {};
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    if (init?.method === "POST") return new Promise<Response>((done) => (answer = done));
    if (url.startsWith("/api/status")) return Response.json({ running: [], waiting_for_user: [], ended_last_day: [], repos: [] });
    return Response.json(url === "/api/me" || url === "/api/inbox/marks" ? {} : []);
  });
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
      addEventListener() {}
    },
  );
  localStorage.setItem("kamar.draft.new", JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "Fix the cart" }] }] }));
  navigate("/chat");
  const box = document.body.appendChild(document.createElement("div"));
  const root = createRoot(box);
  await act(async () => root.render(<App />));
  const main = () => box.querySelector("main")!;
  // The editor comes apart from the rest of the app, so its page takes a moment.
  const shows = async (selector: string) => {
    for (let i = 0; i < 150 && !main().querySelector(selector); i++) await act(() => new Promise<void>((done) => setTimeout(done, 20)));
    expect(main().querySelector(selector)).not.toBeNull();
  };
  await shows(".tiptap");

  await act(async () =>
    main()
      .querySelector<HTMLElement>(`[aria-label="${t("chat.send")}"]`)!
      .click(),
  );
  await shows('[data-slot="starting"]');
  expect(box.querySelector("nav [data-start]")?.getAttribute("aria-current")).toBe("page");
  await act(async () => navigate("/chat"));
  await shows(".tiptap");
  expect(main().querySelector(".tiptap")?.textContent).toBe("");
  await act(async () => answer(Response.json({ error: "no room" }, { status: 409 })));
  expect(main().querySelector('[data-slot="not-started"]')?.textContent).toContain("no room");
  await act(async () => box.querySelector<HTMLElement>("nav [data-start]")!.click());
  await shows(".tiptap");
  expect(main().querySelector(".tiptap")?.textContent).toBe("Fix the cart");
  expect(main().querySelector('[data-slot="not-started"]')).toBeNull();

  act(() => root.unmount());
  // The editor still looks at its page a moment after it closes, which has to be there.
  await new Promise((done) => setTimeout(done, 50));
  box.remove();
});

test("the address of a work of the new app opens its page in the app of before", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal("fetch", async (url: string) => {
    if (url.startsWith("/api/status")) return Response.json({ running: [], waiting_for_user: [], ended_last_day: [], repos: [] });
    if (url.startsWith("/api/tasks/")) return Response.json({ error: "no such task" }, { status: 404 });
    return Response.json(url === "/api/me" || url === "/api/inbox/marks" ? {} : []);
  });
  navigate("/?work=a1&in=waiting");
  const box = document.body.appendChild(document.createElement("div"));
  const root = createRoot(box);
  await act(async () => root.render(<App />));
  expect(location.pathname + location.search).toBe("/tasks/a1");
  act(() => root.unmount());
  box.remove();
});

test("the address of the brain of the new app opens the one of the app of before", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal("fetch", async (url: string) => {
    if (url.startsWith("/api/status")) return Response.json({ running: [], waiting_for_user: [], ended_last_day: [], repos: [] });
    return url === "/api/me" || url === "/api/inbox/marks" ? Response.json({}) : new Promise(() => {});
  });
  for (const [from, to] of [
    ["/brain", "/settings/brain"],
    ["/brain?work=note:me/a.md", "/settings/brain?view=notes&note=me%2Fa.md"],
  ]) {
    // As typed in the browser, which goes by no link of the app.
    history.replaceState(null, "", from);
    const box = document.body.appendChild(document.createElement("div"));
    const root = createRoot(box);
    await act(async () => root.render(<App />));
    expect(location.pathname + location.search).toBe(to);
    act(() => root.unmount());
    box.remove();
  }
});
