import { Circle, CircleAlert, CircleCheck, FileText, Image } from "lucide-react";
import { useState } from "react";
import type { Round } from "../api";
import { t, tn } from "../i18n";
import { proven } from "../fold";
import { at, pointed, sequence } from "../viewer";
import { Thumb, Viewer } from "./Viewer";

// DoneWhen is each point of when the task is done with the proof its agent gave for it beside it, and the screenshots
// and videos of a point under it, which open the viewer on the round's photos and videos at that one.
export function DoneWhen({ task, round }: { task: string; round: Round }) {
  const [open, setOpen] = useState<number>();
  const proofs = round.proofs || [];
  const kept = new Map((round.evidence || []).map((f) => [f.name, f]));
  const url = (name: string) => `/api/tasks/${encodeURIComponent(task)}/evidence/${round.number}/${encodeURIComponent(name)}`;
  const seq = sequence(round.evidence);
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
          const media = pointed(seq, p.files);
          const shots = media.filter((f) => f.kind === "image");
          const videos = media.filter((f) => f.kind === "video");
          const rest = files.filter((f) => !f.file || f.file.kind === "log");
          const says = [shots.length ? tn("done.shots", shots.length) : "", videos.length ? tn("done.videos", videos.length) : ""].filter(Boolean).join(" · ");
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
                  {says && (
                    <span className="tk-file">
                      <Image size={12} /> {says}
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
              {media.length > 0 && (
                <div className="tk-shots">
                  {media.map((f) => (
                    <figure key={f.name}>
                      <Thumb file={f} src={url(f.name)} className="tk-shot" onOpen={() => setOpen(at(seq, f.name))} />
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
      {open !== undefined && <Viewer items={seq} start={open} url={url} onClose={() => setOpen(undefined)} />}
    </section>
  );
}
