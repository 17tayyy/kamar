import type { ReactNode } from "react";
import { cn } from "~/lib/utils";

// Tone is one of the tokens' colors, for the pieces that take one.
export type Tone = "gray" | "accent" | "green" | "orange" | "red" | "yellow" | "blue" | "purple";

export const toneText: Record<Tone, string> = {
  gray: "text-muted-foreground",
  accent: "text-warning-foreground",
  green: "text-success-foreground",
  orange: "text-warning-foreground",
  red: "text-destructive-foreground",
  yellow: "text-warning-foreground",
  blue: "text-info-foreground",
  purple: "text-merged-foreground",
};

export const toneFill: Record<Tone, string> = {
  gray: "bg-muted-foreground/10",
  accent: "bg-warning/12",
  green: "bg-success/12",
  orange: "bg-warning/12",
  red: "bg-destructive/10",
  yellow: "bg-warning/12",
  blue: "bg-info/12",
  purple: "bg-merged/12",
};

export const toneDot: Record<Tone, string> = {
  gray: "bg-muted-foreground",
  accent: "bg-warning",
  green: "bg-success",
  orange: "bg-warning",
  red: "bg-destructive",
  yellow: "bg-warning",
  blue: "bg-info",
  purple: "bg-merged",
};

// Chip is a thin label tinted with its color: a state, a check, a count.
export function Chip({ tone = "gray", title, children }: { tone?: Tone; title?: string; children: ReactNode }) {
  return (
    <span className={cn("inline-flex h-5 max-w-full items-center gap-1 rounded-md px-1.5 font-medium text-xs", toneFill[tone], toneText[tone])} title={title}>
      <span className="min-w-0 truncate">{children}</span>
    </span>
  );
}
