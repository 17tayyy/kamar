import { cn } from "~/lib/utils";
// Orbit is Strange's mark: a core, the orchestrator, on a ring broken by two satellites, its agents. Its state moves
// it: thinking or using a tool turns the satellites, waiting on the user glows.
export type OrbitState = "idle" | "thinking" | "tool" | "waiting" | "error";

export function Orbit({ size = 18, state = "idle" }: { size?: number; state?: OrbitState }) {
  return (
    <svg className={"block flex-none overflow-visible"} width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
      <circle
        className={cn("fill-transparent [stroke:var(--warning-foreground)] [stroke-width:1]", state === "waiting" ? "opacity-45 motion-safe:animate-status-pulse" : "opacity-0")}
        cx="12"
        cy="12"
        r="11"
      />
      <g transform="rotate(-32 12 12)">
        <circle
          className={cn("fill-transparent [stroke-width:1.6] [stroke-linecap:round]", state === "error" ? "[stroke:var(--destructive-foreground)]" : "[stroke:currentColor]")}
          cx="12"
          cy="12"
          r="8.5"
          strokeDasharray="21.7 5"
        />
        <g className={cn("[transform-box:fill-box] [transform-origin:center] fill-foreground", (state === "thinking" || state === "tool") && "motion-safe:animate-spin")}>
          <circle cx="3.87" cy="14.47" r="1.75" />
          <circle cx="20.13" cy="9.53" r="1.75" />
        </g>
      </g>
      <circle className={state === "error" ? "fill-destructive-foreground" : "fill-warning-foreground"} cx="12" cy="12" r="3.4" />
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
