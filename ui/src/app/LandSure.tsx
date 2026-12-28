import { GitMerge } from "lucide-react";
import { useSyncExternalStore } from "react";
import { t } from "~/i18n";
import { plain as unmarked } from "~/work/fold";
import { ask, askingNow, land, surely, watchAsking } from "./land";
import { SureWindow } from "./Sure";

// LandSure is the window that asks before merging from a menu what has a high risk or a check in red.
export function LandSure() {
  const now = useSyncExternalStore(watch, askingNow);
  if (!now) return null;
  const { on, why } = now;
  return (
    <SureWindow close={() => ask()} icon={<GitMerge />} key={on.pull} run={() => land(on, true)} says={surely(why)} title={unmarked(on.title)} yes={t("detail.mergeAnyway")} />
  );
}

const watch = (w: () => void) => {
  const stop = watchAsking(w);
  return () => void stop();
};
