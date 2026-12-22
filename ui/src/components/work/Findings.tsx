import { Check, Send, X } from "lucide-react";
import { useState } from "react";
import { act, answered } from "~/data/act";
import { api } from "~/data/api";
import type { Finding, Round } from "~/data/work";
import { t, tn } from "~/i18n";
import { Tag } from "~/components/work/Status";
import { Button, buttonVariants } from "~/components/ui/button";
import { cn } from "~/lib/utils";

const severity: Record<string, "red" | "orange" | undefined> = { blocker: "red", major: "orange" };

type Mark = "fix" | "skip";

function readMarks(key: string): Record<number, Mark> {
  try {
    return JSON.parse(localStorage.getItem(key) || "{}");
  } catch {
    return {};
  }
}

// unconfirmed is why a finding that blocked is minor, for one a second reading of the code did not confirm.
export const unconfirmed = (f: Finding) => t("findings.unconfirmed", { was: t(("severity." + f.was) as never), why: f.unconfirmed! });

// stillOpen are the findings somebody has to look at: not those a second reading of the code showed do not hold.
export const stillOpen = (findings: Finding[] = []) => findings.filter((f) => !f.unconfirmed);

// countText is how many findings are open, and how many a second reading did not confirm.
export function countText(findings: Finding[]): string {
  const open = stillOpen(findings).length;
  const dropped = findings.length - open;
  return [open && tn("task.fact.findingsN", open), dropped && tn("review.unconfirmedN", dropped)].filter(Boolean).join(" · ");
}

// sinceText says the reviewer read only what changed since a commit it had approved, when it did.
export const sinceText = (r: NonNullable<Round["review"]>) => (r.since ? t("review.since", { sha: r.since.slice(0, 7) }) : "");

// verdictText is what the reviewer made of a task's change, or of its report, how many of its findings a second reading
// did not confirm, and since when it read it, when not whole.
export function verdictText(r: NonNullable<Round["review"]>, report = false): string {
  const open = stillOpen(r.findings).length;
  const dropped = (r.findings?.length || 0) - open;
  let says = t("activity.changesAsked");
  if (r.approved && open) says = tn(report ? "review.reportMinors" : "review.minors", open);
  else if (r.approved && dropped) says = t(report ? "review.reportNoneOpen" : "review.noneOpen");
  else if (r.approved) says = t(report ? "review.reportClean" : "review.clean");
  return [says, dropped && tn("review.unconfirmedN", dropped), sinceText(r)].filter(Boolean).join(" · ");
}

const where = (f: Finding) => f.file + (f.line ? ":" + f.line : "");

// Findings are what a task's reviewer found. On the last round it judged the user marks each to fix or as not real, and
// sends them to the agent, which goes on with them: it fixes the ones marked and leaves the others. With onlyOpen it
// leaves out those a second reading did not confirm; findings are all of the round's either way, as the marks go by
// their place.
export function Findings({
  findings,
  task,
  round,
  actionable,
  running,
  onlyOpen,
}: {
  findings: Finding[];
  task: string;
  round: number;
  actionable: boolean;
  running: boolean;
  onlyOpen?: boolean;
}) {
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
  const shown = (f: Finding) => !onlyOpen || !f.unconfirmed;
  const fix = findings.filter((f, i) => shown(f) && marks[i] === "fix");
  const skip = findings.filter((f, i) => shown(f) && marks[i] === "skip");
  async function send() {
    const lines = [t("findings.intro"), ...fix.map((f) => `- ${where(f)}: ${f.problem}${f.fix ? " (" + t("findings.hint") + ": " + f.fix + ")" : ""}`)];
    if (skip.length) lines.push("", t("findings.skipped"), ...skip.map((f) => `- ${where(f)}: ${f.problem}`));
    const text = lines.join("\n");
    const before = marks;
    save({});
    setBusy(true);
    const took = await act(() => (running ? api(`/tasks/${task}/say`, { text }) : api(`/tasks/${task}/answer`, { answer: text })), {
      change: running ? undefined : answered(task),
      says: t("review.sent"),
    });
    if (!took) save(before);
    setBusy(false);
  }
  return (
    <>
      {findings.map(
        (f, i) =>
          shown(f) && (
            <div className="flex flex-wrap items-start gap-2 mt-2" key={i}>
              <Tag color={severity[f.severity]}>{t(("severity." + f.severity) as never)}</Tag>
              <div className={cn("flex-1 min-w-0 wrap-anywhere", marks[i] === "skip" && "text-muted-foreground line-through")}>
                <span className="font-mono text-[0.92em] text-muted-foreground">{where(f)}</span> {f.problem}
                {f.fix && <div className="text-muted-foreground mt-0.5 text-xs">{f.fix}</div>}
                {f.unconfirmed && <div className="text-muted-foreground mt-0.5 text-xs">{unconfirmed(f)}</div>}
              </div>
              {actionable && (
                <div className="flex flex-none gap-0.5 max-md:basis-full max-md:justify-end max-md:opacity-100 opacity-100 justify-end w-full">
                  <button
                    className={cn(buttonVariants({ variant: "ghost-muted", size: "sm" }) + (marks[i] === "fix" ? " bg-accent text-foreground" : ""))}
                    onClick={() => toggle(i, "fix")}
                    aria-pressed={marks[i] === "fix"}
                  >
                    <Check size={12} /> {t("findings.fix")}
                  </button>
                  <button
                    className={cn(buttonVariants({ variant: "ghost-muted", size: "sm" }) + (marks[i] === "skip" ? " bg-accent text-foreground" : ""))}
                    onClick={() => toggle(i, "skip")}
                    aria-pressed={marks[i] === "skip"}
                  >
                    <X size={12} /> {t("findings.notReal")}
                  </button>
                </div>
              )}
            </div>
          ),
      )}
      {actionable && fix.length > 0 && (
        <div className="flex justify-end mt-2">
          <Button className="h-6 px-2 py-0 text-xs" disabled={busy} onClick={send}>
            <Send size={12} /> {t("findings.send", { n: fix.length })}
          </Button>
        </div>
      )}
    </>
  );
}
