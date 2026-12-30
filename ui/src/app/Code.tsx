import { ChevronDown, ChevronRight } from "lucide-react";
import { createContext, memo, startTransition, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { lines, makeNear, type Line, type Near, type Patch } from "~/components/work/Changes";
import { highlight, langOf } from "~/components/work/highlight";
import { again, useData } from "~/data/api";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { globs } from "~/work/glob";
import { Lines } from "./BoardBits";
import { Loading } from "./Loading";
import { focus } from "./look";
import { Unread } from "./WorkParts";

interface CodeData {
  files: Patch[];
  // every is how often, in seconds, to ask again while a task runs.
  every?: number;
  fold_lines?: number;
  generated?: string[];
}

// A diff is drawn in blocks as they come near, each an empty box of about its height until then, so that a change of
// thousands of lines opens and scrolls on a phone as a short one does.
const blockLines = 40;
const lineHeight = 20;
const charWidth = 7.23;

const Drawing = createContext<{ near: Near | null; chars: number }>({ near: null, chars: 80 });

const signs = { same: "", added: "+", removed: "−", hunk: "" };

const Rows = memo(function Rows({ ls, path }: { ls: Line[]; path: string }) {
  const lang = langOf(path);
  return ls.map((l, i) =>
    l.op === "hunk" ? (
      <div className="wrap-anywhere bg-app-soft px-3 text-app-mut" key={i}>
        {l.text}
      </div>
    ) : (
      <div className={cn("flex", l.op === "added" && "bg-app-green-soft", l.op === "removed" && "bg-app-red-soft")} data-op={l.op} key={i}>
        <span className="w-9 shrink-0 select-none pe-2 text-end text-app-mut phone:hidden">{l.left}</span>
        <span className="w-9 shrink-0 select-none pe-2 text-end text-app-mut">
          {l.right}
          <span className="hidden phone:inline">{l.right ? "" : l.left}</span>
        </span>
        <span aria-hidden="true" className="w-3.5 shrink-0 select-none text-app-mut">
          {signs[l.op]}
        </span>
        <span className="wrap-anywhere min-w-0 flex-1 whitespace-pre-wrap pe-2">{highlight(l.text, lang)}</span>
      </div>
    ),
  );
});

function Block({ ls, path }: { ls: Line[]; path: string }) {
  const { near, chars } = useContext(Drawing);
  const ref = useRef<HTMLDivElement>(null);
  const [drawn, setDrawn] = useState(!near);
  const height = useMemo(() => ls.reduce((n, l) => n + Math.max(1, Math.ceil(l.text.length / chars)), 0) * lineHeight, [ls, chars]);
  useEffect(() => {
    if (!near || drawn || !ref.current) return;
    return near.watch(ref.current, () => startTransition(() => setDrawn(true)));
  }, [near, drawn]);
  return (
    <div className={drawn ? "[content-visibility:auto]" : undefined} ref={ref} style={drawn ? { containIntrinsicSize: `auto ${height}px` } : { height }}>
      {drawn && <Rows ls={ls} path={path} />}
    </div>
  );
}

const File = memo(function File({ file, open, onToggle }: { file: Patch; open: boolean; onToggle: (path: string) => void }) {
  const blocks = useMemo(() => {
    const ls = open ? lines(file.patch || "") : [];
    return Array.from({ length: Math.ceil(ls.length / blockLines) }, (_, i) => ls.slice(i * blockLines, (i + 1) * blockLines));
  }, [file.patch, open]);
  const Chevron = open ? ChevronDown : ChevronRight;
  return (
    <section className="border-app-line border-t first:border-t-0" data-file={file.path}>
      <button
        aria-expanded={open}
        className={cn("sticky top-0 z-1 flex min-h-9 w-full cursor-pointer items-center gap-2 bg-app-band px-3 py-1.5 text-start phone:min-h-app-touch", focus)}
        onClick={() => onToggle(file.path)}
        type="button"
      >
        <Chevron className="size-3.5 shrink-0 text-app-mut" />
        {/* The end of a long path says which file it is. */}
        <span className="min-w-0 flex-1 truncate text-left font-mono text-app-sm [direction:rtl]" title={file.path}>
          <bdi>{file.path}</bdi>
        </span>
        <span className="text-app-sm">
          <Lines added={file.additions} taken={file.deletions} tinted />
        </span>
      </button>
      {open && (
        <div className="border-app-line border-t py-1 font-mono text-app-sm leading-5">
          {blocks.length ? blocks.map((ls, i) => <Block key={i} ls={ls} path={file.path} />) : <p className="px-3 py-1.5 font-sans text-app-mut">{t("detail.noCode")}</p>}
        </div>
      )}
    </section>
  );
});

// Code is what a work changes, file by file, each folded or open.
export function Code({ path, running }: { path: string; running: boolean }) {
  const { data, error } = useData<CodeData>(path);
  const box = useRef<HTMLDivElement>(null);
  const [toggled, setToggled] = useState<Record<string, boolean>>({});
  const [chars, setChars] = useState(80);
  const near = useMemo(() => makeNear(() => box.current?.closest("[data-work-body]") ?? null), []);
  const drawing = useMemo(() => ({ near, chars }), [near, chars]);
  const files = data?.files;
  const every = running ? data?.every : 0;
  useEffect(() => {
    if (!every) return;
    const timer = window.setInterval(() => document.visibilityState === "visible" && again(path), every * 1000);
    return () => window.clearInterval(timer);
  }, [every, path]);
  useLayoutEffect(() => {
    const width = box.current?.clientWidth;
    if (width) setChars(Math.max(20, Math.floor((width - (width < 450 ? 58 : 94)) / charWidth)));
  }, [files]);
  // A lockfile and a file with a very long diff come folded.
  const folded = useMemo(() => {
    const made = globs(data?.generated || []);
    const most = data?.fold_lines || Infinity;
    return Object.fromEntries((files || []).map((f) => [f.path, made(f.path) || f.additions + f.deletions > most]));
  }, [data?.generated, data?.fold_lines, files]);
  const isOpen = (p: string) => toggled[p] ?? !folded[p];
  const latest = useRef(isOpen);
  latest.current = isOpen;
  const [toggle] = useState(() => (p: string) => setToggled((was) => ({ ...was, [p]: !latest.current(p) })));
  if (error && !files)
    return (
      <p role="alert">
        <Unread why={error} />
      </p>
    );
  if (!files) return <Loading />;
  if (!files.length) return <p className="text-app-mut">{t("detail.noChanges")}</p>;
  const all = files.every((f) => isOpen(f.path));
  return (
    <div data-code="" ref={box}>
      <div className="mb-2.25 flex items-center justify-between text-app-mut text-app-sm">
        {tn("detail.files", files.length)}
        <button
          className={cn("cursor-pointer font-medium hover:text-app-fg phone:min-h-app-touch", focus)}
          onClick={() => setToggled(Object.fromEntries(files.map((f) => [f.path, !all])))}
          type="button"
        >
          {t(all ? "detail.fold" : "detail.unfold")}
        </button>
      </div>
      <div className="rounded-app-main border border-app-line bg-app-card shadow-app [overflow:clip]">
        <Drawing value={drawing}>
          {files.map((f) => (
            <File file={f} key={f.path} onToggle={toggle} open={isOpen(f.path)} />
          ))}
        </Drawing>
      </div>
    </div>
  );
}
