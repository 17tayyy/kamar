import { useEffect, useRef, useState, type ReactNode } from "react";

// Menu is a button that opens a list of actions, and closes on a click outside it or Escape.
export function Menu({ label, icon, children, align = "right" }: { label: string; icon: ReactNode; children: (close: () => void) => ReactNode; align?: "left" | "right" }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", away);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", away);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);
  return (
    <div className="wong-menu" ref={ref}>
      <button className="btn quiet icon-only" aria-label={label} title={label} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)}>
        {icon}
      </button>
      {open && (
        <div className={"wong-menu-pop " + align} role="menu">
          {children(() => setOpen(false))}
        </div>
      )}
    </div>
  );
}


// copyLink copies the address of a page of kamar's, this one when none is given.
export function copyLink(path?: string, done?: () => void) {
  const url = location.origin + (path ?? location.pathname + location.search);
  navigator.clipboard?.writeText(url).then(done, () => {});
}
