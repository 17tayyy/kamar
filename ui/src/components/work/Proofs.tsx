import type { EvidenceFile, Proof } from "~/data/work";
import { t } from "~/i18n";

// Proofs shows a round's evidence map: each point of when the task is done with the files of the round's evidence the
// agent says show it, or why it could not show it, and what kamar found the map lacks.
export function Proofs({ task, round, proofs, unproven, files }: { task: string; round: number; proofs: Proof[]; unproven?: string[]; files?: EvidenceFile[] }) {
  const kept = new Set(files?.map((f) => f.name));
  const url = (name: string) => `/api/tasks/${encodeURIComponent(task)}/evidence/${round}/${encodeURIComponent(name)}`;
  return (
    <div className="whitespace-normal [&_ol]:flex [&_ol]:flex-col [&_ol]:gap-2 [&_ol]:m-0 [&_ol]:pl-4.5">
      <ol>
        {proofs.map((p, i) => (
          <li key={i}>
            <div className="text-foreground">{p.point}</div>
            <div className="flex flex-wrap gap-1 mt-[3px] text-xs">
              {p.not_done ? (
                <span className="text-muted-foreground">{t("proofs.notDone", { why: p.not_done })}</span>
              ) : p.files?.length ? (
                p.files.map((f) =>
                  kept.has(f) ? (
                    <a
                      key={f}
                      className="px-1.5 py-[1px] rounded-md bg-muted border text-muted-foreground no-underline font-mono text-[0.92em]"
                      href={url(f)}
                      target="_blank"
                      rel="noreferrer"
                    >
                      {f}
                    </a>
                  ) : (
                    <span key={f} className="px-1.5 py-[1px] rounded-md bg-muted border font-mono text-[0.92em] text-destructive-foreground line-through">
                      {f}
                    </span>
                  ),
                )
              ) : (
                <span className="text-destructive-foreground">{t("proofs.none")}</span>
              )}
            </div>
          </li>
        ))}
      </ol>
      {!!unproven?.length && (
        <div className="text-xs [&_ul]:mx-0 [&_ul]:mt-1 [&_ul]:mb-0 [&_ul]:pl-4.5 mt-2.5 text-muted-foreground">
          {t("proofs.unproven")}
          <ul>
            {unproven.map((u) => (
              <li key={u}>{u}</li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
