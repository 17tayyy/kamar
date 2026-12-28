import { Dialog } from "@base-ui/react/dialog";
import type { ReactNode } from "react";
import { cn } from "~/lib/utils";

interface Props {
  open: boolean;
  onClose: () => void;
  label: string;
  phone: boolean;
  // narrow is for a question, as wide as the one that asks before what cannot be undone.
  narrow?: boolean;
  children: ReactNode;
}

// Layer is a window over the app, which on a phone comes from its foot.
export function Layer({ open, onClose, label, phone, narrow, children }: Props) {
  return (
    <Dialog.Root onOpenChange={(to) => !to && onClose()} open={open}>
      <Dialog.Portal>
        <Dialog.Backdrop className="fixed inset-0 z-50 bg-app-veil" />
        <Dialog.Viewport className={cn("pointer-events-none fixed inset-0 z-50 flex justify-center", phone ? "items-end" : "items-start px-4 pt-[11vh] pb-4")}>
          <Dialog.Popup
            aria-label={label}
            className={cn(
              "pointer-events-auto flex min-w-0 max-w-full animate-app-pop flex-col overflow-hidden border border-app-line bg-app-card text-app text-app-fg shadow-app-pop outline-none motion-reduce:animate-none",
              phone ? "max-h-[84dvh] w-full rounded-t-app-sheet pb-[env(safe-area-inset-bottom)]" : cn("max-h-[70vh] rounded-app-dialog", narrow ? "w-110" : "w-app-dialog"),
            )}
          >
            {children}
          </Dialog.Popup>
        </Dialog.Viewport>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
