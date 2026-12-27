import { TriangleAlert } from "lucide-react";
import { agentName, hiddenFromAgent } from "~/work/claudeenv";
import { t } from "~/i18n";
import { focus, smallButton } from "~/app/look";
import { cn } from "~/lib/utils";

// HiddenSecret warns, for a secret named as one of the variables that choose Claude Code's account, that the agent's
// Claude Code never gets it, only the checks and the setup do, and offers a name the agent does get; nothing for any
// other name.
export function HiddenSecret({ name, onRename }: { name: string; onRename?: (name: string) => void }) {
  if (!hiddenFromAgent(name)) return null;
  const other = agentName(name);
  return (
    <div className="flex gap-2 px-3 py-2.5 rounded-app-card bg-app-soft text-app-sm" role="note">
      <TriangleAlert size={14} className="flex-none mt-0.5 text-app-amber" />
      <div>
        <div>{t("secrets.hidden", { name })}</div>
        <div className="text-app-mut">{t("secrets.hiddenWhy", { other })}</div>
        {onRename && (
          <button className={cn(smallButton, "mt-2", focus)} onClick={() => onRename(other)} type="button">
            {t("secrets.hiddenUse", { other })}
          </button>
        )}
      </div>
    </div>
  );
}
