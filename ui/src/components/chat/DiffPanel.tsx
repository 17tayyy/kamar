import type { DiffLineAnnotation, SelectedLineRange } from "@pierre/diffs";
import { PatchDiff } from "@pierre/diffs/react";
import { ChevronDown, ChevronRight, LoaderCircle, X } from "lucide-react";
import { useEffect, useState } from "react";
import { changesPath, commentText, fullPatch, type ChangesReply, type FileChange, type PanelSource } from "~/chat/changes";
import { Button } from "~/components/ui/button";
import { useData } from "~/data/api";
import { t, tn } from "~/i18n";
import { useTheme } from "~/theme";

// matchKamar has the diff take the background and the monospace font of the page around it.
const matchKamar = ":host, * { --diffs-light-bg: var(--background) !important; --diffs-dark-bg: var(--background) !important; --diffs-font-family: var(--font-mono) !important; }";

type Commenting = { path: string; line: number; side: "additions" | "deletions" };

// DiffPanel is the right panel of a conversation: the diffs of what a turn, the whole conversation, a task or a pull
// request changed, where a line takes a comment that goes to the conversation as a message.
export function DiffPanel({
  source,
  turn,
  onSource,
  onClose,
  onComment,
}: {
  source: PanelSource;
  turn: number;
  onSource: (s: PanelSource) => void;
  onClose: () => void;
  onComment?: (text: string) => Promise<void>;
}) {
  const { data, error } = useData<ChangesReply>(changesPath(source));
  const files = data?.files || [];
  const inChat = source.kind === "turn" || source.kind === "chat";
  const chat = inChat ? source.chat : "";
  return (
    <aside
      aria-label={t("diff.panel")}
      className="flex min-h-0 w-[min(46rem,42vw)] shrink-0 flex-col border-l bg-background max-lg:absolute max-lg:inset-y-0 max-lg:right-0 max-lg:z-20 max-lg:w-full max-lg:shadow-lg"
      data-slot="diff-panel"
    >
      <header className="flex h-12 shrink-0 items-center gap-2 border-b px-3">
        {inChat ? (
          <div className="flex items-center gap-0.5 rounded-md bg-muted p-0.5 text-xs" role="tablist">
            <Tab disabled={!turn} on={source.kind === "turn"} onClick={() => turn && onSource({ kind: "turn", chat, seq: turn })} text={t("diff.turn")} />
            <Tab on={source.kind === "chat"} onClick={() => onSource({ kind: "chat", chat })} text={t("diff.chat")} />
          </div>
        ) : (
          <span className="truncate font-medium text-sm">
            {source.kind === "task" ? t("diff.task", { id: source.id }) : t("diff.pull", { repo: source.repo, number: source.number })}
          </span>
        )}
        {data && files.length > 0 && (
          <span className="text-muted-foreground text-xs tabular-nums">
            {tn("diff.files", files.length + (data.more || 0))} <span className="text-success-foreground">+{data.additions ?? sum(files, "additions")}</span>{" "}
            <span className="text-destructive-foreground">−{data.deletions ?? sum(files, "deletions")}</span>
          </span>
        )}
        <Button aria-label={t("diff.close")} className="ms-auto" onClick={onClose} size="icon-sm" variant="ghost-muted">
          <X />
        </Button>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain" data-slot="diff-files">
        {error && (
          <p className="p-4 text-destructive-foreground text-xs" role="alert">
            {error}
          </p>
        )}
        {!data && !error && (
          <p className="flex items-center gap-2 p-4 text-muted-foreground text-xs" role="status">
            <LoaderCircle className="size-3.5 motion-safe:animate-spin" />
            {t("diff.loading")}
          </p>
        )}
        {data?.unread && <p className="px-4 pt-3 text-warning-foreground text-xs">{t("diff.unread")}</p>}
        {data && !files.length && !data.unread && <p className="p-6 text-center text-muted-foreground text-sm">{t("diff.none")}</p>}
        {files.map((f) => (
          <FileDiffView file={f} key={f.path} onComment={onComment} />
        ))}
        {!!data?.more && <p className="p-4 text-muted-foreground text-xs">{t("diff.more", { n: data.more })}</p>}
      </div>
    </aside>
  );
}

function sum(files: FileChange[], k: "additions" | "deletions") {
  return files.reduce((n, f) => n + f[k], 0);
}

function Tab({ on, disabled, onClick, text }: { on: boolean; disabled?: boolean; onClick: () => void; text: string }) {
  return (
    <button
      aria-selected={on}
      className="rounded px-2 py-1 font-medium text-muted-foreground disabled:opacity-50 aria-selected:bg-background aria-selected:text-foreground aria-selected:shadow-xs"
      disabled={disabled}
      onClick={onClick}
      role="tab"
      type="button"
    >
      {text}
    </button>
  );
}

function FileDiffView({ file, onComment }: { file: FileChange; onComment?: (text: string) => Promise<void> }) {
  const [open, setOpen] = useState(true);
  const [commenting, setCommenting] = useState<Commenting | null>(null);
  const themeType = useTheme();
  const annotations: DiffLineAnnotation<Commenting>[] = commenting ? [{ side: commenting.side, lineNumber: commenting.line, metadata: commenting }] : [];
  const selected: SelectedLineRange | null = commenting ? { start: commenting.line, end: commenting.line, side: commenting.side } : null;
  return (
    <section className="border-b" data-path={file.path} data-slot="diff-file">
      <button className="sticky top-0 z-10 flex w-full items-center gap-2 bg-background px-3 py-2 text-left text-xs hover:bg-muted" onClick={() => setOpen(!open)} type="button">
        {open ? <ChevronDown className="size-3.5 shrink-0" /> : <ChevronRight className="size-3.5 shrink-0" />}
        <span className="min-w-0 truncate font-mono" title={file.path}>
          {file.previous ? `${file.previous} → ${file.path}` : file.path}
        </span>
        <span className="ms-auto shrink-0 tabular-nums">
          <span className="text-success-foreground">+{file.additions}</span> <span className="text-destructive-foreground">−{file.deletions}</span>
        </span>
      </button>
      {open &&
        (file.patch ? (
          <PatchDiff<Commenting>
            lineAnnotations={annotations}
            options={{
              diffStyle: "unified",
              disableFileHeader: true,
              enableGutterUtility: !!onComment,
              lineHoverHighlight: "both",
              onGutterUtilityClick: (range) => setCommenting({ path: file.path, line: range.end, side: range.side === "deletions" ? "deletions" : "additions" }),
              overflow: "wrap",
              theme: { dark: "github-dark", light: "github-light" },
              themeType,
              unsafeCSS: matchKamar,
            }}
            patch={fullPatch(file)}
            renderAnnotation={(a) =>
              a.metadata && onComment ? (
                <CommentBox at={a.metadata} onCancel={() => setCommenting(null)} onSend={(text) => onComment(text).then(() => setCommenting(null))} />
              ) : null
            }
            selectedLines={selected}
          />
        ) : (
          <p className="px-4 pb-3 text-muted-foreground text-xs">{t("diff.noPatch")}</p>
        ))}
    </section>
  );
}

function CommentBox({ at, onCancel, onSend }: { at: Commenting; onCancel: () => void; onSend: (text: string) => Promise<void> }) {
  const [text, setText] = useState("");
  const [sending, setSending] = useState(false);
  const [failed, setFailed] = useState("");
  const send = () => {
    if (!text.trim() || sending) return;
    setSending(true);
    setFailed("");
    onSend(commentText(at.path, at.line, at.side, text)).catch((e: Error) => {
      setSending(false);
      setFailed(e.message);
    });
  };
  return (
    <div className="m-2 flex flex-col gap-2 rounded-lg border bg-card p-2 font-sans" data-slot="line-comment">
      <textarea
        aria-label={t("diff.comment", { path: at.path, line: at.line })}
        autoFocus
        className="min-h-16 w-full resize-y rounded-md bg-transparent px-2 py-1.5 text-sm outline-none placeholder:text-muted-foreground"
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) send();
          if (e.key === "Escape") onCancel();
        }}
        placeholder={t("diff.commentPlaceholder")}
        value={text}
      />
      {failed && (
        <p className="text-destructive-foreground text-xs" role="alert">
          {failed}
        </p>
      )}
      <div className="flex justify-end gap-2">
        <Button onClick={onCancel} size="sm" variant="ghost-muted">
          {t("diff.cancel")}
        </Button>
        <Button disabled={!text.trim() || sending} onClick={send} size="sm">
          {sending && <LoaderCircle className="motion-safe:animate-spin" />}
          {t("diff.send")}
        </Button>
      </div>
    </div>
  );
}

const opening = "kamar:open-panel";

// openPanel shows a task or a pull request of kamar in the right panel of the conversation on screen.
export function openPanel(source: PanelSource) {
  window.dispatchEvent(new CustomEvent<PanelSource>(opening, { detail: source }));
}

// usePanelOpener lets openPanel open what it is given in this conversation's panel.
export function usePanelOpener(open: (s: PanelSource) => void) {
  useEffect(() => {
    const listen = (e: Event) => open((e as CustomEvent<PanelSource>).detail);
    window.addEventListener(opening, listen);
    return () => window.removeEventListener(opening, listen);
  }, [open]);
}
