import { TriangleAlert } from "lucide-react";
import { agentName, hiddenFromAgent } from "~/work/claudeenv";
import { t } from "~/i18n";
import { Button } from "~/components/ui/button";

// HiddenSecret warns, for a secret named as one of the variables that choose Claude Code's account, that the agent's
// Claude Code never gets it, only the checks and the setup do, and offers a name the agent does get; nothing for any
// other name.
export function HiddenSecret({ name, onRename }: { name: string; onRename?: (name: string) => void }) {
  if (!hiddenFromAgent(name)) return null;
  const other = agentName(name);
  return (
    <div className="flex gap-2 px-3 py-2.5 rounded-[9px] bg-muted text-xs leading-[1.45]" role="note">
      <TriangleAlert size={14} className="flex-none mt-0.5 text-warning-foreground" />
      <div>
        <div>{t("secrets.hidden", { name })}</div>
        <div className="text-muted-foreground">{t("secrets.hiddenWhy", { other })}</div>
        {onRename && (
          <Button variant="outline" className="h-6 px-2 py-0 text-xs mt-2" onClick={() => onRename(other)}>
            {t("secrets.hiddenUse", { other })}
          </Button>
        )}
      </div>
    </div>
  );
}
