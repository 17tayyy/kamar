import { Check, ChevronDown, Cloud, Monitor } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useData } from "~/data/api";
import type { Machine } from "~/data/work";
import { ago } from "~/work/format";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";

// MachinePicker chooses where something runs: kamar's server, always on, or one of the user's computers, with
// whether it is on now and how busy it is.
export function MachinePicker({ value, onChange, align = "left" }: { value: string; onChange: (machine: string) => void; align?: "left" | "right" }) {
  const { data: machines } = useData<Machine[]>("/machines");
  const [open, setOpen] = useState(false);
  const [at, setAt] = useState<React.CSSProperties>({});
  const ref = useRef<HTMLDivElement>(null);
  // The list floats over the page, so that a dialog or a scrolling box does not cut it, below the button when it
  // fits there and above it when not.
  const place = () => {
    const r = ref.current?.getBoundingClientRect();
    if (!r) return;
    const width = Math.min(300, window.innerWidth - 16);
    const left = align === "right" ? Math.max(8, r.right - width) : Math.min(r.left, window.innerWidth - width - 8);
    const below = window.innerHeight - r.bottom;
    setAt(below > 260 || below > r.top ? { left, width, top: r.bottom + 4 } : { left, width, bottom: window.innerHeight - r.top + 4 });
  };
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      // Escape closes the list, not the dialog it is in.
      e.stopPropagation();
      setOpen(false);
    };
    const shut = (e: Event) => {
      if (e.target instanceof Node && ref.current?.contains(e.target)) return;
      setOpen(false);
    };
    document.addEventListener("mousedown", away);
    window.addEventListener("keydown", esc, true);
    window.addEventListener("resize", shut);
    document.addEventListener("scroll", shut, true);
    return () => {
      document.removeEventListener("mousedown", away);
      window.removeEventListener("keydown", esc, true);
      window.removeEventListener("resize", shut);
      document.removeEventListener("scroll", shut, true);
    };
  }, [open]);
  const chosen = machines?.find((m) => m.name === value);
  // A computer that takes no tasks, such as one connected only for Claude Code's sessions, is no place to run one.
  const takers = (machines || []).filter((m) => m.slots > 0 || m.updating || m.name === value);
  const options: { name: string; machine?: Machine }[] = [{ name: "" }, ...takers.map((m) => ({ name: m.name, machine: m }))];
  return (
    <div className="relative inline-block w-full" ref={ref}>
      <button
        type="button"
        className="inline-flex items-center gap-[7px] h-7 pr-[9px] pl-2.5 py-0 border-0 rounded-md bg-accent/60 text-foreground text-xs font-medium hover:bg-accent [&_svg]:first:text-muted-foreground w-full"
        onClick={() => {
          place();
          setOpen(!open);
        }}
        aria-haspopup="listbox"
        aria-expanded={open}
      >
        {value ? <Monitor size={14} /> : <Cloud size={14} />}
        <span className="flex-1 text-left">{value || t("where.server")}</span>
        {value && <span className={cn("inline-block flex-none w-[7px] h-[7px] rounded-full bg-muted-foreground/60" + (chosen?.online ? " bg-success-foreground" : ""))} />}
        <ChevronDown size={13} className="text-muted-foreground" />
      </button>
      {open && (
        <div className="fixed z-[200] flex flex-col max-h-[min(420px,_70vh)] overflow-y-auto p-1 rounded-lg bg-popover shadow-lg border" role="listbox" style={at}>
          {options.map((o) => {
            const m = o.machine;
            const sub = !m
              ? t("mp.server")
              : m.updating
                ? t("mp.updating")
                : m.online
                  ? m.running
                    ? tn("mp.running", m.running, { slots: m.slots })
                    : tn("mp.free", m.slots)
                  : m.seen
                    ? t("mp.offSince", { when: ago(m.seen) })
                    : t("mp.off");
            return (
              <button
                type="button"
                role="option"
                aria-selected={o.name === value}
                key={o.name || "server"}
                className={cn(
                  "flex items-center gap-2.5 px-2.5 py-2 border-0 rounded-md bg-transparent text-foreground text-left hover:bg-accent/60" +
                    (o.name === value ? " bg-accent/60" : ""),
                )}
                onClick={() => {
                  onChange(o.name);
                  setOpen(false);
                }}
              >
                <span className="flex items-center justify-center flex-none w-7.5 h-7.5 rounded-lg bg-muted text-muted-foreground">
                  {m ? <Monitor size={15} /> : <Cloud size={15} />}
                </span>
                <span className="flex flex-col flex-1 min-w-0">
                  <span className="flex items-center gap-1.5 text-sm font-medium">
                    {o.name || t("where.server")}
                    {m && <span className={cn("inline-block flex-none w-[7px] h-[7px] rounded-full bg-muted-foreground/60" + (m.online ? " bg-success-foreground" : ""))} />}
                    {m?.this && <span className="text-muted-foreground text-xs font-normal">{t("mp.this")}</span>}
                  </span>
                  <span className="text-muted-foreground text-xs">{sub}</span>
                </span>
                {o.name === value && <Check size={14} className="flex-none text-warning-foreground" />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
