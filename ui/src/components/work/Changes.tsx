import {
  Check,
  ChevronRight,
  ChevronsDownUp,
  ChevronsUpDown,
  Columns2,
  ExternalLink,
  FileCode2,
  GitCommitHorizontal,
  MessageSquarePlus,
  Rows2,
  Search,
  Send,
  Trash2,
} from "lucide-react";
import { Empty } from "~/components/work/Empty";
import { createContext, Fragment, memo, startTransition, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, useData } from "~/data/api";
import { ago } from "~/work/format";
import { t, tn } from "~/i18n";
import { globs } from "~/work/glob";
import { highlight, langOf } from "~/components/work/highlight";
import { Skeleton } from "~/components/work/Skeleton";
import { toast } from "~/components/Toast";
import { Button, buttonVariants } from "~/components/ui/button";
import { cn } from "~/lib/utils";
import { pullIn } from "~/work/pull";

// What a pull request changes, as a code review app shows it: the files in a tree, each with its diff, unified or
// side by side, the ones the user has looked at marked as viewed until a new commit comes, and its commits.

export interface Patch {
  path: string;
  previous?: string;
  status: string;
  additions: number;
  deletions: number;
  patch?: string;
  // touched is when the file was last written, in the changes of a task that runs.
  touched?: string;
}

export interface Commit {
  sha: string;
  message: string;
  author: string;
  date: string;
}

export interface Line {
  op: "same" | "added" | "removed" | "hunk";
  text: string;
  left?: number;
  right?: number;
}

// lines reads a unified diff's hunks into lines with the numbers they have on each side.
export function lines(patch: string): Line[] {
  const out: Line[] = [];
  let left = 0;
  let right = 0;
  for (const raw of patch.split("\n")) {
    const m = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)$/.exec(raw);
    if (m) {
      left = +m[1];
      right = +m[2];
      out.push({ op: "hunk", text: raw });
      continue;
    }
    if (raw.startsWith("\\")) continue;
    const c = raw[0];
    const text = raw.slice(1);
    if (c === "+") out.push({ op: "added", text, right: right++ });
    else if (c === "-") out.push({ op: "removed", text, left: left++ });
    else out.push({ op: "same", text, left: left++, right: right++ });
  }
  return out;
}

interface Row {
  left?: Line;
  right?: Line;
  hunk?: string;
}

// split pairs each run of removed lines with the added lines that replaced it, for a side by side view.
function split(ls: Line[]): Row[] {
  const rows: Row[] = [];
  for (let i = 0; i < ls.length;) {
    const l = ls[i];
    if (l.op === "hunk") {
      rows.push({ hunk: l.text });
      i++;
      continue;
    }
    if (l.op === "same") {
      rows.push({ left: l, right: l });
      i++;
      continue;
    }
    const del: Line[] = [];
    const add: Line[] = [];
    while (i < ls.length && (ls[i].op === "removed" || ls[i].op === "added")) {
      (ls[i].op === "removed" ? del : add).push(ls[i]);
      i++;
    }
    for (let j = 0; j < Math.max(del.length, add.length); j++) rows.push({ left: del[j], right: add[j] });
  }
  return rows;
}

function anchor(path: string) {
  return "f-" + path.replace(/[^a-zA-Z0-9]+/g, "-");
}

// A review is comments on lines of a change, gathered as the user reads it and sent together to the agent that made
// it, as a new round.
export interface LineComment {
  id: string;
  path: string;
  side: "new" | "old";
  line: number;
  code: string;
  text: string;
}

export interface Review {
  // key is where the comments wait, in this browser, until they are sent.
  key: string;
  send: (text: string) => Promise<unknown>;
  // cannot says why the comments cannot go to the agent now, if they cannot.
  cannot?: string;
}

interface ReviewState {
  comments: LineComment[];
  // at is the comments by the line they are on.
  at: Map<string, LineComment[]>;
  editing: string | null;
  edit: (at: string | null) => void;
  add: (c: Omit<LineComment, "id">) => void;
  remove: (id: string) => void;
}

const ReviewContext = createContext<ReviewState | null>(null);

const lineKey = (path: string, side: "new" | "old", line: number) => `${path}|${side}|${line}`;

// sideOf is the side and number a line is commented on: the new file's, unless it was removed.
function sideOf(l: Line): ["new" | "old", number] | null {
  if (l.op === "removed") return l.left ? ["old", l.left] : null;
  return l.right ? ["new", l.right] : null;
}

function readComments(key: string): LineComment[] {
  try {
    return JSON.parse(localStorage.getItem("kamar:review:" + key) || "[]");
  } catch {
    return [];
  }
}

// compose writes the comments as one message for the agent, in the order of the files and lines.
function compose(comments: LineComment[], general: string): string {
  const sorted = [...comments].sort((a, b) => a.path.localeCompare(b.path) || a.line - b.line);
  const parts = sorted.map(
    (c) => `- ${c.path}:${c.line}${c.side === "old" ? " " + t("review.removedLine") : ""}\n  > ${c.code.trim() || "…"}\n  ${c.text.trim().replace(/\n/g, "\n  ")}`,
  );
  return [t("review.intro"), ...parts, general.trim()].filter(Boolean).join("\n\n");
}

function CommentEditor({ onSave, onCancel }: { onSave: (text: string) => void; onCancel: () => void }) {
  const [text, setText] = useState("");
  return (
    <div className="[&_textarea]:w-full [&_textarea]:resize-y [&_textarea]:text-sm">
      <textarea
        className="h-8 w-full min-w-0 rounded-lg border border-input bg-popover px-2.5 text-sm outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
        autoFocus
        rows={3}
        value={text}
        placeholder={t("review.placeholder")}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && text.trim()) onSave(text);
          if (e.key === "Escape") onCancel();
        }}
      />
      <div className="flex justify-end gap-1.5 mt-1.5">
        <Button variant="ghost-muted" onClick={onCancel}>
          {t("common.cancel")}
        </Button>
        <Button disabled={!text.trim()} onClick={() => onSave(text)}>
          {t("review.comment")}
        </Button>
      </div>
    </div>
  );
}

// Thread is what is said on a line, and the editor when the user is writing there.
function Thread({ path, side, line, code, cols }: { path: string; side: "new" | "old"; line: number; code: string; cols: number }) {
  const review = useContext(ReviewContext);
  if (!review) return null;
  const at = lineKey(path, side, line);
  const here = review.at.get(at) || [];
  if (!here.length && review.editing !== at) return null;
  return (
    <tr>
      <td colSpan={cols}>
        {here.map((c) => (
          <div className="flex items-start gap-2 px-2.5 py-2 rounded-lg bg-popover border text-sm leading-normal" key={c.id}>
            <span className="flex-1 whitespace-pre-wrap">{c.text}</span>
            <Button variant="ghost-muted" size="icon-sm" onClick={() => review.remove(c.id)} title={t("review.delete")} aria-label={t("review.delete")}>
              <Trash2 size={12} />
            </Button>
          </div>
        ))}
        {review.editing === at && (
          <CommentEditor
            onCancel={() => review.edit(null)}
            onSave={(text) => {
              review.add({ path, side, line, code, text });
              review.edit(null);
            }}
          />
        )}
      </td>
    </tr>
  );
}

// AddButton opens the editor on a line, shown as the pointer passes over it.
function AddButton({ path, l }: { path: string; l: Line }) {
  const review = useContext(ReviewContext);
  const side = sideOf(l);
  if (!review || !side) return null;
  return (
    <button
      className="absolute top-[1px] left-[-10px] pointer-coarse:left-0 grid [place-items:center] w-4.5 h-4.5 p-0 border-0 rounded-md bg-warning-foreground text-primary-foreground opacity-0 cursor-pointer focus-visible:opacity-100 pointer-coarse:opacity-55"
      onClick={() => review.edit(lineKey(path, side[0], side[1]))}
      title={t("review.add")}
      aria-label={t("review.add")}
    >
      <MessageSquarePlus size={12} />
    </button>
  );
}

// A diff is drawn in blocks of lines: first those near the screen, then the rest one at a time while the browser is
// idle, so that its search finds every line in the end. A block once drawn stays, and the browser neither lays out nor
// paints it while it is off screen; before it is drawn, it is an empty box of the height its lines will take.
const BLOCK = 40;
const ROW = 18.6;
const CHAR = 7.2;

export interface Near {
  watch: (el: Element, show: () => void) => () => void;
}

const NearContext = createContext<Near | null>(null);

// WrapContext is how many characters fit in a line of code before it wraps, side by side and not.
const WrapContext = createContext({ unified: 120, split: 60 });

function chunks<T>(xs: T[]): T[][] {
  const out: T[][] = [];
  for (let i = 0; i < xs.length; i += BLOCK) out.push(xs.slice(i, i + BLOCK));
  return out;
}

// tall is about the height lines of code take, wrapped at so many characters.
function tall(texts: string[], wrap: number): number {
  let rows = 0;
  for (const t of texts) rows += Math.max(1, Math.ceil((t.length + 2) / Math.max(wrap, 10)));
  return rows * ROW;
}

export function makeNear(root: () => Element | null): Near | null {
  if (typeof IntersectionObserver === "undefined") return null;
  const waiting = new Map<Element, () => void>();
  const idle: (cb: (d: { timeRemaining: () => number }) => void) => void =
    typeof requestIdleCallback === "function" ? (cb) => requestIdleCallback(cb) : (cb) => window.setTimeout(() => cb({ timeRemaining: () => 12 }), 40);
  let io: IntersectionObserver | undefined;
  let pumping = false;
  const show = (el: Element) => {
    const f = waiting.get(el);
    if (!f) return;
    waiting.delete(el);
    io?.unobserve(el);
    f();
  };
  const pump = (d: { timeRemaining: () => number }) => {
    if (d.timeRemaining() > 8) {
      const first = waiting.keys().next();
      if (!first.done) show(first.value);
    }
    if (waiting.size) idle(pump);
    else pumping = false;
  };
  return {
    watch(el, f) {
      io ??= new IntersectionObserver((es) => es.forEach((e) => e.isIntersecting && show(e.target)), { root: root(), rootMargin: "1600px 0px" });
      waiting.set(el, f);
      io.observe(el);
      if (!pumping) {
        pumping = true;
        idle(pump);
      }
      return () => {
        waiting.delete(el);
        io?.unobserve(el);
      };
    },
  };
}

// Lazy is a block of a diff, a table of its own with the same columns as the others, so that drawing one does not lay
// out the rest of the file again.
function Lazy({ estimate, table, cols, children }: { estimate: number; table: string; cols: ReactNode; children: () => ReactNode }) {
  const near = useContext(NearContext);
  const ref = useRef<HTMLDivElement>(null);
  const [drawn, setDrawn] = useState(!near);
  useEffect(() => {
    const el = ref.current;
    if (!near || !el || drawn) return;
    return near.watch(el, () => startTransition(() => setDrawn(true)));
  }, [near, drawn]);
  return (
    <div className={drawn ? "[content-visibility:auto]" : undefined} ref={ref} style={drawn ? { containIntrinsicSize: `auto ${Math.round(estimate)}px` } : { height: estimate }}>
      {drawn && (
        <table className={table}>
          {cols}
          <tbody>{children()}</tbody>
        </table>
      )}
    </div>
  );
}

const UnifiedRows = memo(function UnifiedRows({ ls, path, lang }: { ls: Line[]; path: string; lang: ReturnType<typeof langOf> }) {
  const code = useMemo(() => ls.map((l) => (l.op === "hunk" ? null : highlight(l.text, lang))), [ls, lang]);
  return ls.map((l, i) => {
    if (l.op === "hunk")
      return (
        <tr key={i} className="hunk">
          <td colSpan={3}>{l.text}</td>
        </tr>
      );
    const side = sideOf(l);
    return (
      <Fragment key={i}>
        <tr className={l.op}>
          <td className="num">{l.left ?? ""}</td>
          <td className="num">{l.right ?? ""}</td>
          <td className="code">
            <AddButton path={path} l={l} />
            <span className="sign">{l.op === "added" ? "+" : l.op === "removed" ? "−" : " "}</span>
            {code[i]}
          </td>
        </tr>
        {side && <Thread path={path} side={side[0]} line={side[1]} code={l.text} cols={3} />}
      </Fragment>
    );
  });
});

function UnifiedBlock({ ls, path, lang, cols }: { ls: Line[]; path: string; lang: ReturnType<typeof langOf>; cols: ReactNode }) {
  const wrap = useContext(WrapContext).unified;
  const estimate = useMemo(
    () =>
      tall(
        ls.map((l) => l.text),
        wrap,
      ),
    [ls, wrap],
  );
  return (
    <Lazy estimate={estimate} table="cd-table" cols={cols}>
      {() => <UnifiedRows ls={ls} path={path} lang={lang} />}
    </Lazy>
  );
}

// numWidth is the width of a column of line numbers, for the widest number of the diff.
function numWidth(ls: Line[]): string {
  let most = 0;
  for (const l of ls) most = Math.max(most, l.left || 0, l.right || 0);
  return `calc(${Math.max(String(most).length, 3)}ch + 16px)`;
}

function Unified({ ls, path }: { ls: Line[]; path: string }) {
  const lang = langOf(path);
  const blocks = useMemo(() => chunks(ls), [ls]);
  const cols = useMemo(() => {
    const w = numWidth(ls);
    return (
      <colgroup>
        <col style={{ width: w }} />
        <col style={{ width: w }} />
        <col />
      </colgroup>
    );
  }, [ls]);
  return blocks.map((b, i) => <UnifiedBlock key={i} ls={b} path={path} lang={lang} cols={cols} />);
}

const SplitRows = memo(function SplitRows({ rows, path, lang }: { rows: Row[]; path: string; lang: ReturnType<typeof langOf> }) {
  const code = useMemo(() => rows.map((r) => [r.left ? highlight(r.left.text, lang) : "", r.right ? highlight(r.right.text, lang) : ""]), [rows, lang]);
  return rows.map((r, i) => {
    if (r.hunk)
      return (
        <tr key={i} className="hunk">
          <td colSpan={4}>{r.hunk}</td>
        </tr>
      );
    const left = r.left && r.left.op === "removed" ? r.left : undefined;
    return (
      <Fragment key={i}>
        <tr>
          <td className={cn("num " + (r.left?.op || "blank"))}>{r.left?.left ?? ""}</td>
          <td className={cn("code", r.left ? r.left.op : "blank")}>
            {left && <AddButton path={path} l={left} />}
            {code[i][0]}
          </td>
          <td className={cn("num " + (r.right?.op || "blank"))}>{r.right?.right ?? ""}</td>
          <td className={cn("code", r.right ? r.right.op : "blank")}>
            {r.right && <AddButton path={path} l={r.right} />}
            {code[i][1]}
          </td>
        </tr>
        {left?.left && <Thread path={path} side="old" line={left.left} code={left.text} cols={4} />}
        {r.right?.right && <Thread path={path} side="new" line={r.right.right} code={r.right.text} cols={4} />}
      </Fragment>
    );
  });
});

const splitCols = (
  <colgroup>
    <col style={{ width: 48 }} />
    <col style={{ width: "calc(50% - 48px)" }} />
    <col style={{ width: 48 }} />
    <col style={{ width: "calc(50% - 48px)" }} />
  </colgroup>
);

function SplitBlock({ rows, path, lang }: { rows: Row[]; path: string; lang: ReturnType<typeof langOf> }) {
  const wrap = useContext(WrapContext).split;
  const estimate = useMemo(
    () =>
      tall(
        rows.map((r) => r.hunk || ((r.left?.text.length || 0) > (r.right?.text.length || 0) ? r.left!.text : r.right?.text || "")),
        wrap,
      ),
    [rows, wrap],
  );
  return (
    <Lazy estimate={estimate} table="cd-table" cols={splitCols}>
      {() => <SplitRows rows={rows} path={path} lang={lang} />}
    </Lazy>
  );
}

function Split({ ls, path }: { ls: Line[]; path: string }) {
  const blocks = useMemo(() => chunks(split(ls)), [ls]);
  const lang = langOf(path);
  return blocks.map((b, i) => <SplitBlock key={i} rows={b} path={path} lang={lang} />);
}

// ReviewBar is the comments waiting to go, with a word for the agent besides them, and the button that sends them.
function ReviewBar({ review, state, clear }: { review: Review; state: ReviewState; clear: () => void }) {
  const [general, setGeneral] = useState("");
  const [busy, setBusy] = useState(false);
  if (!state.comments.length) return null;
  async function send() {
    setBusy(true);
    try {
      await review.send(compose(state.comments, general));
      clear();
      setGeneral("");
      toast(t("review.sent"));
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="sticky bottom-3 z-[5] flex items-center gap-2 mx-3 mt-4 mb-3 pr-2 pl-3.5 py-2 rounded-xl bg-popover shadow-lg border max-md:flex-wrap">
      <span className="flex-none text-xs font-medium">{tn("review.count", state.comments.length)}</span>
      <input
        className="h-8 w-full min-w-0 rounded-lg border border-input bg-popover px-2.5 text-sm outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
        value={general}
        placeholder={t("review.general")}
        onChange={(e) => setGeneral(e.target.value)}
      />
      <Button variant="ghost-muted" onClick={clear}>
        {t("review.discard")}
      </Button>
      <Button disabled={busy || !!review.cannot} title={review.cannot} onClick={send}>
        <Send size={13} /> {t("review.send")}
      </Button>
    </div>
  );
}

const statusLetter: Record<string, string> = { added: "A", removed: "D", modified: "M", renamed: "R", copied: "C", changed: "M" };

const FileDiff = memo(function FileDiff({
  f,
  mode,
  open,
  viewed,
  changed,
  fold,
  setOpen,
  onViewed,
  url,
}: {
  f: Patch;
  mode: "unified" | "split";
  open: boolean;
  viewed: boolean;
  changed?: boolean;
  // fold is how many lines the diff may have before it comes folded, 0 for no limit.
  fold: number;
  setOpen: (path: string, open: boolean) => void;
  onViewed: (path: string, v: boolean) => void;
  url?: string;
}) {
  const ls = useMemo(() => lines(f.patch || ""), [f.patch]);
  const print = useMemo(() => fingerprint(f.patch), [f.patch]);
  // A long diff comes folded until the user opens it, also when it grows past fold while a running task is read.
  const [unfolded, setUnfolded] = useState(false);
  const big = fold > 0 && ls.length > fold && !unfolded;
  const onToggle = () => setOpen(f.path, !open);
  return (
    <section className={cn("mb-3 rounded-[9px] bg-popover border [overflow:clip]")} id={anchor(f.path)}>
      <header className="sticky top-12 z-[1] flex items-center gap-2 min-h-9.5 pr-2 pl-1 py-1 border-b text-xs bg-background [background-image:linear-gradient(var(--muted),var(--muted))]">
        <button
          className="inline-flex items-center justify-center w-6 h-6 border-0 rounded-md bg-transparent text-muted-foreground hover:bg-accent/60"
          onClick={onToggle}
          aria-expanded={open}
        >
          <ChevronRight size={13} className={cn("" + (open ? " [transform:rotate(90deg)]" : ""))} />
        </button>
        <span
          className={cn(
            "flex-none w-4 font-mono text-2xs font-medium text-center text-warning-foreground",
            f.status === "added" && "text-success-foreground",
            f.status === "removed" && "text-destructive-foreground",
          )}
        >
          {statusLetter[f.status] || "M"}
        </span>
        <span className="flex-1 min-w-0 overflow-hidden text-ellipsis whitespace-nowrap font-mono text-xs cursor-pointer" onClick={onToggle}>
          {f.previous && f.previous !== f.path && <span className="text-muted-foreground">{f.previous} → </span>}
          {f.path}
        </span>
        {changed && (
          <span className="inline-flex h-5 max-w-full items-center gap-1 truncate rounded-md border px-1.5 font-medium text-2xs text-info-foreground flex-none">
            {t("changes.changedSince")}
          </span>
        )}
        <span className="inline-flex gap-1.5 text-xs tabular-nums">
          {f.additions > 0 && <span className="text-success-foreground">+{f.additions}</span>}
          {f.deletions > 0 && <span className="text-destructive-foreground">−{f.deletions}</span>}
        </span>
        {f.touched && <span className="flex-none text-xs text-muted-foreground">{ago(f.touched)}</span>}
        <label className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md text-muted-foreground text-xs cursor-pointer hover:bg-accent/60">
          <input
            type="checkbox"
            className="inline-grid [place-content:center] w-[15px] h-[15px] flex-none m-0 border border-input rounded-sm bg-card cursor-pointer pointer-events-none opacity-100"
            checked={viewed}
            onChange={(e) => onViewed(f.path, e.target.checked)}
          />{" "}
          {t("changes.viewed")}
        </label>
        {url && (
          <a className={buttonVariants({ variant: "ghost-muted", size: "icon-sm" })} href={url} target="_blank" rel="noreferrer" title="GitHub">
            <ExternalLink size={13} />
          </a>
        )}
      </header>
      {open &&
        (!f.patch ? (
          <p className="m-0 px-4 py-3.5 text-xs text-muted-foreground">
            {f.status === "renamed" && !f.additions && !f.deletions ? t("changes.onlyRenamed") : t("changes.noPatch")}
          </p>
        ) : big ? (
          <button className="block w-full p-3.5 border-0 bg-transparent text-warning-foreground text-xs hover:bg-accent/60" onClick={() => setUnfolded(true)}>
            {t("changes.showBig", { n: ls.length })}
          </button>
        ) : (
          <div className="overflow-x-auto overflow-y-hidden [overscroll-behavior-x:contain] max-md:[overflow-x:clip]" key={print}>
            {mode === "split" ? <Split ls={ls} path={f.path} /> : <Unified ls={ls} path={f.path} />}
          </div>
        ))}
    </section>
  );
});

// fingerprint tells one version of a file's diff from another, for a viewed mark to hold only until the file changes.
function fingerprint(patch?: string): string {
  let h = 5381;
  const p = patch || "";
  for (let i = 0; i < p.length; i++) h = ((h << 5) + h + p.charCodeAt(i)) | 0;
  return (h >>> 0).toString(36) + ":" + p.length;
}

// scroller is the element that scrolls el: the nearest ancestor that scrolls, or the page.
function scroller(el: HTMLElement | null): HTMLElement {
  for (let p = el; p; p = p.parentElement) {
    const o = getComputedStyle(p).overflowY;
    if ((o === "auto" || o === "scroll") && p.scrollHeight > p.clientHeight) return p;
  }
  return (document.scrollingElement as HTMLElement) || document.documentElement;
}

// anchorOf is the first file whose diff shows at the top of what scrolls, and how far from the top it is.
function anchorOf(main: HTMLElement | null): { id: string; top: number } | null {
  if (!main) return null;
  const top = Math.max(scroller(main).getBoundingClientRect().top, 0);
  for (const el of main.querySelectorAll<HTMLElement>("section[id]")) {
    const r = el.getBoundingClientRect();
    if (r.bottom > top) return { id: el.id, top: r.top };
  }
  return null;
}

function readViewed(key: string): Record<string, string | boolean> {
  try {
    return JSON.parse(localStorage.getItem(key) || "{}");
  } catch {
    return {};
  }
}

// ChangesView is a change's files and diffs, with a tree to jump between them, and its commits.
export function ChangesView({
  files: all,
  commits,
  viewedKey,
  commitURL,
  fileURL,
  review,
  bar,
  fold = 600,
  generated = [],
}: {
  files: Patch[];
  commits: Commit[];
  viewedKey: string;
  // fold is how many lines a file's diff may have before it comes folded, 0 for no limit.
  fold?: number;
  // generated are the globs of the files that come closed, such as lockfiles.
  generated?: string[];
  commitURL?: (sha: string) => string;
  fileURL?: string;
  review?: Review;
  // bar is more to choose from on the bar above the diffs, such as which round's changes.
  bar?: React.ReactNode;
}) {
  const [comments, setComments] = useState<LineComment[]>(() => (review ? readComments(review.key) : []));
  const [editing, setEditing] = useState<string | null>(null);
  const saveComments = (next: LineComment[]) => {
    setComments(next);
    if (!review) return;
    try {
      if (next.length) localStorage.setItem("kamar:review:" + review.key, JSON.stringify(next));
      else localStorage.removeItem("kamar:review:" + review.key);
    } catch {
      /* the comments stay for this visit only */
    }
  };
  const hasReview = !!review;
  const reviewState = useMemo<ReviewState | null>(() => {
    if (!hasReview) return null;
    const at = new Map<string, LineComment[]>();
    for (const c of comments) {
      const k = lineKey(c.path, c.side, c.line);
      at.set(k, [...(at.get(k) || []), c]);
    }
    return {
      comments,
      at,
      editing,
      edit: setEditing,
      add: (c) => saveComments([...comments, { ...c, id: Math.random().toString(36).slice(2) }]),
      remove: (id) => saveComments(comments.filter((c) => c.id !== id)),
    };
  }, [hasReview, comments, editing]);
  const [mode, setMode] = useState<"unified" | "split">(() => {
    try {
      return (localStorage.getItem("kamar:diff-mode") as "split") || "unified";
    } catch {
      return "unified";
    }
  });
  // Side by side does not fit a phone.
  const narrow = typeof window !== "undefined" && window.matchMedia("(max-width: 820px)").matches;
  const key = viewedKey;
  // A file stays viewed while its diff is the one the user marked; one that changed since says so.
  const [marks, setViewed] = useState<Record<string, string | boolean>>(() => readViewed(key));
  const prints = useMemo(() => new Map(all.map((f) => [f.path, fingerprint(f.patch)])), [all]);
  const viewed = useMemo(() => Object.fromEntries(all.map((f) => [f.path, marks[f.path] === prints.get(f.path)])), [marks, all, prints]);
  const changedSince = (f: Patch) => typeof marks[f.path] === "string" && marks[f.path] !== prints.get(f.path);
  const [closed, setClosed] = useState<Record<string, boolean>>({});
  const [q, setQ] = useState("");
  const main = useRef<HTMLDivElement>(null);
  const near = useMemo(() => makeNear(() => main.current), []);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const el = main.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(([e]) => setWidth(Math.round(e.contentRect.width / 40) * 40));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const wrap = useMemo(() => (width ? { unified: Math.floor((width - 110) / CHAR), split: Math.floor((width - 130) / 2 / CHAR) } : { unified: 120, split: 60 }), [width]);
  // When the files change under the user, as those of a task that runs do, the file they read stays where it was.
  const shownFiles = useRef(all);
  const kept = useRef<{ id: string; top: number } | null>(null);
  if (shownFiles.current !== all) {
    shownFiles.current = all;
    kept.current = anchorOf(main.current);
  }
  useLayoutEffect(() => {
    const a = kept.current;
    kept.current = null;
    const el = a && document.getElementById(a.id);
    if (!a || !el || !main.current) return;
    const moved = el.getBoundingClientRect().top - a.top;
    if (moved) scroller(main.current).scrollTop += moved;
  }, [all]);
  useEffect(() => setViewed(readViewed(key)), [key]);
  useEffect(() => {
    try {
      localStorage.setItem("kamar:diff-mode", mode);
    } catch {
      /* the choice just does not stay */
    }
  }, [mode]);
  const data = { files: all, commits };
  const files = data.files.filter((f) => !q || f.path.toLowerCase().includes(q.toLowerCase()));
  const closedByDefault = useMemo(() => globs(generated), [generated.join("\n")]);
  const isOpen = (f: Patch) => (f.path in closed ? !closed[f.path] : !(viewed[f.path] || closedByDefault(f.path)));
  const now = useRef({ marks, prints, key });
  now.current = { marks, prints, key };
  const mark = useCallback((path: string, v: boolean) => {
    const { marks, prints, key } = now.current;
    const next = { ...marks, [path]: prints.get(path) ?? fingerprint() };
    if (!v) delete next[path];
    setViewed(next);
    if (v) setClosed((c) => ({ ...c, [path]: true }));
    try {
      localStorage.setItem(key, JSON.stringify(next));
    } catch {
      /* viewed marks stay for this visit only */
    }
  }, []);
  const setOpen = useCallback((path: string, open: boolean) => setClosed((c) => ({ ...c, [path]: !open })), []);
  const seen = data.files.filter((f) => viewed[f.path]).length;
  // go jumps to a file at once, and again once the blocks around it have drawn and taken their real heights.
  const go = (path: string) => {
    setClosed({ ...closed, [path]: false });
    const to = () => document.getElementById(anchor(path))?.scrollIntoView({ block: "start" });
    window.setTimeout(to, 0);
    window.setTimeout(to, 150);
  };
  if (!all.length && !bar)
    return (
      <div className="grid flex-1 [place-items:center]">
        <Empty title={t("changes.nothingYet")} />
      </div>
    );
  return (
    <ReviewContext.Provider value={reviewState}>
      <NearContext.Provider value={near}>
        <WrapContext.Provider value={wrap}>
          <div className={cn("grid [grid-template-columns:280px_minmax(0,_1fr)] flex-1 min-h-0 max-md:[grid-template-columns:minmax(0,_1fr)] max-md:h-full")}>
            <aside className="flex flex-col min-h-0 overflow-y-auto px-2 pt-2.5 pb-6 border-r [&_ul]:m-0 [&_ul]:p-0 [&_ul]:list-none max-md:hidden">
              <label className="flex items-center gap-[7px] h-7.5 mx-0.5 mt-0 mb-2 px-2.5 py-0 rounded-md border [&_input]:flex-1 [&_input]:min-w-0 [&_input]:border-0 [&_input]:bg-transparent [&_input]:text-foreground [&_input]:text-xs">
                <Search size={13} className="text-muted-foreground" />
                <input data-passing="" placeholder={t("changes.find")} value={q} onChange={(e) => setQ(e.target.value)} />
              </label>
              <div className="flex items-center gap-2 mx-1 mt-0 mb-2 text-xs text-muted-foreground">
                {t("changes.progress", { n: seen, of: data.files.length })}
                <span className="flex-1 h-1 rounded-[2px] bg-accent/60 overflow-hidden [&_span]:block [&_span]:h-full [&_span]:bg-success-foreground">
                  <span style={{ width: (data.files.length ? (seen / data.files.length) * 100 : 0) + "%" }} />
                </span>
              </div>
              <ul>
                {files.map((f) => {
                  const i = f.path.lastIndexOf("/");
                  return (
                    <li key={f.path}>
                      <button
                        onClick={() => go(f.path)}
                        className={cn("flex h-7 w-full cursor-pointer items-center gap-1.5 rounded-md px-2 text-left text-xs hover:bg-accent/60", viewed[f.path] && "opacity-60")}
                        title={changedSince(f) ? t("changes.changedSince") : f.path}
                      >
                        {viewed[f.path] ? (
                          <Check size={12} className="text-success-foreground" />
                        ) : changedSince(f) ? (
                          <span className="w-[7px] h-[7px] mx-[2.5px] my-0 rounded-full bg-info-foreground flex-none" />
                        ) : (
                          <FileCode2 size={12} className="text-muted-foreground" />
                        )}
                        <span className="text-muted-foreground flex-none max-w-[60%] overflow-hidden text-ellipsis whitespace-nowrap">{f.path.slice(i + 1)}</span>
                        {i > 0 && (
                          <span className="flex-1 min-w-0 overflow-hidden text-ellipsis whitespace-nowrap [direction:rtl] text-left text-2xs text-muted-foreground">
                            {f.path.slice(0, i)}
                          </span>
                        )}
                        <span
                          className={cn(
                            "flex-none w-4 font-mono text-2xs font-medium text-center text-warning-foreground",
                            f.status === "added" && "text-success-foreground",
                            f.status === "removed" && "text-destructive-foreground",
                          )}
                        >
                          {statusLetter[f.status] || "M"}
                        </span>
                      </button>
                    </li>
                  );
                })}
              </ul>
              {data.commits.length > 0 && (
                <div className="mt-4 pt-2.5 border-t">
                  <div className="flex items-center gap-1.5 mx-1.5 mt-0 mb-1.5 text-muted-foreground text-xs font-medium">
                    <GitCommitHorizontal size={13} /> {t("changes.commits")} <span className="text-muted-foreground">{data.commits.length}</span>
                  </div>
                  {data.commits.map((c) => (
                    <a
                      key={c.sha}
                      className="grid [grid-template-columns:auto_minmax(0,_1fr)] gap-y-[1px] gap-x-2 px-2 py-[5px] rounded-md text-foreground text-xs no-underline hover:bg-accent/60"
                      href={commitURL ? commitURL(c.sha) : undefined}
                      target="_blank"
                      rel="noreferrer"
                      title={c.message}
                    >
                      <span className="font-mono text-[0.92em] text-muted-foreground">{c.sha.slice(0, 7)}</span>
                      <span className="overflow-hidden text-ellipsis whitespace-nowrap">{c.message.split("\n")[0]}</span>
                      <span className="text-muted-foreground flex items-center gap-1.5 [grid-column:2] text-2xs">
                        {c.author} · {ago(c.date)}
                      </span>
                    </a>
                  ))}
                </div>
              )}
            </aside>
            <div className="min-w-0 overflow-y-auto px-4.5 pt-0 pb-15 max-md:px-2.5 max-md:pt-0 max-md:pb-10" ref={main}>
              <div className="sticky top-0 z-[2] flex items-center gap-1.5 px-0 py-2.5 bg-background">
                {bar}
                <div
                  className="flex items-center gap-0.5 rounded-lg bg-muted p-0.5 [&_button]:flex [&_button]:h-7 [&_button]:min-w-7 [&_button]:cursor-pointer [&_button]:items-center [&_button]:justify-center [&_button]:gap-1.5 [&_button]:rounded-md [&_button]:px-2 [&_button]:text-muted-foreground [&_button]:text-xs [&_button]:whitespace-nowrap [&_button[aria-pressed=true]]:bg-popover [&_button[aria-pressed=true]]:text-foreground [&_button[aria-pressed=true]]:shadow-xs max-md:hidden"
                  role="group"
                  aria-label={t("changes.view")}
                >
                  <button aria-pressed={mode === "unified"} onClick={() => setMode("unified")}>
                    <Rows2 size={13} /> {t("changes.unified")}
                  </button>
                  <button aria-pressed={mode === "split"} onClick={() => setMode("split")}>
                    <Columns2 size={13} /> {t("changes.split")}
                  </button>
                </div>
                <Button variant="ghost-muted" title={t("changes.openAll")} onClick={() => setClosed(Object.fromEntries(data.files.map((f) => [f.path, false])))}>
                  <ChevronsUpDown size={13} /> <span className="max-md:hidden">{t("changes.openAll")}</span>
                </Button>
                <Button variant="ghost-muted" title={t("changes.closeAll")} onClick={() => setClosed(Object.fromEntries(data.files.map((f) => [f.path, true])))}>
                  <ChevronsDownUp size={13} /> <span className="max-md:hidden">{t("changes.closeAll")}</span>
                </Button>
              </div>
              {files.map((f) => (
                <FileDiff
                  key={f.path}
                  f={f}
                  mode={narrow ? "unified" : mode}
                  open={isOpen(f)}
                  viewed={!!viewed[f.path]}
                  changed={changedSince(f)}
                  fold={fold}
                  setOpen={setOpen}
                  onViewed={mark}
                  url={fileURL}
                />
              ))}
              {files.length === 0 && <p className="text-muted-foreground m-0 px-4 py-3.5 text-xs">{all.length || q ? t("changes.none") : t("changes.nothingYet")}</p>}
              {review && reviewState && <ReviewBar review={review} state={reviewState} clear={() => saveComments([])} />}
            </div>
          </div>
        </WrapContext.Provider>
      </NearContext.Provider>
    </ReviewContext.Provider>
  );
}

// Changes is a pull request's files and diffs, read from GitHub when the user opens them.
export function Changes({ repo, number, url }: { repo: string; number: string; head?: string; url: string }) {
  const { data, error } = useData<{ files: Patch[]; commits: Commit[]; fold_lines?: number; generated?: string[] }>(`/pulls/${repo}/${number}/changes`);
  if (error)
    return (
      <div className="rounded-lg border border-destructive/24 bg-destructive/6 px-3 py-2 text-destructive-foreground text-sm wrap-anywhere" style={{ margin: 18 }}>
        {t("common.error", { why: error })}
      </div>
    );
  if (!data)
    return (
      <div className="p-6 max-md:h-full">
        <Skeleton rows={10} />
      </div>
    );
  return (
    <ChangesView
      files={data.files}
      commits={data.commits}
      viewedKey={`kamar:viewed:${repo}#${number}`}
      fold={data.fold_lines}
      generated={data.generated}
      commitURL={(sha) => `${pullIn(url)?.home}/commit/${sha}`}
      fileURL={`${url}/files`}
    />
  );
}

// LiveTag says the changes are those of a task that runs, as its computer last looked, a moment ago; or, when it has
// not looked for a while, that nothing came from it since. It counts by the server's clock, which seen and now are.
function LiveTag({ seen, now, every }: { seen: string; now: string; every: number }) {
  const [, tick] = useState(0);
  const skew = useMemo(() => Date.now() - new Date(now).getTime(), [now]);
  useEffect(() => {
    const timer = window.setInterval(() => tick((n) => n + 1), 1000);
    return () => window.clearInterval(timer);
  }, []);
  const at = new Date(seen).getTime();
  const s = Math.max(0, Math.round((Date.now() - skew - at) / 1000));
  const stale = s > Math.max(3 * every, 30);
  const when = new Date(at + skew).toISOString();
  return (
    <span className={cn("inline-flex items-center gap-[7px] text-muted-foreground text-xs tabular-nums")} title={new Date(at + skew).toLocaleString()}>
      <span className={cn("w-[7px] h-[7px] rounded-full bg-success-foreground flex-none bg-muted-foreground/60" + (stale ? "" : " animate-status-pulse"))} aria-hidden="true" />
      {stale ? t("changes.stale", { ago: ago(when) }) : s < 60 ? t("changes.live", { s }) : t("changes.liveAgo", { ago: ago(when) })}
    </span>
  );
}

interface TaskChangesData {
  files: Patch[];
  commits: { sha: string; subject: string; author: string; date: string }[];
  rounds?: { number: number; files: Patch[] }[];
  // live says they are what the task's worktree changes now, while it runs: as it was at at, by its computer's clock,
  // which last looked at seen, by the server's, whose time was now.
  live?: boolean;
  at?: string;
  seen?: string;
  now?: string;
  // every is how often, in seconds, to ask again while the task runs; 0 when they do not follow it.
  every?: number;
  fold_lines?: number;
  generated?: string[];
}

// TaskChanges is what a task's branch changed, as its run left it, or, while it runs, as its worktree is now.
export function TaskChanges({ id, home, state, canGoOn }: { id: string; home?: string; state?: string; canGoOn?: boolean }) {
  const { data, error, reload } = useData<TaskChangesData>(`/tasks/${id}/changes`);
  const [round, setRound] = useState(0);
  const running = state === "running";
  const every = running ? data?.every || 0 : 0;
  useEffect(() => {
    if (!every) return;
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") reload();
    }, every * 1000);
    return () => window.clearInterval(timer);
  }, [every, reload]);
  if (error)
    return (
      <div className="rounded-lg border border-destructive/24 bg-destructive/6 px-3 py-2 text-destructive-foreground text-sm wrap-anywhere" style={{ margin: 18 }}>
        {t("common.error", { why: error })}
      </div>
    );
  if (!data)
    return (
      <div className="p-6 max-md:h-full">
        <Skeleton rows={10} />
      </div>
    );
  const commits = data.commits.map((c) => ({ sha: c.sha, message: c.subject, author: c.author, date: c.date }));
  // Comments go to the task's agent: while it works it reads them at once, and once it ended it goes on with them.
  const review: Review = {
    key: "task:" + id,
    send: (text) => (running ? api(`/tasks/${id}/say`, { text }) : api(`/tasks/${id}/answer`, { answer: text })),
    cannot: running || canGoOn ? undefined : t("review.cannotTask"),
  };
  const rounds = data.rounds || [];
  const shown = round ? rounds.find((r) => r.number === round)?.files || data.files : data.files;
  const live = running && data.live && data.seen && data.now;
  const bar = live ? (
    <LiveTag seen={data.seen!} now={data.now!} every={every} />
  ) : (
    rounds.length > 1 && (
      <div
        className="flex items-center gap-0.5 rounded-lg bg-muted p-0.5 [&_button]:flex [&_button]:h-7 [&_button]:min-w-7 [&_button]:cursor-pointer [&_button]:items-center [&_button]:justify-center [&_button]:gap-1.5 [&_button]:rounded-md [&_button]:px-2 [&_button]:text-muted-foreground [&_button]:text-xs [&_button]:whitespace-nowrap [&_button[aria-pressed=true]]:bg-popover [&_button[aria-pressed=true]]:text-foreground [&_button[aria-pressed=true]]:shadow-xs"
        role="group"
        aria-label={t("changes.round", { n: "" })}
      >
        <button aria-pressed={round === 0} onClick={() => setRound(0)}>
          {t("changes.allRounds")}
        </button>
        {[...rounds].reverse().map((r) => (
          <button key={r.number} aria-pressed={round === r.number} onClick={() => setRound(r.number)}>
            {t("changes.round", { n: r.number })}
          </button>
        ))}
      </div>
    )
  );
  return (
    <ChangesView
      files={shown}
      bar={bar}
      commits={commits}
      viewedKey={`kamar:viewed:task:${id}` + (round && !live ? ":r" + round : "")}
      commitURL={home ? (sha) => `${home}/commit/${sha}` : undefined}
      review={review}
      fold={data.fold_lines}
      generated={data.generated}
    />
  );
}
