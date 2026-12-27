import { ChevronDown } from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "~/components/ui/button";
import { Menu, MenuPopup, MenuRadioGroup, MenuRadioItem, MenuTrigger } from "~/components/ui/menu";
import { cn } from "~/lib/utils";

export interface SelectOption {
  value: string;
  label: ReactNode;
  hint?: string;
}

// Select picks one of a few options, each with a hint on its right when it has one.
export function Select({
  value,
  options,
  onChange,
  label,
  align = "left",
  className,
  popup,
  disabled,
  icon,
  finalFocus,
}: {
  value: string;
  options: SelectOption[];
  onChange: (value: string) => void;
  label?: string;
  align?: "left" | "right";
  className?: string;
  // popup is the look of its list, when it is not that of the pages of before.
  popup?: string;
  disabled?: boolean;
  icon?: ReactNode;
  // finalFocus says whether the focus goes back to it as its list closes: always, when it says nothing.
  finalFocus?: () => boolean;
}) {
  return (
    <Menu>
      <MenuTrigger disabled={disabled} render={<Button aria-label={label} className={cn("min-w-0 max-w-64 justify-between font-normal", className)} variant="outline" />}>
        {icon}
        <span className="truncate">{options.find((o) => o.value === value)?.label ?? value}</span>
        <ChevronDown className="text-muted-foreground" />
      </MenuTrigger>
      <MenuPopup align={align === "right" ? "end" : "start"} className={popup} finalFocus={finalFocus}>
        <MenuRadioGroup onValueChange={(v) => onChange(String(v))} value={value}>
          {options.map((o) => (
            <MenuRadioItem key={o.value} value={o.value}>
              <span className="min-w-0 truncate">{o.label}</span>
              {o.hint && <span className="ms-auto ps-3 text-muted-foreground text-xs tabular-nums">{o.hint}</span>}
            </MenuRadioItem>
          ))}
        </MenuRadioGroup>
      </MenuPopup>
    </Menu>
  );
}
