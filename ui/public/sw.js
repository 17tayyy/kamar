// kamar's service worker shows the notifications kamar sends while its app is closed, and opens what they are about in
// the app it belongs to. It caches nothing: the app always comes from kamar itself.
const base = new URL(self.registration.scope).pathname.replace(/\/$/, "");

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil(self.clients.claim()));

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
  const path = url.pathname + url.search;
  e.waitUntil(
    (async () => {
      const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      const own = windows.find((w) => w.url.startsWith(self.registration.scope));
      if (!own) return void (await self.clients.openWindow(base + path));
      await own.focus();
      own.postMessage({ type: "open", path });
    })(),
  );
});
