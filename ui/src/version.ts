import { toast } from "./components/Toast";
import { t } from "./i18n";
import { keptOf, type Kept } from "./serviceWorker";

const said = (name: string) => document.querySelector<HTMLMetaElement>(`meta[name="${name}"]`)?.content;

// The page is of the version of kamar that served it, which says it in the page, as the files it asks for are of that
// build. Once kamar's server runs another, as after it updated itself, the page loads again by itself, unless the user
// is writing, when it says so and waits until they come back to it with nothing written.
export const built: string = said("kamar-version") || "dev";
const build = said("kamar-build") || "";

// The service worker opens the page this device kept, unless its address asks for kamar's with this, which the login in
// front of kamar brings back. public/sw.js has it too.
const fresh = "kamar-fresh";
const freshIn = new RegExp(`([?&])${fresh}=[^&]*(&|$)`);

// withFresh is an address's query asking for the page of kamar, and withoutFresh the query as it was.
export const withFresh = (search: string) => withoutFresh(search) + (withoutFresh(search) ? "&" : "?") + fresh + "=" + Date.now().toString(36);
export const withoutFresh = (search: string) => search.replace(freshIn, (_, before: string, after: string) => (after ? before : ""));

// tidyAddress takes out of the address what a reload from kamar put in it.
export function tidyAddress() {
  if (freshIn.test(location.search)) history.replaceState(history.state, "", location.pathname + withoutFresh(location.search) + location.hash);
}

// page is where the app loads again, which the tests watch: reload is from kamar, past what this device kept, and open
// from what it kept.
export const page = {
  reload: () => location.replace(location.pathname + withFresh(location.search) + location.hash),
  open: () => location.reload(),
};

const tried = "kamar.reloadedFor";
const triedBuild = "kamar.reloadedForBuild";
const mended = "kamar.reloadedForFiles";
const signedIn = "kamar.signedInAt";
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

// leave loads the page again, unless the user is writing: then once they come back to it, or leave it, with nothing written.
function leave(go: () => void) {
  if (!writing()) return go();
  toast(t("version.new"), { sub: t("version.newSub"), kind: "info", ms: 15000 });
  const look = () => {
    if (writing()) return;
    document.removeEventListener("visibilitychange", look);
    go();
  };
  document.addEventListener("visibilitychange", look);
}

// catchUp loads the page again when kamar's server runs another version than the page's, once for each version: from
// this device once it has the new one, or from kamar when it cannot be kept.
export function catchUp(server: string | undefined) {
  if (!server || built === "dev" || server === built || server === behind) return;
  if (remembered(tried) === server) return;
  behind = server;
  const go = (kept: boolean) =>
    leave(() => {
      remember(tried, server);
      if (kept) page.open();
      else page.reload();
    });
  const kept = keptOf(server);
  if (kept) void kept.then(go);
  else go(false);
}

// catchUpBuild loads the page again when the service worker that took it over is of another build, as of another kamar at
// the same address, which may run the same version.
export function catchUpBuild(now: Kept) {
  if (behind || built === "dev" || now.build === build || remembered(triedBuild) === now.build + "/") return;
  behind = now.version;
  leave(() => {
    remember(triedBuild, now.build + "/");
    if (now.whole) page.open();
    else page.reload();
  });
}

// signIn takes the user to the login in front of kamar, by the page itself, and back to it, unless they are writing. Only
// once until kamar answers again: when the login lets the page through and not what it asks for, it would go round.
export function signIn() {
  if (remembered(signedIn) || writing()) return;
  remember(signedIn, String(Date.now()));
  page.reload();
}

// letIn says that kamar answered, for a login that ends later to be gone to again. Not right after the last time, as the
// login may let through only some of what the page asks for.
export function letIn() {
  const at = remembered(signedIn);
  if (at && Date.now() - Number(at) > 60_000) remember(signedIn, "");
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
