// kamar's service worker shows the notifications kamar sends while its app is closed, and opens what they are about in
// the app it belongs to. It also keeps the interface on the device, for the app to open at once and without kamar.
const base = new URL(self.registration.scope).pathname.replace(/\/$/, "");

// kamar serve writes here the version it runs, the id of its build and the files of its interface.
const kamar = { version: "dev", build: "", files: [] };

const prefix = "kamar-ui:";
const own = prefix + kamar.build;
const keeps = kamar.files.length > 0;
const files = new Set(kamar.files);
// What the app puts in an address to have its page come from kamar and not from here; ui/src/version.ts has it too.
const fresh = "kamar-fresh";
// Where kamar serves what is no page of the app, or the login in front of it does.
const others = /^\/(api|p|cdn-cgi|next)(\/|$)/;

// The page is kept the last: a version that has it has everything.
const find = (path, cacheName) => caches.match(path, { cacheName, ignoreSearch: true, ignoreVary: true });
const isWhole = async (name) => !!(await find("/", name));
const kept = async () => (await caches.keys()).filter((name) => name.startsWith(prefix));

async function ask(path) {
  // The files under assets/ have their contents in their names, so any copy of one is good.
  const hashed = path.startsWith("/assets/");
  const have = hashed && (await caches.match(path, { ignoreVary: true }));
  if (have) return have;
  const res = await fetch(path, { cache: hashed ? "default" : "reload", credentials: "same-origin", redirect: "error" });
  const isPage = (res.headers.get("Content-Type") || "").startsWith("text/html");
  if (!res.ok || res.redirected || isPage !== (path === "/")) throw new Error("not kept: " + path);
  return res;
}

async function keep() {
  if (!keeps) return false;
  if (await isWhole(own)) return true;
  try {
    const cache = await caches.open(own);
    const left = [...kamar.files];
    const some = async () => {
      for (let path = left.pop(); path; path = left.pop()) await cache.put(path, await ask(path));
    };
    await Promise.all(Array.from({ length: 6 }, some));
    // The login in front of kamar may answer with a page of its own, and kamar may have been updated meanwhile.
    const page = await ask("/");
    const text = await page.clone().text();
    if (!text.includes('<meta name="kamar-version"') || !text.includes('<meta name="kamar-build" content="' + kamar.build + '"')) throw new Error("not the page of this version");
    await cache.put("/", page);
    return true;
  } catch {
    await caches.delete(own);
    return false;
  }
}

let keeping;
const keepOnce = () => (keeping ??= keep().finally(() => (keeping = undefined)));

// forget leaves this version and the one before it, which another window may still use.
async function forget() {
  const names = await kept();
  const before = [];
  for (const name of names) if (name !== own && (await isWhole(name))) before.push(name);
  const last = keeps ? before.at(-1) : undefined;
  await Promise.all(names.filter((name) => name !== last && !(keeps && name === own)).map((name) => caches.delete(name)));
}

async function lastPage() {
  for (const name of [own, ...(await kept()).reverse()]) {
    const page = await find("/", name);
    if (page) return page;
  }
}

async function openPage(request, url) {
  const asksKamar = new URLSearchParams(url.search).has(fresh);
  const page = !asksKamar && (await find("/", own));
  if (page) return page;
  try {
    const res = await fetch(request);
    // What stands in front of kamar answers so while kamar does not.
    return (res.status >= 500 && (await lastPage())) || res;
  } catch (e) {
    const last = await lastPage();
    if (last) return last;
    throw e;
  }
}

async function openFile(request, path) {
  const hashed = path.startsWith("/assets/");
  const file = (await find(path, own)) || (hashed && (await caches.match(path, { ignoreVary: true })));
  return file || fetch(request);
}

self.addEventListener("install", (e) => {
  // The first one does not wait for the files, as the notifications wait for it: the app asks for them once it is open.
  const first = !self.registration.active;
  e.waitUntil(
    (async () => {
      if (!first) await keepOnce();
      await self.skipWaiting();
    })(),
  );
});

self.addEventListener("activate", (e) =>
  e.waitUntil(
    (async () => {
      await forget().catch(() => {});
      await self.clients.claim();
    })(),
  ),
);

self.addEventListener("fetch", (e) => {
  const { request } = e;
  const url = new URL(request.url);
  if (!keeps || request.method !== "GET" || url.origin !== self.location.origin || others.test(url.pathname)) return;
  if (request.mode === "navigate") {
    if (request.destination === "document" && !files.has(url.pathname) && url.pathname !== "/sw.js") e.respondWith(openPage(request, url));
  } else if (files.has(url.pathname) || url.pathname.startsWith("/assets/")) e.respondWith(openFile(request, url.pathname));
});

// The app asks which version this is and whether it is kept whole, and it is kept then when it was not.
self.addEventListener("message", (e) => {
  if (!e.data || e.data.type !== "kept" || !e.ports[0]) return;
  e.waitUntil(keepOnce().then((whole) => e.ports[0].postMessage({ version: kamar.version, build: kamar.build, whole })));
});

self.addEventListener("push", (e) => {
  let n = {};
  try {
    n = e.data ? e.data.json() : {};
  } catch {
    n = { body: e.data ? e.data.text() : "" };
  }
  e.waitUntil(
    self.registration.showNotification(n.title || "Kamar", {
      body: n.body || "",
      tag: n.tag || undefined,
      icon: base + "/icon-192.png",
      badge: base + "/icon-192.png",
      data: { url: n.url || "/" },
    }),
  );
});

self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  // kamar names the pages without the path the app is served under.
  const url = new URL((e.notification.data && e.notification.data.url) || "/", self.location.origin);
  const path = url.pathname + url.search + url.hash;
  e.waitUntil(
    (async () => {
      const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      // A tab with a file of kamar's own, such as a task's screenshot, is no window of the app: it would hear nothing.
      const own = windows.find((w) => w.url.startsWith(self.registration.scope) && !new URL(w.url).pathname.startsWith(base + "/api/"));
      if (!own) return void (await self.clients.openWindow(base + path));
      await own.focus();
      own.postMessage({ type: "open", path });
    })(),
  );
});
