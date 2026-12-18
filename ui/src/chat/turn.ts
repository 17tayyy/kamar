// What goes with a turn besides its messages: the agent's list of steps and the next step it proposes.
import { kamarTool } from "~/chat/cards";
import type { ChatEvent } from "~/chat/types";

export type StepStatus = "pending" | "in_progress" | "completed";

export interface Step {
  id: string;
  text: string;
  // doing is how the step reads while it is in progress.
  doing: string;
  status: StepStatus;
}

const record = (v: unknown): Record<string, unknown> => (v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : {});
const text = (v: unknown) => (typeof v === "string" ? v.trim() : "");
const statusOf = (v: unknown): StepStatus => (v === "in_progress" || v === "completed" ? v : "pending");

// stepsOf is the agent's list of steps as its last call left it: TodoWrite writes it whole, TaskCreate and TaskUpdate
// one step at a time. Those of a subagent are its own, and do not count. A list the agent has not touched since the
// user last wrote is an earlier turn's, and none shows.
export function stepsOf(events: ChatEvent[]): Step[] {
  let steps: Step[] = [];
  let created = 0;
  let touched = false;
  const pending = new Map<string, Step>();
  for (const e of events) {
    if (e.parent) continue;
    if (e.kind === "user") touched = false;
    if (e.kind === "tool_result") {
      const step = pending.get(e.tool_id || "");
      if (!step) continue;
      pending.delete(e.tool_id || "");
      const id = /#(\d+)/.exec(e.text || "")?.[1];
      if (id && !e.is_error) step.id = id;
      if (e.is_error) steps = steps.filter((s) => s !== step);
      continue;
    }
    if (e.kind !== "tool_use") continue;
    const input = record(e.input);
    if (e.tool === "TodoWrite" || e.tool === "TaskCreate" || e.tool === "TaskUpdate") touched = true;
    switch (e.tool) {
      case "TodoWrite": {
        const todos = Array.isArray(input.todos) ? input.todos : [];
        steps = todos.map((v, i) => {
          const todo = record(v);
          const content = text(todo.content);
          return { id: String(i + 1), text: content, doing: text(todo.activeForm) || content, status: statusOf(todo.status) };
        });
        created = steps.length;
        break;
      }
      case "TaskCreate": {
        created++;
        const subject = text(input.subject);
        const step: Step = { id: String(created), text: subject, doing: text(input.activeForm) || subject, status: "pending" };
        steps = [...steps, step];
        if (e.tool_id) pending.set(e.tool_id, step);
        break;
      }
      case "TaskUpdate": {
        const id = text(input.taskId) || String(input.taskId ?? "");
        if (input.status === "deleted") {
          steps = steps.filter((s) => s.id !== id);
          break;
        }
        steps = steps.map((s) =>
          s.id !== id
            ? s
            : {
                ...s,
                text: text(input.subject) || s.text,
                doing: text(input.activeForm) || s.doing,
                status: input.status === undefined ? s.status : statusOf(input.status),
              },
        );
        break;
      }
    }
  }
  return touched ? steps.filter((s) => s.text) : [];
}

export interface NextStep {
  key: string;
  summary: string;
  question: string;
  buttons: string[];
}

// nextStepOf is the next step the agent proposed at the end of its last turn, or null when the user has written since.
export function nextStepOf(events: ChatEvent[]): NextStep | null {
  for (let i = events.length - 1; i >= 0; i--) {
    const e = events[i];
    if (e.kind === "user") return null;
    if (e.kind !== "tool_use" || e.parent || kamarTool(e.tool || "") !== "next_step") continue;
    const input = record(e.input);
    const failed = events.slice(i + 1).some((r) => r.kind === "tool_result" && r.tool_id === e.tool_id && r.is_error);
    if (failed) return null;
    const buttons = (Array.isArray(input.buttons) ? input.buttons : []).map(text).filter(Boolean).slice(0, 2);
    const summary = text(input.summary);
    if (!summary && !buttons.length) return null;
    return { key: String(e.seq ?? e.tool_id ?? i), summary, question: text(input.question), buttons };
  }
  return null;
}

export interface Chapter {
  // call is the id of the call that started it, which its heading in the thread carries.
  call: string;
  title: string;
}

// chaptersOf are the phases of the work the agent marked with chapter, in order.
export function chaptersOf(events: ChatEvent[]): Chapter[] {
  const failed = new Set(events.filter((e) => e.kind === "tool_result" && e.is_error).map((e) => e.tool_id));
  return events.flatMap((e) => {
    if (e.kind !== "tool_use" || e.parent || !e.tool_id || failed.has(e.tool_id) || kamarTool(e.tool || "") !== "chapter") return [];
    const title = text(record(e.input).title);
    return title ? [{ call: e.tool_id, title }] : [];
  });
}
