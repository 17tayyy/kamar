import { X } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { tn, t } from "~/i18n";
import { Keys } from "~/components/work/Keys";
import { Button } from "~/components/ui/button";
import { cn } from "~/lib/utils";

export type Selection = {
  has: (id: string) => boolean;
  toggle: (id: string, range: boolean) => void;
  clear: () => void;
  ids: string[];
};

// useSelection keeps which rows of a list are selected, in the list's order; shift picks a range, Escape lets go.
export function useSelection(order: string[]): Selection {
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const last = useRef<string>(undefined);
  const key = order.join(",");
  useEffect(() => {
    setPicked((p) => {
      const kept = new Set([...p].filter((id) => order.includes(id)));
      return kept.size === p.size ? p : kept;
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  const clear = useCallback(() => setPicked(new Set()), []);
  useEffect(() => {
    if (picked.size === 0) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !document.querySelector("[role=dialog]")) clear();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [picked, clear]);
  const toggle = (id: string, range: boolean) => {
    const from = last.current ? order.indexOf(last.current) : -1;
    const to = order.indexOf(id);
    last.current = id;
    setPicked((p) => {
      const next = new Set(p);
      if (range && from >= 0 && to >= 0) {
        const on = !p.has(id);
        for (const x of order.slice(Math.min(from, to), Math.max(from, to) + 1)) {
          if (on) next.add(x);
          else next.delete(x);
        }
      } else if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };
  return { has: (id) => picked.has(id), toggle, clear, ids: order.filter((id) => picked.has(id)) };
}

// Pick is the slot at the start of a row: its icon, or a checkbox on hover and while anything is selected.
export function Pick({ id, sel, children }: { id: string; sel?: Selection; children: ReactNode }) {
  if (!sel) return <span className="mt-0.5">{children}</span>;
  const on = sel.has(id);
  return (
    <span
      className="group/pick relative mt-0.5 inline-grid size-4 cursor-pointer place-items-center"
      role="checkbox"
      aria-checked={on}
      onClick={(e) => {
        e.preventDefault();
        e.stopPropagation();
        sel.toggle(id, e.shiftKey);
      }}
    >
      <span className={cn("group-hover/pick:opacity-0", sel.ids.length > 0 && "opacity-0")}>{children}</span>
      <input
        type="checkbox"
        className={cn("pointer-events-none absolute inset-0 m-0 size-4 accent-foreground opacity-0 group-hover/pick:opacity-100", sel.ids.length > 0 && "opacity-100")}
        checked={on}
        readOnly
        tabIndex={-1}
      />
    </span>
  );
}

// SelectionBar floats over a list while rows are selected, with what can be done with all of them.
export function SelectionBar({ sel, children }: { sel: Selection; children: ReactNode }) {
  if (sel.ids.length === 0) return null;
  return (
    <div
      className="fixed left-[50%] bottom-5.5 z-40 flex items-center gap-2 pr-2 pl-3.5 py-1.5 rounded-[11px] bg-popover shadow-lg border [transform:translateX(-50%)] whitespace-nowrap max-md:bottom-[calc(68px_+_env(safe-area-inset-bottom))] max-md:w-[calc(100%_-_16px)] max-md:flex-wrap max-md:justify-center max-md:gap-1"
      role="toolbar"
    >
      <span className="text-xs font-medium tabular-nums">{tn("select.n", sel.ids.length)}</span>
      <span className="w-[1px] h-4.5 mx-0.5 my-0 bg-input" />
      {children}
      <Button variant="ghost-muted" size="icon-sm" onClick={sel.clear} aria-label={t("select.clear")} title={t("select.clear")}>
        <X size={14} />
      </Button>
      <span className="max-md:hidden">
        <Keys k={["Esc"]} />
      </span>
    </div>
  );
}
