import { ArrowUpRight, Check, CircleAlert, Undo2, X } from "lucide-react";
import { useEffect, useSyncExternalStore } from "react";
import { Button } from "~/components/ui/button";
import { Kbd } from "~/components/ui/kbd";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";

interface Toast {
  id: number;
  text: string;
  sub?: string;
  kind: "ok" | "error" | "info";
  undo?: () => void;
  open?: () => void;
  ms: number;
  leaving?: boolean;
}

// Times, in milliseconds: what is done is said in passing, and what failed stays long enough to read it.
const done = 2_000;
const failed = 20_000;
const leaving = 140;

let toasts: Toast[] = [];
let next = 1;
const watchers = new Set<() => void>();
const set = (to: Toast[]) => {
  toasts = to;
  watchers.forEach((w) => w());
};

export function toast(text: string, opts: Partial<Omit<Toast, "id" | "text" | "leaving">> = {}): number {
  const kind = opts.kind || "ok";
  const item: Toast = { ...opts, id: next++, text, kind, ms: opts.ms ?? (kind === "error" ? failed : done) };
  set([...toasts, item].slice(-3));
  return item.id;
}

// dismiss takes a toast off; at once, for another to take its place.
export function dismiss(id: number, atOnce = false) {
  if (atOnce) return set(toasts.filter((x) => x.id !== id));
  if (!toasts.some((x) => x.id === id && !x.leaving)) return;
  set(toasts.map((x) => (x.id === id ? { ...x, leaving: true } : x)));
  window.setTimeout(() => set(toasts.filter((x) => x.id !== id)), leaving);
}

function Item({ item }: { item: Toast }) {
  useEffect(() => {
    const timer = window.setTimeout(() => dismiss(item.id), item.ms);
    return () => window.clearTimeout(timer);
  }, [item.id, item.ms]);
  const undo = item.leaving ? undefined : item.undo;
  useEffect(() => {
    if (!undo) return;
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement;
      if (e.key.toLowerCase() === "z" && !["INPUT", "TEXTAREA"].includes(el.tagName) && !e.metaKey && !e.ctrlKey) undo();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [undo]);
  return (
    <div
      className={cn(
        "dropdown-glass pointer-events-auto flex w-full items-center gap-2.5 rounded-lg py-2 ps-3 pe-2 text-sm shadow-lg",
        item.leaving ? "animate-toast-out" : "animate-toast-in",
      )}
      role={item.kind === "error" ? "alert" : "status"}
    >
      {item.kind === "error" && <CircleAlert className="size-4 shrink-0 text-destructive-foreground" />}
      {item.kind === "ok" && <Check className="size-4 shrink-0 text-success-foreground" />}
      <div className="min-w-0 flex-1 wrap-anywhere">
        {item.text}
        {item.sub && <div className="line-clamp-6 whitespace-pre-line text-muted-foreground text-xs">{item.sub}</div>}
      </div>
      {item.open && (
        <Button
          onClick={() => {
            item.open!();
            dismiss(item.id);
          }}
          size="sm"
          variant="ghost-muted"
        >
          {t("notify.open")} <ArrowUpRight />
        </Button>
      )}
      {item.undo && (
        <Button onClick={item.undo} size="sm" variant="ghost-muted">
          <Undo2 /> {t("common.undo")} <Kbd>Z</Kbd>
        </Button>
      )}
      <Button aria-label={t("common.close")} onClick={() => dismiss(item.id)} size="icon-xs" variant="ghost-muted">
        <X />
      </Button>
    </div>
  );
}

export function Toaster({ className }: { className?: string }) {
  const list = useSyncExternalStore(
    (w) => {
      watchers.add(w);
      return () => watchers.delete(w);
    },
    () => toasts,
  );
  return (
    <div aria-live="polite" className={cn("pointer-events-none fixed inset-x-4 bottom-4 z-[140] flex flex-col items-end gap-2 sm:inset-x-auto sm:end-4 sm:w-90", className)}>
      {list.map((x) => (
        <Item item={x} key={x.id} />
      ))}
    </div>
  );
}
