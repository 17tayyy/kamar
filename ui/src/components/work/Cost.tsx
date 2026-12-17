import type { Tokens } from "~/data/work";
import { tokenCount } from "~/work/format";
import { locale, t } from "~/i18n";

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
