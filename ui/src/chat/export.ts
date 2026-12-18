import type { ChatEvent } from "./types";

// toMarkdown is a conversation as a Markdown file: what the user and Claude said, turn by turn, with the tools Claude
// used named, and nothing of what it thought.
export function toMarkdown(title: string, events: ChatEvent[]): string {
  const out = [`# ${title.trim() || "Conversation"}`];
  let who = "";
  for (const e of events) {
    if (e.kind === "user" || e.kind === "text") {
      const text = (e.text || "").trim();
      const files = (e.files || []).map((f) => f.name);
      if (!text && !files.length) continue;
      const now = e.kind === "user" ? "User" : "Claude";
      if (now !== who) out.push(`## ${now}`);
      who = now;
      if (text) out.push(text);
      if (files.length) out.push(files.map((f) => `- 📎 ${f}`).join("\n"));
    } else if (e.kind === "tool_use" && e.tool) {
      if (who !== "Claude") out.push("## Claude");
      who = "Claude";
      out.push(`> ${e.tool}`);
    }
  }
  return out.join("\n\n") + "\n";
}

// fileName is the name a conversation downloads with: its title, kept to what every system takes.
export function fileName(title: string): string {
  const base = title
    .normalize("NFKD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 60)
    .replace(/-+$/, "");
  return (base || "conversation") + ".md";
}

// download hands the browser a text file to keep.
export function download(name: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: "text/markdown;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.append(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}
