// The reasons kamar gives why a task stopped short, by their code. reasons.json is a copy of internal/reason's, which a
// test of that package keeps the same.
import list from "./reasons.json";

interface Entry {
  code: string;
  text: string;
  detail?: boolean;
  joins?: boolean;
  was?: string[];
}

// Reason is one reason of a text, with its arguments: what kamar did not write has no code, and is whole in what.
export interface Reason {
  code?: string;
  args: Record<string, string>;
}

const forms: Record<string, string> = { n: "\\d+", times: "\\d+", at: "\\S+", version: "\\S+", server: "\\S+" };
const quoted = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

function formOf(text: string, detail?: boolean): RegExp {
  const form = text
    .split(/\{(\w+)\}/)
    .map((part, i) => (i % 2 ? `(?<${part}>${forms[part] || ".+"})` : quoted(part)))
    .join("");
  return new RegExp("^" + form + (detail ? "(?:: (?<what>.+))?" : "") + "$", "s");
}

const entries = (list.reasons as Entry[]).map((e) => {
  const texts = [e.text, ...(e.was || [])];
  return { ...e, texts, forms: texts.map((text) => formOf(text, e.detail)) };
});

function one(text: string): Reason | undefined {
  for (const e of entries)
    for (const form of e.forms) {
      const m = text.match(form);
      if (m) return { code: e.code, args: Object.fromEntries(Object.entries(m.groups || {}).filter(([, v]) => v)) };
    }
}

// reasonsOf are the reasons a text gives, in order, as reason.Of of kamar reads them: one, or one and why publishing
// failed after it.
export function reasonsOf(text = ""): Reason[] {
  text = text.trim();
  const whole = one(text);
  const joins = entries.filter((e) => e.joins);
  if (!joins.some((e) => e.code === whole?.code))
    for (const start of joins.flatMap((e) => e.texts)) {
      const at = text.indexOf("; " + start + ": ");
      if (at > 0) return [...reasonsOf(text.slice(0, at)), ...reasonsOf(text.slice(at + 2))];
    }
  return [whole || { args: { what: text } }];
}

// commonArgs are the arguments a reason is said with for many tasks at once: its numbers as N and the rest as "…".
export function commonArgs(code: string): Record<string, string> | undefined {
  const e = entries.find((e) => e.code === code);
  if (!e) return;
  const names = [...e.text.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).filter((name) => name !== "what");
  return Object.fromEntries(names.map((name) => [name, name === "n" || name === "times" ? "N" : "…"]));
}
