import { toast } from "~/components/Toast";
import { api, atLogin } from "~/data/api";
import { t, tn } from "~/i18n";

// The desktop app opens kamar with ?app=Kamar desktop&v=<its version>. That is kept for the page's life, as the
// router drops the query, so that the page can tell it runs inside the app and which version that is.
const key = "kamar.desktop";

function read(): { version: string } | null {
  const q = new URLSearchParams(location.search);
  try {
    if (q.get("app") === "Kamar desktop") {
      const v = { version: q.get("v") || "dev" };
      sessionStorage.setItem(key, JSON.stringify(v));
      return v;
    }
    const kept = sessionStorage.getItem(key);
    return kept ? JSON.parse(kept) : null;
  } catch {
    return null;
  }
}

export const desktop = read();

// The desktop app runs what it tells the page only once the page says it is ready, as Wails' own runtime does on the
// app's pages; kamar's pages come from its server and lack that runtime, so the page says it itself.
if (desktop) {
  (window as unknown as { chrome?: { webview?: { postMessage(m: string): void } } }).chrome?.webview?.postMessage("wails:runtime:ready");
}

interface Webview {
  postMessage(message: string): void;
}

function webview(): Webview | undefined {
  return (window as unknown as { chrome?: { webview?: Webview } }).chrome?.webview;
}

// openOutside opens a page of another site in the user's browser: from the desktop app, which keeps its window for
// kamar, through the app; elsewhere in a new tab.
export function openOutside(url: string) {
  const wv = webview();
  if (desktop && wv) wv.postMessage("kamar:open:" + url);
  else window.open(url, "_blank", "noopener");
}

// In the desktop app, links to other sites, and those meant for a new tab, open in the user's browser.
if (desktop) {
  document.addEventListener(
    "click",
    (e) => {
      const a = (e.target as Element | null)?.closest?.("a[href]") as HTMLAnchorElement | null;
      if (!a || a.hasAttribute("download")) return;
      const u = new URL(a.href, location.href);
      if ((u.protocol === "https:" || u.protocol === "http:") && (u.origin !== location.origin || a.target === "_blank")) {
        e.preventDefault();
        openOutside(u.href);
      }
    },
    true,
  );
}

export interface DesktopApp {
  version: string;
  sha256: string;
  size: number;
}

let updating = false;
let stuck: number | undefined;

// updateDesktop has the desktop app this page runs in update itself when kamar's server carries another version of
// it: the page downloads it with its own session, which the app's code could not pass through Cloudflare Access,
// checks its SHA-256 and hands it to the app in pieces; the app checks it again, puts it in place and starts over.
export async function updateDesktop(asked?: unknown) {
  const loud = asked !== undefined;
  const wv = webview();
  if (!desktop || updating || desktop.version === "dev") return;
  if (!wv) {
    if (loud) toast(t("app.noBridge"), { kind: "error" });
    return;
  }
  const info = await api<DesktopApp>("/app/windows").catch((e: Error) => {
    if (loud) toast(t("app.updateFailed"), { sub: e.message, kind: "error" });
    return null;
  });
  if (!info || info.version === desktop.version) return;
  updating = true;
  try {
    const res = await fetch("/api/app/windows/download", { credentials: "same-origin", redirect: "manual" });
    if (atLogin(res)) return;
    if (!res.ok) {
      toast(t("app.updateFailed"), { sub: res.statusText || t("gate.unreachableTitle"), kind: "error" });
      return;
    }
    const body = new Uint8Array(await res.arrayBuffer());
    const sum = Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256", body)), (b) => b.toString(16).padStart(2, "0")).join("");
    if (sum !== info.sha256 || body.length !== info.size) {
      toast(t("app.updateBad"), { kind: "error" });
      return;
    }
    toast(t("app.updating"), { sub: info.version, kind: "info" });
    const post = (m: object) => wv.postMessage("kamar:update:" + JSON.stringify(m));
    post({ kind: "begin", version: info.version, sha256: info.sha256, size: info.size });
    const piece = 512 * 1024;
    for (let at = 0, seq = 0; at < body.length; at += piece, seq++) {
      post({ kind: "chunk", seq, data: base64(body.subarray(at, at + piece)) });
    }
    post({ kind: "end" });
    window.clearTimeout(stuck);
    stuck = window.setTimeout(() => toast(t("app.updateStuck"), { kind: "error" }), 45000);
  } catch (e) {
    toast(t("app.updateFailed"), { sub: (e as Error).message, kind: "error" });
  } finally {
    updating = false;
  }
}

// updateWaits is the desktop app saying it updates itself once the n tasks its kamar worker runs end, rather than
// cancel them, -1 when it cannot yet say how many: the update did not get stuck.
export function updateWaits(n: number) {
  window.clearTimeout(stuck);
  toast(n < 0 ? t("app.updateWaitsSome") : tn("app.updateWaits", n), { sub: t("app.updateWaitsSub"), kind: "info", ms: 8000 });
}

// updateFailed is the desktop app saying it could not take the update it was handed, and why.
export function updateFailed(why: string) {
  window.clearTimeout(stuck);
  toast(t("app.updateFailed"), { sub: why, kind: "error" });
}

let told = 0;

// tellLooking tells the desktop app whether the user is looking at the page and it shows them what kamar tells: the app
// has Windows show it otherwise. Its messages may arrive in another order, so each says which one it is.
export function tellLooking(is: boolean) {
  if (desktop) webview()?.postMessage("kamar:looking:" + JSON.stringify({ is, page: performance.timeOrigin, n: ++told }));
}

// Tray is what the desktop app asks of the page its window shows: from its tray menu, and to open what a notification of
// Windows is about. newTask is what a desktop app of before calls to note one.
export interface Tray {
  newTask: () => void;
  togglePause: () => void;
  open: (path: string) => void;
  idea: () => void;
}

// startTray leaves the hooks the desktop app calls on the page, those of tray and about its update.
export function startTray(tray: Tray) {
  const w = window as unknown as { kamar?: object };
  w.kamar = { ...tray, updateFailed, updateWaits };
  return () => {
    delete w.kamar;
  };
}

// trayAsked is the tray action the desktop app opened its window for, as ?tray= says, taken out of the address.
export function trayAsked(): string {
  const q = new URLSearchParams(location.search);
  const action = q.get("tray") || "";
  if (!action) return "";
  q.delete("tray");
  history.replaceState(history.state, "", location.pathname + (q.size ? "?" + q : "") + location.hash);
  return action;
}

function base64(bytes: Uint8Array): string {
  let s = "";
  for (let i = 0; i < bytes.length; i += 8192) s += String.fromCharCode(...bytes.subarray(i, i + 8192));
  return btoa(s);
}

// startDesktop looks for a new version of the desktop app now and every half hour, while the page runs inside it;
// the page also looks each time kamar's server comes back, as after it was updated.
export function startDesktop() {
  if (!desktop) return;
  const t0 = window.setTimeout(() => updateDesktop(), 5000);
  const every = window.setInterval(() => updateDesktop(), 30 * 60 * 1000);
  return () => {
    window.clearTimeout(t0);
    window.clearInterval(every);
  };
}

// WorkerState is what the desktop app says of the kamar worker it runs on its computer.
export interface WorkerState {
  enabled: boolean;
  machine: string;
  hostname: string;
  running: boolean;
  problem?: string;
  // alone says that one the app did not start runs there, as a service: the app does not stop it.
  alone?: boolean;
  tasks?: number;
  updating?: boolean;
  updateWaits?: number;
}

// askWorker asks the desktop app for something about its kamar worker, and resolves with what it answers.
export function askWorker(m: object, wait = 8000): Promise<{ state: WorkerState; error?: string }> {
  const wv = webview();
  if (!wv) return Promise.reject(new Error(t("app.noBridge")));
  return new Promise((resolve, reject) => {
    const on = (e: Event) => {
      window.removeEventListener("kamar:worker", on);
      window.clearTimeout(late);
      resolve((e as CustomEvent).detail);
    };
    const late = window.setTimeout(() => {
      window.removeEventListener("kamar:worker", on);
      reject(new Error(t("app.noAnswer")));
    }, wait);
    window.addEventListener("kamar:worker", on);
    wv.postMessage("kamar:worker:" + JSON.stringify(m));
  });
}
