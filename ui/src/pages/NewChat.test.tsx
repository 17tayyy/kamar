import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { Starts, StartsFailed } from "~/components/Starts";
import { t } from "~/i18n";
import { newChatKey, store } from "~/lib/stored";
import { navigate, usePath } from "~/router";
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
  navigate("/chat");
  localStorage.setItem("kamar.draft.new", JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "Fix the cart" }] }] }));
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    if (url.startsWith("/api/chats/models?provider=codex")) return Response.json([{ id: "gpt-5-codex", name: "GPT-5 Codex" }, { id: "o3" }]);
    if (init?.method !== "POST") return Response.json([]);
    told.push({ url, body: JSON.parse(String(init.body)) });
    return Response.json({ id: "c1" }, { status: 201 });
  });
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
});

afterEach(async () => {
  act(() => root.unmount());
  // The editor still looks at its page a moment after it closes, which has to be there.
  await new Promise((done) => setTimeout(done, 50));
  box.remove();
  vi.unstubAllGlobals();
});

const button = (name: string) => [...box.querySelectorAll("button")].find((b) => (b.getAttribute("aria-label") || b.textContent) === name);
const click = (name: string) => act(async () => button(name)!.click());

test("a conversation starts where the user chose, with the model and the effort, and its page opens", async () => {
  store(newChatKey, JSON.stringify({ repo: "/src/demo", worktree: false, model: "opus", effort: "high" }));
  await act(async () => root.render(<Here />));
  await click(t("new.worktree"));
  await click(t("chat.send"));
  expect(told).toEqual([{ url: "/api/chats", body: { repo: "/src/demo", worktree: true, model: "opus", effort: "high", text: "Fix the cart", files: [] } }]);
  expect(location.pathname).toMatch(/\/chat\/c1$/);
});

test("a conversation with another agent says it as its provider, with one of the models that agent offers", async () => {
  store(newChatKey, JSON.stringify({ provider: "codex", effort: "high" }));
  await act(async () => root.render(<Here />));
  expect(button(t("provider.choose"))?.textContent).toBe("Codex");
  expect(button(t("model.choose"))?.textContent).toBe(t("model.default"));
  await click(t("model.choose"));
  const offered = [...document.querySelectorAll<HTMLElement>('[role="menuitemradio"]')];
  expect(offered.map((i) => i.textContent)).toEqual([t("model.default"), "GPT-5 Codex", "o3"]);
  await act(async () => offered[1].click());
  expect(button(t("model.choose"))?.textContent).toBe("GPT-5 Codex");
  await click(t("chat.send"));
  expect(told).toEqual([{ url: "/api/chats", body: { repo: "", worktree: false, provider: "codex", model: "gpt-5-codex", effort: "", text: "Fix the cart", files: [] } }]);
});

// Here is what the app shows of them where it is: the notice, the sidebar's rows and the page.
function Here() {
  const at = usePath();
  const id = /^\/chat\/(new-.+)$/.exec(at)?.[1];
  return (
    <>
      <StartsFailed path={at} />
      <Starts path={at} />
      {(id || at === "/chat") && <NewChat id={id} key={id} repos={repos} />}
    </>
  );
}

// kamar answers each start when the test says.
function starting() {
  const answers: ((r: Response) => void)[] = [];
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    if (init?.method !== "POST") return Response.json([]);
    told.push({ url, body: JSON.parse(String(init.body)) });
    return new Promise<Response>((done) => answers.push(done));
  });
  return {
    starts: (n: number, id: string) => act(async () => answers[n](Response.json({ id }, { status: 201 }))),
    fails: (n: number, error: string) => act(async () => answers[n](Response.json({ error }, { status: 409 }))),
  };
}
const go = (to: string) => act(async () => navigate(to));
const write = (text: string) => localStorage.setItem("kamar.draft.new", JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text }] }] }));
const written = () => box.querySelector(".tiptap")?.textContent;
const rows = () => [...box.querySelectorAll("[data-start]")].map((r) => r.textContent);

test("while one starts another can be written and started, each in a page of its own", async () => {
  const kamar = starting();
  store(newChatKey, JSON.stringify({ repo: "https://github.com/acme/shop" }));
  await act(async () => root.render(<Here />));
  await click(t("chat.send"));
  expect(box.querySelector('[data-slot="starting"]')?.textContent).toContain("Fix the cart");
  expect(box.querySelector('[role="status"]')?.textContent).toBe(t("new.startingClone"));
  expect(rows()).toEqual(["Fix the cart" + t("new.startingShort")]);
  const first = location.pathname;

  await go("/chat");
  expect(written()).toBe("");
  write("Name the release");
  await go("/pulls");
  await act(async () => store(newChatKey, JSON.stringify({ repo: "/src/demo" })));
  await go("/chat");
  await click(t("chat.send"));
  expect(rows()).toEqual(["Name the release" + t("new.startingShort"), "Fix the cart" + t("new.startingShort")]);
  expect(told.map((x) => (x.body as { repo: string; text: string }).repo)).toEqual(["https://github.com/acme/shop", "/src/demo"]);

  // The one whose page is not open starts without taking the user there, and the other one does, with no page to go back to.
  const second = location.pathname;
  await kamar.starts(0, "c1");
  expect(location.pathname).toBe(second);
  await kamar.starts(1, "c2");
  expect(location.pathname).toMatch(/\/chat\/c2$/);
  expect(rows()).toEqual([]);
  expect(Object.keys(localStorage).filter((k) => k.startsWith("kamar.draft."))).toEqual([]);
  await go(first.slice(first.indexOf("/chat")));
  expect(box.textContent).toContain(t("page.notFound"));
});

test("one that does not start says so on any page, and has its message again to send or to discard", async () => {
  const kamar = starting();
  store(newChatKey, JSON.stringify({ repo: "/src/demo", model: "opus" }));
  await act(async () => root.render(<Here />));
  await click(t("chat.send"));
  await go("/pulls");
  await kamar.fails(0, "no room");
  expect(location.pathname).toMatch(/\/pulls$/);
  const notice = () => box.querySelector<HTMLElement>('[data-slot="not-started"]');
  expect(notice()?.textContent).toContain(t("new.failed", { why: "no room" }));
  expect(rows()).toEqual(["Fix the cart" + t("new.notStarted")]);
  // What is chosen for the next one leaves this one as it was.
  await act(async () => store(newChatKey, ""));
  await act(async () => notice()!.click());
  expect(written()).toBe("Fix the cart");
  expect(box.querySelector('[role="alert"]')?.textContent).toBe(t("new.failed", { why: "no room" }));

  await click(t("chat.send"));
  expect(told[1]).toEqual(told[0]);
  expect(told[1].body).toMatchObject({ repo: "/src/demo", model: "opus", text: "Fix the cart" });
  expect(box.querySelector('[data-slot="starting"]')).not.toBeNull();
  await kamar.fails(1, "no room");
  await go("/pulls");
  expect(notice()).toBeNull();
  await act(async () => box.querySelector<HTMLElement>("[data-start]")!.click());
  await click(t("new.discard"));
  expect(rows()).toEqual([]);
  expect(location.pathname).toMatch(/\/chat$/);
  expect(written()).toBe("");
  expect(Object.keys(localStorage).filter((k) => k.startsWith("kamar.draft."))).toEqual([]);
});

test("one the page knows nothing of, as after it is loaded again, keeps its message and says it may have started", async () => {
  localStorage.setItem(
    "kamar.chats.starts",
    JSON.stringify([{ id: "new-before", title: "Fix the cart", choice: { repo: "/src/demo", worktree: true, model: "", effort: "" } }, "broken"]),
  );
  localStorage.setItem("kamar.draft.new-before", localStorage.getItem("kamar.draft.new")!);
  navigate("/chat/new-before");
  await act(async () => root.render(<Here />));
  expect(rows()).toEqual(["Fix the cart" + t("new.unsure")]);
  expect(written()).toBe("Fix the cart");
  expect(box.textContent).toContain(t("new.unknown"));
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
  const nothing = { repo: "", worktree: false, provider: "", model: "", effort: "" };
  expect(choiceOf("", repos)).toEqual(nothing);
  expect(choiceOf("{broken", repos)).toEqual(nothing);
  expect(choiceOf("null", repos)).toEqual(nothing);
  expect(choiceOf(JSON.stringify({ repo: "/src/gone", worktree: true, model: "opus" }), repos)).toEqual({ ...nothing, worktree: true, model: "opus" });
  expect(choiceOf(JSON.stringify({ provider: "codex" }), repos)).toEqual({ ...nothing, provider: "codex" });
  expect(choiceOf(JSON.stringify({ provider: "gone" }), repos)).toEqual(nothing);
});
