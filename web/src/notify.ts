import { api } from "./api";
import { toast } from "./components/Toast";
import { locale, t } from "./i18n";
import { navigate } from "./router";

// Notice is something kamar tells the user about, as the server writes it for this device.
export interface Notice {
  kind: string;
  tag: string;
  url: string;
  title: string;
  body: string;
  looking?: boolean;
}

// How this device can take notifications: "push" even with kamar closed, "open" only while kamar is open, or not
// at all: "install" on an iPhone until kamar is added to the home screen, "insecure" without HTTPS.
export type Support = "push" | "open" | "install" | "insecure" | "none";

const ios = /iphone|ipad|ipod/i.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
const standalone = matchMedia("(display-mode: standalone)").matches || (navigator as { standalone?: boolean }).standalone === true;

export function support(): Support {
  if (!window.isSecureContext) return "insecure";
  if (ios && !standalone) return "install";
  if (!("Notification" in window)) return "none";
  if (!("serviceWorker" in navigator) || !("PushManager" in window)) return "open";
  return "push";
}

let registered: Promise<ServiceWorkerRegistration | undefined> | undefined;

// worker registers kamar's service worker, once.
export function worker(): Promise<ServiceWorkerRegistration | undefined> {
  if (!registered) {
    registered =
      "serviceWorker" in navigator && window.isSecureContext
        ? navigator.serviceWorker.register("/sw.js").catch(() => undefined)
        : Promise.resolve(undefined);
  }
  return registered;
}

export async function subscription(): Promise<PushSubscription | null> {
  const reg = await worker();
  return reg?.pushManager ? reg.pushManager.getSubscription() : null;
}

const localKey = "kamar.notify.open";
let pushing = false;

function store(key: string, value: string | null) {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    /* without storage, notifications while kamar is open last until it closes */
  }
}

// whileOpen says whether this device shows notifications itself while kamar is open, having no push service.
export function whileOpen(): boolean {
  try {
    return localStorage.getItem(localKey) === "1" && Notification.permission === "granted";
  } catch {
    return false;
  }
}

function decode(key: string): Uint8Array<ArrayBuffer> {
  const b64 = key.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((key.length + 3) % 4);
  const raw = atob(b64);
  const out = new Uint8Array(new ArrayBuffer(raw.length));
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

function sameKey(sub: PushSubscription, key: Uint8Array): boolean {
  const have = sub.options.applicationServerKey;
  if (!have) return false;
  const a = new Uint8Array(have);
  return a.length === key.length && a.every((v, i) => v === key[i]);
}

// enable turns notifications on for this device: through its push service when it has one, or else while kamar is
// open. It says which.
export async function enable(key: string): Promise<"push" | "open"> {
  const permission = await Notification.requestPermission();
  if (permission !== "granted") throw new Error(t("notify.denied"));
  const reg = support() === "push" ? await worker() : undefined;
  if (reg?.pushManager) {
    try {
      await navigator.serviceWorker.ready;
      const want = decode(key);
      let sub = await reg.pushManager.getSubscription();
      if (sub && !sameKey(sub, want)) {
        await sub.unsubscribe();
        sub = null;
      }
      sub ??= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: want });
      const json = sub.toJSON();
      await api("/push/subscribe", { endpoint: json.endpoint, keys: json.keys, lang: locale });
      pushing = true;
      store(localKey, null);
      return "push";
    } catch (e) {
      if ((e as Error).name !== "NotSupportedError" && (e as Error).name !== "AbortError" && (e as Error).name !== "NotAllowedError") throw e;
    }
  }
  store(localKey, "1");
  return "open";
}

// disable turns notifications off for this device.
export async function disable() {
  store(localKey, null);
  pushing = false;
  const sub = await subscription().catch(() => null);
  if (!sub) return;
  await api("/push/unsubscribe", { endpoint: sub.endpoint }).catch(() => {});
  await sub.unsubscribe().catch(() => {});
}

function looking(): boolean {
  return document.visibilityState === "visible" && document.hasFocus();
}

// startNotices tells kamar whether the user is looking at it here, so that the other devices keep quiet then, and
// opens what a notification is about when the user clicks it.
export function startNotices() {
  let last: boolean | undefined;
  const say = (force = false) => {
    const now = looking();
    if (!force && now === last) return;
    last = now;
    fetch("/api/presence", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ visible: now }),
      credentials: "same-origin",
      keepalive: true,
    }).catch(() => {});
  };
  document.addEventListener("visibilitychange", () => say());
  window.addEventListener("focus", () => say());
  window.addEventListener("blur", () => say());
  window.addEventListener("pagehide", () => {
    last = undefined;
    fetch("/api/presence", { method: "POST", headers: { "Content-Type": "application/json" }, body: '{"visible":false}', credentials: "same-origin", keepalive: true }).catch(() => {});
  });
  window.setInterval(() => looking() && say(true), 20_000);
  say(true);

  if ("serviceWorker" in navigator) {
    navigator.serviceWorker.addEventListener("message", (e) => {
      if (e.data?.type === "open" && typeof e.data.path === "string" && e.data.path.startsWith("/")) navigate(e.data.path);
    });
  }
  worker();
  subscription()
    .then((s) => (pushing = !!s))
    .catch(() => {});
}

// onIt says whether the user is already on the page a notice leads to, such as the conversation Strange answered in.
function onIt(url: string): boolean {
  if (!url) return false;
  const [path] = url.split("?");
  const here = location.pathname;
  return here === path || (path.startsWith("/strange/") && here.startsWith("/strange/") && (here.startsWith(path) || path.startsWith(here)));
}

// notice shows what kamar told: in the app while the user looks at it, as a notification of this device's when
// nobody looks at kamar and no push service brings it.
export function notice(n: Notice) {
  if (looking()) {
    if (onIt(n.url)) return;
    toast(n.title, { sub: n.body, kind: "info", ms: 7000, open: n.url ? () => navigate(n.url) : undefined });
    return;
  }
  if (n.looking || pushing || !whileOpen()) return;
  try {
    const shown = new Notification(n.title, { body: n.body, tag: n.tag, icon: "/icon-192.png" });
    shown.onclick = () => {
      window.focus();
      if (n.url) navigate(n.url);
      shown.close();
    };
  } catch {
    /* some browsers show notifications only through a service worker */
  }
}
