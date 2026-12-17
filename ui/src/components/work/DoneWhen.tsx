import { Circle, CircleAlert, CircleCheck, FileText, Image } from "lucide-react";
import { useState } from "react";
import type { Round } from "~/data/work";
import { t, tn } from "~/i18n";
import { proven } from "~/work/fold";
import { at, pointed, sequence } from "~/work/viewer";
import { Thumb, Viewer } from "~/components/work/Viewer";
import { cn } from "~/lib/utils";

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
    <section className="mt-5">
      <div className="flex items-center gap-2 mx-0 mb-3 text-sm font-medium first:mt-0 mt-0">
        {t("done.title")}
        <span className={cn("text-warning-foreground text-xs font-medium" + (shown === proofs.length ? " text-success-foreground" : ""))}>
          {t("done.proven", { n: shown, of: proofs.length })}
        </span>
      </div>
      <div className="rounded-lg bg-popover border">
        {proofs.map((p, i) => {
          const files = (p.files || []).map((name) => ({ name, file: kept.get(name) }));
          const media = pointed(seq, p.files);
          const shots = media.filter((f) => f.kind === "image");
          const videos = media.filter((f) => f.kind === "video");
          const rest = files.filter((f) => !f.file || f.file.kind === "log");
          const says = [shots.length ? tn("done.shots", shots.length) : "", videos.length ? tn("done.videos", videos.length) : ""].filter(Boolean).join(" · ");
          return (
            <div className="px-3.5 py-[11px]" key={i}>
              <div className="grid [grid-template-columns:16px_minmax(0,_1fr)_auto] items-start gap-2.5 [&>svg]:mt-0.5 max-md:[grid-template-columns:16px_minmax(0,_1fr)]">
                {proven(p, kept) ? (
                  <CircleCheck size={15} className="text-success-foreground fill-success/18" />
                ) : p.not_done || files.length ? (
                  <CircleAlert size={15} className="text-warning-foreground fill-warning/18" />
                ) : (
                  <Circle size={15} className="text-muted-foreground" />
                )}
                <div className="text-foreground">{p.point}</div>
                <div className="flex flex-wrap justify-end gap-y-1 gap-x-3 max-w-70 pt-0.5 max-md:[grid-column:2] max-md:justify-start max-md:max-w-none">
                  {says && (
                    <span className="inline-flex items-center gap-[5px] text-muted-foreground text-xs whitespace-nowrap">
                      <Image size={12} /> {says}
                    </span>
                  )}
                  {rest.map((f) =>
                    f.file ? (
                      <a
                        key={f.name}
                        className="inline-flex items-center gap-[5px] text-muted-foreground whitespace-nowrap font-mono text-[0.92em]"
                        href={url(f.name)}
                        target="_blank"
                        rel="noreferrer"
                      >
                        <FileText size={12} /> {f.name}
                      </a>
                    ) : (
                      <span
                        key={f.name}
                        className="inline-flex items-center gap-[5px] text-muted-foreground whitespace-nowrap font-mono text-[0.92em] line-through"
                        title={t("proofs.none")}
                      >
                        <FileText size={12} /> {f.name}
                      </span>
                    ),
                  )}
                </div>
              </div>
              {p.not_done && <div className="mr-0 ml-6.5 mt-1 mb-0 text-muted-foreground text-xs">{t("proofs.notDone", { why: p.not_done })}</div>}
              {!p.not_done && !files.length && <div className="mr-0 ml-6.5 mt-1 mb-0 text-muted-foreground text-xs">{t("proofs.none")}</div>}
              {media.length > 0 && (
                <div className="flex flex-wrap gap-3 mr-0 ml-6.5 mt-2.5 mb-0.5">
                  {media.map((f) => (
                    <figure key={f.name}>
                      <Thumb
                        file={f}
                        src={url(f.name)}
                        className="block w-full [aspect-ratio:16_/_10] p-0 rounded-lg overflow-hidden bg-muted border [cursor:zoom-in] [&_img]:block [&_img]:w-full [&_img]:h-full [&_img]:object-cover [&_img]:[object-position:top]"
                        onOpen={() => setOpen(at(seq, f.name))}
                      />
                      <figcaption className="font-mono text-[0.92em]">{f.name}</figcaption>
                    </figure>
                  ))}
                </div>
              )}
            </div>
          );
        })}
      </div>
      {!!round.unproven?.length && (
        <div className="text-xs [&_ul]:mx-0 [&_ul]:mt-1 [&_ul]:mb-0 [&_ul]:pl-4.5 mt-2.5 text-muted-foreground">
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
