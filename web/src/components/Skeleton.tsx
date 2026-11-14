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
    <div className="list" aria-busy="true">
      {Array.from({ length: rows }, (_, i) => (
        <div className="skel-row" key={i}>
          <span className="skel" style={{ width: 14, height: 14, borderRadius: 7 }} />
          <span className="skel" style={{ width: 54 }} />
          <span className="skel" style={{ width: `${38 + ((i * 17) % 34)}%` }} />
          <span className="skel" style={{ width: 48, marginLeft: "auto" }} />
        </div>
      ))}
    </div>
  );
}
