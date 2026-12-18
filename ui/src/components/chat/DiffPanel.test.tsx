import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { changesPath, commentText, fullPatch, lastTurn, type PanelSource } from "~/chat/changes";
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
  if (url === "/api/chats/c1/changes") return Response.json({ files: [], additions: 0, deletions: 0, fold_lines: 0, generated: [] });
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

test("the panel shows the diff of the turn, and a comment on a line goes to the chat as a message", async () => {
  const sent: string[] = [];
  let source: PanelSource = { kind: "turn", chat: "c1", seq: 7 };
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
        turn={7}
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
  expect(sent).toEqual(["`cart.go:2`\n\nKeep it at 1"]);
  expect(box.querySelector("[data-slot=line-comment]")).toBeNull();

  const whole = [...box.querySelectorAll("[role=tab]")].find((b) => b.textContent === t("diff.chat")) as HTMLButtonElement;
  await act(async () => whole.click());
  await settle();
  expect(asked).toContain("/api/chats/c1/changes");
  expect(box.textContent).toContain(t("diff.none"));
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
  expect(commentText("a.go", 3, "deletions", " why? ")).toBe("`a.go:3 (removed line)`\n\nwhy?");
  expect(
    lastTurn([
      { kind: "files_changed", seq: 3 },
      { kind: "text", seq: 4 },
      { kind: "files_changed", seq: 5 },
      { kind: "turn_end", seq: 6 },
    ]),
  ).toBe(5);
  expect(lastTurn([{ kind: "text", seq: 1 }])).toBe(0);
});
