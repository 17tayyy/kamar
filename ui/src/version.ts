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
// signedIn is when the login was last gone to, with answered after it once kamar answered since.
const signedIn = "kamar.signedInAt";
const answered = " answered";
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

const editable = '[contenteditable="true"], [contenteditable=""]';
// passing are the fields that hold the page only while they have the focus: those that only look for something, and those
// marked so, whose text is kept as they are left.
const passing = '[type="search"], [role="search"] *, [role="combobox"], [data-passing]';
// typed are the fields the user wrote in, which may have the only copy of what they say after the focus left them.
const typed = new Set<Element>();
document.addEventListener("input", (e) => e.target instanceof Element && typed.add(e.target.closest(editable) ?? e.target), true);

function hasText(el: Element | null | undefined): boolean {
  if (el instanceof HTMLInputElement) return !["checkbox", "radio", "range", "file"].includes(el.type) && el.value.trim() !== "";
  if (el instanceof HTMLTextAreaElement) return el.value.trim() !== "";
  return !!el?.matches(editable) && (el.textContent || "").trim() !== "";
}

// held is how much of what the user did only this page has: its boxes are empty, and kamar does not have it yet.
let held = 0;

// hold keeps the page from loading again by itself until what it gives is called.
export function hold(): () => void {
  held++;
  let over = false;
  return () => {
    if (!over) held--;
    over = true;
  };
}

// writing says whether the user would lose something: what they just sent, or what a field says, with the focus in it or
// not.
function writing(): boolean {
  if (held) return true;
  const el = document.activeElement;
  if (hasText(el?.closest(editable) ?? el)) return true;
  for (const field of typed) if (!field.isConnected) typed.delete(field);
  return [...typed].some((field) => hasText(field) && !field.matches(passing));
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
// once until kamar answers again: when the login lets the page through and not what it asks for, it would go round. Nor
// again right after, as the login may let through only some of what the page asks for.
export function signIn() {
  const last = remembered(signedIn);
  if (last && (!last.endsWith(answered) || Date.now() - parseInt(last) < 60_000)) return;
  if (writing()) return;
  remember(signedIn, String(Date.now()));
  page.reload();
}

// letIn says that kamar answered since the login was last gone to, for one that ends later to be gone to again.
export function letIn() {
  const last = remembered(signedIn);
  if (last && !last.endsWith(answered)) remember(signedIn, last + answered);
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
