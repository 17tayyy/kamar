import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { LogoNow } from "~/data/logos";
import { endTimers } from "./endTimers";
import { settingsDouble } from "./settingsDouble";

type Root = import("react-dom/client").Root;

const repoLogo = "repo-0123456789abcdef-none.svg";
const drawings = (from: string) => ["1", "2", "3", "4"].map((n) => `drawn-${from.repeat(15)}${n}-none.svg`);
const board = { ideas: [], issues: [], working: [], waiting: [], ended: [], ended_yesterday: 0, github: { state: "ok" }, linear: { state: "none" } };

let logo: LogoNow;
let sent: [string, Record<string, unknown>][] = [];
let refuses: { code: string; error: string } | undefined;
let phone = false;
let root: Root | undefined;
let box: HTMLElement;
let act: typeof import("react").act;

// take does what kamar does with a change of the logo.
function take(path: string, body: Record<string, unknown>) {
  if (path === "/settings/logo/draw") {
    logo = { ...logo, drawn: { state: "ready", wish: body.wish as string, logos: drawings(logo.drawn.logos ? "b" : "a") } };
  } else if (body.data) logo = { ...logo, from: "mine", logo: "mine-0123456789abcdef-dark-in.png" };
  else if (body.pick === "repo") logo = { ...logo, from: "repo", logo: logo.repo };
  else if (body.pick === "letter") logo = { ...logo, from: "letter", logo: undefined };
  else logo = { ...logo, from: "drawn", logo: body.pick as string };
}

endTimers();
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.clear();
  logo = { project: "shop", from: "repo", logo: repoLogo, repo: repoLogo, drawn: { state: "" }, draws: true };
  sent = [];
  refuses = undefined;
  phone = false;
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: phone && query.includes("820"), addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const path = url.replace("/api", "");
    if (init?.method === "POST") {
      if (!path.startsWith("/settings/logo")) return Response.json({});
      const body = JSON.parse(String(init.body)) as Record<string, unknown>;
      sent.push([path, body]);
      if (refuses) return Response.json(refuses, { status: 400 });
      take(path, body);
      return Response.json({});
    }
    const frame = {
      projects: [
        { name: "shop", repos: ["acme/shop"], running: 0, logo: logo.logo },
        { name: "blog", repos: ["acme/blog"], running: 0 },
      ],
      waiting: 0,
      pulls: 0,
      computers: [],
      accounts: [],
    };
    const answers: Record<string, unknown> = { "/me": {}, "/frame": frame, "/board": board, "/settings/window": settingsDouble(), "/settings/logo?project=shop": logo };
    return Response.json(answers[path] ?? []);
  });
});

afterEach(async () => {
  if (root) await act(async () => root!.unmount());
  root = undefined;
  box?.remove();
  vi.unstubAllGlobals();
});

async function open(address = "/board") {
  vi.resetModules();
  history.replaceState(null, "", address);
  act = (await import("react")).act;
  const { createRoot } = await import("react-dom/client");
  const { NewShell } = await import("./NewShell");
  const { TooltipProvider } = await import("~/components/ui/tooltip");
  box = document.body.appendChild(document.createElement("div"));
  root = createRoot(box);
  await act(async () =>
    root!.render(
      <TooltipProvider>
        <NewShell />
      </TooltipProvider>,
    ),
  );
}

const $ = <E extends HTMLElement = HTMLElement>(selector: string) => document.querySelector<E>(selector);
const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)];
const click = (el: Element | null) => act(async () => (el as HTMLElement).click());
const settle = () => act(() => new Promise<void>((done) => setTimeout(done, 20)));
const until = async (is: () => boolean) => {
  for (let i = 0; i < 100 && !is(); i++) await settle();
};
const drawnNow = () => all("[data-drawing]").map((d) => d.dataset.drawing);
const inBar = () => $('[data-project="shop"] [data-logo]')?.dataset.logo;
const from = (name: string) => $<HTMLButtonElement>(`[data-logo-from="${name}"]`)!;
const picked = () => all('[data-logo-window] [aria-pressed="true"]').map((b) => b.dataset.logoFrom ?? b.dataset.drawing);

async function openWindow() {
  await act(async () => void $('[data-project="shop"]')!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 9, clientY: 9 })));
  await click($('[data-does="logo"]'));
  await settle();
}

async function choose(file: File) {
  const input = $<HTMLInputElement>('[data-logo-window] input[type="file"]')!;
  Object.defineProperty(input, "files", { value: [file], configurable: true });
  await act(async () => void input.dispatchEvent(new Event("change", { bubbles: true })));
  await settle();
}

test("a project with a logo is told by it, over its plate, and one without by its letter", async () => {
  logo = { ...logo, logo: "mine-0123456789abcdef-dark-in.png", from: "mine" };
  await open();
  const mark = $('[data-project="shop"] [data-logo]')!;
  expect(mark.querySelector("img")!.getAttribute("src")).toBe("/api/logos/mine-0123456789abcdef-dark-in.png");
  expect(mark.className).toContain("bg-app-plate-dark");
  expect($('[data-project="blog"] [data-logo]')).toBeNull();
  expect($('[data-project="blog"] [aria-hidden]')!.textContent).toBe("B");
  // One that cannot be shown leaves the letter.
  await act(async () => void mark.querySelector("img")!.dispatchEvent(new Event("error")));
  expect(inBar()).toBeUndefined();
  expect($('[data-project="shop"] [aria-hidden]')!.textContent).toBe("S");
});

test("from the menu of the project its logo changes at once: Claude's, the repository's, an image and the letter", async () => {
  await open();
  await openWindow();
  expect(picked()).toEqual(["repo"]);
  expect(all("[data-drawing]")).toHaveLength(0);

  await click($('[data-deed="draw"]'));
  await until(() => drawnNow().length > 0);
  expect(sent.at(-1)).toEqual(["/settings/logo/draw", { project: "shop", wish: "" }]);
  expect(drawnNow()).toEqual(drawings("a"));
  expect(all("[data-drawing]").map((d) => d.textContent)).toEqual(["Option 1", "Option 2", "Option 3", "Option 4"]);
  expect($("[data-draw-says]")!.textContent).toBe("");
  expect($('[data-deed="draw"]')!.textContent).toBe("Draw again");
  await click(all("[data-drawing]")[2]);
  expect(sent.at(-1)).toEqual(["/settings/logo", { project: "shop", pick: drawings("a")[2] }]);
  expect(inBar()).toBe(drawings("a")[2]);
  expect(picked()).toEqual([drawings("a")[2]]);

  // Drawing again changes the four, and not the one it has.
  await click($('[data-deed="draw"]'));
  await until(() => drawnNow()[0] === drawings("b")[0]);
  expect(drawnNow()).toEqual(drawings("b"));
  expect(inBar()).toBe(drawings("a")[2]);

  await click(from("repo"));
  expect(sent.at(-1)).toEqual(["/settings/logo", { project: "shop", pick: "repo" }]);
  expect(inBar()).toBe(repoLogo);
  await choose(new File(["<svg/>"], "hat.svg", { type: "image/svg+xml" }));
  expect(sent.at(-1)).toEqual(["/settings/logo", { project: "shop", data: btoa("<svg/>") }]);
  await until(() => picked()[0] === "mine");
  expect(picked()).toEqual(["mine"]);
  await click(from("letter"));
  expect(inBar()).toBeUndefined();
  expect(picked()).toEqual(["letter"]);
});

test("the drawing it has is picked among the others, also when it is of before the last four", async () => {
  const before = drawings("a")[2];
  logo = { ...logo, from: "drawn", logo: before, drawn: { state: "ready", logos: [...drawings("b"), before] } };
  await open();
  await openWindow();
  expect(picked()).toEqual([before]);
  expect($("[data-drawings]")!.className).toContain("grid-cols-5");
  await click(from("letter"));
  expect(picked()).toEqual(["letter"]);
  await click($(`[data-drawing="${before}"]`));
  expect(picked()).toEqual([before]);
  expect(inBar()).toBe(before);
});

test("without an icon in the repository that one is off, and says so", async () => {
  logo = { ...logo, from: "letter", logo: undefined, repo: undefined };
  await open();
  await openWindow();
  expect(from("repo").disabled).toBe(true);
  expect(from("repo").textContent).toContain("It has no icon");
});

test("with the plan stopped Claude is not asked to draw, and what failed says why", async () => {
  logo = { ...logo, held: true };
  await open();
  await openWindow();
  expect($<HTMLButtonElement>('[data-deed="draw"]')!.disabled).toBe(true);
  expect($("[data-draw-says]")!.textContent).toContain("spends nothing");
  await act(async () => void $("[data-logo-window] form")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
  expect(sent).toEqual([]);
});

test("a drawing that failed says why, and keeps the ones of before", async () => {
  logo = { ...logo, drawn: { state: "failed", why: "plan", logos: drawings("a") } };
  await open();
  await openWindow();
  expect($("[data-draw-says]")!.textContent).toBe("The plan ran out before Claude drew them");
  expect(all("[data-drawing]")).toHaveLength(4);
});

test("a file of more than 1 MB is not sent, and one kamar does not take says why", async () => {
  await open();
  await openWindow();
  await choose(new File([new Uint8Array(1024 * 1024 + 1)], "big.png", { type: "image/png" }));
  expect(sent).toEqual([]);
  expect($('[aria-live="polite"]')!.textContent).toContain("more than 1 MB");
  refuses = { code: "logo_type", error: "a logo is…" };
  await choose(new File(["hello"], "notes.png", { type: "image/png" }));
  expect($('[aria-live="polite"]')!.textContent).toContain("It has to be a PNG, JPG, WebP, SVG or ICO image");
  expect(inBar()).toBe(repoLogo);
});

test("it changes from the settings of the project, beside its name", async () => {
  await open("/board?settings=projects&settings-project=shop&settings-repo=acme%2Fshop");
  const row = $('[data-row="name"]')!;
  expect(row.querySelector("[data-logo]")!.getAttribute("data-logo")).toBe(repoLogo);
  await click(row.querySelector('[data-deed="logo"]'));
  await settle();
  expect($('[data-logo-window="shop"]')).not.toBeNull();
});

test("on a phone it changes with a long press in the list of projects", async () => {
  phone = true;
  await open();
  await click($("header button"));
  const shop = all("[data-pop] button").find((b) => b.textContent!.includes("shop"))!;
  expect(shop.dataset.ctx).toBe("");
  await act(async () => void shop.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  await click($('[data-does="logo"]'));
  await settle();
  expect($('[data-logo-window="shop"]')).not.toBeNull();
});
