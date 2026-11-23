import type { LearnedNote } from "../api";
import { t, type Key } from "../i18n";
import { link } from "../router";
import { notePath } from "../pages/wong/shared";

const tones: Record<LearnedNote["outcome"], string> = {
  kept: "green",
  dropped: "",
  waiting: "yellow",
  accepted: "green",
  rejected: "",
  approved: "green",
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

function reasonName(reason: string): string {
  const key = ("learned.reason." + reason) as Key;
  const name = t(key);
  return name === key ? reason : name;
}

// LearnedNotes shows the notes a task learned for the brain and what came of each: kept by kamar, dropped by the
// reviewer of the notes with its reason, or waiting for the user.
export function LearnedNotes({ notes }: { notes: LearnedNote[] }) {
  return (
    <div className="learned-list">
      {notes.map((n) => (
        <div className="learned-note" key={(n.shelf || "") + "/" + n.name}>
          <div className="learned-head">
            {n.outcome === "kept" && n.path ? (
              <a className="mono link" {...link(notePath(n.path))}>
                {n.name}
              </a>
            ) : (
              <span className="mono">{n.name}</span>
            )}
            <span className={"tag tint " + (tones[n.outcome] ?? "")}>{t(outcomes[n.outcome] ?? "learned.proposed")}</span>
          </div>
          {n.description && <div className="learned-desc">{n.description}</div>}
          {n.reason && <div className="learned-why faint">{t("learned.reason", { reason: reasonName(n.reason) })}</div>}
          {n.why && <div className="learned-why faint">{n.why}</div>}
          {n.stale && <div className="learned-why faint">{t("learned.stale")}</div>}
        </div>
      ))}
    </div>
  );
}
