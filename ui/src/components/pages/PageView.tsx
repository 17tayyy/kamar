import { Crosshair, Maximize2, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button } from "~/components/ui/button";
import { api, useData } from "~/data/api";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { navigate } from "~/router";

export interface Page {
  id: string;
  title: string;
  chat?: string;
  task?: string;
  version: number;
  updated: string;
  from?: string;
}

interface Comment {
  id: number;
  version: number;
  spot?: string;
  text: string;
  at: string;
}

interface Whole {
  page: Page;
  versions: { version: number; frame: string; files: string[] }[];
  comments: Comment[];
}

// renewBefore is how long before its address stops serving it the frame takes the newer one the app read.
const renewBefore = 30 * 60 * 1000;

// sealEnds is when the address of a page's version stops serving it, as its seal says, /p/<id>/<version>/<end>-<sign>/,
// with the end in seconds in base 36; 0 when it says none.
export function sealEnds(frame: string): number {
  const end = parseInt(frame.split("/")[4]?.split("-")[0] || "", 36);
  return Number.isFinite(end) ? end * 1000 : 0;
}

// PageView is a page an agent published, in a sandboxed frame of its own, with its versions and the user's comments.
// beside says it is in the panel of a conversation shown beside another, whose button that closes the split takes the
// top right.
export function PageView({ id, onClose, whole, beside }: { id: string; onClose?: () => void; whole?: boolean; beside?: boolean }) {
  const loaded = useData<Whole>(`/pages/${id}`);
  const [picked, setPicked] = useState(0);
  const [spot, setSpot] = useState("");
  const [text, setText] = useState("");
  const [said, setSaid] = useState("");
  const [sending, setSending] = useState(false);
  // The address of each version as first read, until it is about to stop serving it: the app reads the page again
  // often, and a newer address would load the frame anew.
  const frames = useRef(new Map<number, string>());
  const frameRef = useRef<HTMLIFrameElement>(null);
  const [pointing, setPointing] = useState(false);
  // The page names the spot the user clicked once asked to, as kamar's script in it does; only its own frame counts.
  useEffect(() => {
    const heard = (e: MessageEvent) => {
      const d = e.data as { kamar?: string; selector?: string; x?: number; y?: number } | null;
      if (e.source !== frameRef.current?.contentWindow || d?.kamar !== "spot") return;
      setSpot(d.selector ? `${d.selector} (${d.x}, ${d.y})` : `(${d.x}, ${d.y})`);
      setPointing(false);
    };
    addEventListener("message", heard);
    return () => removeEventListener("message", heard);
  }, []);
  const point = () => {
    const on = !pointing;
    setPointing(on);
    frameRef.current?.contentWindow?.postMessage({ kamar: "pick", on }, "*");
  };
  const w = loaded.data;
  if (!w) {
    return (
      <p className="p-6 text-muted-foreground text-sm" role="status">
        {loaded.error ? String(loaded.error) : t("pages.loading")}
      </p>
    );
  }
  const shown = w.versions.find((v) => v.version === picked) || w.versions[0];
  const kept = frames.current.get(shown.version);
  if (!kept || sealEnds(kept) - Date.now() < renewBefore) frames.current.set(shown.version, shown.frame);
  const frame = frames.current.get(shown.version) || shown.frame;
  const send = async () => {
    if (!text.trim()) return;
    setSending(true);
    try {
      const r = await api<{ not_told?: string }>(`/pages/${id}/comments`, { version: shown.version, spot, text });
      setSaid(t(r.not_told ? "pages.kept" : "pages.sent"));
      setText("");
      setSpot("");
      loaded.reload();
    } catch (e) {
      setSaid(String(e));
    } finally {
      setSending(false);
    }
  };
  return (
    <div className="flex min-h-0 flex-1 flex-col" data-slot="page-view">
      <header className={cn("flex h-12 shrink-0 items-center gap-2 border-b px-4", beside && "pe-12")}>
        <h2 className="min-w-0 flex-1 truncate font-medium text-sm">{w.page.title}</h2>
        <select
          aria-label={t("pages.version", { n: shown.version })}
          className="h-7 rounded-md border bg-background px-2 text-xs"
          onChange={(e) => setPicked(Number(e.target.value))}
          value={shown.version}
        >
          {w.versions.map((v, i) => (
            <option key={v.version} value={v.version}>
              {t("pages.version", { n: v.version })}
              {i === 0 ? ` · ${t("pages.latest")}` : ""}
            </option>
          ))}
        </select>
        {!whole && (
          <Button aria-label={t("pages.whole")} onClick={() => navigate(`/pages/${id}`)} size="icon-sm" title={t("pages.whole")} variant="ghost-muted">
            <Maximize2 />
          </Button>
        )}
        {onClose && (
          <Button aria-label={t("pages.close")} onClick={onClose} size="icon-sm" title={t("pages.close")} variant="ghost-muted">
            <X />
          </Button>
        )}
      </header>
      <iframe
        className="min-h-0 w-full flex-1 border-0 bg-white"
        key={frame}
        onLoad={() => setPointing(false)}
        ref={frameRef}
        referrerPolicy="no-referrer"
        sandbox="allow-scripts allow-popups allow-modals"
        src={frame}
        title={w.page.title}
      />
      <section className="max-h-72 shrink-0 overflow-y-auto border-t px-4 py-3 text-sm">
        <h3 className="mb-2 font-medium text-muted-foreground text-xs">{t("pages.comments")}</h3>
        {!w.comments.length && <p className="mb-2 text-muted-foreground text-xs">{t("pages.noComments")}</p>}
        <ul className="mb-3 flex flex-col gap-1.5">
          {w.comments.map((c) => (
            <li className="rounded-md bg-muted px-2.5 py-1.5 text-xs" key={c.id}>
              <span className="text-muted-foreground">
                {t("pages.version", { n: c.version })} · {c.spot || t("pages.onAll")}
              </span>
              <p className="whitespace-pre-wrap">{c.text}</p>
            </li>
          ))}
        </ul>
        <div className="flex flex-col gap-2">
          <div className="flex gap-2">
            <input
              aria-label={t("pages.spot")}
              className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-xs"
              onChange={(e) => setSpot(e.target.value)}
              placeholder={t("pages.spot")}
              value={spot}
            />
            <Button aria-pressed={pointing} data-slot="point" onClick={point} size="sm" title={t("pages.pointHint")} variant="outline">
              <Crosshair />
              {t(pointing ? "pages.pointing" : "pages.point")}
            </Button>
          </div>
          <textarea
            aria-label={t("pages.say")}
            className="min-h-16 rounded-md border bg-background px-2 py-1.5 text-xs"
            onChange={(e) => setText(e.target.value)}
            placeholder={t("pages.say")}
            value={text}
          />
          <div className="flex items-center gap-3">
            <Button disabled={sending || !text.trim()} onClick={() => void send()} size="sm">
              {t("pages.send")}
            </Button>
            {said && (
              <span className="text-muted-foreground text-xs" role="status">
                {said}
              </span>
            )}
          </div>
        </div>
      </section>
    </div>
  );
}
