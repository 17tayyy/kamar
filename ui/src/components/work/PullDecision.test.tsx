import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { PullQuestion, PullQuestions } from "~/data/work";

const sent: string[] = [];
// lost is what was sent and never reached kamar, while away.
const lost: string[] = [];
let away = false;
const q = {
  id: "d1",
  decision: { what: "Keep the old address", instead: "take it out" },
  ask: { recommended: 1, options: [{ do: "keep" }, { do: "change" }, { do: "talk" }] },
} as unknown as PullQuestion;
const pq = { pull: "acme/shop#7", repo: "acme/shop", number: 7, title: "Addresses", questions: [q] } as unknown as PullQuestions;

let root: ReturnType<typeof createRoot>;
let box: HTMLElement;

// open draws the decision in a page loaded afresh.
async function open() {
  vi.resetModules();
  const { PullDecide } = await import("./PullDecision");
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () => root.render(<PullDecide pq={pq} q={q} />));
}
const shut = async () => {
  await act(async () => root.unmount());
  box.remove();
};
const area = () => box.querySelector("textarea");
const press = (at: number) => act(async () => box.querySelectorAll("button")[at].click());

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.useFakeTimers();
  sessionStorage.clear();
  sent.length = lost.length = 0;
  away = false;
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    if (init?.method === "POST") (away ? lost : sent).push(`${url} ${init.body}`);
    if (away) throw new TypeError("Failed to fetch");
    return Response.json({});
  });
});
afterEach(async () => {
  await shut();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("the reason of a decision is in its box again when the page goes before kamar has it, and gone once it does", async () => {
  await open();
  await press(3);
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(area(), "Others link to it");
    area()!.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await press(0);
  await act(() => vi.advanceTimersByTimeAsync(2_000));
  expect(sent).toEqual([]);
  away = true;
  window.dispatchEvent(new Event("pagehide"));
  vi.clearAllTimers();
  await shut();
  expect(lost).toEqual(['/api/pulls/acme/shop/7/decisions/d1 {"option":1,"note":"Others link to it"}']);
  away = false;

  await open();
  expect(area()!.value).toBe("Others link to it");
  await press(0);
  await act(() => vi.advanceTimersByTimeAsync(6_000));
  expect(sent).toEqual(['/api/pulls/acme/shop/7/decisions/d1 {"option":1,"note":"Others link to it"}']);
  await shut();
  await open();
  expect(area()).toBeNull();
});
