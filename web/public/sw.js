// kamar's service worker shows the notifications kamar sends while its app is closed, and opens what they are
// about. It caches nothing: the app always comes from kamar itself.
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
      icon: "/icon-192.png",
      badge: "/icon-192.png",
      data: { url: n.url || "/" },
    }),
  );
});

self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  const url = new URL((e.notification.data && e.notification.data.url) || "/", self.location.origin);
  e.waitUntil(
    (async () => {
      const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      for (const w of windows) {
        if (new URL(w.url).origin === self.location.origin) {
          await w.focus();
          w.postMessage({ type: "open", path: url.pathname + url.search });
          return;
        }
      }
      await self.clients.openWindow(url.pathname + url.search);
    })(),
  );
});
