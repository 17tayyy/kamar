// The messages of a thread, as the session of a task shows them.

export type Part =
  | { type: "text"; text: string }
  | { type: "reasoning"; text: string }
  | { type: "tool-call"; toolCallId: string; toolName: string; args?: Record<string, unknown>; argsText?: string; result?: unknown; isError?: boolean };

export interface ThreadMessageLike {
  id?: string;
  role: "user" | "assistant" | "system";
  content: Part[];
  createdAt?: Date;
  status?: { type: "running" } | { type: "complete"; reason: "stop" } | { type: "incomplete"; reason: "cancelled" | "error" | "other"; error?: string };
  metadata?: { isOptimistic?: boolean; custom?: Record<string, unknown> };
}
