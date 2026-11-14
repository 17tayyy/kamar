import { FileText, MessageSquareText, Search, SquarePen, Terminal, Wrench } from "lucide-react";
import type { Part, Step } from "../api";
import { t } from "../i18n";

function ToolIcon({ tool }: { tool?: string }) {
  switch (tool) {
    case "Bash":
      return <Terminal size={13} />;
    case "Read":
      return <FileText size={13} />;
    case "Edit":
    case "Write":
      return <SquarePen size={13} />;
    case "Grep":
    case "Glob":
      return <Search size={13} />;
    default:
      return <Wrench size={13} />;
  }
}

export function PartLine({ part }: { part: Part }) {
  if (part.kind === "tool") {
    return (
      <div className="step-part">
        <ToolIcon tool={part.tool} />
        <div className="tool">
          <b>{part.tool}</b> {part.detail}
        </div>
      </div>
    );
  }
  return (
    <div className="step-part">
      <MessageSquareText size={13} />
      <div className="say">{part.text}</div>
    </div>
  );
}

// Session shows what the agents of a task did, step by step, and what the running one does now.
export function Session({ steps, live, running }: { steps: Step[]; live: Part[]; running: boolean }) {
  if (steps.length === 0 && live.length === 0) {
    return <div className="empty-row" style={{ paddingLeft: 12, borderBottom: "none" }}>{t("task.noSession")}</div>;
  }
  return (
    <div className="session">
      {steps.map((s) => (
        <div key={s.name}>
          <div className="step-head">{s.name}</div>
          {s.parts.map((p, i) => (
            <PartLine key={i} part={p} />
          ))}
        </div>
      ))}
      {live.length > 0 && (
        <div>
          <div className="step-head">
            {running && <span className="pulse" style={{ width: 6, height: 6, borderRadius: 3, background: "var(--yellow)" }} />}
            {t("task.live")}
          </div>
          {live.map((p, i) => (
            <PartLine key={i} part={p} />
          ))}
        </div>
      )}
    </div>
  );
}
