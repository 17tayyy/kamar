// followNotifications opens what a notification is about when the user presses it with this app open. The service
// worker, which is the one of the web at /, brings kamar's first window to the front and tells it the page by a
// message. That page is still of the web at /, so the whole window goes to it.
export function followNotifications(
  worker: Pick<EventTarget, "addEventListener"> | undefined = navigator.serviceWorker,
  open: (url: string) => void = (url) => location.assign(url),
) {
  worker?.addEventListener("message", (e) => {
    const said = (e as MessageEvent).data;
    if (said?.type !== "open" || typeof said.path !== "string" || !said.path.startsWith("/")) return;
    const url = new URL(said.path, location.origin);
    if (url.origin === location.origin) open(url.pathname + url.search);
  });
}
