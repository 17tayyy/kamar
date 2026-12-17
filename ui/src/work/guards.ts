import type { Guard, GuardKind, GuardRun } from "~/data/work";
import type { Tone } from "~/components/work/Chip";
import { t, tn } from "~/i18n";
import { shortRepo } from "~/work/format";
import { taskState, taskTone, type Said } from "~/work/schedules";

export const kinds: GuardKind[] = ["ci", "errors", "stale_pulls"];

export function reposText(repos: string[]): string {
  return repos.length ? repos.map(shortRepo).join(" · ") : t("guard.allRepos");
}

// subText is what sets a guard off and what it does, in a line.
export function subText(g: Pick<Guard, "kind" | "start" | "source" | "days">): { when: string; does: string } {
  switch (g.kind) {
    case "errors":
      return { when: t("guard.sub.errors", { source: g.source || "" }), does: t(`guard.does.errors.${g.start}`) };
    case "stale_pulls":
      return { when: tn("guard.sub.stale_pulls", g.days || 3), does: t("guard.does.stale_pulls.notify") };
  }
  return { when: t("guard.sub.ci"), does: t(`guard.does.ci.${g.start}`) };
}

// byIncident are a guard's runs in their order, with those of one incident together where its newest is: an errors
// guard's incident of more than one error comes as a group.
export function byIncident(runs: GuardRun[]): GuardRun[][] {
  const groups = new Map<string, GuardRun[]>();
  for (const r of runs) {
    const key = r.incident || "run:" + r.seq;
    groups.set(key, [...(groups.get(key) || []), r]);
  }
  return [...groups.values()];
}

// guardRunSays is how a time a guard went off went: the task it made and where that stands, or what it told.
export function guardRunSays(kind: GuardKind, r: GuardRun, cap?: number): Said {
  const where = r.repo ? shortRepo(r.repo) + " · " : "";
  const what = r.subject || "";
  const about = kind !== "errors" || !what ? "" : (r.cause === "regression" || r.cause === "burst" ? t(`guard.run.${r.cause}`, { what }) : what) + ": ";
  const says = (tone: Tone, text: string): Said => ({ tone, text: where + text, task: r.task, url: r.url });
  switch (r.outcome) {
    case "waiting":
      return says("gray", about + t("guard.run.waiting"));
    case "added":
      return says(taskTone(r), about + t("guard.run.added", { id: r.task || "", state: taskState(r) }));
    case "flaky":
      return says("yellow", t("guard.run.flaky", { what: r.detail || what }));
    case "billing":
      return says("gray", t("guard.run.billing"));
    case "capped":
      return says("gray", (what ? what + ": " : "") + t("guard.run.capped", { n: cap || 1 }));
    case "task":
      return says(taskTone(r), about + t(kind === "ci" ? "guard.run.ciTask" : "guard.run.task", { id: r.task || "", state: taskState(r) }));
  }
  if (kind === "stale_pulls") return says("orange", t("guard.run.stale", { pull: what, who: r.who || "" }));
  return says("red", kind === "ci" ? t("guard.run.ciTold", { what }) : what);
}
