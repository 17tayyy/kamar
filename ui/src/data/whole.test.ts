import { expect, test } from "vitest";
import { onTasks } from "./act";
import { pageOf, workAddress, type Work } from "./whole";

test("the address of a work opens its page in the app of before", () => {
  expect(pageOf(workAddress("a1", "waiting", true))).toBe("/tasks/a1");
  expect(pageOf(workAddress("acme/shop/7"))).toBe("/pulls/acme/shop/7");
  expect(pageOf("/?view=waits")).toBeUndefined();
  expect(pageOf("/tasks?work=a1")).toBe("/tasks/a1");
  expect(pageOf("/tasks?work=page:p1")).toBe("/pages/p1");
  expect(pageOf("/tasks?tab=mine")).toBeUndefined();
});

test("a change of a task shows in the work that is open too", () => {
  const work = { task: { id: "a1", state: "waiting" } } as Work;
  const change = onTasks(["a1"], (x) => ({ ...x, state: "queued" }));
  expect((change("/work/a1", work) as Work).task?.state).toBe("queued");
  expect(change("/work/b2", { task: { id: "b2" } })).toEqual({ task: { id: "b2" } });
});
