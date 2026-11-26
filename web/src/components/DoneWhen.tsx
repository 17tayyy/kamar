import { Circle, CircleAlert, CircleCheck, FileText, Image } from "lucide-react";
import { useState } from "react";
import type { EvidenceFile, Round } from "../api";
import { t, tn } from "../i18n";
import { Lightbox } from "./Evidence";

// proven says whether a point of when the task is done has its proof: files the round kept, and no reason it could not.
function proven(p: NonNullable<Round["proofs"]>[number], kept: Map<string, EvidenceFile>): boolean {
  return !p.not_done && !!p.files?.length && p.files.every((f) => kept.has(f));
}

// proofCount is how many points of when the task is done a round proved, of how many.
export function proofCount(round: Round): [number, number] {
  const kept = new Map((round.evidence || []).map((f) => [f.name, f]));
  const proofs = round.proofs || [];
  return [proofs.filter((p) => proven(p, kept)).length, proofs.length];
}

// DoneWhen is each point of when the task is done with the proof its agent gave for it beside it, and the screenshots
// and videos of a point under it.
export function DoneWhen({ task, round }: { task: string; round: Round }) {
  const [open, setOpen] = useState<string>();
  const proofs = round.proofs || [];
  const kept = new Map((round.evidence || []).map((f) => [f.name, f]));
  const url = (name: string) => `/api/tasks/${encodeURIComponent(task)}/evidence/${round.number}/${encodeURIComponent(name)}`;
  const shown = proofs.filter((p) => proven(p, kept)).length;
  return (
    <section className="tk-section">
      <div className="block-title">
        {t("done.title")}
        <span className={"tk-count" + (shown === proofs.length ? " ok" : "")}>{t("done.proven", { n: shown, of: proofs.length })}</span>
      </div>
      <div className="tk-box tk-done">
        {proofs.map((p, i) => {
          const files = (p.files || []).map((name) => ({ name, file: kept.get(name) }));
          const shots = files.filter((f) => f.file?.kind === "image");
          const videos = files.filter((f) => f.file?.kind === "video");
          const rest = files.filter((f) => !f.file || f.file.kind === "log");
          const media = [shots.length ? tn("done.shots", shots.length) : "", videos.length ? tn("done.videos", videos.length) : ""].filter(Boolean).join(" · ");
          return (
            <div className="tk-point" key={i}>
              <div className="tk-point-head">
                {proven(p, kept) ? (
                  <CircleCheck size={15} className="tk-ok" />
                ) : p.not_done || files.length ? (
                  <CircleAlert size={15} className="tk-warn" />
                ) : (
                  <Circle size={15} className="faint" />
                )}
                <div className="tk-point-text">{p.point}</div>
                <div className="tk-point-files">
                  {media && (
                    <span className="tk-file">
                      <Image size={12} /> {media}
                    </span>
                  )}
                  {rest.map((f) =>
                    f.file ? (
                      <a key={f.name} className="tk-file mono" href={url(f.name)} target="_blank" rel="noreferrer">
                        <FileText size={12} /> {f.name}
                      </a>
                    ) : (
                      <span key={f.name} className="tk-file mono missing" title={t("proofs.none")}>
                        <FileText size={12} /> {f.name}
                      </span>
                    ),
                  )}
                </div>
              </div>
              {p.not_done && <div className="tk-point-why">{t("proofs.notDone", { why: p.not_done })}</div>}
              {!p.not_done && !files.length && <div className="tk-point-why">{t("proofs.none")}</div>}
              {(shots.length > 0 || videos.length > 0) && (
                <div className="tk-shots">
                  {shots.map((f) => (
                    <figure key={f.name}>
                      <button className="tk-shot" title={f.name} onClick={() => setOpen(f.name)}>
                        <img src={url(f.name)} alt={f.name} loading="lazy" />
                      </button>
                      <figcaption className="mono">{f.name}</figcaption>
                    </figure>
                  ))}
                  {videos.map((f) => (
                    <figure key={f.name}>
                      <video src={url(f.name)} controls preload="metadata" />
                      <figcaption className="mono">{f.name}</figcaption>
                    </figure>
                  ))}
                </div>
              )}
            </div>
          );
        })}
      </div>
      {!!round.unproven?.length && (
        <div className="evidence-dropped faint">
          {t("proofs.unproven")}
          <ul>
            {round.unproven.map((u) => (
              <li key={u}>{u}</li>
            ))}
          </ul>
        </div>
      )}
      {open && <Lightbox src={url(open)} alt={open} onClose={() => setOpen(undefined)} />}
    </section>
  );
}
