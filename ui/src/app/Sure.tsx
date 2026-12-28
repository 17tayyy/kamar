import { Trash2 } from "lucide-react";
import { useSyncExternalStore, type ReactNode } from "react";
import { t } from "~/i18n";
import { useEscape } from "~/lib/escape";
import { cn } from "~/lib/utils";
import { focus, mainButton, plainButton } from "./look";
import { askSure, sureNow, watchSure } from "./askSure";

// Sure is the window that asks before what cannot be undone, such as deleting a work.
export function Sure() {
  const now = useSyncExternalStore(watchSure, sureNow);
  if (!now) return null;
  return <SureWindow close={() => askSure()} icon={now.icon ?? <Trash2 />} run={now.run} says={now.says} title={now.title} yes={now.yes} />;
}

export function SureWindow({ title, says, yes, icon, run, close }: { title: string; says: string; yes: string; icon: ReactNode; run: () => unknown; close: () => void }) {
  useEscape(close);
  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-app-veil px-4 phone:place-items-end phone:pb-4" onMouseDown={(e) => e.target === e.currentTarget && close()}>
      <div
        aria-label={title}
        className="w-full max-w-110 rounded-app-dialog border border-app-line bg-app-card p-4.5 text-app text-app-fg shadow-app-pop"
        data-confirm=""
        role="alertdialog"
      >
        <p className="font-semibold wrap-anywhere">{title}</p>
        <p className="mt-1.5 mb-4 wrap-anywhere text-app-fg2">{says}</p>
        <div className="flex flex-wrap gap-2 [&>button]:flex-[1_0_auto]">
          <button
            autoFocus
            className={cn(mainButton, focus)}
            data-deed="sure"
            onClick={() => {
              close();
              void run();
            }}
            type="button"
          >
            {icon}
            {yes}
          </button>
          <button className={cn(plainButton, focus)} onClick={close} type="button">
            {t("common.cancel")}
          </button>
        </div>
      </div>
    </div>
  );
}
