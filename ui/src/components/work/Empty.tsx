import type { ReactNode } from "react";
import { cn } from "~/lib/utils";

// Drawings in one family, built on the portal's broken ring: neutral lines with one orange touch.
const drawings: Record<string, ReactNode> = {
  calm: (
    <>
      <circle cx="28" cy="28" r="18" fill="none" stroke="currentColor" strokeWidth="1.5" strokeDasharray="88 25" strokeLinecap="round" transform="rotate(-60 28 28)" />
      <path d="M20 28.5l5.5 5.5L37 22.5" fill="none" stroke="var(--warning-foreground)" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
    </>
  ),
  tasks: (
    <>
      <rect x="10" y="14" width="36" height="28" rx="6" fill="none" stroke="currentColor" strokeWidth="1.5" />
      <path d="M17 24h14M17 31h22" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
      <circle cx="42" cy="14" r="5" fill="var(--card)" stroke="var(--warning-foreground)" strokeWidth="1.6" />
    </>
  ),
  pulls: (
    <>
      <circle cx="18" cy="16" r="4" fill="none" stroke="currentColor" strokeWidth="1.5" />
      <circle cx="18" cy="40" r="4" fill="none" stroke="currentColor" strokeWidth="1.5" />
      <circle cx="38" cy="40" r="4" fill="none" stroke="var(--warning-foreground)" strokeWidth="1.6" />
      <path d="M18 20v16M38 36V24a6 6 0 00-6-6h-6" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
      <path d="M29 15l-3 3 3 3" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
    </>
  ),
  shipped: (
    <>
      <path d="M8 44h40" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
      <path d="M28 12c6 4 8 12 6 22h-12c-2-10 0-18 6-22z" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round" />
      <circle cx="28" cy="23" r="2.6" fill="var(--warning-foreground)" />
      <path d="M22 34l-4 5M34 34l4 5" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
    </>
  ),
  search: (
    <>
      <circle cx="25" cy="25" r="11" fill="none" stroke="currentColor" strokeWidth="1.5" />
      <path d="M33 33l9 9" stroke="var(--warning-foreground)" strokeWidth="1.8" strokeLinecap="round" />
    </>
  ),
  talk: (
    <>
      <circle cx="28" cy="28" r="18" fill="none" stroke="currentColor" strokeWidth="1.5" strokeDasharray="88 25" strokeLinecap="round" transform="rotate(-20 28 28)" />
      <circle cx="11.5" cy="33" r="2.2" fill="currentColor" />
      <circle cx="44.5" cy="23" r="2.2" fill="currentColor" />
      <circle cx="28" cy="28" r="6.5" fill="var(--warning-foreground)" />
    </>
  ),
};

export function Empty({
  kind = "calm",
  title,
  desc,
  children,
  small,
}: {
  kind?: keyof typeof drawings | string;
  title: string;
  desc?: string;
  children?: ReactNode;
  small?: boolean;
}) {
  return (
    <div className={cn("flex flex-col items-center gap-2 px-6 py-16 text-center text-sm" + (small ? " min-h-0 px-4 py-5" : ""))}>
      {!small && (
        <svg width="56" height="56" viewBox="0 0 56 56" aria-hidden="true">
          {drawings[kind] || drawings.calm}
        </svg>
      )}
      <div className="min-w-0 flex-1 overflow-hidden text-ellipsis whitespace-nowrap font-medium text-sm">{title}</div>
      {desc && <div className="max-w-[36ch] text-muted-foreground">{desc}</div>}
      {children && <div className="flex gap-2 mt-3.5">{children}</div>}
    </div>
  );
}
