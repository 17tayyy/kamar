import { toast } from "./components/Toast";
import { api, hears, isSignedOut, whenHears } from "./data/api";
import { locale, t } from "./i18n";
import { askWorker, desktop, tellLooking } from "./lib/desktop";
import { installed, onIphone } from "./lib/installed";
import { store } from "./lib/stored";
import { navigate, ownAddress } from "./router";
import { worker } from "./serviceWorker";

// Notice is something kamar tells the user about, as the server writes it for this device.
export interface Notice {
  kind: string;
  tag: string;
  url: string;
  title: string;
  body: string;
  // looking says the user is looking at kamar on some device.
  looking?: boolean;
}

// How this device can take notifications: "push" even with kamar closed, "open" only while kamar is open, or not at
// all: "install" on an iPhone until kamar is added to the home screen, "insecure" without HTTPS.
export type Support = "push" | "open" | "install" | "insecure" | "none";

export function support(): Support {
  if (!window.isSecureContext) return "insecure";
  if (onIphone() && !installed()) return "install";
  if (!("Notification" in window)) return "none";
  if (!("serviceWorker" in navigator) || !("PushManager" in window)) return "open";
  return "push";
}

export async function subscription(): Promise<PushSubscription | null> {
  const reg = await worker();
  return (await reg?.pushManager?.getSubscription()) || null;
}

const openKey = "kamar.notify.open";
let pushing = false;

// whileOpen says whether this device shows notifications itself while kamar is open, having no push service.
export function whileOpen(): boolean {
  try {
    return localStorage.getItem(openKey) === "1" && Notification.permission === "granted";
  } catch {
    return false;
  }
}

function decode(key: string): Uint8Array<ArrayBuffer> {
  const b64 = key.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((key.length + 3) % 4);
  return Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
}

function sameKey(sub: PushSubscription, key: Uint8Array): boolean {
  const have = sub.options.applicationServerKey;
  if (!have) return false;
  const a = new Uint8Array(have);
  return a.length === key.length && a.every((v, i) => v === key[i]);
}

async function forget(sub: PushSubscription) {
  await api("/push/unsubscribe", { endpoint: sub.endpoint }).catch(() => {});
  await sub.unsubscribe().catch(() => {});
}

// enable turns notifications on for this device: through its push service when it has one, or else while kamar is open.
// It says which.
export async function enable(key: string): Promise<"push" | "open"> {
  if ((await Notification.requestPermission()) !== "granted") throw new Error(t("notify.denied"));
  const reg = support() === "push" ? await worker() : undefined;
  if (reg?.pushManager) {
    try {
      const want = decode(key);
      let sub = await reg.pushManager.getSubscription();
      if (sub && !sameKey(sub, want)) {
        await sub.unsubscribe();
        sub = null;
      }
      sub ??= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: want });
      const { endpoint, keys } = sub.toJSON();
      await api("/push/subscribe", { endpoint, keys, lang: locale });
      pushing = true;
      store(openKey, "");
      return "push";
    } catch (e) {
      // The browser has no push service it can reach.
      if (!["NotSupportedError", "AbortError", "NotAllowedError"].includes((e as Error).name)) throw e;
    }
  }
  store(openKey, "1");
  return "open";
}

// The address the app had while kamar's first web was at /. The service worker a device registered there stays behind:
// its script answers with a redirect now, which a browser does not update a service worker from, so it would never learn
// to bring an open window to the front.
const oldScope = "/next/";

// leaveOldAddress unregisters the service worker of the app's old address on this device and, when notifications came
// through it, has them come here instead, without asking again: the permission is the site's.
async function leaveOldAddress() {
  if (!("serviceWorker" in navigator) || !navigator.serviceWorker) return;
  for (const reg of await navigator.serviceWorker.getRegistrations()) {
    if (new URL(reg.scope).pathname !== oldScope) continue;
    const old = await reg.pushManager?.getSubscription().catch(() => null);
    if (old && "Notification" in window && Notification.permission === "granted") {
      const key = (await api<{ key?: string }>("/push").catch(() => undefined))?.key;
      if (key) await enable(key).catch(() => {});
    }
    if (old) await forget(old);
    await reg.unregister().catch(() => false);
  }
}

// disable turns notifications off for this device.
export async function disable() {
  store(openKey, "");
  pushing = false;
  const sub = await subscription().catch(() => null);
  if (sub) await forget(sub);
}

// keep has kamar send here again when this device takes notifications and kamar no longer knows it: kamar forgets a device
// that was removed, and one its push service says is gone, and the browser keeps its subscription.
async function keep() {
  const sub = await subscription();
  pushing = !!sub;
  if (!sub || Notification.permission !== "granted") return;
  const { key, subscriptions } = await api<{ key?: string; subscriptions: { endpoint: string }[] }>("/push");
  if (!key || subscriptions.some((s) => s.endpoint === sub.endpoint)) return;
  pushing = false;
  await forget(sub);
  await enable(key);
}

const looking = () => document.visibilityState === "visible" && document.hasFocus();

// startNotices tells kamar whether the user is looking at it here, so that the other devices keep quiet then. It also
// takes this device off the app's old address, and has kamar know it still takes notifications.
export function startNotices() {
  let last: boolean | undefined;
  const tell = (visible: boolean) => {
    // The login in front of kamar would redirect it, and Chrome holds a connection for each one redirected as its page
    // goes: a few take all it opens to kamar, and nothing else reaches it.
    if (isSignedOut()) return;
    fetch("/api/presence", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ visible }),
      credentials: "same-origin",
      keepalive: true,
    }).catch(() => {});
  };
  // The desktop app leaves a notification to the page only while it reaches the page too.
  let shows: boolean | undefined;
  const sayShows = () => {
    if ((looking() && hears()) === shows) return;
    shows = looking() && hears();
    tellLooking(shows);
  };
  const say = () => {
    sayShows();
    if (looking() === last) return;
    last = looking();
    tell(last);
  };
  const leave = () => {
    last = shows = undefined;
    tellLooking(false);
    tell(false);
  };
  document.addEventListener("visibilitychange", say);
  window.addEventListener("focus", say);
  window.addEventListener("blur", say);
  window.addEventListener("pagehide", leave);
  const again = window.setInterval(() => looking() && tell(true), 20_000);
  const stopHearing = whenHears(sayShows);
  say();
  leaveOldAddress()
    .catch(() => {})
    .then(keep)
    .catch(() => {});
  return () => {
    document.removeEventListener("visibilitychange", say);
    window.removeEventListener("focus", say);
    window.removeEventListener("blur", say);
    window.removeEventListener("pagehide", leave);
    window.clearInterval(again);
    stopHearing();
  };
}

// Those kamar also told its workers, for the system's notifications of their computers and with no command of the user's.
const toWorkers = new Set<string>();

// tellsWorkers takes what kamar tells its workers, right before it tells the apps.
export function tellsWorkers(n: { key: string; command?: string }) {
  if (n.command) return;
  if (toWorkers.size > 500) toWorkers.clear();
  toWorkers.add(n.key);
}

// byDesktop says whether the desktop app this page is in has Windows show a notification, as the one that runs the
// worker of its computer does.
async function byDesktop(tag: string): Promise<boolean> {
  if (!desktop || !toWorkers.has(tag)) return false;
  return askWorker({ action: "status" }).then(
    ({ state }) => state.running,
    () => false,
  );
}

// notice shows what kamar told: in the app while the user looks at it, but for what its page already shows, or as a
// notification of this device when nobody looks at kamar and no push service brings it.
export async function notice(n: Notice, page: string) {
  const open = n.url ? () => navigate(n.url) : undefined;
  if (looking() && (hears() || !(await byDesktop(n.tag)))) {
    if (!n.url || page !== n.url.split("?")[0]) toast(n.title, { sub: n.body, kind: "info", ms: 7000, open });
    return;
  }
  if (n.looking || pushing || !whileOpen() || (await byDesktop(n.tag))) return;
  try {
    const shown = new Notification(n.title, { body: n.body, tag: n.tag, icon: "/icon-192.png" });
    shown.onclick = () => {
      window.focus();
      open?.();
      shown.close();
    };
  } catch {
    // Some browsers show notifications only through a service worker.
  }
}

// followNotifications opens what a notification is about when the user presses it with this app open: the service
// worker brings its window to the front and tells it the page by a message.
export function followNotifications(worker: Pick<EventTarget, "addEventListener"> | undefined = navigator.serviceWorker, open: (url: string) => void = navigate) {
  worker?.addEventListener("message", (e) => {
    const said = (e as MessageEvent).data;
    const to = said?.type === "open" && ownAddress(said.path);
    if (to) open(to);
  });
}
