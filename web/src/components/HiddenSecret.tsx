import { TriangleAlert } from "lucide-react";
import { agentName, hiddenFromAgent } from "../claudeenv";
import { t } from "../i18n";

// HiddenSecret warns, for a secret named as one of the variables that choose Claude Code's account, that the agent's
// Claude Code never gets it, only the checks and the setup do, and offers a name the agent does get; nothing for any
// other name.
export function HiddenSecret({ name, onRename }: { name: string; onRename?: (name: string) => void }) {
  if (!hiddenFromAgent(name)) return null;
  const other = agentName(name);
  return (
    <div className="hidden-secret" role="note">
      <TriangleAlert size={14} className="hidden-secret-icon" />
      <div>
        <div>{t("secrets.hidden", { name })}</div>
        <div className="faint">{t("secrets.hiddenWhy", { other })}</div>
        {onRename && (
          <button className="btn small hidden-secret-use" onClick={() => onRename(other)}>
            {t("secrets.hiddenUse", { other })}
          </button>
        )}
      </div>
    </div>
  );
}
