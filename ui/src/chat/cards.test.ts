import { expect, test } from "vitest";
import { cardOf, kamarTool, noticeOf, pageCommentOf, repeated, viewPath, visualDoc } from "./cards";

test("kamarTool names kamar's own tools, by any server name they come with", () => {
  expect(kamarTool("mcp__kamar__get_task")).toBe("get_task");
  expect(kamarTool("mcp__plugin_kamar_kamar__status")).toBe("status");
  expect(kamarTool("mcp__github__get_pull")).toBe("");
  expect(kamarTool("Bash")).toBe("");
});

test("a task's tools show the task, by the id they return or were given", () => {
  expect(cardOf("mcp__kamar__add_task", { repo: "r", task: "x" }, JSON.stringify({ id: "ab12cd34", state: "queued" }))).toEqual({ type: "task", id: "ab12cd34" });
  expect(cardOf("mcp__kamar__get_task", { id: "ab12cd34" }, "not json")).toEqual({ type: "task", id: "ab12cd34" });
  expect(cardOf("mcp__kamar__get_task", { id: "ab12cd34" }, undefined)).toBeNull();
  expect(cardOf("mcp__kamar__get_task", { id: "ab12cd34" }, "no such task", true)).toBeNull();
});

test("a pull request's tools show it, and status what waits for the user", () => {
  expect(cardOf("mcp__kamar__get_pull", { repo: "o/r", number: 7 }, "{}")).toEqual({ type: "pull", pull: "o/r#7" });
  expect(cardOf("mcp__kamar__get_pull", { number: 7 }, JSON.stringify({ pull: "o/r#7" }))).toEqual({ type: "pull", pull: "o/r#7" });
  const waiting = [{ id: "a", state: "waiting", repo: "o/r", task: "Fix it" }];
  expect(cardOf("mcp__kamar__status", {}, JSON.stringify({ waiting_for_user: waiting, running: [] }))).toEqual({ type: "waiting", tasks: waiting });
  expect(cardOf("mcp__kamar__list_repos", {}, "[]")).toBeNull();
});

test("show opens a view or draws a visual, as soon as it is called", () => {
  expect(cardOf("mcp__kamar__show", { view: "pull", id: "o/r#7", place: "main" })).toEqual({ type: "view", view: "pull", id: "o/r#7", place: "main", title: undefined });
  expect(cardOf("mcp__kamar__show", { view: "section", id: "pulls" })).toMatchObject({ place: "panel" });
  expect(cardOf("mcp__kamar__show", { html: "<b>hi</b>", title: "Plan" })).toEqual({ type: "visual", html: "<b>hi</b>", title: "Plan" });
  expect(viewPath("pull", "o/r#7")).toBe("/pulls/o/r/7");
  expect(viewPath("diff", "ab")).toBe("/tasks/ab?tab=changes");
  expect(viewPath("section", "guards")).toBe("/guards");
  expect(viewPath("section", "now")).toBe("/");
});

test("a visual loads nothing from outside", () => {
  for (const html of ["<b>hi</b>", "<html><head><title>x</title></head><body>x</body></html>", "<html><body>x</body></html>"]) {
    expect(visualDoc(html)).toContain("Content-Security-Policy");
    expect(visualDoc(html)).toContain("default-src 'none'");
  }
});

test("a notice of kamar's is told apart from what the user wrote", () => {
  const said =
    '<kamar-notice task="t1" kind="pull">\nTask t1 of app ended with a pull request: Fix it\nPull request: https://github.com/o/app/pull/7\n</kamar-notice>\nThis is kamar, not the user';
  expect(noticeOf(said)).toEqual({ task: "t1", kind: "pull", text: "Task t1 of app ended with a pull request: Fix it\nPull request: https://github.com/o/app/pull/7" });
  expect(noticeOf('please look at <kamar-notice task="t1" kind="pull">')).toBeNull();
});

test("a task shown again in the same turn is drawn once, as the latest call shows it", () => {
  const call = (key: string, tool: string, input: Record<string, unknown>, result?: string) => ({ type: "tool", key, tool: "mcp__kamar__" + tool, input, result });
  const items = [
    call("a", "add_task", { repo: "r", task: "x" }, JSON.stringify({ id: "t1" })),
    { type: "text", key: "b" },
    call("c", "show", { view: "task", id: "t1" }, "{}"),
    call("d", "get_task", { id: "t2" }, "{}"),
    call("e", "show", { view: "task", id: "t1", place: "main" }, "{}"),
    call("f", "get_task", { id: "t1" }, "{}"),
  ];
  expect([...repeated(items)].sort()).toEqual(["a", "c"]);
});

test("a comment on a page reads as what the user said of it", () => {
  const text =
    '<kamar-page-comment page="88c00ef6" version="1" spot="#total">\nThe user commented on version 1 of the page "Release \\"plan\\"", at #total:\nMake it green.\nAnd bigger.\n</kamar-page-comment>\nPublish its next version with publish_page.';
  expect(pageCommentOf(text)).toEqual({ page: "88c00ef6", version: 1, spot: "#total", title: 'Release "plan"', text: "Make it green.\nAnd bigger." });
  const all = '<kamar-page-comment page="p1" version="2">\nThe user commented on version 2 of the page "Plan", on all of it:\nGood.\n</kamar-page-comment>\n';
  expect(pageCommentOf(all)).toMatchObject({ spot: "", version: 2, text: "Good." });
  expect(pageCommentOf("Make it green.")).toBeNull();
});

test("a chapter is a heading with its title, and one without a title is none", () => {
  expect(cardOf("mcp__kamar__chapter", { title: " Testing " })).toEqual({ type: "chapter", title: "Testing" });
  expect(cardOf("mcp__kamar__chapter", { title: "" })).toBeNull();
});

test("a file the agent showed is a card once kamar kept it, and none while it keeps it or when it failed", () => {
  const kept = JSON.stringify({ file: "ab12-chart.png", name: "chart.png", type: "image/png", size: 2048, title: "The chart", opens: true });
  expect(cardOf("mcp__kamar__show_file", { path: "/x/chart.png" }, kept)).toEqual({
    type: "file",
    file: "ab12-chart.png",
    name: "chart.png",
    mime: "image/png",
    size: 2048,
    opens: true,
    title: "The chart",
  });
  // Whether it opens beside the thread is the server's to say: an SVG that starts as XML only downloads.
  const svg = JSON.stringify({ file: "cd34-chart.svg", name: "chart.svg", type: "text/xml", size: 90 });
  expect(cardOf("mcp__kamar__show_file", { path: "/x/chart.svg" }, svg)).toMatchObject({ mime: "text/xml", opens: false });
  expect(cardOf("mcp__kamar__show_file", { path: "/x/chart.png" })).toBeNull();
  expect(cardOf("mcp__kamar__show_file", { path: "/x/chart.png" }, "no such file", true)).toBeNull();
});
