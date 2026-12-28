import { useSignedOut } from "~/data/api";
import { t } from "~/i18n";
import { page } from "~/version";

// Lost is what the notice over a page says while kamar does not answer it: that what shows may be old and, once the login
// in front of kamar ended, how to go to it.
export function Lost() {
  if (!useSignedOut()) return t("live.off");
  return (
    <>
      <span>{t("live.signedOut")}</span>
      <button
        className="shrink-0 cursor-pointer rounded-app-mark font-semibold underline underline-offset-2 outline-none focus-visible:outline-2 focus-visible:outline-current focus-visible:outline-offset-2"
        data-sign-in=""
        onClick={() => page.reload()}
        type="button"
      >
        {t("gate.signIn")}
      </button>
    </>
  );
}
