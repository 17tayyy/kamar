import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { changed } from "~/data/api";
import type { TaskView } from "~/data/work";
import { takeAgentEvent, useAgentParts } from "~/work/agents";
import TaskSession from "./TaskSession";

const at = (s: number) => new Date(Date.UTC(2026, 11, 22, 9, 0, s)).toISOString();
let root: Root;

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  document.body.innerHTML = "<div></div>";
  root = createRoot(document.body.firstElementChild!);
});
afterEach(() => {
  act(() => root.unmount());
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

test("the session of a task that runs has its times and what the agent is writing", async () => {
  const events = [
    { kind: "tool_use", at: at(0), tool: "Bash", tool_id: "b", input: { command: "sh test.sh" } },
    { kind: "tool_result", at: at(7), tool_id: "b", text: "ok" },
    { kind: "thinking", at: at(10), text: "It passes" },
  ];
  const steps = [{ name: "implement-1", from: 0, size: 90, events, draft: [{ kind: "delta", at: at(11), block: "text", text: "The greeting now" }] }];
  vi.stubGlobal("fetch", async (path: string) => Response.json(path.includes("/log") ? { steps } : []));
  await act(async () => root.render(<TaskSession task={{ id: "a", asked: "Greet", state: "running" } as TaskView} />));
  await vi.waitFor(() => expect(document.body.textContent).toContain("The greeting now"));
  const text = document.body.textContent!;
  expect(text).toMatch(/sh test\.sh7 s/);
  expect(text).toMatch(/(Thought for|Ha pensado) 3 s/);
  expect(document.querySelector("time")?.dateTime).toBe(at(0));
});

test("a turn with nothing to show has no time on its own", async () => {
  const says = (name: string, ...events: object[]) => ({ name, from: 0, size: 90, events });
  const end = { kind: "turn_end", at: at(30), subtype: "success" };
  const steps = [
    says("implement-1", { kind: "text", at: at(0), text: "Done." }, end),
    says("review-1", { kind: "tool_use", at: at(20), tool: "StructuredOutput", tool_id: "o", input: {} }, { kind: "tool_result", at: at(21), tool_id: "o", text: "ok" }, end),
    says("describe", { kind: "cost", at: at(25), cost_usd: 0 }, end),
  ];
  vi.stubGlobal("fetch", async (path: string) => Response.json(path.includes("/log") ? { steps } : []));
  await act(async () => root.render(<TaskSession task={{ id: "bare", asked: "Greet", state: "done" } as TaskView} />));
  await vi.waitFor(() => expect(document.body.textContent).toContain("Done."));
  expect(document.body.textContent).toContain("describe");
  expect([...document.querySelectorAll("time")].map((t) => t.dateTime)).toEqual([at(0)]);
});

test("what the user says stays on the session until the log has it, also once the agent read it", async () => {
  vi.useFakeTimers();
  const said = { kind: "user", at: at(12), text: "In Spanish" };
  const writes = { kind: "delta", at: at(11), block: "text", text: "The greeting now" };
  let messages = [{ seq: 1, text: "In Spanish", at: at(10) }] as object[];
  let step: object = { from: 0, size: 90, events: [{ kind: "text", at: at(5), text: "First." }], draft: [writes] };
  vi.stubGlobal("fetch", async (path: string) => Response.json(path.includes("/log") ? { steps: [{ name: "implement-1", ...step }] } : messages));
  const looks = async () => {
    await act(async () => {
      changed();
      await vi.advanceTimersByTimeAsync(3_000);
    });
    const text = document.body.textContent!;
    return [text.split("In Spanish").length - 1, /On its way|De camino/.test(text)];
  };
  await act(async () => root.render(<TaskSession task={{ id: "said", asked: "Greet", state: "running", started: at(0) } as TaskView} />));
  expect(await looks()).toEqual([1, true]);
  messages = [{ seq: 1, text: "In Spanish", at: at(10), delivered: at(12) }];
  expect(await looks()).toEqual([1, false]);
  step = { from: 90, size: 90, events: [], draft: [said, writes] };
  expect(await looks()).toEqual([1, false]);
  step = { from: 90, size: 200, events: [said, { kind: "text", at: at(14), text: "Hola." }] };
  expect(await looks()).toEqual([1, false]);
});

test("what an agent did last is not lost to what it is writing", () => {
  const Did = () => useAgentParts("a").map((p) => p.tool || p.kind);
  takeAgentEvent({ type: "agent", data: { task: "a", kind: "tool", tool: "Bash" } });
  for (let i = 0; i < 500; i++) takeAgentEvent({ type: "agent", data: { task: "a", kind: "delta", text: "and " } });
  act(() => root.render(<Did />));
  expect(document.body.textContent).toBe("Bash");
});
