// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { cva } from "class-variance-authority";
import type { ComponentProps } from "react";

import { cn } from "~/lib/utils";

// A row of the sidebar: a link or a button with an icon, its name and what stands at its end.
const sidebarRow = cva(
  "flex w-full min-w-0 shrink-0 cursor-pointer items-center gap-2 rounded-[var(--control-radius)] px-2.5 text-left text-sm outline-none transition-colors hover:bg-sidebar-row-hover hover:text-sidebar-foreground focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring aria-[current=page]:bg-sidebar-row-selected aria-[current=page]:text-sidebar-foreground data-popup-open:bg-sidebar-row-hover pointer-coarse:min-h-10 [&>svg:not([class*='size-'])]:size-4 [&>svg]:shrink-0",
  {
    defaultVariants: { tone: "section" },
    variants: {
      tone: {
        section: "h-7.5 font-medium text-sidebar-muted-foreground",
        chat: "h-7.5 text-sidebar-foreground/85",
      },
    },
  },
);

function SidebarLabel({ className, ...props }: ComponentProps<"div">) {
  return <div className={cn("flex h-7 shrink-0 items-center px-2.5 font-medium text-sidebar-muted-foreground text-xs", className)} data-slot="sidebar-label" {...props} />;
}

export { SidebarLabel, sidebarRow };
