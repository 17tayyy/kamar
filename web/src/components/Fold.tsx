import { ChevronRight } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { isOpen, type Opens, type Words } from "../fold";
import { ago, usd } from "../format";
import { t, tn } from "../i18n";
import { stateName } from "./Status";

// words are the words of the interface's language that the lines of the folded blocks are made of.
export const words: Words = { t, tn, usd, ago, state: stateName };

function readStored(key: string): Partial<Record<string, boolean>> {
  try {
    return JSON.parse(localStorage.getItem(key) || "{}");
  } catch {
    return {};
  }
}

// useFolds is which blocks of a page show open, and how to fold or open one. The device keeps what the user opened or
// folded, for every page of that kind; place is the page itself, whose blocks start again as kept when it changes. A
// part in the address opens its block and brings it into view.
export function useFolds<T extends string>(kind: string, place: string, opens: Opens<T> | undefined, part?: T) {
  const key = "kamar:folds:" + kind;
  const [stored, setStored] = useState(() => readStored(key));
  const [now, setNow] = useState<{ place: string; open: Partial<Record<string, boolean>> }>({ place, open: {} });
  const here = now.place === place ? now.open : {};
  const ready = !!opens;
  const reveal = (id: T) => {
    setNow((n) => ({ place, open: { ...(n.place === place ? n.open : {}), [id]: true } }));
    requestAnimationFrame(() => document.getElementById("fd-" + id)?.scrollIntoView({ block: "start" }));
  };
  useEffect(() => {
    if (part && ready) reveal(part);
  }, [part, place, ready]);
  const open = (id: T) => !!opens && isOpen(id, opens, stored, here);
  const toggle = (id: T) => {
    const v = !open(id);
    setNow({ place, open: { ...here, [id]: v } });
    const next = { ...stored, [id]: v };
    setStored(next);
    try {
      localStorage.setItem(key, JSON.stringify(next));
    } catch {
      /* it stays as left for this visit only */
    }
  };
  return { open, toggle, reveal };
}

// Fold is a block of a page that folds to its title and a line that says what it holds, which it does not repeat open.
export function Fold({ id, title, line, open, onToggle, children }: { id: string; title: string; line?: ReactNode; open: boolean; onToggle: () => void; children: ReactNode }) {
  return (
    <section className={"fd" + (open ? " open" : "")} id={"fd-" + id}>
      <h2 className="fd-h">
        <button className="fd-head" aria-expanded={open} aria-controls={"fd-body-" + id} onClick={onToggle}>
          <ChevronRight size={14} className="fd-chev" />
          <span className="fd-title">{title}</span>
          {line && !open && <span className="fd-line">{line}</span>}
        </button>
      </h2>
      {open && (
        <div className="fd-body" id={"fd-body-" + id}>
          {children}
        </div>
      )}
    </section>
  );
}

// Clamp shows the start of a long text, a few lines, with a button that opens it whole where it is.
export function Clamp({ lines = 6, children }: { lines?: number; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  const inner = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const [over, setOver] = useState(false);
  useLayoutEffect(() => {
    const el = box.current;
    if (open || !el || !inner.current) return;
    const check = () => setOver(el.scrollHeight > el.clientHeight + 2);
    check();
    const watch = new ResizeObserver(check);
    watch.observe(inner.current);
    watch.observe(el);
    return () => watch.disconnect();
  }, [open]);
  return (
    <div className="fd-clamp">
      <div ref={box} className={open ? "" : "fd-clamp-box" + (over ? " over" : "")} style={open ? undefined : ({ "--lines": lines } as React.CSSProperties)}>
        <div ref={inner}>{children}</div>
      </div>
      {over && !open && (
        <button className="link fd-more" onClick={() => setOpen(true)}>
          {t("common.seeMore")}
        </button>
      )}
    </div>
  );
}
