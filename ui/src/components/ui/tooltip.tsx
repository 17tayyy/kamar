// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { Tooltip as TooltipPrimitive } from "@base-ui/react/tooltip";
import type { ReactElement, ReactNode } from "react";

import { Kbd } from "./kbd";

const TooltipProvider = TooltipPrimitive.Provider;

// Hint names the control it wraps, with the keys that do the same.
function Hint({ label, keys, side = "bottom", children }: { label: ReactNode; keys?: string[]; side?: TooltipPrimitive.Positioner.Props["side"]; children: ReactElement }) {
  return (
    <TooltipPrimitive.Root>
      <TooltipPrimitive.Trigger data-slot="tooltip-trigger" render={children as ReactElement<Record<string, unknown>>} />
      <TooltipPrimitive.Portal>
        <TooltipPrimitive.Positioner className="pointer-events-none z-[140] max-w-(--available-width)" side={side} sideOffset={4}>
          <TooltipPrimitive.Popup
            className="flex origin-(--transform-origin) items-center gap-2 rounded-md border bg-popover px-2 py-1 text-popover-foreground text-xs shadow-md/5 transition-[scale,opacity] data-ending-style:scale-98 data-starting-style:scale-98 data-ending-style:opacity-0 data-starting-style:opacity-0 data-instant:duration-0"
            data-slot="tooltip-popup"
          >
            {label}
            {keys && (
              <span className="flex gap-0.5">
                {keys.map((k) => (
                  <Kbd key={k}>{k}</Kbd>
                ))}
              </span>
            )}
          </TooltipPrimitive.Popup>
        </TooltipPrimitive.Positioner>
      </TooltipPrimitive.Portal>
    </TooltipPrimitive.Root>
  );
}

export { Hint, TooltipProvider };
