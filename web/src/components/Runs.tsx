import type { Cost, CostPart } from "../api";
import { took, usd } from "../format";
import { t, tn, type Key } from "../i18n";
import { tokensText, tokensTitle } from "./Cost";

const tones: Partial<Record<CostPart, string>> = { plan: "purple", task: "yellow", trial: "blue", reviewer: "green", notes: "gray", learn: "faint" };

// tone is the color of a part of the cost: the agent's rounds after the first are orange, as more work it was given.
function tone(part: CostPart): string {
  return tones[part] || "orange";
}

// Runs is what a task's runs cost, the tokens they used and how long the agents took, with a bar of each part's share
// of the cost and the list of the parts.
export function Runs({ cost }: { cost: Cost }) {
  const paid = cost.parts.filter((p) => p.usd > 0);
  return (
    <div className="tk-runs">
      <div className="tk-stats">
        <div title={t("cost.note")}>
          <b className="num">{usd(cost.usd)}</b>
          <span>{t("runs.estimated")}</span>
        </div>
        {cost.tokens && (
          <div title={tokensTitle(cost.tokens)}>
            <b className="num">{tokensText(cost.tokens)}</b>
            <span>{t("runs.tokens")}</span>
          </div>
        )}
        {!!cost.seconds && (
          <div>
            <b className="num">{took(cost.seconds)}</b>
            <span>{t("runs.agentTime")}</span>
          </div>
        )}
      </div>
      {paid.length > 0 && (
        <div className="tk-bar" aria-hidden>
          {paid.map((p) => (
            <span key={p.part} className={"tk-seg " + tone(p.part)} style={{ flexGrow: p.usd }} />
          ))}
        </div>
      )}
      {cost.parts.map((p) => (
        <div className="tk-part" key={p.part} title={tokensTitle(p.tokens)}>
          <span className={"tk-seg tk-swatch " + tone(p.part)} />
          <span className="tk-part-name">
            {t(("cost.part." + p.part) as Key)}
            {p.runs > 1 && <span className="faint"> · {tn("cost.runsN", p.runs)}</span>}
          </span>
          <span className="num">{usd(p.usd)}</span>
        </div>
      ))}
    </div>
  );
}
