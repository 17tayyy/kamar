import type { DiffLineAnnotation, SelectedLineRange } from "@pierre/diffs";
import { PatchDiff } from "@pierre/diffs/react";
import { ChevronDown, ChevronRight, LoaderCircle, SquareArrowOutUpRight, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { changesPath, commentText, foldedAtFirst, fullPatch, lineText, type ChangedTurn, type ChangesReply, type FileChange, type PanelSource } from "~/chat/changes";
import { Button } from "~/components/ui/button";
import { Hint } from "~/components/ui/tooltip";
import { Menu, MenuPopup, MenuRadioGroup, MenuRadioItem, MenuTrigger } from "~/components/ui/menu";
import { useData } from "~/data/api";
import { locale, t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { useTheme } from "~/theme";
import { globs } from "~/work/glob";

// matchKamar has the diff take the background and the monospace font of the page around it.
const matchKamar = ":host, * { --diffs-light-bg: var(--background) !important; --diffs-dark-bg: var(--background) !important; --diffs-font-family: var(--font-mono) !important; }";

type Commenting = { path: string; line: number; side: "additions" | "deletions"; code?: string };

// rightPanel is the place of the right panel of a conversation, beside the thread when the conversation is wide and
// over it when it is narrow, on a small screen or beside another conversation: a diff or a page its agent published
// takes it, one at a time. The conversation's box is the container it measures, for where it goes and how wide it is,
// so that beside it the thread keeps more than half the box.
export const rightPanel =
  "flex min-h-0 w-[min(46rem,45cqw)] shrink-0 flex-col border-l bg-background @max-4xl:absolute @max-4xl:inset-y-0 @max-4xl:right-0 @max-4xl:z-20 @max-4xl:w-full @max-4xl:shadow-lg";

// besideThread says a conversation's box has room for its right panel beside the thread, as rightPanel measures it.
export const besideThread = (box: HTMLElement | null) => (box?.clientWidth || 0) >= 56 * 16;

// DiffPanel is the right panel of a conversation: the diffs of what a turn, the whole conversation, a task or a pull
// request changed, where a line takes a comment that goes to the conversation as a message. turns are the
// conversation's turns that changed files, the latest first.
export function DiffPanel({
  source,
  turns,
  onSource,
  onClose,
  onComment,
  beside,
  openIn,
}: {
  source: PanelSource;
  turns: ChangedTurn[];
  onSource: (s: PanelSource) => void;
  onClose: () => void;
  onComment?: (text: string) => Promise<void>;
  // beside says the conversation is shown beside another, whose button that closes the split takes the top right.
  beside?: boolean;
  // openIn is the address that opens a file of the worktree in the user's editor, when it is on one of their computers.
  openIn?: (path: string, line?: number) => string;
}) {
  const latest = turns[0]?.seq || 0;
  // A turn before the latest is named in a comment on it, as its lines may have moved since.
  const before = source.kind === "turn" && source.seq && source.seq !== latest ? turns.find((x) => x.seq === source.seq)?.n : undefined;
  const shown = source.kind === "turn" && !source.seq ? { ...source, seq: latest } : source;
  const path = shown.kind === "turn" && !shown.seq ? null : changesPath(shown);
  const { data, error } = useData<ChangesReply>(path);
  const files = path ? data?.files || [] : [];
  const inChat = source.kind === "turn" || source.kind === "chat";
  const chat = inChat ? source.chat : "";
  const generated = useMemo(() => globs(data?.generated || []), [(data?.generated || []).join("\n")]);
  return (
    <aside aria-label={t("diff.panel")} className={rightPanel} data-slot="diff-panel">
      <header className={cn("flex h-12 shrink-0 items-center gap-2 border-b px-3", beside && "pe-12")}>
        {inChat ? (
          <div className="flex items-center gap-0.5 rounded-md bg-muted p-0.5 text-xs" role="tablist">
            <Tab on={source.kind === "turn"} onClick={() => source.kind !== "turn" && onSource({ kind: "turn", chat, seq: 0 })} text={t("diff.turn")} />
            <Tab on={source.kind === "chat"} onClick={() => onSource({ kind: "chat", chat })} text={t("diff.chat")} />
          </div>
        ) : null}
        {source.kind === "turn" && turns.length > 0 && <TurnPicker onPick={(seq) => onSource({ kind: "turn", chat, seq })} seq={source.seq} turns={turns} />}
        {inChat ? null : (
          <span className="truncate font-medium text-sm">
            {source.kind === "task" ? t("diff.task", { id: source.id }) : t("diff.pull", { repo: source.repo, number: source.number })}
          </span>
        )}
        {path && data && files.length > 0 && (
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
        {path && !data && !error && (
          <p className="flex items-center gap-2 p-4 text-muted-foreground text-xs" role="status">
            <LoaderCircle className="size-3.5 motion-safe:animate-spin" />
            {t("diff.loading")}
          </p>
        )}
        {path && data?.unread && <p className="px-4 pt-3 text-warning-foreground text-xs">{t("diff.unread")}</p>}
        {(!path || (data && !files.length && !data.unread)) && <p className="p-6 text-center text-muted-foreground text-sm">{t("diff.none")}</p>}
        {files.map((f) => (
          <FileDiffView
            file={f}
            folded={foldedAtFirst(f, generated, data?.fold_lines ?? 0)}
            key={path + " " + f.path}
            onComment={onComment}
            openIn={openIn}
            source={shown}
            turn={before}
          />
        ))}
        {path && !!data?.more && <p className="p-4 text-muted-foreground text-xs">{t("diff.more", { n: data.more })}</p>}
      </div>
    </aside>
  );
}

function sum(files: FileChange[], k: "additions" | "deletions") {
  return files.reduce((n, f) => n + f[k], 0);
}

function Tab({ on, onClick, text }: { on: boolean; onClick: () => void; text: string }) {
  return (
    <button
      aria-selected={on}
      className="rounded px-2 py-1 font-medium text-muted-foreground aria-selected:bg-background aria-selected:text-foreground aria-selected:shadow-xs"
      onClick={onClick}
      role="tab"
      type="button"
    >
      {text}
    </button>
  );
}

// TurnPicker picks which turn the panel shows: the latest, which goes on to each new one, or any that changed files.
function TurnPicker({ turns, seq, onPick }: { turns: ChangedTurn[]; seq: number; onPick: (seq: number) => void }) {
  const picked = turns.find((x) => x.seq === seq);
  return (
    <Menu>
      <MenuTrigger aria-label={t("diff.pickTurn")} render={<Button className="gap-1 px-2" size="sm" variant="ghost-muted" />}>
        {picked ? t("diff.turnN", { n: picked.n }) : t("diff.latest")}
        <ChevronDown className="size-3.5" />
      </MenuTrigger>
      <MenuPopup align="start">
        <MenuRadioGroup onValueChange={(v: string) => onPick(Number(v))} value={String(picked ? seq : 0)}>
          <MenuRadioItem value="0">{t("diff.latestFollows")}</MenuRadioItem>
          {turns.map((x) => (
            <MenuRadioItem className="max-w-96" key={x.seq} value={String(x.seq)}>
              <span className="shrink-0">{t("diff.turnN", { n: x.n })}</span>
              <span className="min-w-0 truncate text-muted-foreground" title={x.said}>
                {x.said || clock(x.at)}
              </span>
              <span className="ms-auto shrink-0 ps-3 text-muted-foreground tabular-nums">{tn("diff.files", x.files)}</span>
            </MenuRadioItem>
          ))}
        </MenuRadioGroup>
      </MenuPopup>
    </Menu>
  );
}

// clock is the time of day something happened, for a turn the agent started by itself, which no message names.
function clock(at: string): string {
  const when = new Date(at);
  return Number.isNaN(when.getTime()) ? "" : when.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });
}

function FileDiffView({
  file,
  folded,
  source,
  turn,
  onComment,
  openIn,
}: {
  file: FileChange;
  folded: "generated" | "long" | "";
  source: PanelSource;
  // turn is the number of the turn the diff is of, when it is one before the latest.
  turn?: number;
  onComment?: (text: string) => Promise<void>;
  openIn?: (path: string, line?: number) => string;
}) {
  const [open, setOpen] = useState(!folded);
  const [commenting, setCommenting] = useState<Commenting | null>(null);
  const themeType = useTheme();
  const annotations: DiffLineAnnotation<Commenting>[] = commenting ? [{ side: commenting.side, lineNumber: commenting.line, metadata: commenting }] : [];
  const selected: SelectedLineRange | null = commenting ? { start: commenting.line, end: commenting.line, side: commenting.side } : null;
  return (
    <section className="border-b" data-path={file.path} data-slot="diff-file">
      <div className="sticky top-0 z-10 flex items-center bg-background hover:bg-muted">
        <button className="flex min-w-0 flex-1 items-center gap-2 px-3 py-2 text-left text-xs" onClick={() => setOpen(!open)} type="button">
          {open ? <ChevronDown className="size-3.5 shrink-0" /> : <ChevronRight className="size-3.5 shrink-0" />}
          <span className="min-w-0 truncate font-mono" title={file.path}>
            {file.previous ? `${file.previous} → ${file.path}` : file.path}
          </span>
          {folded && !open && <span className="shrink-0 text-muted-foreground">{folded === "generated" ? t("diff.isGenerated") : t("diff.long")}</span>}
          <span className="ms-auto shrink-0 tabular-nums">
            <span className="text-success-foreground">+{file.additions}</span> <span className="text-destructive-foreground">−{file.deletions}</span>
          </span>
        </button>
        {openIn && file.status !== "deleted" && (
          <Hint label={t("git.openInEditor", { editor: "" }).trim()}>
            <a
              aria-label={t("git.openInEditor", { editor: file.path })}
              className="me-2 flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground"
              data-editor-link
              href={openIn(file.path)}
            >
              <SquareArrowOutUpRight className="size-3.5" />
            </a>
          </Hint>
        )}
      </div>
      {open &&
        (file.patch ? (
          <PatchDiff<Commenting>
            lineAnnotations={annotations}
            options={{
              diffStyle: "unified",
              disableFileHeader: true,
              enableGutterUtility: !!onComment,
              lineHoverHighlight: "both",
              onGutterUtilityClick: (range) => {
                const side = range.side === "deletions" ? "deletions" : "additions";
                setCommenting({ path: file.path, line: range.end, side, code: lineText(file.patch || "", range.end, side) });
              },
              overflow: "wrap",
              theme: { dark: "github-dark", light: "github-light" },
              themeType,
              unsafeCSS: matchKamar,
            }}
            patch={fullPatch(file)}
            renderAnnotation={(a) =>
              a.metadata && onComment ? (
                <CommentBox at={a.metadata} source={source} turn={turn} onCancel={() => setCommenting(null)} onSend={(text) => onComment(text).then(() => setCommenting(null))} />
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

function CommentBox({ at, source, turn, onCancel, onSend }: { at: Commenting; source: PanelSource; turn?: number; onCancel: () => void; onSend: (text: string) => Promise<void> }) {
  const [text, setText] = useState("");
  const [sending, setSending] = useState(false);
  const [failed, setFailed] = useState("");
  const send = () => {
    if (!text.trim() || sending) return;
    setSending(true);
    setFailed("");
    onSend(commentText(at.path, at.line, at.side, text, { source, turn, code: at.code })).catch((e: Error) => {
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
