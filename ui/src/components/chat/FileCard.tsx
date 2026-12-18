import { Download, FileText, PanelRight, X } from "lucide-react";
import { useContext, useEffect } from "react";
import type { Card } from "~/chat/cards";
import { CardChat } from "~/components/chat/KamarCard";
import { rightPanel } from "~/components/chat/DiffPanel";
import { Button } from "~/components/ui/button";
import { t } from "~/i18n";

export type FileSource = { kind: "file"; chat: string; file: string; name: string; type: string };

type Shown = Extract<Card, { type: "file" }>;

export const fileURL = (chat: string, file: string) => `/api/chats/${encodeURIComponent(chat)}/files/${encodeURIComponent(file)}`;
const isImage = (type: string) => /^image\/(png|jpeg|gif|webp)$/.test(type);
// isPDF says the server serves the file as a PDF, as it does by its type or its name.
const isPDF = (type: string, name: string) => type === "application/pdf" || /\.pdf$/i.test(name);
// opens says the server shows the file beside the thread, as it does an image, a PDF, an HTML page or text; any other
// only downloads.
const opens = (type: string, name: string) => isImage(type) || isPDF(type, name) || type.startsWith("text/") || /\.html?$/i.test(name);
const sizeText = (n: number) => (n < 1024 ? `${n} B` : n < 1 << 20 ? `${Math.round(n / 1024)} KB` : `${(n / (1 << 20)).toFixed(1)} MB`);

const opening = "kamar:open-file";

// useFileOpener lets a file's card open the file in this conversation's right panel.
export function useFileOpener(open: (s: FileSource) => void) {
  useEffect(() => {
    const listen = (e: Event) => open((e as CustomEvent<FileSource>).detail);
    window.addEventListener(opening, listen);
    return () => window.removeEventListener(opening, listen);
  }, [open]);
}

// FileCard is a file the agent showed the user: an image shows in it, one the browser can show opens beside the thread,
// and any downloads.
export function FileCard({ card }: { card: Shown }) {
  const chat = useContext(CardChat);
  if (!chat) return null;
  const url = fileURL(chat, card.file);
  const open = () => window.dispatchEvent(new CustomEvent<FileSource>(opening, { detail: { kind: "file", chat, file: card.file, name: card.name, type: card.mime } }));
  return (
    <div className="my-2 flex flex-col gap-2.5 rounded-xl border bg-card px-3.5 py-3 text-sm" data-card="file">
      {isImage(card.mime) && (
        <button className="overflow-hidden rounded-lg bg-muted" onClick={open} type="button">
          <img alt={card.title || card.name} className="max-h-64 w-full object-contain" src={url} />
        </button>
      )}
      <div className="flex items-center gap-2">
        <FileText className="size-4 shrink-0 text-muted-foreground" />
        <span className="min-w-0 flex-1 truncate">
          {card.title || card.name}
          <span className="text-muted-foreground text-xs"> · {sizeText(card.size)}</span>
        </span>
        {opens(card.mime, card.name) && (
          <Button onClick={open} size="sm" variant="outline">
            <PanelRight />
            {t("file.open")}
          </Button>
        )}
        <Button aria-label={t("file.download")} render={<a download={card.name} href={url} />} size="icon-sm" variant="ghost-muted">
          <Download />
        </Button>
      </div>
    </div>
  );
}

// FilePanel shows a file the agent showed beside the thread: an image as itself, anything else in a frame where no script
// of it runs, as the browser can show it. A PDF's frame has no sandbox, where the browser's viewer shows nothing: the
// viewer runs no script of the file with the app.
export function FilePanel({ source, onClose }: { source: FileSource; onClose: () => void }) {
  const url = fileURL(source.chat, source.file);
  return (
    <aside aria-label={source.name} className={rightPanel} data-slot="chat-file">
      <header className="flex h-12 shrink-0 items-center gap-2 border-b px-3">
        <span className="min-w-0 flex-1 truncate font-medium text-sm">{source.name}</span>
        <Button aria-label={t("file.download")} render={<a download={source.name} href={url} />} size="icon-sm" variant="ghost-muted">
          <Download />
        </Button>
        <Button aria-label={t("file.close")} onClick={onClose} size="icon-sm" variant="ghost-muted">
          <X />
        </Button>
      </header>
      <div className="min-h-0 flex-1 overflow-auto bg-muted/40">
        {isImage(source.type) ? (
          <img alt={source.name} className="mx-auto max-w-full p-3" src={url + "?inline=1"} />
        ) : (
          <iframe className="size-full border-0 bg-background" sandbox={isPDF(source.type, source.name) ? undefined : ""} src={url + "?inline=1"} title={source.name} />
        )}
      </div>
    </aside>
  );
}
