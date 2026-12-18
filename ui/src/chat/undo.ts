// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { closeHistory, isHistoryTransaction } from "@tiptap/pm/history";
import type { Transaction } from "@tiptap/pm/state";
import { ReplaceStep } from "@tiptap/pm/transform";

// Changes of one kind in a row are one step to undo; a pause of this many milliseconds starts another.
export const undoPause = 1000;

export type ChangeKind = "insert" | "delete" | "other";

function kindOf(tr: Transaction): ChangeKind | null {
  if (!tr.docChanged) return null;
  if (["paste", "drop", "cut"].includes(tr.getMeta("uiEvent"))) return "other";
  // An input method replaces its own range with each key: it is still typing.
  if (tr.getMeta("composition") != null) return "insert";
  if (tr.steps.length !== 1) return "other";
  const [step] = tr.steps;
  if (!(step instanceof ReplaceStep)) return "other";
  const inserts = step.slice.size > 0;
  const deletes = step.to > step.from;
  return inserts && !deletes ? "insert" : deletes && !inserts ? "delete" : "other";
}

// groupUndo starts a new step to undo when the kind of change is another, before the transaction is applied.
export function groupUndo(tr: Transaction, previous: ChangeKind | null): ChangeKind | null {
  if (isHistoryTransaction(tr)) return "other";
  const kind = kindOf(tr);
  if (kind === null) return previous;
  if (previous !== null && (kind !== previous || kind === "other")) closeHistory(tr);
  return kind;
}
