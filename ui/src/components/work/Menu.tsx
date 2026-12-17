import { Menu as MenuPrimitive } from "@base-ui/react/menu";
import type { ReactNode } from "react";
import { Button } from "~/components/ui/button";
import { Menu as MenuRoot, MenuPopup, MenuTrigger } from "~/components/ui/menu";
import { cn } from "~/lib/utils";
import { link } from "~/router";

export interface Action {
  icon: ReactNode;
  label: ReactNode;
  run: () => void;
  danger?: boolean;
}

// Menu is a button that opens the actions of what it goes with.
export function Menu({ label, icon, actions }: { label: string; icon: ReactNode; actions: Action[] }) {
  return (
    <MenuRoot>
      <MenuTrigger render={<Button aria-label={label} size="icon-sm" title={label} variant="ghost-muted" />}>{icon}</MenuTrigger>
      <MenuPopup align="end">
        {actions.map((a, i) => (
          <MenuPrimitive.Item
            className={cn(
              "flex min-h-8 cursor-pointer select-none items-center gap-2 rounded-sm px-2 py-1 text-sm outline-none data-highlighted:bg-accent sm:min-h-7 [&_svg]:size-3.5 [&_svg]:shrink-0",
              a.danger ? "text-destructive-foreground" : "[&_svg]:text-muted-foreground",
            )}
            key={i}
            onClick={a.run}
          >
            {a.icon} {a.label}
          </MenuPrimitive.Item>
        ))}
      </MenuPopup>
    </MenuRoot>
  );
}

// copyLink copies the address of a page of this app.
export function copyLink(to: string, done: () => void) {
  navigator.clipboard?.writeText(location.origin + link(to).href).then(done, () => {});
}
