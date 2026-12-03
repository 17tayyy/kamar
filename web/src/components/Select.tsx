import { Check, ChevronDown, Search } from "lucide-react";
import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { t } from "../i18n";

export interface Option {
  value: string;
  label: string;
  hint?: string;
}

// Select is a choice among options, drawn by kamar rather than the system: it follows the app's theme, opens over
// dialogs without being cut, takes the keyboard, and has a search box when the options are many.
export function Select({
  value,
  onChange,
  options,
  label,
  className = "select",
  icon,
  placeholder,
  align = "left",
  disabled,
}: {
  value: string;
  onChange: (value: string) => void;
  options: Option[];
  label?: string;
  className?: string;
  icon?: ReactNode;
  placeholder?: string;
  align?: "left" | "right";
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const [at, setAt] = useState(0);
  const [pos, setPos] = useState<CSSProperties>({});
  const box = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const searchable = options.length > 12;
  const shown = q ? options.filter((o) => (o.label + " " + (o.hint || "") + " " + o.value).toLowerCase().includes(q.toLowerCase())) : options;
  const chosen = options.find((o) => o.value === value);

  function place() {
    const r = button.current?.getBoundingClientRect();
    if (!r) return;
    const width = Math.min(Math.max(r.width, 200), 340, window.innerWidth - 16);
    const left = align === "right" ? Math.max(8, r.right - width) : Math.min(Math.max(8, r.left), window.innerWidth - width - 8);
    const below = window.innerHeight - r.bottom;
    setPos(below > 280 || below > r.top ? { left, width, top: r.bottom + 4 } : { left, width, bottom: window.innerHeight - r.top + 4 });
  }
  function show() {
    if (disabled) return;
    place();
    setQ("");
    setAt(
      Math.max(
        0,
        options.findIndex((o) => o.value === value),
      ),
    );
    setOpen(true);
  }
  function choose(o: Option) {
    setOpen(false);
    button.current?.focus();
    if (o.value !== value) onChange(o.value);
  }

  useEffect(() => {
    if (!open) return;
    const away = (e: Event) => !box.current?.contains(e.target as Node) && setOpen(false);
    const shut = (e: Event) => {
      if (e.target instanceof Node && box.current?.contains(e.target)) return;
      setOpen(false);
    };
    document.addEventListener("mousedown", away, true);
    document.addEventListener("scroll", shut, true);
    window.addEventListener("resize", () => setOpen(false), { once: true });
    return () => {
      document.removeEventListener("mousedown", away, true);
      document.removeEventListener("scroll", shut, true);
    };
  }, [open]);
  useEffect(() => {
    if (open) list.current?.querySelector<HTMLElement>(`[data-i="${at}"]`)?.scrollIntoView({ block: "nearest" });
  }, [at, open]);

  function key(e: React.KeyboardEvent) {
    if (!open) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        show();
      }
      return;
    }
    if (e.key === "Escape") {
      // Escape closes the list, not the dialog it is in.
      e.preventDefault();
      e.stopPropagation();
      setOpen(false);
      button.current?.focus();
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      setAt((i) => Math.min(shown.length - 1, i + 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setAt((i) => Math.max(0, i - 1));
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (shown[at]) choose(shown[at]);
    } else if (e.key === "Tab") {
      setOpen(false);
    }
  }

  return (
    <div className="ks" ref={box} onKeyDown={key}>
      <button
        ref={button}
        type="button"
        className={"ks-btn " + className}
        onClick={() => (open ? setOpen(false) : show())}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={label}
        disabled={disabled}
      >
        {icon}
        <span className={"ks-value" + (chosen ? "" : " faint")}>{chosen?.label ?? placeholder ?? ""}</span>
        <ChevronDown size={13} className="ks-chev" />
      </button>
      {open && (
        <div className="ks-pop" style={pos} role="listbox" aria-label={label}>
          {searchable && (
            <label className="ks-search">
              <Search size={13} className="faint" />
              <input
                autoFocus
                value={q}
                placeholder={t("common.search")}
                onChange={(e) => {
                  setQ(e.target.value);
                  setAt(0);
                }}
              />
            </label>
          )}
          <div className="ks-list" ref={list}>
            {shown.map((o, i) => (
              <button
                type="button"
                role="option"
                aria-selected={o.value === value}
                key={o.value}
                data-i={i}
                className={"ks-opt" + (i === at ? " at" : "")}
                onMouseEnter={() => setAt(i)}
                onClick={() => choose(o)}
              >
                <span className="ks-lines">
                  <span>{o.label}</span>
                  {o.hint && <span className="ks-hint">{o.hint}</span>}
                </span>
                {o.value === value && <Check size={13} className="ks-check" />}
              </button>
            ))}
            {shown.length === 0 && <div className="ks-none faint">{t("palette.nothing", { q })}</div>}
          </div>
        </div>
      )}
    </div>
  );
}
