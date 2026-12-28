import type { ReactNode } from "react";

// The pieces of the forms of scheduled tasks, guards and the settings.

export function Failure({ children }: { children: ReactNode }) {
  return (
    <div
      className="wrap-anywhere flex flex-col items-start gap-2 rounded-lg border border-destructive/24 bg-destructive/6 px-3 py-2 text-destructive-foreground text-sm"
      role="alert"
    >
      {children}
    </div>
  );
}
