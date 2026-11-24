import { FileJson, X } from "lucide-react";
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import type { EvidenceFile } from "../api";
import { t } from "../i18n";
import { Markdown } from "./Markdown";

// Evidence shows what a task's agent left when it tried its change: its screenshots in a gallery, its videos with a
// player, its log.md as Markdown and any other text it left as it is, html and svg too, each read from kamar with the
// device's session.
export function Evidence({ task, round, tried, files, dropped, flattened }: { task: string; round: number; tried?: boolean; files?: EvidenceFile[]; dropped?: string[]; flattened?: string[] }) {
  const [open, setOpen] = useState<string>();
  const url = (name: string) => `/api/tasks/${encodeURIComponent(task)}/evidence/${round}/${encodeURIComponent(name)}`;
  const shots = files?.filter((f) => f.kind === "image") || [];
  const videos = files?.filter((f) => f.kind === "video") || [];
  const logs = files?.filter((f) => f.kind === "log") || [];
  return (
    <div className="evidence">
      {tried && !files?.length && <div className="faint">{t("evidence.none")}</div>}
      {shots.length > 0 && (
        <div className="evidence-shots">
          {shots.map((f) => (
            <button key={f.name} className="evidence-shot" title={f.name} onClick={() => setOpen(f.name)}>
              <img src={url(f.name)} alt={f.name} loading="lazy" />
            </button>
          ))}
        </div>
      )}
      {videos.map((f) => (
        <figure key={f.name} className="evidence-video">
          <video src={url(f.name)} controls preload="metadata" />
          <figcaption className="faint mono">{f.name}</figcaption>
        </figure>
      ))}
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
      {open && <Lightbox src={url(open)} alt={open} onClose={() => setOpen(undefined)} />}
    </div>
  );
}

// Lightbox shows a screenshot of the evidence large, over the page, until Escape or a click outside it.
export function Lightbox({ src, alt, onClose }: { src: string; alt: string; onClose: () => void }) {
  return createPortal(
    <div className="overlay evidence-view" onMouseDown={onClose} onKeyDown={(e) => e.key === "Escape" && onClose()}>
      <button className="icon-btn" aria-label={t("common.close")} title={t("common.close")} autoFocus onClick={onClose}>
        <X size={15} />
      </button>
      <img src={src} alt={alt} onMouseDown={(e) => e.stopPropagation()} />
    </div>,
    document.body,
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
