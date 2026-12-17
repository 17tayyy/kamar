// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { Autocomplete } from "@base-ui/react/autocomplete";
import { Dialog } from "@base-ui/react/dialog";
import { SearchIcon } from "lucide-react";
import { useRef, type ComponentProps } from "react";

import { cn } from "~/lib/utils";
import { DIALOG_BACKDROP_CLASS, DIALOG_POPUP_CLASS } from "./dialog-styles";
import { Kbd, KbdGroup } from "./kbd";
import { ScrollArea } from "./scroll-area";

const CommandDialog = Dialog.Root;

function CommandDialogPopup({ className, children, ...props }: Dialog.Popup.Props) {
  const popup = useRef<HTMLDivElement>(null);
  return (
    <Dialog.Portal>
      <Dialog.Backdrop className={cn(DIALOG_BACKDROP_CLASS, "data-ending-style:pointer-events-none")} data-slot="command-dialog-backdrop" />
      <Dialog.Viewport
        className="pointer-events-none fixed inset-0 z-50 flex flex-col items-center px-4 pt-[max(--spacing(4),4vh)] pb-[max(--spacing(4),4vh)] sm:pt-[max(min(25vh,calc(90vh-26.25rem)),10vh)] sm:pb-[10vh]"
        data-slot="command-dialog-viewport"
      >
        <Dialog.Popup
          className={cn(DIALOG_POPUP_CLASS, "pointer-events-auto max-h-105 max-w-xl text-foreground data-ending-style:pointer-events-none", className)}
          data-slot="command-dialog-popup"
          initialFocus={() => popup.current?.querySelector<HTMLInputElement>('input:not(:disabled):not([aria-hidden="true"])') ?? true}
          ref={popup}
          {...props}
        >
          {children}
        </Dialog.Popup>
      </Dialog.Viewport>
    </Dialog.Portal>
  );
}

const Command: typeof Autocomplete.Root = ((props: ComponentProps<typeof Autocomplete.Root>) => (
  <Autocomplete.Root autoHighlight="always" inline keepHighlight open {...props} />
)) as typeof Autocomplete.Root;

function CommandInput({ className, ...props }: Autocomplete.Input.Props) {
  return (
    <div className="relative flex items-center border-b border-foreground/[0.07]">
      <SearchIcon aria-hidden="true" className="pointer-events-none absolute start-4 size-4 text-muted-foreground" />
      <Autocomplete.Input
        className={cn("h-12 w-full bg-transparent ps-11 pe-4 text-base outline-none placeholder:text-muted-foreground sm:text-sm", className)}
        data-slot="command-input"
        {...props}
      />
    </div>
  );
}

function CommandList({ className, ...props }: Autocomplete.List.Props) {
  return (
    <ScrollArea className="flex min-h-0 flex-1 flex-col" observeContent radius="none" scrollFade>
      <Autocomplete.List className={cn("not-empty:scroll-py-2 not-empty:p-2", className)} data-slot="command-list" {...props} />
    </ScrollArea>
  );
}

function CommandGroup({ className, ...props }: Autocomplete.Group.Props) {
  return <Autocomplete.Group className={cn("[[role=group]+&]:mt-1.5", className)} data-slot="command-group" {...props} />;
}

function CommandGroupLabel({ className, ...props }: Autocomplete.GroupLabel.Props) {
  return <Autocomplete.GroupLabel className={cn("px-2 py-1.5 font-medium text-muted-foreground text-xs", className)} data-slot="command-group-label" {...props} />;
}

const CommandCollection = Autocomplete.Collection;

function CommandItem({ className, ...props }: Autocomplete.Item.Props) {
  return (
    <Autocomplete.Item
      className={cn(
        "flex min-h-8 cursor-pointer select-none items-center gap-2 rounded-lg px-2 py-1.5 text-sm outline-none data-highlighted:bg-accent data-highlighted:text-accent-foreground [&_svg:not([class*='size-'])]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground",
        className,
      )}
      data-slot="command-item"
      {...props}
    />
  );
}

function CommandEmpty({ className, ...props }: Autocomplete.Empty.Props) {
  return <Autocomplete.Empty className={cn("not-empty:py-10 text-center text-muted-foreground text-sm", className)} data-slot="command-empty" {...props} />;
}

function CommandShortcut({ keys, className }: { keys: string[]; className?: string }) {
  return (
    <KbdGroup className={cn("ms-auto", className)} data-slot="command-shortcut">
      {keys.map((key) => (
        <Kbd key={key}>{key}</Kbd>
      ))}
    </KbdGroup>
  );
}

function CommandFooter({ className, ...props }: ComponentProps<"div">) {
  return (
    <div
      className={cn(
        "flex items-center gap-4 rounded-b-[calc(var(--radius-2xl)-1px)] border-t border-foreground/[0.07] bg-foreground/[0.025] px-4 py-2.5 text-muted-foreground text-xs",
        className,
      )}
      data-slot="command-footer"
      {...props}
    />
  );
}

export {
  Command,
  CommandCollection,
  CommandDialog,
  CommandDialogPopup,
  CommandEmpty,
  CommandFooter,
  CommandGroup,
  CommandGroupLabel,
  CommandInput,
  CommandItem,
  CommandList,
  CommandShortcut,
};
