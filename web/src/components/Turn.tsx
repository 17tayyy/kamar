import { Check, ChevronRight, Copy, RotateCcw, FileText, GitPullRequest, LayoutGrid, Lightbulb, Rocket, ScrollText, Sun, Wrench } from "lucide-react";
import { useState } from "react";
import type { Part } from "../api";
import { clock } from "../format";
import { t, tn } from "../i18n";
import { Markdown } from "./Markdown";
import { Orbit, type OrbitState } from "./Orbit";
import { useTick } from "./TaskRow";
import { toast } from "./Toast";

// A turn of Strange's reads like the Claude apps: what it looked at, as a few quiet lines that fold away once it
// answers, then the answer, which grows as it is written.

const toolIcons: Record<string, typeof Wrench> = {
  status: Sun,
  what_happened: ScrollText,
  list_tasks: LayoutGrid,
  get_task: FileText,
  list_pulls: GitPullRequest,
  get_pull: GitPullRequest,
  list_releases: Rocket,
  propose: Lightbulb,
};

// verb says what a tool of Strange's does, now or done: "Reading a pull request", "Read a pull request".
export function verb(tool: string | undefined, done: boolean): string {
  const key = ("tool." + tool + (done ? ".done" : ".doing")) as never;
  const said = t(key);
  return said === key ? (tool || "").replace(/_/g, " ") : said;
}

// target is what a tool worked on, in a few words: the pull request or task it read, or the project or repository
// it looked at.
function target(p: Part): string {
  const i = (p.input || {}) as Record<string, unknown>;
  const s = (k: string) => (typeof i[k] === "string" || typeof i[k] === "number" ? String(i[k]) : "");
  if (s("repo") && s("number")) return `${s("repo")}#${s("number")}`;
  return s("id") || s("repo") || s("project") || "";
}

function Step({ p, live, since }: { p: Part; live: boolean; since?: string }) {
  const Icon = toolIcons[p.tool || ""] || Wrench;
  const what = target(p);
  return (
    <div className={"step" + (live ? " live" : "")}>
      <Icon size={13} className="step-icon" />
      <span className="step-verb">{verb(p.tool, !live)}</span>
      {what && <span className="step-what">{what}</span>}
      {live && since && <span className="step-time">{clock(since)}</span>}
    </div>
  );
}

// Looked is what Strange looked at for an answer, folded into a line the user may open.
export function Looked({ tools }: { tools: Part[] }) {
  const [open, setOpen] = useState(false);
  if (tools.length === 0) return null;
  return (
    <div className="looked">
      <button className={"looked-sum" + (open ? " open" : "")} onClick={() => setOpen(!open)}>
        <ChevronRight size={13} className="chev" />
        {tn("strange.looked", tools.length)}
      </button>
      {open && (
        <div className="steps">
          {tools.map((p, i) => (
            <Step key={i} p={p} live={false} />
          ))}
        </div>
      )}
    </div>
  );
}

// withText folds the pieces of text written so far into the text they make, until its whole message replaces them.
export function withPart(parts: Part[], p: Part): Part[] {
  const last = parts[parts.length - 1];
  if (p.kind === "delta") {
    if (last?.kind === "delta") return [...parts.slice(0, -1), { ...last, text: (last.text || "") + (p.text || "") }];
    return [...parts, p];
  }
  if (last?.kind === "delta") return [...parts.slice(0, -1), p];
  return [...parts, p];
}

// closed closes the marks a text written so far leaves open, bold, italics or code, so that half a bold word does
// not show its asterisks until the rest comes.
function closed(text: string): string {
  let out = text;
  if ((out.match(/`/g) || []).length % 2) out += "`";
  if ((out.match(/\*\*/g) || []).length % 2) out += "**";
  if ((out.replace(/\*\*/g, "").match(/\*/g) || []).length % 2) out += "*";
  return out;
}

// Working is a turn under way: one line with what Strange does now, shimmering, which opens to every step so far,
// and its answer as it writes it.
export function Working({ parts, since }: { parts: Part[]; since: string }) {
  useTick(true);
  const [open, setOpen] = useState(false);
  const tools = parts.filter((p) => p.kind === "tool");
  const texts = parts.filter((p) => p.kind === "text" || p.kind === "delta");
  const last = parts[parts.length - 1];
  const writing = last?.kind === "delta";
  const using = last?.kind === "tool";
  const now = using ? tools[tools.length - 1] : undefined;
  const Icon = now ? toolIcons[now.tool || ""] || Wrench : undefined;
  return (
    <div className="turn">
      <button className={"work-line" + (open ? " open" : "")} onClick={() => tools.length && setOpen(!open)} aria-expanded={open} disabled={!tools.length}>
        {tools.length > 0 ? <ChevronRight size={13} className="chev" /> : null}
        {now && Icon ? <Icon size={13} className="step-icon" /> : <Orbit size={15} state={"thinking" as OrbitState} />}
        <span className="shimmer-text">
          {now ? verb(now.tool, false) : writing || texts.length ? t("strange.writing") : t("strange.thinking")}
          {now && target(now) ? <span className="step-what"> {target(now)}</span> : null}
          {!now && "…"}
        </span>
        <span className="num">{clock(since)}</span>
        {tools.length > 0 && <span className="faint">· {tn("strange.steps", tools.length)}</span>}
      </button>
      {open && (
        <div className="steps">
          {tools.map((p, i) => (
            <Step key={i} p={p} live={using && i === tools.length - 1} since={since} />
          ))}
        </div>
      )}
      {texts.map((p, i) => (
        <div key={i} className={"answer" + (writing && i === texts.length - 1 ? " streaming" : "")}>
          <Markdown text={writing && i === texts.length - 1 ? closed(p.text || "") : p.text || ""} />
        </div>
      ))}
    </div>
  );
}

// Answer is a reply of Strange's: what it looked at, folded, the reply, and a way to copy it.
export function Answer({ text, tools, model, modelLabel, onRetry }: { text: string; tools?: Part[]; model?: string; modelLabel?: string; onRetry?: () => void }) {
  const [copied, setCopied] = useState(false);
  function copy() {
    navigator.clipboard
      ?.writeText(text)
      .then(() => {
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1400);
      })
      .catch(() => toast(t("strange.copyFailed"), { kind: "error" }));
  }
  return (
    <div className="turn">
      {tools && tools.length > 0 && <Looked tools={tools} />}
      <div className="answer">
        <Markdown text={text} />
      </div>
      <div className="answer-actions">
        <button className="icon-btn" onClick={copy} title={t("strange.copy")} aria-label={t("strange.copy")}>
          {copied ? <Check size={13} /> : <Copy size={13} />}
        </button>
        {onRetry && (
          <button className="icon-btn" onClick={onRetry} title={t("strange.retry")} aria-label={t("strange.retry")}>
            <RotateCcw size={13} />
          </button>
        )}
        {model && <span className="faint">{modelLabel}</span>}
      </div>
    </div>
  );
}
