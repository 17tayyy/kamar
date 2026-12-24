import { GitMerge } from "lucide-react";
import { useSyncExternalStore } from "react";
import { t } from "~/i18n";
import { useEscape } from "~/lib/escape";
import { cn } from "~/lib/utils";
import { ask, askingNow, land, surely, watchAsking } from "./land";
import { focus, mainButton, plainButton } from "./look";

// LandSure is the window that asks before merging from a menu what has a high risk or a check in red.
export function LandSure() {
  const now = useSyncExternalStore(watch, askingNow);
  return now ? <Window key={now.on.pull} now={now} /> : null;
}

const watch = (w: () => void) => {
  const stop = watchAsking(w);
  return () => void stop();
};

function Window({ now: { on, why } }: { now: NonNullable<ReturnType<typeof askingNow>> }) {
  useEscape(() => ask());
  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-app-veil px-4 phone:place-items-end phone:pb-4" onMouseDown={(e) => e.target === e.currentTarget && ask()}>
      <div
        aria-label={on.title}
        className="w-full max-w-110 rounded-app-dialog border border-app-line bg-app-card p-4.5 text-app text-app-fg shadow-app-pop"
        data-confirm=""
        role="alertdialog"
      >
        <p className="font-semibold wrap-anywhere">{on.title}</p>
        <p className="mt-1.5 mb-4 wrap-anywhere text-app-fg2">{surely(why)}</p>
        <div className="flex flex-wrap gap-2 [&>button]:flex-[1_0_auto]">
          <button
            autoFocus
            className={cn(mainButton, focus)}
            data-deed="sure"
            onClick={() => {
              ask();
              void land(on, true);
            }}
            type="button"
          >
            <GitMerge />
            {t("detail.mergeAnyway")}
          </button>
          <button className={cn(plainButton, focus)} onClick={() => ask()} type="button">
            {t("common.cancel")}
          </button>
        </div>
      </div>
    </div>
  );
}
