// Orbit is Strange's mark: a core, the orchestrator, on a ring broken by two satellites, its agents. Its state moves
// it: thinking turns the satellites, using a tool ticks the ring, waiting on the user glows.
export type OrbitState = "idle" | "thinking" | "tool" | "waiting" | "error";

export function Orbit({ size = 18, state = "idle" }: { size?: number; state?: OrbitState }) {
  return (
    <svg className={"orbit " + state} width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
      <circle className="halo" cx="12" cy="12" r="11" />
      <g transform="rotate(-32 12 12)">
        <circle className="ring" cx="12" cy="12" r="8.5" strokeDasharray="21.7 5" />
        <g className="sats">
          <circle cx="3.87" cy="14.47" r="1.75" />
          <circle cx="20.13" cy="9.53" r="1.75" />
        </g>
      </g>
      <circle className="core" cx="12" cy="12" r="3.4" />
    </svg>
  );
}

export function StrangeMark({ state = "idle", size = 24 }: { state?: OrbitState; size?: number }) {
  return (
    <span className="mark" style={{ width: size, height: size, borderRadius: size * 0.3 }}>
      <Orbit size={Math.round(size * 0.74)} state={state} />
    </span>
  );
}
