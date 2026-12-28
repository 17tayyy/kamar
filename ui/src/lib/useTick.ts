import { useEffect, useState } from "react";

// useTick re-renders every second while on, for clocks that run.
export function useTick(on: boolean) {
  const [, set] = useState(0);
  useEffect(() => {
    if (!on) return;
    const timer = window.setInterval(() => set((n) => n + 1), 1000);
    return () => window.clearInterval(timer);
  }, [on]);
}
