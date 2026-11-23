import { ChevronRight, FileSearch, MessageSquareText, SquarePen, Terminal, Wrench } from "lucide-react";
import { useState } from "react";
import type { Part, Step } from "../api";
import { t, tn } from "../i18n";

export type Kind = "explore" | "run" | "edit" | "other";

export function kindOf(tool?: string): Kind {
  switch (tool) {
    case "Read":
    case "Grep":
    case "Glob":
    case "LS":
      return "explore";
    case "Bash":
      return "run";
    case "Edit":
    case "Write":
    case "MultiEdit":
    case "NotebookEdit":
      return "edit";
  }
  return "other";
}

const icons: Record<Kind, typeof Terminal> = { explore: FileSearch, run: Terminal, edit: SquarePen, other: Wrench };

type Block = { kind: "say"; text: string } | { kind: Kind; parts: Part[] };

// blocks puts an agent's steps together the way a person reads them: what it said, and runs of the same kind of
// tool folded into one line, such as "Explored 6 files".
function blocks(parts: Part[]): Block[] {
  const out: Block[] = [];
  for (const p of parts) {
    if (p.kind === "text") {
      out.push({ kind: "say", text: p.text || "" });
      continue;
    }
    const k = kindOf(p.tool);
    const last = out[out.length - 1];
    if (last && last.kind === k) (last as { parts: Part[] }).parts.push(p);
    else out.push({ kind: k, parts: [p] });
  }
  return out;
}

export function Fold({ kind, parts, open: start }: { kind: Kind; parts: Part[]; open?: boolean }) {
  const [open, setOpen] = useState(!!start);
  const Icon = icons[kind];
  const n = parts.length;
  const label = kind === "explore" ? tn("session.explored", n) : kind === "run" ? tn("session.ran", n) : kind === "edit" ? tn("session.edited", n) : tn("session.used", n);
  return (
    <>
      <button className={"fold" + (open ? " open" : "")} onClick={() => setOpen(!open)}>
        <Icon size={13} color="var(--text-3)" />
        <span>
          <b>{label}</b>
          {!open && <span className="faint mono"> · {parts[parts.length - 1].detail}</span>}
        </span>
        <ChevronRight size={13} className="chev" />
      </button>
      {open && (
        <div className="fold-body">
          {parts.map((p, i) => (
            <div className="step-part" key={i}>
              <div className="tool">
                <b style={{ color: "var(--text)" }}>{p.tool}</b> {p.detail}
              </div>
            </div>
          ))}
        </div>
      )}
    </>
  );
}

function Blocks({ parts, live }: { parts: Part[]; live?: boolean }) {
  const list = blocks(parts);
  return (
    <>
      {list.map((b, i) =>
        b.kind === "say" ? (
          <div className="step-part" key={i} style={{ padding: "6px 16px" }}>
            <MessageSquareText size={13} />
            <div className="say">{b.text}</div>
          </div>
        ) : (
          <Fold key={i} kind={b.kind} parts={b.parts} open={live && i === list.length - 1} />
        ),
      )}
    </>
  );
}

function stepName(name: string): string {
  const [what, n] = name.split("-");
  if (what === "implement") return t("session.implement", { n: n || "1" });
  if (what === "review") return t("session.review", { n: n || "1" });
  if (what === "learn") return t("session.learn");
  if (what === "notes") return t("session.notes");
  return name;
}

// Session shows what the agents of a task did, step by step, and what the running one does now.
export function Session({ steps, live, running, worked }: { steps: Step[]; live: Part[]; running: boolean; worked?: string }) {
  if (steps.length === 0 && live.length === 0) {
    return <div className="worked" style={{ padding: "10px 0" }}>{t("task.noSession")}</div>;
  }
  return (
    <div className="session">
      {steps.map((s) => (
        <div key={s.name}>
          <div className="step-head">
            {stepName(s.name)} <span className="rule" />
          </div>
          <Blocks parts={s.parts} />
        </div>
      ))}
      {live.length > 0 && (
        <div>
          <div className="step-head">
            {running && <span className="pulse" style={{ width: 6, height: 6, borderRadius: 3, background: "var(--yellow)" }} />}
            {t("task.live")} <span className="rule" />
          </div>
          <Blocks parts={live} live />
        </div>
      )}
      {worked && <div className="worked">{worked}</div>}
    </div>
  );
}
