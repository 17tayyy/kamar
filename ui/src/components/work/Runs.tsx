import type { Cost, CostPart } from "~/data/work";
import { took, usd } from "~/work/format";
import { t, tn, type Key } from "~/i18n";
import { tokensText, tokensTitle } from "~/components/work/Cost";
import { cn } from "~/lib/utils";

const tones: Partial<Record<CostPart, string>> = {
  plan: "bg-merged",
  task: "bg-warning",
  trial: "bg-info",
  reviewer: "bg-success",
  notes: "bg-muted-foreground",
  learn: "bg-muted-foreground/40",
};

// tone is the color of a part of the cost: the agent's rounds after the first are a paler shade of its first, as more of the same work.
function tone(part: CostPart): string {
  return tones[part] || "bg-warning/50";
}

// Runs is what a task's runs cost, the tokens they used and how long the agents took, with a bar of each part's share
// of the cost and the list of the parts.
export function Runs({ cost }: { cost: Cost }) {
  const paid = cost.parts.filter((p) => p.usd > 0);
  return (
    <div>
      <div className="grid [grid-template-columns:repeat(3,_minmax(0,_1fr))] gap-2 mb-3 [&>div]:grid [&_b]:text-foreground [&_b]:text-base [&_b]:font-medium [&_span]:text-muted-foreground [&_span]:text-xs max-w-105">
        <div title={t("cost.note")}>
          <b className="tabular-nums">{usd(cost.usd)}</b>
          <span>{t("runs.estimated")}</span>
        </div>
        {cost.tokens && (
          <div title={tokensTitle(cost.tokens)}>
            <b className="tabular-nums">{tokensText(cost.tokens)}</b>
            <span>{t("runs.tokens")}</span>
          </div>
        )}
        {!!cost.seconds && (
          <div>
            <b className="tabular-nums">{took(cost.seconds)}</b>
            <span>{t("runs.agentTime")}</span>
          </div>
        )}
      </div>
      {paid.length > 0 && (
        <div className="flex gap-0.5 h-1.5 mb-2" aria-hidden>
          {paid.map((p) => (
            <span key={p.part} className={cn("basis-0 min-w-[3px] rounded-[2px] " + tone(p.part))} style={{ flexGrow: p.usd }} />
          ))}
        </div>
      )}
      {cost.parts.map((p) => (
        <div className="grid [grid-template-columns:8px_minmax(0,_1fr)_auto] items-center gap-[9px] min-h-6.5 text-muted-foreground" key={p.part} title={tokensTitle(p.tokens)}>
          <span className={cn("basis-0 min-w-[3px] rounded-[2px] w-2 h-2 " + tone(p.part))} />
          <span>
            {t(("cost.part." + p.part) as Key)}
            {p.runs > 1 && <span className="text-muted-foreground"> · {tn("cost.runsN", p.runs)}</span>}
          </span>
          <span className="tabular-nums">{usd(p.usd)}</span>
        </div>
      ))}
    </div>
  );
}
