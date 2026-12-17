import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Loaded } from "~/data/live";
import type { Chat } from "~/data/types";
import { t } from "~/i18n";
import { ChatPage } from "./ChatPage";

const chat = (id: string, title: string): Chat => ({ id, title, repo: "", state: "idle", updated: "2026-12-17T12:00:00Z" });

// kamar has one conversation the list leaves out, as an archived one, and fails with another.
const asked: string[] = [];
async function kamar(url: string): Promise<Response> {
  asked.push(url);
  if (url.startsWith("/api/chats/archived?")) return Response.json({ chat: chat("archived", "Name the release"), events: [] });
  if (url.startsWith("/api/chats/broken?")) return Response.json({ error: "the disk is full" }, { status: 500 });
  return Response.json({ error: "there is no such conversation" }, { status: 404 });
}

let root: Root;
let box: HTMLElement;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  asked.length = 0;
  vi.stubGlobal("fetch", kamar);
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
});

afterEach(() => {
  act(() => root.unmount());
  box.remove();
  vi.unstubAllGlobals();
});

const show = (id: string, chats: Loaded<Chat[]>) => act(async () => root.render(<ChatPage chats={chats} id={id} />));
const list = { data: [chat("listed", "Fix the cart"), chat("bare", "")] };

test("while the list loads, the page says that it loads and nothing of the conversation", async () => {
  await show("listed", {});
  expect(box.querySelector('[role="status"]')?.getAttribute("aria-label")).toBe(t("chat.loading"));
  expect(box.textContent).toBe("");
  await show("listed", list);
  expect(box.textContent).toContain("Fix the cart");
  await show("bare", list);
  expect(box.textContent).toContain(t("chats.untitled"));
  expect(asked).toEqual([]);
});

test("a conversation that is not in the list is asked for", async () => {
  await show("archived", list);
  expect(box.textContent).toContain("Name the release");
  expect(asked).toHaveLength(1);
});

test("one that does not exist has no page, and one that fails says why", async () => {
  await show("gone", list);
  expect(box.textContent).toContain(t("page.notFound"));
  expect(box.textContent).not.toContain(t("chats.untitled"));
  await show("broken", list);
  expect(box.textContent).toContain(t("chat.failed"));
  expect(box.textContent).toContain("the disk is full");
});
