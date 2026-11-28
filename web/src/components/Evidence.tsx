import { FileJson } from "lucide-react";
import { useEffect, useState } from "react";
import type { EvidenceFile } from "../api";
import { t } from "../i18n";
import { sequence } from "../viewer";
import { Markdown } from "./Markdown";
import { Thumb, Viewer } from "./Viewer";

// Evidence shows what a task's agent left when it tried its change: its screenshots and videos in a grid that opens
// them in the viewer, its log.md as Markdown and any other text it left as it is, html and svg too, each read from
// kamar with the device's session.
export function Evidence({ task, round, tried, files, dropped, flattened }: { task: string; round: number; tried?: boolean; files?: EvidenceFile[]; dropped?: string[]; flattened?: string[] }) {
  const [open, setOpen] = useState<number>();
  const url = (name: string) => `/api/tasks/${encodeURIComponent(task)}/evidence/${round}/${encodeURIComponent(name)}`;
  const media = sequence(files);
  const logs = files?.filter((f) => f.kind === "log") || [];
  return (
    <div className="evidence">
      {tried && !files?.length && <div className="faint">{t("evidence.none")}</div>}
      {media.length > 0 && (
        <div className="evidence-shots">
          {media.map((f, i) => (
            <Thumb key={f.name} file={f} src={url(f.name)} className="evidence-shot" onOpen={() => setOpen(i)} />
          ))}
        </div>
      )}
      {logs.map((f) => (
        <EvidenceLog key={f.name} name={f.name} url={url(f.name)} />
      ))}
      {!!flattened?.length && (
        <div className="evidence-dropped faint">
          {t("evidence.flattened")}
          <ul>
            {flattened.map((d) => (
              <li key={d}>{d}</li>
            ))}
          </ul>
        </div>
      )}
      {!!dropped?.length && (
        <div className="evidence-dropped faint">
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
      .then((res) => (res.ok ? res.text() : Promise.reject(new Error(res.statusText))))
      .then((body) => live && setText(body), () => live && setFailed(true));
    return () => {
      live = false;
    };
  }, [url]);
  const json = name.toLowerCase().endsWith(".json");
  const plain = !name.toLowerCase().endsWith(".md");
  return (
    <div className="evidence-log">
      <div className="evidence-log-head faint mono">
        {json && <FileJson size={12} />} {name}
      </div>
      {failed ? (
        <div className="faint">{t("evidence.unreadable")}</div>
      ) : text === undefined ? null : plain ? (
        <pre className="gate-output">{text}</pre>
      ) : (
        <Markdown text={text} />
      )}
    </div>
  );
}
