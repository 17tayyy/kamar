import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { expect, test, vi } from "vitest";

const origin = "https://kamar.example";
type Answer = Response & { redirected: boolean };
interface Asked {
  url: string;
  method: string;
  mode: string;
  destination: string;
}

// Device is the browser's own storage of answers, which outlives the service workers.
class Device {
  all = new Map<string, Map<string, Response>>();
  open = async (name: string) => {
    if (!this.all.has(name)) this.all.set(name, new Map());
    const files = this.all.get(name)!;
    return { put: async (path: string, res: Response) => void files.set(path, res) };
  };
  match = async (path: string, { cacheName }: { cacheName?: string } = {}) => {
    for (const [name, files] of this.all) if ((!cacheName || name === cacheName) && files.has(path)) return files.get(path)!.clone();
  };
  keys = async () => [...this.all.keys()];
  delete = async (name: string) => this.all.delete(name);
  // whole are the builds whose page is kept.
  whole = () => [...this.all].filter(([, files]) => files.has("/")).map(([name]) => name.replace("kamar-ui:", ""));
}

const html = { headers: { "Content-Type": "text/html; charset=utf-8" } };
const page = (version: string, build: string) => `<meta name="kamar-version" content="${version}" /><meta name="kamar-build" content="${build}" />`;

// Server is the kamar behind the worker, whose answers a test changes.
class Server {
  asked: string[] = [];
  down = false;
  answers: Record<string, () => Response> = {};
  constructor(
    public version: string,
    public build: string,
    public files: string[],
  ) {}
  fetch = async (what: string | Asked) => {
    const path = typeof what === "string" ? what : what.url.replace(origin, "");
    this.asked.push(path);
    if (this.down) throw new TypeError("Failed to fetch");
    const own = this.answers[path.split("?")[0]];
    if (own) return own();
    if (this.files.includes(path)) return new Response("file " + path + " of " + this.build, { headers: { "Content-Type": "text/javascript" } });
    if (path.startsWith("/assets/")) return new Response("", { status: 404 });
    return new Response(page(this.version, this.build), html);
  };
}

// worker is the service worker of a kamar as the browser runs it, on a device and with the one of before if any.
function worker(server: Server, device: Device, active: object | null = {}) {
  const handlers: Record<string, (e: unknown) => void> = {};
  const self = {
    addEventListener: (type: string, run: (e: unknown) => void) => void (handlers[type] = run),
    location: { origin },
    registration: { scope: origin + "/", active },
    clients: { claim: vi.fn(async () => {}) },
    skipWaiting: vi.fn(async () => {}),
  };
  const kamar = JSON.stringify(server.version === "dev" ? { version: "dev", build: "", files: [] } : { version: server.version, build: server.build, files: server.files });
  const script = readFileSync("public/sw.js", "utf8").replace('const kamar = { version: "dev", build: "", files: [] };', `const kamar = ${kamar};`);
  runInNewContext(script, { self, URL, URLSearchParams, caches: device, fetch: server.fetch });
  const send = async (type: string, event: object = {}) => {
    let done: Promise<unknown> | undefined;
    handlers[type]({ ...event, waitUntil: (p: Promise<unknown>) => (done = p) });
    await done;
  };
  // get is what the worker answers to a request, and undefined when it leaves it to the browser.
  const get = async (path: string, as: Partial<Asked> = {}) => {
    let answer: Promise<Response> | undefined;
    const request = { url: new URL(path, origin).href, method: "GET", mode: "cors", destination: "", ...as };
    handlers.fetch({ request, respondWith: (p: Promise<Response>) => (answer = p) });
    return answer && (await answer);
  };
  const open = (path: string) => get(path, { mode: "navigate", destination: "document" });
  const kept = async () => {
    const said = vi.fn();
    await send("message", { data: { type: "kept" }, ports: [{ postMessage: said }] });
    return said.mock.calls[0][0] as { version: string; build: string; whole: boolean };
  };
  const start = async () => {
    await send("install");
    await send("activate");
  };
  return { self, send, get, open, kept, start };
}

const files = ["/theme.js", "/assets/index-1.js", "/assets/ChatPage-1.js"];
const one = () => new Server("v1", "b1", files);
const two = () => new Server("v2", "b2", ["/theme.js", "/assets/index-2.js"]);
const text = async (res: Response | undefined) => res && (await res.text());

test("the app opens with the page and the files of its version, also of parts not opened, with kamar stopped", async () => {
  const [server, device] = [one(), new Device()];
  const w = worker(server, device);
  await w.start();
  expect(server.asked.toSorted()).toEqual(["/", ...files].toSorted());
  server.down = true;
  server.asked = [];
  for (const path of ["/", "/pulls", "/?work=a1", "/tasks/1a2b"]) expect(await text(await w.open(path))).toBe(page("v1", "b1"));
  for (const path of files) expect(await text(await w.get(path))).toBe(`file ${path} of b1`);
  expect(server.asked).toEqual([]);
});

test("only the interface is served from the device: the rest goes to the network untouched", async () => {
  const [server, device] = [one(), new Device()];
  const w = worker(server, device);
  await w.start();
  for (const path of ["/api/frame", "/p/x/1/s/index.html", "/cdn-cgi/access/logout", "/next/tasks", "/next"]) {
    expect(await w.open(path)).toBeUndefined();
    expect(await w.get(path)).toBeUndefined();
  }
  // A published page goes in a frame, and what is sent is not asked for.
  expect(await w.get("/tasks", { mode: "navigate", destination: "iframe" })).toBeUndefined();
  expect(await w.get("/", { method: "POST", mode: "navigate", destination: "document" })).toBeUndefined();
  expect(await w.get("https://other.example/theme.js")).toBeUndefined();
  expect(await w.open("/sw.js")).toBeUndefined();
  expect([...device.all.get("kamar-ui:b1")!.keys()].toSorted()).toEqual(["/", ...files].toSorted());
});

const redirected = () => Object.defineProperty(new Response(page("v1", "b1"), html), "redirected", { value: true }) as Answer;
for (const [what, path, answer] of [
  ["the page of a login", "/", () => new Response("<form>Sign in</form>", html)],
  ["a page that came by a redirect", "/", redirected],
  ["an error", "/", () => new Response(page("v1", "b1"), { status: 502, ...html })],
  ["the page of another build", "/", () => new Response(page("v1", "b9"), html)],
  ["a file that is not there", "/assets/ChatPage-1.js", () => new Response("", { status: 404 })],
  ["the page of a login for a file", "/theme.js", () => new Response("<form>Sign in</form>", html)],
] as const)
  test(`${what} leaves no version kept, and the one of before opens without kamar`, async () => {
    const device = new Device();
    await worker(new Server("v0", "b0", ["/assets/index-0.js"]), device).start();
    const server = one();
    server.answers[path] = answer;
    const w = worker(server, device);
    await w.start();
    expect(device.whole()).toEqual(["b0"]);
    expect(await w.kept()).toEqual({ version: "v1", build: "b1", whole: false });
    expect(w.self.skipWaiting).toHaveBeenCalled();
    server.down = true;
    expect(await text(await w.open("/pulls"))).toBe(page("v0", "b0"));
    // Once it can, it is kept.
    server.down = false;
    server.answers = {};
    expect((await w.kept()).whole).toBe(true);
    expect(await text(await w.open("/pulls"))).toBe(page("v1", "b1"));
  });

test("an address that asks for kamar's page goes to it, by the login too, and opens the kept one when nobody answers", async () => {
  const [server, device] = [one(), new Device()];
  const w = worker(server, device);
  await w.start();
  const login = Object.defineProperty(new Response(null), "type", { value: "opaqueredirect" });
  server.answers["/pulls"] = () => login;
  expect(await w.open("/pulls?a=1&kamar-fresh=x")).toBe(login);
  server.answers["/pulls"] = () => new Response("Bad gateway", { status: 502, ...html });
  expect(await text(await w.open("/pulls?kamar-fresh=x"))).toBe(page("v1", "b1"));
  server.down = true;
  expect(await text(await w.open("/pulls?kamar-fresh=x"))).toBe(page("v1", "b1"));
});

test("a new version takes over once it is whole, keeps the one before for the windows that use it, and drops the others", async () => {
  const device = new Device();
  await worker(new Server("v0", "b0", ["/assets/index-0.js"]), device).start();
  await worker(one(), device).start();
  const server = two();
  const w = worker(server, device);
  await w.send("install");
  expect(device.whole()).toEqual(["b0", "b1", "b2"]);
  await w.send("activate");
  expect(device.whole()).toEqual(["b1", "b2"]);
  server.down = true;
  expect(await text(await w.open("/"))).toBe(page("v2", "b2"));
  expect(await text(await w.get("/assets/ChatPage-1.js"))).toBe("file /assets/ChatPage-1.js of b1");
  // What is not in the name of the file is of the version that opens.
  expect(await text(await w.get("/theme.js"))).toBe("file /theme.js of b2");
});

test("two versions with the same files are kept apart, and what both have is not asked for again", async () => {
  const device = new Device();
  await worker(one(), device).start();
  const server = new Server("v2", "b2", files);
  await worker(server, device).start();
  expect(server.asked.toSorted()).toEqual(["/", "/theme.js"]);
  expect(device.whole()).toEqual(["b1", "b2"]);
});

test("a kamar without a version keeps nothing, and takes off what another one kept", async () => {
  const device = new Device();
  await worker(one(), device).start();
  device.all.set("of-another-app", new Map());
  const w = worker(new Server("dev", "", []), device);
  await w.start();
  expect(await device.keys()).toEqual(["of-another-app"]);
  expect(await w.open("/")).toBeUndefined();
  expect(await w.kept()).toEqual({ version: "dev", build: "", whole: false });
  expect(device.all.size).toBe(1);
});

test("the first worker of a device starts at once, for the notifications, and keeps the files when the app asks", async () => {
  const [server, device] = [one(), new Device()];
  const w = worker(server, device, null);
  await w.start();
  expect(server.asked).toEqual([]);
  expect(w.self.clients.claim).toHaveBeenCalled();
  expect(await text(await w.open("/pulls"))).toBe(page("v1", "b1"));
  expect(await w.kept()).toEqual({ version: "v1", build: "b1", whole: true });
});
