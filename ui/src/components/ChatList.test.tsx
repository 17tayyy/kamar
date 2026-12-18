import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test } from "vitest";
import type { Chat } from "~/data/types";
import { besideKey, chatsSeenKey, chatsSinceKey, chatsViewKey, store, stored } from "~/lib/stored";
import { ChatList } from "./ChatList";
import { ContextMenuHost } from "./work/ContextMenu";

const repos = [{ repo: "acme/api", project: "shop" }, { repo: "me/blog" }];
const at = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const chats: Chat[] = [
  { id: "run", title: "Fix the cart", repo: "acme/api", state: "answering", tool: "Bash", updated: at(1) },
  { id: "wait", title: "Pick a name", repo: "me/blog", state: "waiting", updated: at(2), settled: at(2) },
  { id: "pin", title: "Plan the week", repo: "acme/api", state: "idle", pinned: true, updated: at(9000), settled: at(9000) },
  { id: "bare", title: "From an older kamar", repo: "", updated: at(3) },
];

let root: Root;
let box: HTMLElement;

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
});

afterEach(() => {
  act(() => root.unmount());
  box.remove();
  localStorage.clear();
});

const show = (project = "") => act(() => root.render(<ChatList chats={{ data: chats }} path="/chat/wait" project={project} repos={repos} />));
const rows = () => [...box.querySelectorAll<HTMLElement>("[data-chat]")].map((r) => r.dataset.chat);

test("the pinned go first, then the recent, and each says how it stands", () => {
  show();
  expect(rows()).toEqual(["pin", "run", "wait", "bare"]);
  const states = Object.fromEntries(
    [...box.querySelectorAll<HTMLElement>("[data-chat]")].map((r) => [r.dataset.chat, r.querySelector<HTMLElement>("[data-state]")?.dataset.state]),
  );
  expect(states).toEqual({ pin: "quiet", run: "running", wait: "waits", bare: undefined });
  expect(box.querySelector('[data-chat="wait"]')?.getAttribute("aria-current")).toBe("page");
});

test("the view by project is remembered, and a folded project stays folded", () => {
  show();
  act(() => store(chatsViewKey, "project"));
  const projects = () => [...box.querySelectorAll<HTMLElement>("[data-project]")].map((p) => p.dataset.project);
  expect(projects()).toEqual(["shop", "me/blog", ""]);
  expect(rows()).toEqual(["pin", "run", "wait", "bare"]);

  act(() => box.querySelector<HTMLElement>('[data-project="shop"] button')!.click());
  act(() => root.unmount());
  root = createRoot(box);
  show();
  expect(projects()).toEqual(["shop", "me/blog", ""]);
  expect(box.querySelector('[data-project="shop"] button')?.getAttribute("aria-expanded")).toBe("false");
  expect(rows()).toEqual(["wait", "bare"]);
});

test("with a project chosen, only its chats are listed", () => {
  show("shop");
  expect(rows()).toEqual(["pin", "run"]);
});

const unread = () => [...box.querySelectorAll<HTMLElement>("[data-unread]")].map((r) => r.dataset.chat);
const menu = (id: string) => {
  act(() => {
    box.querySelector(`[data-chat="${id}"]`)!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, clientX: 10, clientY: 10 }));
  });
  return [...box.querySelectorAll<HTMLElement>('[role="menu"] [role="menuitem"]')];
};
const pick = (id: string, label: string) => {
  const item = menu(id).find((i) => i.textContent?.includes(label));
  act(() => item!.click());
};

test("a chat that ended a turn since the user saw it shows unread, and the user marks it by hand", () => {
  store(chatsSinceKey, at(60));
  act(() =>
    root.render(
      <>
        <ChatList chats={{ data: chats }} path="/chat/wait" project="" repos={repos} />
        <ContextMenuHost />
      </>,
    ),
  );
  // The one open counts as seen, the one answering is not done, and the pinned one changed before.
  expect(unread()).toEqual([]);
  expect(JSON.parse(stored(chatsSeenKey)).wait).toBe(chats[1].settled);

  pick("pin", "Mark as unread");
  expect(unread()).toEqual(["pin"]);
  pick("pin", "Mark as read");
  expect(unread()).toEqual([]);

  expect(menu("run").map((i) => i.textContent?.trim())).toEqual(["Open", "Open beside", "Mark as unread", "Pin", "Fork", "Export as Markdown", "Archive"]);
  pick("run", "Open beside");
  expect(stored(besideKey)).toBe("run");
});

test("a chat that settles while it is open beside the page counts as seen", () => {
  store(chatsSinceKey, at(60));
  store(besideKey, "done");
  const done: Chat = { id: "done", title: "Done beside", repo: "", state: "idle", updated: at(1), settled: at(1) };
  const list = [...chats, done];
  act(() => root.render(<ChatList chats={{ data: list }} path="/chat/wait" project="" repos={repos} />));
  expect(unread()).toEqual([]);
  expect(JSON.parse(stored(chatsSeenKey)).done).toBe(done.settled);
  act(() => store(besideKey, ""));
  expect(unread()).toEqual([]);
});
