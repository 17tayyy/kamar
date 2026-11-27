import type { EvidenceFile, PullQuestions, PullView, Round, TaskView } from "./api";
import type { Key } from "./i18n";

// The blocks the pages of a task and of a pull request fold: the line that says what each holds while folded, and
// which open by default. Nothing here touches the page, so that it can be tested on its own; the words come from the
// page, which has the interface's language.

export interface Words {
  t(key: Key, vars?: Record<string, string | number>): string;
  tn(key: Key, n: number, vars?: Record<string, string | number>): string;
  usd(n: number): string;
  ago(when: string): string;
  state(state: TaskView["state"]): string;
}

// Opens are the blocks a page opens by default: always the ones in base, and the ones in attention even when the user
// folded them on another page, as they hold what waits for them.
export interface Opens<T extends string> {
  base: T[];
  attention: T[];
}

// isOpen says whether a block shows open: as the user left it on this visit, else open if it needs them, else as they
// left it last on this device, else as the page opens it.
export function isOpen<T extends string>(id: T, opens: Opens<T>, stored: Partial<Record<string, boolean>>, now: Partial<Record<string, boolean>>): boolean {
  if (now[id] !== undefined) return now[id]!;
  if (opens.attention.includes(id)) return true;
  if (stored[id] !== undefined) return stored[id]!;
  return opens.base.includes(id);
}

export type Part = "resumen" | "pruebas" | "revisor" | "actividad" | "mas";

export const parts: Part[] = ["resumen", "pruebas", "revisor", "actividad", "mas"];

// proven says whether a point of when the task is done has its proof: files the round kept, and no reason it could not.
export function proven(p: NonNullable<Round["proofs"]>[number], kept: Map<string, EvidenceFile>): boolean {
  return !p.not_done && !!p.files?.length && p.files.every((f) => kept.has(f));
}

// proofCount is how many points of when the task is done a round proved, of how many.
export function proofCount(round: Round): [number, number] {
  const kept = new Map((round.evidence || []).map((f) => [f.name, f]));
  const proofs = round.proofs || [];
  return [proofs.filter((p) => proven(p, kept)).length, proofs.length];
}

// waits says the task stopped for a person: an answer, a choice or another try.
export const waits = (task: TaskView) => task.state === "waiting" || task.state === "needs_human" || task.state === "failed";

const last = <T>(xs: T[], has: (x: T) => unknown) => [...xs].reverse().find(has);

// unresolved says the last round's reviewer found something the user can still send back to the agent.
function unresolved(task: TaskView): boolean {
  const rounds = task.rounds || [];
  const r = rounds[rounds.length - 1];
  return !!r?.review?.findings?.length && (!!task.can_go_on || task.state === "running");
}

export function taskOpens(task: TaskView): Opens<Part> {
  return { base: ["resumen"], attention: unresolved(task) || waits(task) ? ["revisor"] : [] };
}

// taskLines is the line each block of a task's review shows beside its title.
export function taskLines(task: TaskView, w: Words): Record<Part, string> {
  const rounds = task.rounds || [];
  const proved = last(rounds, (r) => r.proofs?.length);
  const tried = proved ? undefined : last(rounds, (r) => r.evidence?.length);
  const reviewed = last(rounds, (r) => r.review);
  const shown = proved ? proofCount(proved) : undefined;
  const proofs = shown ? w.t("fold.proofs", { n: shown[0], of: shown[1] }) : tried ? w.tn("evidence.count", tried.evidence!.length) : w.t("task.part.noProofs");

  let review = w.t("task.part.noReview");
  if (reviewed) {
    const r = reviewed.review!;
    const found = r.findings || [];
    const minor = found.every((f) => f.severity === "minor");
    review = [r.approved ? w.t("fold.approved") : w.t("fold.changesAsked"), found.length ? w.tn(minor ? "fold.minorsN" : "task.part.findingsN", found.length) : ""].filter(Boolean).join(", ");
  }

  let activity = w.t("task.part.noActivity");
  const end = rounds[rounds.length - 1];
  if (end) {
    const when = end.ended || end.worked || end.started;
    activity = w.tn("task.roundsN", rounds.length) + (when ? ", " + (rounds.length > 1 ? w.t("fold.lastAgo", { when: w.ago(when) }) : w.ago(when)) : "");
  }

  const more = [task.notes?.length ? w.tn("fold.learnedN", task.notes.length) : "", task.cost ? w.usd(task.cost.usd) : "", task.resume ? w.t("task.resume") : ""].filter(Boolean);

  return {
    resumen: w.state(task.state),
    pruebas: proofs,
    revisor: review,
    actividad: activity,
    mas: more.length ? more.join(" · ") : w.t("task.part.noMore"),
  };
}

export type PullPart = "decisiones" | "mirar" | "riesgos" | "zonas" | "demas" | "ficheros";

export const pullParts: PullPart[] = ["decisiones", "mirar", "riesgos", "zonas", "demas", "ficheros"];

type Brief = NonNullable<PullView["brief"]>;

// briefOf is the brief of a pull request when kamar has one to show.
export const briefOf = (p: PullView): Brief | undefined => (p.brief?.summary ? p.brief : undefined);

// told are the decisions of a pull request's brief that are not put to the user as a question.
export function told(b: Brief | undefined, decided?: PullQuestions): string[] {
  const asked = new Set((decided?.questions || []).map((q) => q.decision.what));
  return (b?.decisions || []).filter((d) => !asked.has(d.what)).map((d) => d.what);
}

const pending = (decided?: PullQuestions) => (decided?.questions || []).filter((q) => !q.answer).length;

export function pullOpens(p: PullView, decided?: PullQuestions): Opens<PullPart> {
  const risks = briefOf(p)?.risks || [];
  const attention: PullPart[] = [];
  if (pending(decided)) attention.push("decisiones");
  if (risks.some((r) => r.level === "high" || r.new)) attention.push("riesgos");
  return { base: [], attention };
}

// plain is a line of markdown as plain text.
export function plain(md: string): string {
  return md.replace(/\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/[*_`#>]/g, "").trim();
}

const firstLine = (md?: string) => plain((md || "").split("\n").find((l) => l.trim()) || "");

// pullLines is the line each block of a pull request's page shows beside its title.
export function pullLines(p: PullView, decided: PullQuestions | undefined, w: Words): Record<PullPart, string> {
  const b = briefOf(p);
  const questions = decided?.questions.length || 0;
  const open = pending(decided);
  const said = told(b, decided).length;
  const decisions = [open ? w.tn("fold.toSettleN", open) : questions ? w.tn("fold.settledN", questions) : "", said ? w.tn("fold.untoldN", said) : ""].filter(Boolean).join(", ");

  const risks = b?.risks || [];
  const levels = (["high", "medium", "low"] as const).map((l) => [l, risks.filter((r) => r.level === l).length] as const).filter(([, n]) => n);
  const fresh = risks.filter((r) => r.new).length;
  const resolved = b?.resolved?.length || 0;
  const risky = [...levels.map(([l, n]) => w.tn(("fold.risk." + l) as Key, n)), fresh ? w.tn("pull.newRisks", fresh) : "", resolved && b?.compared_with ? w.tn("pull.resolvedCount", resolved) : ""].filter(Boolean);

  const zones = (b?.changes || []).map((c) => c.area).filter(Boolean);
  const adds = p.files_touched.reduce((n, f) => n + f.additions, 0);
  const dels = p.files_touched.reduce((n, f) => n + f.deletions, 0);

  return {
    decisiones: decisions,
    mirar: b?.check?.length ? w.tn("fold.pointsN", b.check.length) : "",
    riesgos: risky.length ? risky.join(", ") : w.t("pull.noRisks"),
    zonas: zones.join(", "),
    demas: firstLine(b?.beyond) || firstLine(b?.mixed),
    ficheros: w.tn("fold.filesN", p.files_touched.length) + (adds + dels ? ` · +${adds} −${dels}` : ""),
  };
}
