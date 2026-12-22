import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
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

test("what an agent did last is not lost to what it is writing", () => {
  const Did = () => useAgentParts("a").map((p) => p.tool || p.kind);
  takeAgentEvent({ type: "agent", data: { task: "a", kind: "tool", tool: "Bash" } });
  for (let i = 0; i < 500; i++) takeAgentEvent({ type: "agent", data: { task: "a", kind: "delta", text: "and " } });
  act(() => root.render(<Did />));
  expect(document.body.textContent).toBe("Bash");
});
