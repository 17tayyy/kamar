// Kept is what the service worker says it has of the interface: the version it is of, the id of its build and whether
// all of it is on this device.
export interface Kept {
  version: string;
  build: string;
  whole: boolean;
}

const here = () => ("serviceWorker" in navigator && window.isSecureContext ? navigator.serviceWorker : undefined);

let registered: Promise<ServiceWorkerRegistration | undefined> | undefined;

// worker registers the service worker of this app, once.
export function worker(): Promise<ServiceWorkerRegistration | undefined> {
  registered ??=
    here()
      ?.register("/sw.js")
      .catch(() => undefined) ?? Promise.resolve(undefined);
  return registered;
}

// ask has a service worker keep its version of the interface, unless it has it, and say what it has.
export function ask(of: Pick<ServiceWorker, "postMessage">): Promise<Kept> {
  return new Promise((done) => {
    const { port1, port2 } = new MessageChannel();
    port1.onmessage = (e) => {
      port1.close();
      done(e.data as Kept);
    };
    of.postMessage({ type: "kept" }, [port2]);
  });
}

function ready(next: ServiceWorker): Promise<void> {
  return new Promise((done, no) => {
    const look = () => {
      if (next.state === "activated") done();
      else if (next.state === "redundant") no(new Error("the new service worker did not start"));
    };
    next.addEventListener("statechange", look);
    look();
  });
}

const patience = 30_000;

// keptOf says whether the interface of a version of kamar is whole on this device, once its service worker had the time
// to keep it. undefined says the device keeps none, as without HTTPS.
export function keptOf(version: string): Promise<boolean> | undefined {
  const all = here();
  if (!all) return undefined;
  const look = async () => {
    const reg = await all.getRegistration();
    if (!reg) return false;
    await reg.update();
    const next = reg.installing ?? reg.waiting;
    if (next) await ready(next);
    const now = reg.active && (await ask(reg.active));
    return !!now?.whole && now.version === version;
  };
  return Promise.race([look().catch(() => false), new Promise<boolean>((done) => window.setTimeout(() => done(false), patience))]);
}

// followWorker keeps the interface on this device, and tells of each service worker that takes the page over. It looks for
// a new one at once, as the page may be one kept from another kamar at the same address.
export function followWorker(took: (now: Kept) => void) {
  const all = here();
  if (!all) return;
  all.addEventListener("controllerchange", () => {
    if (all.controller) void ask(all.controller).then(took);
  });
  void worker()
    .then(() => all.ready)
    .then((reg) => {
      if (reg.active) void ask(reg.active);
      return reg.update();
    })
    .catch(() => {});
}
