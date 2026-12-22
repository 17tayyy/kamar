import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ProposalCard } from "./Proposal";
import { Toaster } from "~/components/Toast";
import type { Proposal } from "~/data/work";

const proposal: Proposal = { id: "p1", why: "The tests are slow", created: "2026-01-01T10:00:00Z", items: [{ kind: "task", repo: "acme/api", task: "Split the tests" }] };
let root: Root;
let status: number;

beforeEach(async () => {
  vi.useFakeTimers();
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  status = 200;
  // kamar takes a second to answer.
  vi.stubGlobal("fetch", async () => {
    await new Promise((ok) => setTimeout(ok, 1000));
    return new Response(JSON.stringify(status === 200 ? { ...proposal, state: "approved" } : { error: "kamar is busy" }), { status });
  });
  document.body.innerHTML = '<div id="root"></div>';
  root = createRoot(document.getElementById("root")!);
  await act(async () =>
    root.render(
      <>
        <ProposalCard proposal={proposal} />
        <Toaster />
      </>,
    ),
  );
});
afterEach(async () => {
  await act(async () => root.unmount());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const button = (name: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.trim().startsWith(name));
const press = (name: string) => act(async () => button(name)!.click());
const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));

test("a proposal leaves its buttons as it is approved, and has them back when kamar does not take it", async () => {
  status = 409;
  await press("Create 1 task");
  expect(button("Create 1 task")).toBeUndefined();
  expect(document.body.textContent).not.toContain("Dropped");
  await wait(1500);
  expect(button("Create 1 task")).toBeDefined();
  expect(document.body.textContent).toContain("kamar is busy");
});

test("a proposal turned down comes back when the user undoes it", async () => {
  await press("Not now");
  expect(button("Not now")).toBeUndefined();
  await press("Undo");
  await wait(6000);
  expect(button("Not now")).toBeDefined();
});

test("an issue shows the note that goes with it", async () => {
  const issue: Proposal = {
    ...proposal,
    id: "p2",
    items: [{ kind: "issue", title: "Mark a message sent once it is", body: "It is marked when queued.", team: "OPS", note: "Look at the provider." }],
  };
  await act(async () => root.render(<ProposalCard proposal={issue} />));
  expect(document.body.textContent).toContain("Mark a message sent once it is");
  expect(document.body.textContent).toContain("Your agents get a note that works around it until the issue is closed.");
  expect(document.body.textContent).not.toContain("Look at the provider.");
  await press("See the note");
  expect(document.body.textContent).toContain("Look at the provider.");
});

test("an issue says where it will be created", async () => {
  const items: Proposal["items"] = [
    { kind: "issue", title: "Mark a message sent once it is", repo: "acme/api", labels: ["bug"] },
    { kind: "issue", title: "Rotate the logs", team: "OPS" },
    { kind: "issue", title: "Say how to run it" },
  ];
  await act(async () => root.render(<ProposalCard key="p4" proposal={{ ...proposal, id: "p4", items }} />));
  expect(document.body.textContent).toContain("GitHub issue in acme/api · bug");
  expect(document.body.textContent).toContain("Linear issue in OPS");
  expect(document.body.textContent).toContain("Linear issue, without a team");
});

test("a proposal whose notes were settled meanwhile is approved with what is left of it", async () => {
  const sent: string[] = [];
  vi.stubGlobal("fetch", async (_: string, init?: RequestInit) => {
    if (init?.body) sent.push(String(init.body));
    return new Response(JSON.stringify({ ...proposal, state: "approved" }));
  });
  const task = proposal.items[0];
  await act(async () => root.render(<ProposalCard key="p3" proposal={{ ...proposal, id: "p3", items: [task, { kind: "note", task: "slow-tests: They are slow" }] }} />));
  await act(async () => root.render(<ProposalCard key="p3" proposal={{ ...proposal, id: "p3", items: [task] }} />));
  await press("Create 1 task");
  await wait(10);
  expect(sent.map((b) => JSON.parse(b).keep)).toEqual([[1]]);
});
