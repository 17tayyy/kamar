import { useEffect, useRef } from "react";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { focus } from "./look";

// Older brings the days before as it comes into sight, or only when asked: with the closed ones under it, they would never
// be reached.
export function Older({ asks, bringing, load, n }: { asks: boolean; bringing: string; load: () => void; n: number }) {
  const at = useRef<HTMLButtonElement>(null);
  const run = useRef(load);
  run.current = load;
  useEffect(() => {
    if (asks || bringing || !at.current || typeof IntersectionObserver === "undefined") return;
    const seen = new IntersectionObserver((all) => all.some((x) => x.isIntersecting) && run.current(), { rootMargin: "400px" });
    seen.observe(at.current);
    return () => seen.disconnect();
  }, [asks, bringing, n]);
  return (
    <button className={cn("min-h-11 w-full cursor-pointer px-4 text-center text-app-mut text-app-sm hover:text-app-fg", focus)} data-older="" onClick={load} ref={at} type="button">
      {t(bringing === "failed" ? "prs.retry" : asks && !bringing ? "prs.older" : "prs.loading")}
    </button>
  );
}
