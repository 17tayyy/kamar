import type { EvidenceFile, PullQuestions, PullView, Round, TaskView } from "~/data/work";
import type { Key } from "~/i18n";
import { pending as waits } from "~/work/review";

// The blocks the page of a pull request folds: the line that says what each holds while folded, and which open by
// default; and how many points of when a task is done have their proof.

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

export type PullPart = "decisiones" | "mirar" | "riesgos" | "zonas" | "demas";

export const pullParts: PullPart[] = ["decisiones", "mirar", "riesgos", "zonas", "demas"];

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
  if (decided?.questions.some(waits)) attention.push("decisiones");
  if (risks.some((r) => r.level === "high" || r.new)) attention.push("riesgos");
  return { base: [], attention };
}

// marked is code, or words between * or _; those inside a word or a name, as in pull_answers, are part of it.
const marked = /(`+)(.+?)\1|(?<![\p{L}\p{N}*_])(\*{1,3}|_{1,3})(?=\S)((?:`[^`]+`|[^`])+?)(?<=\S)\3(?![\p{L}\p{N}*_])/gu;

const unmarked = (md: string): string => md.replace(marked, (_, _ticks, code?: string, _mark?: string, words?: string) => code ?? unmarked(words!));

// open is a mark that what a title was cut at left with no other to close it.
const open = /(?<![\p{L}\p{N}*`])(?:`+|\*{2,3})(?=[^\s*`][^*`]*…$)/u;

// plain is a line of markdown as plain text: without its marks, and with what it names as it is written.
export function plain(md: string): string {
  const lines = md.replace(/^[ \t]*(?:(?:#{1,6}|>|\*)[ \t]+)+/gm, "");
  return unmarked(lines.replace(/\[([^\]]*)\]\([^)]*\)/g, "$1"))
    .replace(open, "")
    .trim();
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
  const risky = [
    ...levels.map(([l, n]) => w.tn(("fold.risk." + l) as Key, n)),
    fresh ? w.tn("pull.newRisks", fresh) : "",
    resolved && b?.compared_with ? w.tn("pull.resolvedCount", resolved) : "",
  ].filter(Boolean);

  const zones = (b?.changes || []).map((c) => c.area).filter(Boolean);

  return {
    decisiones: decisions,
    mirar: b?.check?.length ? w.tn("fold.pointsN", b.check.length) : "",
    riesgos: risky.length ? risky.join(", ") : w.t("pull.noRisks"),
    zonas: zones.join(", "),
    demas: firstLine(b?.beyond) || firstLine(b?.mixed),
  };
}
