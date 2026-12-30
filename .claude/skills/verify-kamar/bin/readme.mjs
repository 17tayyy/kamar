// readme.mjs makes the README's pictures and its recording in docs/assets, from the built app and the answers of
// readme-data.mjs, with no kamar running. verify-kamar readme runs it; see features/readme-pictures.md.
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { homedir } from "node:os";
import { extname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import * as data from "./readme-data.mjs";

const here = fileURLToPath(new URL(".", import.meta.url));
const root = resolve(here, "../../../..");
const out = join(root, "docs/assets");
const dist = join(root, "internal/web/dist");
const mods = process.env.VERIFY_KAMAR_NODE || join(homedir(), ".cache/verify-kamar/node");
const only = new RegExp(process.argv[2] || ".");
const run = (cwd, ...cmd) => execFileSync(cmd[0], cmd.slice(1), { cwd, stdio: ["ignore", "ignore", "inherit"] });

// npm takes out of a folder with no package.json what it is not asked for: both go together.
if (!["playwright-core", "sharp"].every((m) => existsSync(join(mods, "node_modules", m)))) {
  mkdirSync(mods, { recursive: true });
  run(mods, "npm", "install", "--prefix", mods, "--no-save", "--silent", "playwright-core@1.58", "sharp@0.34");
}
run(join(root, "ui"), "pnpm", "install", "--frozen-lockfile", "--silent");
run(join(root, "ui"), "pnpm", "run", "build", "--logLevel", "error");
const require = createRequire(join(mods, "node_modules/"));
const { chromium } = require("playwright-core");
const sharp = require("sharp");

const browsers = join(homedir(), ".cache/ms-playwright");
const chrome = readdirSync(browsers)
  .filter((d) => /^chromium-\d+$/.test(d))
  .sort((a, b) => a.slice(9) - b.slice(9))
  .flatMap((d) => ["chrome-linux", "chrome-linux64"].map((x) => join(browsers, d, x, "chrome")))
  .findLast(existsSync);
if (!chrome) throw new Error("no Chromium in ~/.cache/ms-playwright");

// --- The app, with what it is answered.

const photos = {};
const missed = new Set();
const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2", ".webmanifest": "application/json" };

function answer(path, { board, works }) {
  const [, of, id] = /^\/(work|tasks)\/([^/]+)/.exec(path) || [];
  if (path === "/me") return { name: "Browser" };
  if (path === "/frame") return data.frame(board);
  if (path === "/board") return board;
  if (path === "/brain/vault") return data.brain;
  if (path === "/issues/take") return { id: data.total };
  if (of === "work") return works[id];
  if (of === "tasks" && path.endsWith("/changes")) return { files: [] };
  if (of === "tasks" && path.endsWith("/log")) return { events: [] };
  return undefined;
}

// serve gives the app at an address of its own, answered with state, which tell changes for the pages that are open.
async function serve(state) {
  let open = [];
  const server = createServer((req, res) => {
    const { pathname } = new URL(req.url, "http://localhost");
    const send = (body, type, status = 200) => res.writeHead(status, { "Content-Type": type }).end(body);
    if (pathname === "/api/events") {
      res.writeHead(200, { "Content-Type": "text/event-stream" }).write('data: {"type":"hello"}\n\n');
      open.push(res);
      return req.on("close", () => (open = open.filter((p) => p !== res)));
    }
    if (pathname.startsWith("/api/")) {
      const path = pathname.slice(4);
      const [, photo] = /\/evidence\/\d+\/(.+\.png)$/.exec(path) || [];
      if (photo) return send(photos[photo], "image/png", photos[photo] ? 200 : 404);
      const json = answer(path, state);
      if (!json) missed.add(path);
      return send(JSON.stringify(json ?? { error: "not in readme-data.mjs" }), "application/json", json ? 200 : 404);
    }
    if (pathname === "/readme-shop.html") return send(readFileSync(join(here, "readme-shop.html")), "text/html");
    const file = join(dist, pathname);
    const found = extname(pathname) && file.startsWith(dist) && existsSync(file) ? file : join(dist, "index.html");
    send(readFileSync(found), types[extname(found)] ?? "application/octet-stream");
  });
  await new Promise((done) => server.listen(0, "127.0.0.1", done));
  return {
    base: `http://127.0.0.1:${server.address().port}`,
    set: (to) => (state = to),
    tell: (to) => {
      state = to;
      for (const p of open) p.write('data: {"type":"hello"}\n\n');
    },
    close: () => (server.closeAllConnections(), server.close()),
  };
}

// The window is as narrow as the app draws its bar in: three columns of the board fit in it whole, and GitHub, which shows
// a picture some 830 px wide, hardly shrinks its letters.
const looks = { "": { width: 972, height: 620 }, "-phone": { width: 390, height: 700 } };
const browser = await chromium.launch({ executablePath: chrome, args: ["--font-render-hinting=none"] });

async function openApp(look, theme, at, state, size) {
  const app = await serve(state);
  const context = await browser.newContext({
    viewport: { ...looks[look], ...size },
    deviceScaleFactor: 2,
    colorScheme: theme,
    locale: "en-US",
    timezoneId: "UTC",
    reducedMotion: "reduce",
    serviceWorkers: "block",
  });
  const page = await context.newPage();
  page.setDefaultTimeout(10_000);
  page.on("pageerror", (e) => console.error("page error:", e.message));
  await page.clock.setFixedTime(state.time ?? data.now);
  await page.addInitScript(
    ([theme, look]) => {
      localStorage.setItem("kamar:theme", theme);
      // An issue is dragged from a column to another. A phone has the list, where it starts from its menu.
      if (!look) localStorage.setItem("kamar.board.view", "columns");
      localStorage.setItem("kamar.brain.open", "me");
    },
    [theme, look],
  );
  await page.goto(app.base + at);
  await page.locator("[data-inbox], [data-board], [data-brain], [data-facts]").first().waitFor();
  await page.evaluate(() => document.fonts.ready);
  return { app, page, close: () => context.close().then(app.close) };
}

// settled is once every picture in the page is drawn and what opened is still.
async function settled(page) {
  await page.evaluate(() => Promise.all([...document.images].map((i) => i.decode().catch(() => {}))));
  await page.waitForTimeout(400);
}

const save = (name, image, says = "") => {
  writeFileSync(join(out, name), image);
  console.log(name.padEnd(26), `${Math.round(image.length / 1024)} KB`.padStart(7), says);
};

// Each one is as tall as what its description says, and ends between two cards: a phone's is taller, with one thing under
// another. The work is as wide as its tabs need to end after a whole one.
const stills = {
  inbox: { at: "/", "": { width: 1024, height: 640 }, "-phone": { height: 520 } },
  work: { at: `/?work=${data.total}`, "": { width: 1024, height: 730 }, "-phone": { height: 825 } },
  brain: { at: "/brain", "": { width: 1000, height: 640 }, "-phone": { height: 865 } },
};

async function still(name, look, theme) {
  const { page, close } = await openApp(look, theme, stills[name].at, name === "work" ? data.story.approved : { board: data.day, works: data.works }, stills[name][look]);
  if (name === "inbox" && !look) await page.locator("[data-panel=work] [data-option]").first().waitFor();
  if (name === "work") await page.locator("[data-panel=work] [data-facts]").waitFor();
  if (name === "brain" && !look) await page.locator("canvas[data-graph-ready]").waitFor();
  await settled(page);
  save(`${name}${look}-${theme}.webp`, await sharp(await page.screenshot()).webp({ lossless: true, effort: 6 }).toBuffer());
  await close();
}

// --- The recording: a picture of each step, and how long it is shown.

async function record(look, theme) {
  const { story, total } = data;
  const phone = !!look;
  const { app, page, close } = await openApp(look, theme, "/board", story.before);
  const frames = [];
  const delay = [];
  const shoot = async (ms) => {
    frames.push(await page.screenshot());
    delay.push(ms);
  };
  // to has the page answered with the next step, and waits for its clocks to tick.
  const to = async (state, sees) => {
    await page.clock.setFixedTime(state.time);
    app.tell(state);
    await page.locator(sees).first().waitFor({ state: "attached" });
    await page.waitForTimeout(1100);
    await settled(page);
  };
  const card = page.locator(`[data-card="SHO-42"], [data-card="${total}"]`).first();
  const running = `[data-column=working][data-card="${total}"]`;

  await settled(page);
  await shoot(story.before.ms);
  if (phone) {
    // A phone has no dragging: an issue starts from its menu.
    await card.click({ button: "right" });
    await settled(page);
    await shoot(1100);
    app.set(story.queued);
    await page.getByText("Start", { exact: true }).last().click();
  } else await drag(page, card, page.locator("[data-board-column=working]"), shoot, () => app.set(story.queued));
  await page.mouse.move(2, 2);
  await to(story.queued, running);
  await shoot(story.queued.ms);
  for (const step of story.made) {
    // A row of a phone says what the agent does, and has no steps.
    await to(step, `${running} ${phone ? "[data-doing]" : "[data-steps]"}`);
    await shoot(step.ms);
  }
  await card.locator("a").first().click();
  await page.mouse.move(2, 2);
  await page.locator("[data-now]").waitFor();
  await settled(page);
  await shoot(1300);
  await to(story.returned, "[data-work-tab=rounds]");
  await page.locator("[data-work-tab=rounds]").click();
  await settled(page);
  await shoot(story.returned.ms);
  await to(story.approved, "[data-foot] [data-deed=merge]");
  await shoot(story.approved.ms);
  await page.locator("[data-work-tab=summary]").click();
  await page.locator("[data-panel=work] [data-facts]").waitFor();
  await page.mouse.move(2, 2);
  await settled(page);
  await shoot(story.proof.ms);
  await page.keyboard.press("Escape");
  await page.locator("[data-page=inbox]").filter({ visible: true }).click();
  await page.mouse.move(2, 2);
  await settled(page);
  await shoot(story.pulled.ms);
  await close();
  const film = await sharp(frames, { join: { animated: true } }).webp({ lossless: true, effort: 4, loop: 0, delay }).toBuffer();
  save(`demo${look}-${theme}.webp`, film, `${frames.length} pictures, ${(delay.reduce((a, b) => a + b) / 1000).toFixed(1)} s`);
}

// drag takes a card to a column. A browser draws the card under the pointer by itself, but not in its screenshots: a copy
// of the card stands for it.
async function drag(page, card, column, shoot, dropped) {
  const [from, into] = [await card.boundingBox(), await column.boundingBox()];
  const grip = { x: 90, y: 24 };
  const start = { x: from.x + grip.x, y: from.y + grip.y };
  const end = { x: into.x + into.width / 2 - 20, y: into.y + 215 };
  await card.evaluate((el) => {
    const copy = el.cloneNode(true);
    copy.id = "dragged";
    copy.style.cssText = `position:fixed;left:0;top:0;width:${el.offsetWidth}px;opacity:0;z-index:99;pointer-events:none`;
    el.parentElement.append(copy);
  });
  await page.mouse.move(start.x, start.y);
  await page.mouse.down();
  const steps = 14;
  for (let i = 1; i <= steps; i++) {
    const part = (1 - Math.cos((Math.PI * i) / steps)) / 2;
    const at = { x: start.x + (end.x - start.x) * part, y: start.y + (end.y - start.y) * part };
    await page.mouse.move(at.x, at.y);
    await page.evaluate(([x, y]) => (document.getElementById("dragged").style.cssText += `;opacity:.9;transform:translate(${x}px,${y}px)`), [at.x - grip.x, at.y - grip.y]);
    await page.waitForTimeout(40);
    await shoot(i === steps ? 350 : 70);
  }
  await page.evaluate(() => document.getElementById("dragged").remove());
  dropped();
  await page.mouse.up();
}

mkdirSync(out, { recursive: true });
const shop = await serve({ board: data.day, works: {} });
const inter = readdirSync(join(dist, "assets")).find((f) => /^inter-latin-wght.*woff2$/.test(f));
const counter = await browser.newPage({ deviceScaleFactor: 4 });
await counter.goto(shop.base + "/readme-shop.html");
await counter.addStyleTag({ content: `@font-face { font-family: Inter; font-weight: 100 900; src: url(/assets/${inter}) }` });
for (const [name, { at, size }] of Object.entries(data.photos)) {
  await counter.setViewportSize({ width: size[0], height: size[1] });
  await counter.evaluate((at) => ((document.body.dataset.at = at), document.fonts.load("16px Inter")), at);
  photos[name] = await counter.screenshot();
}
await counter.close();
shop.close();

const jobs = ["light", "dark"].flatMap((theme) =>
  Object.keys(looks).flatMap((look) => [
    [`demo${look}-${theme}`, () => record(look, theme)],
    ...Object.keys(stills).map((name) => [`${name}${look}-${theme}`, () => still(name, look, theme)]),
  ]),
);
const left = jobs.filter(([name]) => only.test(name)).sort(([a], [b]) => b.startsWith("demo") - a.startsWith("demo"));
if (!left.length) {
  console.error(`no picture is called like ${only}; there are ${jobs.map(([name]) => name).join(", ")}`);
  process.exitCode = 1;
}
await Promise.all(
  Array.from({ length: 4 }, async () => {
    for (let job = left.shift(); job; job = left.shift()) await job[1]();
  }),
);
await browser.close();
if (missed.size) console.log("asked behind the pictures and not answered:", [...missed].sort().join(", "));
