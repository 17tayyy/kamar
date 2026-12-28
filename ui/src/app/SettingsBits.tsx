import { Check, TriangleAlert } from "lucide-react";
import type { ReactNode } from "react";
import { cn } from "~/lib/utils";
import { focus, plainButton } from "./look";

// Line is a row of what is no setting: its name, what it says and its buttons at the right, and below, what opens in it.
export function Line({ id, title, says, end, children }: { id: string; title: ReactNode; says?: ReactNode; end?: ReactNode; children?: ReactNode }) {
  return (
    <div className="border-app-line border-b py-2.75 last:border-b-0 phone:py-3.25" data-row={id}>
      <div className="flex min-h-7.5 items-center gap-x-4 gap-y-2 phone:flex-wrap phone:gap-x-3.5">
        <div className="min-w-0 flex-1 phone:flex-[1_1_180px]">
          <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 wrap-anywhere font-medium phone:text-app-touch">{title}</div>
          {says}
        </div>
        {end && <div className="flex shrink-0 items-center gap-2 phone:max-w-full phone:flex-wrap">{end}</div>}
      </div>
      {children && <div className="mt-2.5">{children}</div>}
    </div>
  );
}

export const Do = ({ children, run, name, disabled }: { children: ReactNode; run: () => void; name?: string; disabled?: boolean }) => (
  <button className={cn(plainButton, focus)} data-do={name} disabled={disabled} onClick={run} type="button">
    {children}
  </button>
);

// Mark says in a word how a thing is.
export function Mark({ tone = "plain", children }: { tone?: "good" | "bad" | "plain"; children: ReactNode }) {
  return (
    <span
      className={cn(
        "inline-flex h-5 shrink-0 items-center gap-1 whitespace-nowrap rounded-app-badge px-1.5 font-medium text-app-xs [&>svg]:size-3",
        tone === "good" ? "bg-app-green-soft text-app-green" : tone === "bad" ? "bg-app-red-soft text-app-red" : "bg-app-gray-soft text-app-fg2",
      )}
      data-mark={tone}
    >
      {tone === "good" ? <Check aria-hidden="true" /> : tone === "bad" ? <TriangleAlert aria-hidden="true" /> : null}
      {children}
    </span>
  );
}
