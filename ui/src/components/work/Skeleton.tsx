import { useEffect, useState } from "react";

// Skeleton stands in for rows only when loading takes long enough to notice, so fast loads show nothing at all.
export function Skeleton({ rows = 6, delay = 180 }: { rows?: number; delay?: number }) {
  const [shown, setShown] = useState(false);
  useEffect(() => {
    const timer = window.setTimeout(() => setShown(true), delay);
    return () => window.clearTimeout(timer);
  }, [delay]);
  if (!shown) return null;
  return (
    <div className="px-0 pt-0 pb-3" aria-busy="true">
      {Array.from({ length: rows }, (_, i) => (
        <div className="flex items-center gap-3 h-9.5 mx-1.5 my-0 px-3 py-0" key={i}>
          <span
            className="block h-2.5 rounded-md bg-[linear-gradient(90deg,_var(--accent)_25%,_var(--accent)_37%,_var(--accent)_63%)]"
            style={{ width: 14, height: 14, borderRadius: 7 }}
          />
          <span className="block h-2.5 rounded-md bg-[linear-gradient(90deg,_var(--accent)_25%,_var(--accent)_37%,_var(--accent)_63%)]" style={{ width: 54 }} />
          <span
            className="block h-2.5 rounded-md bg-[linear-gradient(90deg,_var(--accent)_25%,_var(--accent)_37%,_var(--accent)_63%)]"
            style={{ width: `${38 + ((i * 17) % 34)}%` }}
          />
          <span className="block h-2.5 rounded-md bg-[linear-gradient(90deg,_var(--accent)_25%,_var(--accent)_37%,_var(--accent)_63%)]" style={{ width: 48, marginLeft: "auto" }} />
        </div>
      ))}
    </div>
  );
}
