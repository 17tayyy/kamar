import { FileJson, FileText } from "lucide-react";
import { useEffect, useState } from "react";
import type { EvidenceFile } from "~/data/work";
import { box, prose } from "~/app/look";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { sequence } from "~/work/viewer";
import { Markdown } from "~/components/work/Markdown";
import { Thumb, Viewer } from "~/components/work/Viewer";

// Evidence shows what a task's agent left when it tried its change: its screenshots and videos in a grid that opens
// them in the viewer, its log.md as Markdown and any other text it left as it is, html and svg too, each read from
// kamar with the device's session.
export function Evidence({
  task,
  round,
  tried,
  files,
  dropped,
  flattened,
}: {
  task: string;
  round: number;
  tried?: boolean;
  files?: EvidenceFile[];
  dropped?: string[];
  flattened?: string[];
}) {
  const [open, setOpen] = useState<number>();
  const url = (name: string) => `/api/tasks/${encodeURIComponent(task)}/evidence/${round}/${encodeURIComponent(name)}`;
  const media = sequence(files);
  const logs = files?.filter((f) => f.kind === "log") || [];
  return (
    <div className="flex flex-col gap-2 whitespace-normal" data-evidence="">
      {tried && !files?.length && <p className="text-app-mut">{t("evidence.none")}</p>}
      {media.length > 0 && (
        <div className="grid [grid-template-columns:repeat(auto-fill,_minmax(min(150px,_calc(50%_-_4px)),_1fr))] gap-2">
          {media.map((f, i) => (
            <Thumb
              key={f.name}
              file={f}
              src={url(f.name)}
              className="relative block aspect-16/10 cursor-zoom-in overflow-hidden rounded-app-card border border-app-line bg-app-soft hover:border-app-line2 [&_img]:size-full [&_img]:object-cover [&_img]:object-top [&_video]:size-full [&_video]:object-cover [&_video]:object-top"
              onOpen={() => setOpen(i)}
            />
          ))}
        </div>
      )}
      {logs.map((f) => (
        <EvidenceLog key={f.name} name={f.name} url={url(f.name)} />
      ))}
      {!!flattened?.length && (
        <div className="wrap-anywhere text-app-mut text-app-sm [&_ul]:mt-1 [&_ul]:list-disc [&_ul]:ps-4.5">
          {t("evidence.flattened")}
          <ul>
            {flattened.map((d) => (
              <li key={d}>{d}</li>
            ))}
          </ul>
        </div>
      )}
      {!!dropped?.length && (
        <div className="wrap-anywhere text-app-mut text-app-sm [&_ul]:mt-1 [&_ul]:list-disc [&_ul]:ps-4.5">
          {t("evidence.dropped")}
          <ul>
            {dropped.map((d) => (
              <li key={d}>{d}</li>
            ))}
          </ul>
        </div>
      )}
      {open !== undefined && <Viewer items={media} start={open} url={url} onClose={() => setOpen(undefined)} />}
    </div>
  );
}

function EvidenceLog({ name, url }: { name: string; url: string }) {
  const [text, setText] = useState<string>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let live = true;
    fetch(url, { credentials: "same-origin" })
      .then((res) => (res.ok ? res.text() : Promise.reject(new Error(res.statusText || t("gate.unreachableTitle")))))
      .then(
        (body) => live && setText(body),
        () => live && setFailed(true),
      );
    return () => {
      live = false;
    };
  }, [url]);
  const json = name.toLowerCase().endsWith(".json");
  const plain = !name.toLowerCase().endsWith(".md");
  return (
    <div className={box} data-log={name}>
      <div className="flex items-start gap-1.5 px-3 py-2 text-app-mut text-app-sm">
        {json ? <FileJson className="mt-0.5 size-3.5 shrink-0" /> : <FileText className="mt-0.5 size-3.5 shrink-0" />}
        <span className="min-w-0 wrap-anywhere">{name}</span>
      </div>
      {failed ? (
        <p className="border-app-line border-t px-3 py-2 text-app-mut">{t("evidence.unreadable")}</p>
      ) : text === undefined ? null : plain ? (
        <pre className="max-h-80 overflow-auto whitespace-pre-wrap wrap-anywhere border-app-line border-t bg-app-soft px-3 py-2 font-mono text-app-fg2 text-app-sm leading-normal">
          {text}
        </pre>
      ) : (
        <Markdown className={cn(prose, "max-h-120 overflow-y-auto border-app-line border-t px-3 py-2.5")} text={text} />
      )}
    </div>
  );
}
