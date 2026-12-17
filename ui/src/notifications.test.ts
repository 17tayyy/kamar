import { expect, test } from "vitest";
import { followNotifications } from "./notifications";

test("a notification pressed with the app open takes the window to its page, and to no other site", () => {
  const worker = new EventTarget();
  const opened: string[] = [];
  followNotifications(worker, (url) => opened.push(url));
  const say = (data: unknown) => worker.dispatchEvent(new MessageEvent("message", { data }));

  say({ type: "open", path: "/tasks/1a2b?tab=changes" });
  expect(opened).toEqual(["/tasks/1a2b?tab=changes"]);
  for (const data of [null, "open", { type: "other", path: "/" }, { type: "open" }, { type: "open", path: "//example.com/x" }, { type: "open", path: "/\\example.com" }]) say(data);
  expect(opened).toHaveLength(1);
});

test("a browser with no service worker has nothing to listen to", () => {
  expect(() => followNotifications(undefined)).not.toThrow();
});
