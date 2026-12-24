// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.

// A shortcut is written as its keys: "c", "mod+k" with Ctrl or Cmd, or two in a row, "g t".
export interface Shortcut {
  keys: string;
  run: () => void;
  // everywhere says it works too while the user types or has a dialog or a menu open.
  everywhere?: boolean;
}

type KeyEvent = Pick<KeyboardEvent, "key" | "metaKey" | "ctrlKey" | "altKey" | "shiftKey" | "target" | "isComposing" | "defaultPrevented" | "preventDefault">;

// How long the second key of a shortcut of two may take.
const sequenceMs = 900;

export function isMac(platform = navigator.platform): boolean {
  return /mac|iphone|ipad/i.test(platform);
}

// chordOf is a key press as shortcuts write it, empty for a modifier alone. Shift counts only with a letter: in "?" or
// "/" it is part of how the keyboard writes the key.
export function chordOf(e: Pick<KeyEvent, "key" | "metaKey" | "ctrlKey" | "altKey" | "shiftKey">): string {
  if (["Shift", "Control", "Alt", "Meta", "Dead", "AltGraph"].includes(e.key)) return "";
  const key = e.key.toLowerCase();
  const parts = [];
  if (e.metaKey || e.ctrlKey) parts.push("mod");
  if (e.altKey) parts.push("alt");
  if (e.shiftKey && /^[a-z]$/.test(key)) parts.push("shift");
  return [...parts, key].join("+");
}

// keyLabels are the keys of a shortcut as the keyboard names them.
export function keyLabels(keys: string, mac = isMac()): string[] {
  const named: Record<string, string> = { mod: mac ? "⌘" : "Ctrl", alt: mac ? "⌥" : "Alt", shift: mac ? "⇧" : "Shift", escape: "Esc" };
  return keys.split(/[ +]/).map((k) => named[k] ?? k.toUpperCase());
}

// typing says whether what is written goes to this element.
export function typing(target: EventTarget | null): target is HTMLElement {
  return target instanceof HTMLElement && (target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName));
}

// covered says whether something is open over the page or beside it, which leaves the page's own keys without effect.
export function covered(): boolean {
  return !!document.querySelector("[role=dialog], [role=menu], [role=listbox], [data-panel]");
}

// Shortcuts is the one place of the app that listens to the keyboard: what is bound last wins, so that a page takes a
// key of the app's while it is open and gives it back when it closes.
export class Shortcuts {
  private bound: Shortcut[] = [];
  private first?: { chord: string; at: number };

  constructor(
    private blocked: () => boolean = () => !!document.querySelector('[role="dialog"], [role="menu"]'),
    private now: () => number = Date.now,
  ) {}

  bind(shortcuts: Shortcut[]): () => void {
    this.bound.push(...shortcuts);
    return () => {
      this.bound = this.bound.filter((s) => !shortcuts.includes(s));
    };
  }

  handle = (e: KeyEvent) => {
    const chord = chordOf(e);
    if (!chord || e.isComposing || e.defaultPrevented) return;
    const first = this.first && this.now() - this.first.at < sequenceMs ? this.first.chord + " " : "";
    this.first = undefined;
    const quiet = typing(e.target) || this.blocked();
    const works = (s: Shortcut) => s.everywhere || !quiet;
    const found = this.bound.findLast((s) => s.keys === first + chord && works(s));
    if (found) {
      e.preventDefault();
      found.run();
      return;
    }
    // A second key that completes nothing is spent with the first: "g c" never opens what "c" does.
    if (!first && this.bound.some((s) => s.keys.startsWith(chord + " ") && works(s))) this.first = { chord, at: this.now() };
  };
}
