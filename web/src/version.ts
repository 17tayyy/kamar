import { toast } from "./components/Toast";
import { t } from "./i18n";

// The page is the version of kamar it was built with. When kamar's server runs another, as after an update, the
// page loads again by itself, unless the user is in the middle of writing, when it waits until they leave it.

export const built: string = import.meta.env.VITE_KAMAR_VERSION || "dev";

const tried = "kamar.reloadedFor";
let behind = "";

function writing(): boolean {
  const el = document.activeElement as HTMLInputElement | HTMLTextAreaElement | null;
  return !!el && "value" in el && typeof el.value === "string" && el.value.trim() !== "" && el.tagName !== "BUTTON";
}

function reload() {
  try {
    sessionStorage.setItem(tried, behind);
  } catch {
    /* without storage, it may load twice, no more */
  }
  location.reload();
}

// catchUp loads the page again when the server runs another version than the page's.
export function catchUp(server: string | undefined) {
  if (!server || server === "dev" || built === "dev" || server === built || behind === server) return;
  try {
    if (sessionStorage.getItem(tried) === server) return;
  } catch {
    /* as above */
  }
  behind = server;
  if (document.hidden || !writing()) {
    reload();
    return;
  }
  toast(t("app.newVersion"), { sub: t("app.newVersionSub"), kind: "info", ms: 15000 });
}

document.addEventListener("visibilitychange", () => {
  if (behind && document.visibilityState === "visible" && !writing()) reload();
});
