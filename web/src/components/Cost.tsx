import type { Cost, Tokens } from "../api";
import { tokenCount, usd } from "../format";
import { locale, t, tn, type Key } from "../i18n";

function allTokens(k: Tokens): number {
  return k.input + k.output + k.cache_write + k.cache_read;
}

// tokensTitle says each kind of tokens, for a title.
export function tokensTitle(k?: Tokens): string | undefined {
  if (!k) return undefined;
  const n = (x: number) => x.toLocaleString(locale);
  return t("cost.tokensTitle", { input: n(k.input), output: n(k.output), write: n(k.cache_write), read: n(k.cache_read) });
}

export function tokensText(k: Tokens): string {
  return tokenCount(allTokens(k));
}

// CostBreakdown is what a task's runs cost, in all and by part, with the tokens they used and what the figure is.
export function CostBreakdown({ cost }: { cost: Cost }) {
  return (
    <div className="cost">
      <div className="cost-total">
        <span>{t("cost.total")}</span>
        <span className="num strong">{usd(cost.usd)}</span>
      </div>
      {cost.parts.map((p) => (
        <div className="cost-line" key={p.part} title={tokensTitle(p.tokens)}>
          <span>
            {t(("cost.part." + p.part) as Key)}
            {p.runs > 1 && <span className="faint"> · {tn("cost.runsN", p.runs)}</span>}
          </span>
          <span className="num">{usd(p.usd)}</span>
        </div>
      ))}
      <div className="cost-foot faint" title={tokensTitle(cost.tokens)}>
        {cost.tokens ? t("cost.tokens", { total: tokensText(cost.tokens), cached: tokenCount(cost.tokens.cache_read) }) : t("cost.noTokens")}
      </div>
      <div className="cost-foot faint">{t("cost.note")}</div>
    </div>
  );
}
