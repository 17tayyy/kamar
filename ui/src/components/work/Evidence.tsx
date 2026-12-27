import { FileJson } from "lucide-react";
import { useEffect, useState } from "react";
import type { EvidenceFile } from "~/data/work";
import { t } from "~/i18n";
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
    <div className="flex flex-col gap-2.5 mt-2.5 whitespace-normal">
      {tried && !files?.length && <div className="text-muted-foreground">{t("evidence.none")}</div>}
      {media.length > 0 && (
        <div className="grid [grid-template-columns:repeat(auto-fill,_minmax(min(150px,_calc(50%_-_4px)),_1fr))] gap-2">
          {media.map((f, i) => (
            <Thumb
              key={f.name}
              file={f}
              src={url(f.name)}
              className="block p-0 rounded-md overflow-hidden bg-muted border [aspect-ratio:16_/_10] [cursor:zoom-in] hover:border [&_img]:block [&_img]:w-full [&_img]:h-full [&_img]:object-cover [&_img]:[object-position:top]"
              onOpen={() => setOpen(i)}
            />
          ))}
        </div>
      )}
      {logs.map((f) => (
        <EvidenceLog key={f.name} name={f.name} url={url(f.name)} />
      ))}
      {!!flattened?.length && (
        <div className="text-xs [&_ul]:mx-0 [&_ul]:mt-1 [&_ul]:mb-0 [&_ul]:pl-4.5 mt-2.5 text-muted-foreground">
          {t("evidence.flattened")}
          <ul>
            {flattened.map((d) => (
              <li key={d}>{d}</li>
            ))}
          </ul>
        </div>
      )}
      {!!dropped?.length && (
        <div className="text-xs [&_ul]:mx-0 [&_ul]:mt-1 [&_ul]:mb-0 [&_ul]:pl-4.5 mt-2.5 text-muted-foreground">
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
    <div className="px-[11px] py-[9px] rounded-lg bg-muted border">
      <div className="flex items-center gap-[5px] mx-0 mt-0 mb-1.5 text-muted-foreground font-mono text-[0.92em]">
        {json && <FileJson size={12} />} {name}
      </div>
      {failed ? (
        <div className="text-muted-foreground">{t("evidence.unreadable")}</div>
      ) : text === undefined ? null : plain ? (
        <pre className="mt-2 max-h-80 overflow-auto rounded-lg bg-muted px-3 py-2 font-mono text-xs leading-normal whitespace-pre-wrap wrap-anywhere">{text}</pre>
      ) : (
        <Markdown text={text} />
      )}
    </div>
  );
}
