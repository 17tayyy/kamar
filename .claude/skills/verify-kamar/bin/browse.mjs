// browse.mjs drives the isolated kamar's interface over CDP, one journey per call, and keeps a webm of the journey
// and the screenshots it asks for in the evidence folder. verify-kamar browse runs it; see SKILL.md for the steps.
import { createRequire } from "node:module";
import { mkdtempSync, readdirSync, renameSync, rmdirSync, appendFileSync } from "node:fs";
import { join } from "node:path";

const { BASE, CDP, TOKEN, EVID, SCRATCH, NODE_PATH } = process.env;
const { chromium } = createRequire(NODE_PATH + "/")("playwright-core");
const [journey, ...steps] = process.argv.slice(2);
if (!journey || !/^[a-z0-9][a-z0-9-]*$/.test(journey) || !steps.length) {
  console.error("usage: verify-kamar browse <journey, lowercase-with-dashes> <step>...");
  process.exit(2);
}
const videos = mkdtempSync(join(SCRATCH, "video-"));
const transcript = [];
const note = (line) => {
  transcript.push(line);
  console.log(line);
};

const [width, height] = (process.env.VK_SIZE || "1280x800").split("x").map(Number);
const browser = await chromium.connectOverCDP(CDP);
const context = await browser.newContext({
  viewport: { width, height },
  locale: process.env.VK_LOCALE || "en-US",
  colorScheme: process.env.VK_SCHEME === "dark" ? "dark" : "light",
  hasTouch: process.env.VK_TOUCH === "1",
  isMobile: process.env.VK_TOUCH === "1",
  timezoneId: "Europe/Madrid",
  recordVideo: { dir: videos, size: { width, height } },
});
await context.addCookies([{ name: "kamar_token", value: TOKEN, url: BASE }]);
const page = await context.newPage();
page.setDefaultTimeout(10_000);
const errors = [];
page.on("pageerror", (e) => errors.push(e.message));

const target = (sel) => page.locator(sel).first();
let failed = null;
for (const step of steps) {
  const i = step.indexOf("=");
  const [verb, arg] = i < 0 ? [step, ""] : [step.slice(0, i), step.slice(i + 1)];
  const [what, value, seconds] = arg.split("::");
  let saw = "";
  try {
    switch (verb) {
      case "goto":
        await page.goto(BASE + arg, { waitUntil: "domcontentloaded" });
        await page.locator("#root > *").first().waitFor();
        break;
      case "wait":
        await target(arg).waitFor();
        break;
      case "gone":
        await target(arg).waitFor({ state: "detached" });
        break;
      case "click":
        await target(arg).click();
        break;
      case "rclick":
        await target(arg).click({ button: "right" });
        break;
      case "longpress": {
        const box = await target(arg).boundingBox();
        if (!box) throw new Error(arg + " is not on the screen");
        const point = [{ x: box.x + Math.min(40, box.width / 2), y: box.y + box.height / 2 }];
        const cdp = await context.newCDPSession(page);
        await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: point });
        await page.waitForTimeout(700);
        await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
        await cdp.detach();
        break;
      }
      case "drag":
        await target(what).dragTo(target(value));
        break;
      case "swipe": {
        const box = await target(what).boundingBox();
        if (!box) throw new Error(what + " is not on the screen");
        const y = box.y + box.height / 2;
        const [from, to] = value === "left" ? [0.85, 0.15] : [0.15, 0.85];
        const at = (part) => [{ x: box.x + box.width * (from + (to - from) * part), y }];
        const cdp = await context.newCDPSession(page);
        await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: at(0) });
        for (let n = 1; n <= 10; n++) {
          await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: at(n / 10) });
          await page.waitForTimeout(16);
        }
        await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
        await cdp.detach();
        break;
      }
      case "answer":
        await page.route(
          (u) => u.pathname === "/api" + what,
          (route) => route.fulfill({ path: value, contentType: "application/json" }),
        );
        break;
      case "within": {
        // The page itself says when it drew it, so that what the driver takes does not count.
        await page.addInitScript((sel) => {
          const look = () => (document.querySelector(sel) ? (window.verifySeen = performance.now()) : requestAnimationFrame(look));
          look();
        }, what);
        // kamar's answers wait until it is drawn: only what the device kept can draw it.
        let drawn;
        const isDrawn = new Promise((done) => (drawn = done));
        const ofKamar = (u) => u.pathname.startsWith("/api/");
        const held = (route) => isDrawn.then(() => route.fallback()).catch(() => {});
        await page.route(ofKamar, held);
        await page.reload({ waitUntil: "domcontentloaded" });
        const seen = await page.waitForFunction(() => window.verifySeen).finally(drawn);
        const took = Math.round(await seen.jsonValue());
        await page.unroute(ofKamar, held);
        saw = ` (${took} ms)`;
        if (took > Number(value)) throw new Error(`${what} took ${took} ms, over ${value}`);
        break;
      }
      case "glide": {
        const gaps = await target(what).evaluate(
          (el) =>
            new Promise((done) => {
              const gaps = [];
              let last = performance.now();
              const end = last + 2_000;
              const next = (now) => {
                gaps.push(now - last);
                last = now;
                el.scrollTop += 30;
                if (now < end) requestAnimationFrame(next);
                else done(gaps.slice(1).sort((a, b) => a - b));
              };
              requestAnimationFrame(next);
            }),
        );
        const most = Math.round(gaps.at(-1));
        saw = ` (${gaps.length} frames, the middle one ${Math.round(gaps[gaps.length >> 1])} ms, the longest ${most} ms)`;
        if (most > Number(value)) throw new Error(`a frame of ${what} took ${most} ms, over ${value}`);
        break;
      }
      case "fill":
        await target(what).fill(value ?? "");
        break;
      case "scroll":
        await target(arg).scrollIntoViewIfNeeded();
        break;
      case "press":
        await page.keyboard.press(arg);
        break;
      case "expect": {
        const loc = target(what);
        const wait = Number(seconds || 10) * 1000;
        await loc.waitFor({ timeout: wait });
        const deadline = Date.now() + wait;
        let text = "";
        while (Date.now() < deadline) {
          text = (await loc.innerText()).replace(/\s+/g, " ");
          if (text.includes(value)) break;
          await page.waitForTimeout(200);
        }
        if (!text.includes(value)) throw new Error(`${what} says "${text.slice(0, 300)}", not "${value}"`);
        break;
      }
      case "url":
        await page.waitForURL((u) => u.pathname + u.search === arg || u.pathname === arg);
        break;
      case "shot":
        await page.screenshot({ path: join(EVID, `${journey}-${arg}.png`), fullPage: true });
        break;
      case "sleep":
        await page.waitForTimeout(Number(arg));
        break;
      default:
        throw new Error("unknown step " + verb);
    }
    note(`ok    ${step}${saw}`);
  } catch (e) {
    failed = `${step}: ${e.message.split("\n")[0]}`;
    note(`FAIL  ${failed}`);
    await page.screenshot({ path: join(EVID, `${journey}-failed.png`), fullPage: true }).catch(() => {});
    break;
  }
}
if (errors.length) note(`page errors: ${errors.join(" | ")}`);
await page.waitForTimeout(600);
await context.close();
await browser.close().catch(() => {});
for (const f of readdirSync(videos)) renameSync(join(videos, f), join(EVID, `${journey}.webm`));
rmdirSync(videos);
appendFileSync(
  join(EVID, `browse-${journey}.md`),
  `# Browser journey ${journey}\n\n${BASE}, video ${journey}.webm\n\n\`\`\`\n${transcript.join("\n")}\n\`\`\`\n\n${failed ? "Failed: " + failed : "Every step passed."}\n`,
);
process.exit(failed ? 1 : 0);
