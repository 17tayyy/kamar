import { Check, ChevronDown, Cloud, Monitor } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useData, type Machine } from "../api";
import { ago } from "../format";
import { t, tn } from "../i18n";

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
    <div className="mp" ref={ref}>
      <button
        type="button"
        className="mp-btn"
        onClick={() => {
          place();
          setOpen(!open);
        }}
        aria-haspopup="listbox"
        aria-expanded={open}
      >
        {value ? <Monitor size={14} /> : <Cloud size={14} />}
        <span className="mp-name">{value || t("where.server")}</span>
        {value && <span className={"mp-dot" + (chosen?.online ? " on" : "")} />}
        <ChevronDown size={13} className="faint" />
      </button>
      {open && (
        <div className="mp-pop" role="listbox" style={at}>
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
                className={"mp-opt" + (o.name === value ? " on" : "")}
                onClick={() => {
                  onChange(o.name);
                  setOpen(false);
                }}
              >
                <span className="mp-icon">{m ? <Monitor size={15} /> : <Cloud size={15} />}</span>
                <span className="mp-lines">
                  <span className="mp-title">
                    {o.name || t("where.server")}
                    {m && <span className={"mp-dot" + (m.online ? " on" : "")} />}
                    {m?.this && <span className="faint mp-this">{t("mp.this")}</span>}
                  </span>
                  <span className="mp-sub">{sub}</span>
                </span>
                {o.name === value && <Check size={14} className="mp-check" />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
