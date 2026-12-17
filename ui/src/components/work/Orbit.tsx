import { cn } from "~/lib/utils";
// Orbit is Strange's mark: a core, the orchestrator, on a ring broken by two satellites, its agents. Its state moves
// it: thinking turns the satellites, using a tool ticks the ring, waiting on the user glows.
export type OrbitState = "idle" | "thinking" | "tool" | "waiting" | "error";

export function Orbit({ size = 18, state = "idle" }: { size?: number; state?: OrbitState }) {
  return (
    <svg className={cn("block flex-none overflow-visible " + state)} width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
      <circle
        className="[transform-box:fill-box] [transform-origin:center] fill-transparent [stroke:var(--warning-foreground)] [stroke-width:1] opacity-0"
        cx="12"
        cy="12"
        r="11"
      />
      <g transform="rotate(-32 12 12)">
        <circle
          className="[transform-box:fill-box] [transform-origin:center] fill-transparent [stroke-width:1.6] [stroke-linecap:round] [stroke:var(--destructive-foreground)] [stroke-dasharray:2_3]"
          cx="12"
          cy="12"
          r="8.5"
          strokeDasharray="21.7 5"
        />
        <g className="[transform-box:fill-box] [transform-origin:center] fill-foreground">
          <circle cx="3.87" cy="14.47" r="1.75" />
          <circle cx="20.13" cy="9.53" r="1.75" />
        </g>
      </g>
      <circle className="[transform-box:fill-box] [transform-origin:center] fill-destructive-foreground" cx="12" cy="12" r="3.4" />
    </svg>
  );
}

export function StrangeMark({ state = "idle", size = 24 }: { state?: OrbitState; size?: number }) {
  return (
    <span
      className="inline-flex items-center justify-center flex-none w-6 h-6 rounded-md bg-warning/14 text-[color-mix(in_oklch,_var(--warning-foreground)_70%,_var(--muted-foreground))]"
      style={{ width: size, height: size, borderRadius: size * 0.3 }}
    >
      <Orbit size={Math.round(size * 0.74)} state={state} />
    </span>
  );
}
