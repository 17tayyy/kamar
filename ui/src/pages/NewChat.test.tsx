import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { t } from "~/i18n";
import { newChatKey, store } from "~/lib/stored";
import { choiceOf, NewChat } from "./NewChat";

const repos = [
  { repo: "demo", source: "/src/demo" },
  { repo: "acme/shop", source: "https://github.com/acme/shop" },
];
const told: { url: string; body: unknown }[] = [];
let root: Root;
let box: HTMLElement;

// jsdom lays nothing out, and the box asks where its caret is to scroll to it.
Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
Range.prototype.getBoundingClientRect = () => new DOMRect();

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  told.length = 0;
  localStorage.clear();
  localStorage.setItem("kamar.draft.new", JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "Fix the cart" }] }] }));
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    if (init?.method !== "POST") return Response.json([]);
    told.push({ url, body: JSON.parse(String(init.body)) });
    return Response.json({ id: "c1" }, { status: 201 });
  });
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
});

afterEach(() => {
  act(() => root.unmount());
  box.remove();
  vi.unstubAllGlobals();
});

const button = (name: string) => [...box.querySelectorAll("button")].find((b) => (b.getAttribute("aria-label") || b.textContent) === name);
const click = (name: string) => act(async () => button(name)!.click());

test("a conversation starts where the user chose, with the model and the effort, and its page opens", async () => {
  store(newChatKey, JSON.stringify({ repo: "/src/demo", worktree: false, model: "opus", effort: "high" }));
  await act(async () => root.render(<NewChat repos={repos} />));
  await click(t("new.worktree"));
  await click(t("chat.send"));
  expect(told).toEqual([{ url: "/api/chats", body: { repo: "/src/demo", worktree: true, model: "opus", effort: "high", text: "Fix the cart", files: [] } }]);
  expect(location.pathname).toMatch(/\/chat\/c1$/);
});

test("a repository that is no folder always has a worktree, and no repository has none", async () => {
  store(newChatKey, JSON.stringify({ repo: "https://github.com/acme/shop" }));
  await act(async () => root.render(<NewChat repos={repos} />));
  await click(t("new.worktree"));
  expect(button(t("new.worktree"))?.getAttribute("aria-pressed")).toBe("true");
  await act(async () => store(newChatKey, ""));
  expect(button(t("new.worktree"))).toBeUndefined();
});

test("the last choice is kept only as far as it can still be", () => {
  const nothing = { repo: "", worktree: false, model: "", effort: "" };
  expect(choiceOf("", repos)).toEqual(nothing);
  expect(choiceOf("{broken", repos)).toEqual(nothing);
  expect(choiceOf("null", repos)).toEqual(nothing);
  expect(choiceOf(JSON.stringify({ repo: "/src/gone", worktree: true, model: "opus" }), repos)).toEqual({ ...nothing, worktree: true, model: "opus" });
});
