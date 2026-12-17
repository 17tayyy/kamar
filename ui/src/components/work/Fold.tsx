import { ChevronRight } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { stateName } from "~/components/work/Status";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { isOpen, type Opens, type Words } from "~/work/fold";
import { ago, usd } from "~/work/format";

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
  // A block that opened because it needed the user stays open once they have seen to it: what they answered is in it.
  const needed = useRef<{ place: string; ids: Set<T> }>({ place, ids: new Set() });
  if (needed.current.place !== place) needed.current = { place, ids: new Set() };
  opens?.attention.forEach((id) => needed.current.ids.add(id));
  const ready = !!opens;
  useEffect(() => {
    if (!part || !ready) return;
    setNow((n) => ({ place, open: { ...(n.place === place ? n.open : {}), [part]: true } }));
    const frame = requestAnimationFrame(() => document.getElementById("fd-" + part)?.scrollIntoView({ block: "start" }));
    return () => cancelAnimationFrame(frame);
  }, [part, place, ready]);
  const open = (id: T) => !!opens && isOpen(id, { ...opens, attention: [...needed.current.ids] }, stored, here);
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
  return { open, toggle };
}

// Fold is a block of a page that folds to its title and a line that says what it holds, which it does not repeat open.
export function Fold({ id, title, line, open, onToggle, children }: { id: string; title: string; line?: ReactNode; open: boolean; onToggle: () => void; children: ReactNode }) {
  return (
    <section className="scroll-mt-2 border-t" id={"fd-" + id}>
      <h2>
        <button
          aria-controls={"fd-body-" + id}
          aria-expanded={open}
          className="flex min-h-11 w-full cursor-pointer items-center gap-2 rounded-lg ps-1 pe-2 text-left text-sm outline-none hover:bg-accent/60 focus-visible:ring-2 focus-visible:ring-ring"
          onClick={onToggle}
          type="button"
        >
          <ChevronRight className={cn("size-3.5 shrink-0 text-muted-foreground transition-transform", open && "rotate-90")} />
          <span className="shrink-0 font-medium">{title}</span>
          {line && !open && <span className="min-w-0 flex-1 truncate text-muted-foreground">· {line}</span>}
        </button>
      </h2>
      {open && (
        <div className="pt-1 pb-7 ps-6.5 max-md:ps-0 [&>:first-child]:mt-0" id={"fd-body-" + id}>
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
    <div>
      <div
        className={cn(!open && "max-h-[calc(var(--lines)*1.65em)] overflow-hidden", !open && over && "[mask-image:linear-gradient(#000_60%,transparent)]")}
        ref={box}
        style={{ "--lines": lines } as CSSProperties}
      >
        <div ref={inner}>{children}</div>
      </div>
      {over && !open && (
        <button className="mt-1 cursor-pointer font-normal text-info-foreground text-xs hover:underline" onClick={() => setOpen(true)} type="button">
          {t("common.seeMore")}
        </button>
      )}
    </div>
  );
}
