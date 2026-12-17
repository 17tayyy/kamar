// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
export interface Trigger {
  kind: "mention" | "pull" | "slash";
  query: string;
  start: number;
  end: number;
}

// A second slash or backslash makes the whole word a path, even when the caret comes before it.
function isPath(text: string, start: number, cursor: number): boolean {
  let end = cursor;
  while (end < text.length && !/\s/.test(text[end])) end += 1;
  return /[/\\]/.test(text.slice(start + 1, end));
}

// @table.tsx:266-271 names lines already: there is nothing left to search for.
const namesLines = /[^:]:\d+(?:-\d+)?[^\w/\\]*$/u;

const chunk = 1024;

// detectTrigger is what the word the caret is in opens a menu for: @ for what kamar has, # for its pull requests and /
// for the commands and the skills.
export function detectTrigger(text: string, caret: number): Trigger | null {
  const cursor = Math.max(0, Math.min(text.length, Math.floor(caret)));
  let at = cursor - 1;
  // A pasted blob can be one huge word: whole chunks with no space in them are skipped before looking at each letter.
  while (at >= chunk - 1 && !/\s/.test(text.slice(at - chunk + 1, at + 1))) at -= chunk;
  while (at >= 0 && !/\s/.test(text[at])) at -= 1;
  const start = at + 1;
  const word = text.slice(start, cursor);
  const found = (kind: Trigger["kind"]): Trigger => ({ kind, query: word.slice(1), start, end: cursor });
  if (word.startsWith("/")) return isPath(text, start, cursor) ? null : found("slash");
  if (/^#[\p{L}\p{N}_-]*$/u.test(word)) return found("pull");
  if (word.startsWith("@") && !word.includes("@", 1) && !namesLines.test(word.slice(1))) return found("mention");
  return null;
}

// startsPrompt says nothing is written before the trigger: sending trims the message, so spaces do not count.
export function startsPrompt(text: string, trigger: Pick<Trigger, "start">): boolean {
  return text.slice(0, trigger.start).trim() === "";
}
