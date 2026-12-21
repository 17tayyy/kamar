import { toast } from "./components/Toast";
import { t } from "./i18n";

// The page is of the version of kamar that served it, which says it in the page, as the files it asks for are of that
// build. Once kamar's server runs another, as after it updated itself, those files are gone: the page loads again by
// itself, unless the user is writing, when it says so and waits until they come back to it with nothing written.
export const built: string = document.querySelector<HTMLMetaElement>('meta[name="kamar-version"]')?.content || "dev";

// page is where the app loads again, which the tests watch.
export const page = { reload: () => location.reload() };

const tried = "kamar.reloadedFor";
const mended = "kamar.reloadedForFiles";
let behind = "";

// The tab's own memory, which outlives loading the page again and no other tab sees.
function remembered(key: string): string {
  try {
    return sessionStorage.getItem(key) || "";
  } catch {
    return "";
  }
}

function remember(key: string, value: string) {
  try {
    sessionStorage.setItem(key, value);
  } catch {
    // Without it, the page may load twice, no more: the second has the version it loaded for.
  }
}

function writing(): boolean {
  const el = document.activeElement;
  if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) return el.value.trim() !== "";
  return !!el?.closest('[contenteditable="true"], [contenteditable=""]') && (el.textContent || "").trim() !== "";
}

function again() {
  remember(tried, behind);
  page.reload();
}

function back() {
  if (document.visibilityState !== "visible" || writing()) return;
  document.removeEventListener("visibilitychange", back);
  again();
}

// catchUp loads the page again when kamar's server runs another version than the page's, once for each version.
export function catchUp(server: string | undefined) {
  if (!server || server === "dev" || built === "dev" || server === built || server === behind) return;
  if (remembered(tried) === server) return;
  behind = server;
  if (document.hidden || !writing()) return again();
  toast(t("version.new"), { sub: t("version.newSub"), kind: "info", ms: 15000 });
  document.addEventListener("visibilitychange", back);
}

// reloadOnMissingFiles loads the page again when a part of the app that comes apart from the rest does not load, as
// one of the build kamar ran before it updated itself. Once: if it fails again right after, the page says so.
export function reloadOnMissingFiles(): () => void {
  const missing = (e: Event) => {
    if (Date.now() - Number(remembered(mended) || 0) < 60_000) return;
    e.preventDefault();
    remember(mended, String(Date.now()));
    page.reload();
  };
  window.addEventListener("vite:preloadError", missing);
  return () => window.removeEventListener("vite:preloadError", missing);
}
