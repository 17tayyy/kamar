import type { LearnedNote } from "~/data/work";
import { t, type Key } from "~/i18n";
import { link } from "~/router";
import { notePath } from "~/work/notes";
import { toneText } from "~/components/work/Chip";
import { cn } from "~/lib/utils";

const tones: Record<LearnedNote["outcome"], string> = {
  kept: toneText.green,
  dropped: "",
  waiting: toneText.yellow,
  accepted: toneText.green,
  rejected: "",
  approved: toneText.green,
  proposed: "",
};

const outcomes: Record<LearnedNote["outcome"], Key> = {
  kept: "learned.kept",
  dropped: "learned.dropped",
  waiting: "learned.waiting",
  accepted: "learned.accepted",
  rejected: "learned.rejected",
  approved: "learned.approved",
  proposed: "learned.proposed",
};

// withItsIssue says whether a note waits with the issue that fixes the defect it works around, which the user decides on;
// any other that waits does so for the reviewer of the notes.
export function withItsIssue(n: LearnedNote): boolean {
  return n.outcome === "waiting" && n.reason === "defecto";
}

function reasonName(reason: string): string {
  const key = ("learned.reason." + reason) as Key;
  const name = t(key);
  return name === key ? reason : name;
}

// LearnedNotes shows the notes a task learned for the brain and what came of each: kept by kamar, dropped by the
// reviewer of the notes with its reason, or waiting for the user.
export function LearnedNotes({ notes }: { notes: LearnedNote[] }) {
  return (
    <div className="flex flex-col mt-2 gap-0">
      {notes.map((n) => (
        <div className="px-3.5 py-[11px]" key={(n.shelf || "") + "/" + n.name}>
          <div className="flex items-center justify-between gap-2">
            {n.outcome === "kept" && n.path ? (
              <a className="font-mono text-[0.92em] text-foreground underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground" {...link(notePath(n.path))}>
                {n.name}
              </a>
            ) : (
              <span className="font-mono text-[0.92em]">{n.name}</span>
            )}
            <span
              className={cn(
                "inline-flex h-5 max-w-full items-center gap-1 truncate rounded-md border px-1.5 font-medium text-2xs text-muted-foreground " + (tones[n.outcome] ?? ""),
              )}
            >
              {t(withItsIssue(n) ? "learned.withIssue" : (outcomes[n.outcome] ?? "learned.proposed"))}
            </span>
          </div>
          {n.description && <div className="mt-[3px] text-muted-foreground">{n.description}</div>}
          {n.reason && <div className="mt-0.5 text-xs text-muted-foreground">{t("learned.reason", { reason: reasonName(n.reason) })}</div>}
          {n.why && <div className="mt-0.5 text-xs text-muted-foreground">{n.why}</div>}
          {n.stale && <div className="mt-0.5 text-xs text-muted-foreground">{t("learned.stale")}</div>}
        </div>
      ))}
    </div>
  );
}
