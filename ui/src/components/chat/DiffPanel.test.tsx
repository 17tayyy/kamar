import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { changedTurns, changesPath, commentText, foldedAtFirst, fullPatch, lineText, type ChangedTurn, type PanelSource } from "~/chat/changes";
import { globs } from "~/work/glob";
import { t } from "~/i18n";
import { DiffPanel, openPanel, usePanelOpener } from "./DiffPanel";

type Props = {
  patch: string;
  options: { onGutterUtilityClick?: (r: { start: number; end: number; side?: string }) => void };
  lineAnnotations?: { lineNumber: number; side: string; metadata?: unknown }[];
  renderAnnotation?: (a: { lineNumber: number; side: string; metadata?: unknown }) => ReactNode;
};

// The diff view draws in a shadow root jsdom does not lay out: this one shows the patch and a button per line's gutter.
vi.mock("@pierre/diffs/react", () => ({
  PatchDiff: ({ patch, options, lineAnnotations, renderAnnotation }: Props) => (
    <div data-slot="patch">
      <pre>{patch}</pre>
      <button data-slot="gutter-2" onClick={() => options.onGutterUtilityClick?.({ start: 2, end: 2, side: "additions" })} type="button" />
      {lineAnnotations?.map((a) => (
        <div key={a.lineNumber}>{renderAnnotation?.(a)}</div>
      ))}
    </div>
  ),
}));

const patch = "diff --git a/cart.go b/cart.go\n--- a/cart.go\n+++ b/cart.go\n@@ -1,2 +1,2 @@\n package cart\n-var total = 1\n+var total = 2\n";
const asked: string[] = [];
async function kamar(url: string): Promise<Response> {
  asked.push(url);
  if (url === "/api/chats/c1/changes/7")
    return Response.json({ files: [{ path: "cart.go", status: "modified", additions: 1, deletions: 1, patch }], additions: 1, deletions: 1, fold_lines: 0, generated: [] });
  if (url === "/api/chats/c1/changes/3" || url === "/api/chats/c1/changes/9")
    return Response.json({ files: [{ path: "go.sum", status: "modified", additions: 1, deletions: 0, patch: "@@ -1 +1,2 @@\n a\n+b\n" }], fold_lines: 0, generated: ["go.sum"] });
  if (url === "/api/chats/c1/changes") return Response.json({ files: [], additions: 0, deletions: 0, fold_lines: 0, generated: [] });
  if (url === "/api/tasks/ab12/changes")
    return Response.json({ files: [{ path: "greet.sh", status: "modified", additions: 1, deletions: 1, patch }], fold_lines: 0, generated: [] });
  return Response.json({ error: "no" }, { status: 404 });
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

const settle = () => act(async () => void (await new Promise((done) => setTimeout(done, 30))));

const two: ChangedTurn[] = [
  { seq: 7, n: 2, files: 1, at: "" },
  { seq: 3, n: 1, files: 1, at: "" },
];

test("the panel shows the diff of the latest turn, and a comment on a line goes to the chat as a message", async () => {
  const sent: string[] = [];
  let source: PanelSource = { kind: "turn", chat: "c1", seq: 0 };
  let turns = two;
  const draw = () =>
    root.render(
      <DiffPanel
        onClose={() => {}}
        onComment={async (text) => void sent.push(text)}
        onSource={(s) => {
          source = s;
          draw();
        }}
        source={source}
        turns={turns}
      />,
    );
  await act(async () => draw());
  await settle();
  expect(asked).toContain("/api/chats/c1/changes/7");
  expect(box.querySelector("[data-slot=diff-file]")?.getAttribute("data-path")).toBe("cart.go");
  expect(box.querySelector("[data-slot=patch] pre")?.textContent).toContain("+var total = 2");

  await act(async () => (box.querySelector("[data-slot=gutter-2]") as HTMLButtonElement).click());
  const area = box.querySelector("[data-slot=line-comment] textarea") as HTMLTextAreaElement;
  expect(area.getAttribute("aria-label")).toBe(t("diff.comment", { path: "cart.go", line: 2 }));
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(area, "Keep it at 1");
    area.dispatchEvent(new Event("input", { bubbles: true }));
  });
  const sendButton = [...box.querySelectorAll("button")].find((b) => b.textContent === t("diff.send"))!;
  await act(async () => sendButton.click());
  await settle();
  expect(sent).toEqual(["cart.go:2\n> var total = 2\n\nKeep it at 1"]);
  expect(box.querySelector("[data-slot=line-comment]")).toBeNull();

  // The latest goes on to a new turn that changes files; an older one stays where the user picked it.
  turns = [{ seq: 9, n: 3, files: 1, at: "" }, ...two];
  await act(async () => draw());
  await settle();
  expect(asked.at(-1)).toBe("/api/chats/c1/changes/9");
  await act(async () => box.querySelector<HTMLButtonElement>(`[aria-label="${t("diff.pickTurn")}"]`)!.click());
  await act(async () => [...document.querySelectorAll<HTMLElement>('[role="menuitemradio"]')].find((i) => i.textContent?.startsWith(t("diff.turnN", { n: 1 })))!.click());
  await settle();
  expect(source).toEqual({ kind: "turn", chat: "c1", seq: 3 });
  expect(asked.at(-1)).toBe("/api/chats/c1/changes/3");
  // A generated file comes folded, and says why.
  expect(box.querySelector("[data-path='go.sum'] [data-slot=patch]")).toBeNull();
  expect(box.querySelector("[data-path='go.sum']")?.textContent).toContain(t("diff.isGenerated"));

  const whole = [...box.querySelectorAll("[role=tab]")].find((b) => b.textContent === t("diff.chat")) as HTMLButtonElement;
  await act(async () => whole.click());
  await settle();
  expect(asked).toContain("/api/chats/c1/changes");
  expect(box.textContent).toContain(t("diff.none"));
});

test("opened before any turn is known, the panel waits for the latest and shows it once it comes", async () => {
  const draw = (turns: ChangedTurn[]) => root.render(<DiffPanel onClose={() => {}} onSource={() => {}} source={{ kind: "turn", chat: "c1", seq: 0 }} turns={turns} />);
  await act(async () => draw([]));
  await settle();
  expect(asked).toEqual([]);
  expect(box.textContent).toContain(t("diff.none"));
  await act(async () => draw(two));
  await settle();
  expect(asked).toEqual(["/api/chats/c1/changes/7"]);
  expect(box.querySelector("[data-slot=diff-file]")?.getAttribute("data-path")).toBe("cart.go");
});

test("a comment on a turn before the latest says which turn, as its lines may have moved since", async () => {
  const sent: string[] = [];
  const turns = [{ seq: 9, n: 3, files: 1, at: "" }, ...two];
  await act(async () =>
    root.render(<DiffPanel onClose={() => {}} onComment={async (text) => void sent.push(text)} onSource={() => {}} source={{ kind: "turn", chat: "c1", seq: 7 }} turns={turns} />),
  );
  await settle();
  await act(async () => (box.querySelector("[data-slot=gutter-2]") as HTMLButtonElement).click());
  const area = box.querySelector("[data-slot=line-comment] textarea") as HTMLTextAreaElement;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(area, "Why 2?");
    area.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await act(async () => [...box.querySelectorAll("button")].find((b) => b.textContent === t("diff.send"))!.click());
  await settle();
  expect(sent).toEqual(["cart.go:2, as turn 2 of this conversation left it\n> var total = 2\n\nWhy 2?"]);
});

test("the turns to pick from say what the user asked for in each, or when one the agent started was", async () => {
  const turns: ChangedTurn[] = [
    { seq: 9, n: 3, files: 1, at: "2026-12-18T10:30:00Z" },
    { seq: 7, n: 2, files: 2, at: "", said: "Count each line's quantity" },
  ];
  await act(async () => root.render(<DiffPanel onClose={() => {}} onSource={() => {}} source={{ kind: "turn", chat: "c1", seq: 0 }} turns={turns} />));
  await act(async () => box.querySelector<HTMLButtonElement>(`[aria-label="${t("diff.pickTurn")}"]`)!.click());
  const items = [...document.querySelectorAll<HTMLElement>('[role="menuitemradio"]')].map((i) => i.textContent);
  const time = new Date("2026-12-18T10:30:00Z").toLocaleTimeString(navigator.language || "en", { hour: "2-digit", minute: "2-digit" });
  expect(items).toEqual([t("diff.latestFollows"), t("diff.turnN", { n: 3 }) + time + "1 file", t("diff.turnN", { n: 2 }) + "Count each line's quantity" + "2 files"]);
  await act(async () => document.querySelector<HTMLElement>('[role="menuitemradio"]')!.click());
});

test("a comment on a task's diff says which task it is of", async () => {
  const sent: string[] = [];
  await act(async () =>
    root.render(<DiffPanel onClose={() => {}} onComment={async (text) => void sent.push(text)} onSource={() => {}} source={{ kind: "task", id: "ab12" }} turns={[]} />),
  );
  await settle();
  await act(async () => (box.querySelector("[data-slot=gutter-2]") as HTMLButtonElement).click());
  const area = box.querySelector("[data-slot=line-comment] textarea") as HTMLTextAreaElement;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(area, "Why here?");
    area.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await act(async () => [...box.querySelectorAll("button")].find((b) => b.textContent === t("diff.send"))!.click());
  await settle();
  expect(sent).toEqual(["greet.sh:2, in kamar's task ab12\n> var total = 2\n\nWhy here?"]);
});

test("a task or a pull request opens in the panel from anywhere", async () => {
  const opened: PanelSource[] = [];
  function Host() {
    usePanelOpener((s) => opened.push(s));
    return null;
  }
  await act(async () => root.render(<Host />));
  openPanel({ kind: "task", id: "ab12" });
  openPanel({ kind: "pull", repo: "acme/shop", number: 4 });
  expect(opened).toEqual([
    { kind: "task", id: "ab12" },
    { kind: "pull", repo: "acme/shop", number: 4 },
  ]);
  expect(opened.map(changesPath)).toEqual(["/tasks/ab12/changes", "/pulls/acme/shop/4/changes"]);
});

test("a pull request's patch gets the header the diff view reads the file from", () => {
  expect(fullPatch({ path: "a.go", status: "modified", additions: 1, deletions: 0, patch: "@@ -1 +1,2 @@\n x\n+y" })).toBe("--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n x\n+y\n");
  expect(fullPatch({ path: "n.go", status: "added", additions: 1, deletions: 0, patch: "@@ -0,0 +1 @@\n+y\n" })).toBe("--- /dev/null\n+++ b/n.go\n@@ -0,0 +1 @@\n+y\n");
  expect(fullPatch({ path: "a.go", status: "modified", additions: 0, deletions: 0, patch })).toBe(patch);
  expect(commentText("a.go", 3, "deletions", " why? ")).toBe("a.go:3 (removed line)\n\nwhy?");
  expect(commentText("a.go", 3, "additions", "ok", { source: { kind: "pull", repo: "acme/shop", number: 4 } })).toBe("a.go:3, in the pull request acme/shop#4\n\nok");
  expect(commentText("a.go", 3, "additions", "ok", { source: { kind: "chat", chat: "c1" }, code: "  " })).toBe("a.go:3\n\nok");
  expect(lineText(patch, 2, "additions")).toBe("var total = 2");
  expect(lineText(patch, 2, "deletions")).toBe("var total = 1");
  expect(lineText(patch, 1, "additions")).toBe("package cart");
  expect(lineText(patch, 5, "additions")).toBeUndefined();
  expect(
    changedTurns([
      { kind: "user", seq: 1, text: "Fix the cart\nplease" },
      { kind: "files_changed", seq: 3, changes: { files: [{}, {}] } },
      { kind: "turn_end", seq: 4 },
      { kind: "user", seq: 5 },
      { kind: "turn_end", seq: 6 },
      { kind: "files_changed", seq: 8, changes: { files: [{}], more: 2 } },
      { kind: "turn_end", seq: 9 },
    ]),
  ).toEqual([
    { seq: 8, n: 3, files: 3, at: "" },
    { seq: 3, n: 1, files: 2, at: "", said: "Fix the cart" },
  ]);
  expect(changedTurns([{ kind: "text", seq: 1 }])).toEqual([]);
  const lock = globs(["**/*.lock"]);
  const file = (path: string, lines: number) => ({ path, status: "modified", additions: lines, deletions: 0, patch: "@@\n" + "+x\n".repeat(lines) });
  expect(foldedAtFirst(file("web/pnpm.lock", 1), lock, 600)).toBe("generated");
  expect(foldedAtFirst(file("a.go", 700), lock, 600)).toBe("long");
  expect(foldedAtFirst(file("a.go", 700), lock, 0)).toBe("");
  expect(foldedAtFirst(file("a.go", 10), lock, 600)).toBe("");
});
