import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { Failure } from "~/components/work/Form";
import { Box, Field } from "~/components/work/SetField";
import { seldom, useData } from "~/data/api";
import type { SettingOption, Settings } from "~/data/work";
import { locale, t, tn } from "~/i18n";
import { anchor, defaultOf, textOf, type Lang } from "~/work/options";

export const lang: Lang = locale.toLowerCase().startsWith("es") ? "es" : "en";

export const useOptions = () => useData<SettingOption[]>("/settings/options", seldom).data;

// Opt is the field of one of kamar's own settings: its name, what touching it changes and its default, from kamar, in
// the language of the app.
export function Opt({ k, children, wide }: { k: string; children: ReactNode; wide?: boolean }) {
  const o = useOptions()?.find((x) => x.key === k);
  const text = o && textOf(o, lang);
  const words = { on: t("opt.on"), off: t("opt.off"), none: t("opt.none") };
  return (
    <Field desc={text?.desc} id={anchor(k)} label={text?.label || k} note={o && t("opt.default", { value: defaultOf(o, lang, words) })} wide={wide}>
      {children}
    </Field>
  );
}

// FileProblem says kamar.yaml has a mistake, so what is changed here may not be kept, until it is right.
export function FileProblem({ s }: { s?: Settings }) {
  return s?.problem ? (
    <div className="mb-5">
      <Failure>{t("settings.problem", { why: s.problem })}</Failure>
    </div>
  ) : null;
}

// Advanced folds the settings of a page that few people touch.
export function Advanced({ n, children }: { n: number; children: ReactNode }) {
  return (
    <details className="group mt-3">
      <summary className="flex w-fit cursor-pointer list-none items-center gap-1.5 rounded-md py-1.5 pe-2 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
        <ChevronRight className="size-3.5 text-muted-foreground transition-transform group-open:rotate-90" />
        <span className="font-medium">{t("settings.advanced")}</span>
        <span className="text-muted-foreground text-xs">{tn("settings.advancedN", n)}</span>
      </summary>
      <Box className="mt-1.5">{children}</Box>
    </details>
  );
}
