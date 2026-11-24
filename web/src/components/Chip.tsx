import type { ReactNode } from "react";

// Tone is one of the tokens' colors, for the pieces that take one.
export type Tone = "gray" | "accent" | "green" | "orange" | "red" | "yellow" | "blue" | "purple";

// Chip is a thin label with a dot of its color before the text: a state, a check, a count.
export function Chip({ tone = "gray", title, children }: { tone?: Tone; title?: string; children: ReactNode }) {
  return (
    <span className={"ui-chip " + tone} title={title}>
      <span className="ui-dot" />
      {children}
    </span>
  );
}
