import type { EvidenceFile, Round } from "~/data/work";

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
