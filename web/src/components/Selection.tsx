import { X } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { tn, t } from "../i18n";
import { Keys } from "./Keys";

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
      if (e.key === "Escape" && !document.querySelector(".overlay")) clear();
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
  if (!sel) return <span className="lead">{children}</span>;
  const on = sel.has(id);
  return (
    <span
      className={"lead pick-slot" + (on ? " on" : "") + (sel.ids.length > 0 ? " picking" : "")}
      role="checkbox"
      aria-checked={on}
      onClick={(e) => {
        e.preventDefault();
        e.stopPropagation();
        sel.toggle(id, e.shiftKey);
      }}
    >
      <span className="pick-icon">{children}</span>
      <input type="checkbox" className="check" checked={on} readOnly tabIndex={-1} />
    </span>
  );
}

// SelectionBar floats over a list while rows are selected, with what can be done with all of them.
export function SelectionBar({ sel, children }: { sel: Selection; children: ReactNode }) {
  if (sel.ids.length === 0) return null;
  return (
    <div className="selection-bar" role="toolbar">
      <span className="count">{tn("select.n", sel.ids.length)}</span>
      <span className="sep" />
      {children}
      <button className="icon-btn" onClick={sel.clear} aria-label={t("select.clear")} title={t("select.clear")}>
        <X size={14} />
      </button>
      <span className="desktop-only">
        <Keys k={["Esc"]} />
      </span>
    </div>
  );
}
