import { useEffect, useRef } from "react";
import { draftOf, lasting, setDraft } from "~/data/drafts";
import { boardHome, inboxHome } from "~/data/whole";
import { typing } from "~/lib/shortcuts";
import { path, query } from "~/router";

// What the user writes down beside the board: an idea, or an issue at once.
export type Noting = "idea" | "issue";
// Writing is what the panel at the right is open to write: one of those, or, beside the brain, what the user teaches it.
export type Writing = Noting | "teach";

const listeners = new Set<(what: Writing) => void>();

// note opens the panel to write one down.
export const note = (what: Writing) => listeners.forEach((l) => l(what));

// What is written in the panel of an idea stays on this device until kamar has it, also with the panel or the app closed.
export const ideaText = lasting("note");
export const ideaProject = lasting("note:project");

// noteWith opens the panel with that already written, after what the user had there: for an issue in a project whose issues
// kamar has, and for an idea in one of Linear's.
export function noteWith(text: string, project: string, linear: boolean) {
  const had = draftOf(ideaText).trim();
  if (!had.includes(text)) setDraft(ideaText, [had, text].filter(Boolean).join("\n\n"));
  if (project && !linear && !had) setDraft(ideaProject, project);
  note(linear ? "idea" : "issue");
}

// overPanel is what opens over the panel, as the search and the menus do.
export const overPanel = '[role="dialog"], [role="menu"], [data-pop]';

// isFree says whether something may open by itself without taking the user from what they do: they are at the inbox or the
// board, with nothing they opened there nor over it, and write nowhere but in the panel.
export function isFree(): boolean {
  const at = document.activeElement;
  return [inboxHome, boardHome].includes(path()) && !query("work") && !document.querySelector(overPanel) && (!typing(at) || !!at.closest('[data-panel="idea"]'));
}

export function useNote(open: (what: Writing) => void) {
  const latest = useRef(open);
  latest.current = open;
  useEffect(() => {
    const l = (what: Writing) => latest.current(what);
    listeners.add(l);
    return () => void listeners.delete(l);
  }, []);
}
