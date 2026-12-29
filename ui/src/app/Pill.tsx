import { useLayoutEffect, useRef } from "react";
import { cn } from "~/lib/utils";
import { glide } from "./look";

// Pill is what goes under the one chosen of a group, and glides to the next as another is. of finds the chosen one among
// those around the pill, and at changes with it.
export function Pill({ of, at, className }: { of: string; at: string; className: string }) {
  const ref = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    const pill = ref.current;
    const around = pill?.parentElement;
    if (!pill || !around) return;
    const place = () => {
      const chosen = around.querySelector<HTMLElement>(of);
      pill.hidden = !chosen;
      if (!chosen) return;
      const { offsetLeft: x, offsetTop: y, offsetWidth: width, offsetHeight: height } = chosen;
      Object.assign(pill.style, { transform: `translate(${x}px, ${y}px)`, width: `${width}px`, height: `${height}px` });
    };
    place();
    if (typeof ResizeObserver === "undefined") return;
    const sizes = new ResizeObserver(place);
    sizes.observe(around);
    return () => sizes.disconnect();
  }, [of, at]);
  return <i aria-hidden="true" className={cn("pointer-events-none absolute start-0 top-0", glide, className)} data-pill="" ref={ref} />;
}
