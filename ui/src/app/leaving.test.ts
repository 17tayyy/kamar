import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { load } from "~/data/api";
import type { SettingNow } from "~/data/settingsWindow";
import { dropCapture } from "./ownActions";
import { removeSetting } from "./settingsSave";
import { dropWait } from "./waitActions";

// asked is what the page asks kamar, with whether it outlives the page.
let asked: string[];
const files = [{ id: "one" }, { id: "two" }];
const leave = () => window.dispatchEvent(new Event("pagehide"));

beforeEach(() => {
  vi.useFakeTimers();
  asked = [];
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    asked.push([init?.method ?? "GET", url, init?.body, init?.keepalive && "kept"].filter(Boolean).join(" "));
    return Response.json(url.includes("/ideas/") ? { id: "i1", text: "An idea", files } : { id: "a", state: "backlog" });
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("a work discarded as the page goes away is discarded, without looking first at how it stands", async () => {
  dropWait({ id: "a", task: "A job" });
  leave();
  expect(asked).toEqual(['POST /api/tasks/a/cancel {"reason":""} kept']);
  await vi.advanceTimersByTimeAsync(9_000);
  asked = asked.filter((a) => a.startsWith("POST"));
  expect(asked).toHaveLength(1);

  asked = [];
  dropWait({ id: "a", task: "A job" });
  await vi.advanceTimersByTimeAsync(9_000);
  expect(asked.slice(0, 2)).toEqual(["GET /api/tasks/a", 'POST /api/tasks/a/cancel {"reason":""}']);
});

test("a capture taken out as the page goes away leaves the others the page has", async () => {
  await load("/ideas/i1");
  asked = [];
  dropCapture({ is: "idea", id: "i1" }, files[0] as never, "An idea");
  leave();
  expect(asked).toEqual(['POST /api/ideas/i1 {"keep":["two"]} kept']);
});

test("a setting emptied as the page goes away is emptied", () => {
  removeSetting({ key: "notify.webhook.secret" } as SettingNow, "Emptied");
  leave();
  expect(asked).toEqual(['POST /api/settings/one {"key":"notify.webhook.secret","value":""} kept']);
});
