import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { IssueDialog, type IssueLine } from "./Issue";

const issue: IssueLine = { kind: "linear", ref: "BLO-1", title: "Of Linear", state: "Todo", url: "", where: "BLO", updated: "2026-01-01T10:00:00Z", repo: "acme/api" };
let root: Root;
let sent: { path: string; body: unknown }[];

beforeEach(async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  sent = [];
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    if (init?.method !== "POST") return new Response("[]");
    sent.push({ path, body: JSON.parse(String(init.body)) });
    return new Response(JSON.stringify({ id: "t1" }));
  });
  document.body.innerHTML = '<div id="root"></div>';
  root = createRoot(document.getElementById("root")!);
  await act(async () => root.render(<IssueDialog issue={issue} onClose={() => undefined} repos={["acme/api"]} />));
});
afterEach(async () => {
  await act(async () => root.unmount());
  vi.unstubAllGlobals();
});

test("an issue starts with the source it is of, for kamar to take no other called the same", async () => {
  await act(async () => [...document.querySelectorAll("button")].find((b) => b.textContent?.trim() === "Start")!.click());
  await vi.waitFor(() => expect(sent).toHaveLength(1));
  expect(sent[0].path).toContain("/issues/take");
  expect(sent[0].body).toMatchObject({ ref: "BLO-1", kind: "linear", repo: "acme/api", start: true });
});
