import { locale, t } from "~/i18n";

const gb = 1024 ** 3;

// diskSize is an amount of a disk in GB, with a decimal while there are few, so that what is left never looks like more.
export function diskSize(bytes: number): string {
  const n = bytes / gb;
  const shown = n < 20 ? Math.floor(n * 10) / 10 : Math.floor(n);
  return t("set.m.disk.gb", { n: shown.toLocaleString(locale, { maximumFractionDigits: 1 }) });
}
