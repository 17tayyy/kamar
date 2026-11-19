import type { EvidenceFile, Proof } from "../api";
import { t } from "../i18n";

// Proofs shows a round's evidence map: each point of when the task is done with the files of the round's evidence the
// agent says show it, or why it could not show it, and what kamar found the map lacks.
export function Proofs({ task, round, proofs, unproven, files }: { task: string; round: number; proofs: Proof[]; unproven?: string[]; files?: EvidenceFile[] }) {
  const kept = new Set(files?.map((f) => f.name));
  const url = (name: string) => `/api/tasks/${encodeURIComponent(task)}/evidence/${round}/${encodeURIComponent(name)}`;
  return (
    <div className="proofs">
      <ol>
        {proofs.map((p, i) => (
          <li key={i}>
            <div className="proof-point">{p.point}</div>
            <div className="proof-files">
              {p.not_done ? (
                <span className="faint">{t("proofs.notDone", { why: p.not_done })}</span>
              ) : p.files?.length ? (
                p.files.map((f) =>
                  kept.has(f) ? (
                    <a key={f} className="proof-file mono" href={url(f)} target="_blank" rel="noreferrer">
                      {f}
                    </a>
                  ) : (
                    <span key={f} className="proof-file mono missing">
                      {f}
                    </span>
                  ),
                )
              ) : (
                <span className="proof-none">{t("proofs.none")}</span>
              )}
            </div>
          </li>
        ))}
      </ol>
      {!!unproven?.length && (
        <div className="evidence-dropped faint">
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
