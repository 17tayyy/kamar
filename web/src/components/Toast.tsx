import { ArrowUpRight, Check, CircleAlert, Undo2, X } from "lucide-react";
import { useEffect, useSyncExternalStore } from "react";
import { t } from "../i18n";

type Toast = { id: number; text: string; sub?: string; kind: "ok" | "error" | "info"; undo?: () => void; open?: () => void; ms: number };

let toasts: Toast[] = [];
let next = 1;
const watchers = new Set<() => void>();
const emit = () => watchers.forEach((w) => w());

export function toast(text: string, opts: { sub?: string; kind?: Toast["kind"]; undo?: () => void; open?: () => void; ms?: number } = {}) {
  const item: Toast = { id: next++, text, sub: opts.sub, kind: opts.kind || "ok", undo: opts.undo, open: opts.open, ms: opts.ms ?? (opts.undo ? 6000 : 3500) };
  toasts = [...toasts, item].slice(-3);
  emit();
  return item.id;
}

export function dismiss(id: number) {
  toasts = toasts.filter((x) => x.id !== id);
  emit();
}

// later runs an action after a few seconds unless the user takes it back from the toast that announces it, which
// then runs onUndo.
export function later(text: string, run: () => Promise<unknown>, { ms = 5000, sub, onUndo }: { ms?: number; sub?: string; onUndo?: () => void } = {}) {
  let undone = false;
  const id = toast(text, {
    sub,
    kind: "info",
    ms,
    undo: () => {
      undone = true;
      dismiss(id);
      onUndo?.();
    },
  });
  window.setTimeout(() => {
    if (!undone) run().catch((e) => toast((e as Error).message, { kind: "error" }));
  }, ms);
}

function Item({ item }: { item: Toast }) {
  useEffect(() => {
    let left = item.ms;
    let started = Date.now();
    let timer = window.setTimeout(() => dismiss(item.id), left);
    const pause = () => {
      window.clearTimeout(timer);
      left -= Date.now() - started;
    };
    const resume = () => {
      started = Date.now();
      timer = window.setTimeout(() => dismiss(item.id), left);
    };
    const el = document.getElementById("toast-" + item.id);
    el?.addEventListener("mouseenter", pause);
    el?.addEventListener("mouseleave", resume);
    return () => window.clearTimeout(timer);
  }, [item]);
  useEffect(() => {
    if (!item.undo) return;
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement;
      if (e.key.toLowerCase() === "z" && !["INPUT", "TEXTAREA"].includes(el.tagName) && !e.metaKey && !e.ctrlKey) item.undo!();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [item]);
  return (
    <div className="toast" id={"toast-" + item.id} role="status">
      {item.kind === "error" ? <CircleAlert size={15} color="var(--red)" /> : item.kind === "ok" ? <Check size={15} color="var(--green)" /> : null}
      <div className="text">
        {item.text}
        {item.sub && <div className="sub">{item.sub}</div>}
      </div>
      {item.open && (
        <button
          className="btn quiet"
          onClick={() => {
            item.open!();
            dismiss(item.id);
          }}
        >
          {t("notify.open")} <ArrowUpRight size={13} />
        </button>
      )}
      {item.undo && (
        <button className="btn quiet" onClick={item.undo}>
          <Undo2 size={13} /> {t("common.undo")} <kbd>Z</kbd>
        </button>
      )}
      <button className="icon-btn" onClick={() => dismiss(item.id)} aria-label={t("common.close")}>
        <X size={14} />
      </button>
    </div>
  );
}

export function Toaster() {
  const list = useSyncExternalStore(
    (cb) => {
      watchers.add(cb);
      return () => watchers.delete(cb);
    },
    () => toasts,
  );
  return (
    <div className="toasts" aria-live="polite">
      {list.map((x) => (
        <Item key={x.id} item={x} />
      ))}
    </div>
  );
}
