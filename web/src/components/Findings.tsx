import { Check, Send, X } from "lucide-react";
import { useState } from "react";
import { api, changed, type Finding } from "../api";
import { t } from "../i18n";
import { Tag } from "./Status";
import { toast } from "./Toast";

const severity: Record<string, "red" | "orange" | undefined> = { blocker: "red", major: "orange" };

type Mark = "fix" | "skip";

function readMarks(key: string): Record<number, Mark> {
  try {
    return JSON.parse(localStorage.getItem(key) || "{}");
  } catch {
    return {};
  }
}

const where = (f: Finding) => f.file + (f.line ? ":" + f.line : "");

// Findings are what a task's reviewer found. On its last round the user marks each to fix or as not real, and sends
// them to the agent, which goes on with them: it fixes the ones marked and leaves the others.
export function Findings({ findings, task, round, actionable, running }: { findings: Finding[]; task: string; round: number; actionable: boolean; running: boolean }) {
  const key = `kamar:findings:${task}:${round}`;
  const [marks, setMarks] = useState<Record<number, Mark>>(() => readMarks(key));
  const [busy, setBusy] = useState(false);
  const save = (next: Record<number, Mark>) => {
    setMarks(next);
    try {
      localStorage.setItem(key, JSON.stringify(next));
    } catch {
      /* the marks stay for this visit only */
    }
  };
  const toggle = (i: number, m: Mark) => {
    const next = { ...marks };
    if (next[i] === m) delete next[i];
    else next[i] = m;
    save(next);
  };
  const fix = findings.filter((_, i) => marks[i] === "fix");
  const skip = findings.filter((_, i) => marks[i] === "skip");
  async function send() {
    const lines = [t("findings.intro"), ...fix.map((f) => `- ${where(f)}: ${f.problem}${f.fix ? " (" + t("findings.hint") + ": " + f.fix + ")" : ""}`)];
    if (skip.length) lines.push("", t("findings.skipped"), ...skip.map((f) => `- ${where(f)}: ${f.problem}`));
    const text = lines.join("\n");
    setBusy(true);
    try {
      await (running ? api(`/tasks/${task}/say`, { text }) : api(`/tasks/${task}/answer`, { answer: text }));
      changed();
      save({});
      toast(t("review.sent"));
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      {findings.map((f, i) => (
        <div className={"finding" + (marks[i] ? " marked-" + marks[i] : "")} key={i}>
          <Tag color={severity[f.severity]}>{t(("severity." + f.severity) as never)}</Tag>
          <div className="finding-text">
            <span className="mono faint">{where(f)}</span> {f.problem}
            {f.fix && <div className="faint finding-fix">{f.fix}</div>}
          </div>
          {actionable && (
            <div className="finding-acts">
              <button className={"btn quiet small" + (marks[i] === "fix" ? " on" : "")} onClick={() => toggle(i, "fix")} aria-pressed={marks[i] === "fix"}>
                <Check size={12} /> {t("findings.fix")}
              </button>
              <button className={"btn quiet small" + (marks[i] === "skip" ? " on" : "")} onClick={() => toggle(i, "skip")} aria-pressed={marks[i] === "skip"}>
                <X size={12} /> {t("findings.notReal")}
              </button>
            </div>
          )}
        </div>
      ))}
      {actionable && fix.length > 0 && (
        <div className="finding-send">
          <button className="btn primary small" disabled={busy} onClick={send}>
            <Send size={12} /> {t("findings.send", { n: fix.length })}
          </button>
        </div>
      )}
    </>
  );
}
