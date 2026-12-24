import { expect, test } from "vitest";
import { onTasks } from "./act";
import { itemOf, pageOf, workAddress, workPath, type Work } from "./whole";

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

test("an idea, an issue of each source and what is decided in the inbox have an address of their own", () => {
  const ref = "acme/shop#7";
  const address = workAddress("issue:github:" + ref, "issues");
  expect(new URL(address, "http://kamar").searchParams.get("work")).toBe("issue:github:" + ref);
  expect(itemOf("issue:github:" + ref)).toEqual({ is: "issue", kind: "github", ref });
  expect(itemOf("idea:d1")).toEqual({ is: "idea", id: "d1" });
  expect(itemOf("issue:other:7")).toBeUndefined();
  expect(itemOf("acme/shop/7")).toBeUndefined();
  expect([workPath("idea:d1"), workPath("issue:kamar:SHO-4"), workPath("wait:setup:acme/shop"), workPath("a1")]).toEqual([
    "/ideas/d1",
    "/issues/one?ref=SHO-4&kind=kamar",
    null,
    "/work/a1",
  ]);
  expect([pageOf("/?work=idea:d1"), pageOf("/?work=wait:setup:x"), pageOf("/?work=wait:proposal:p1")]).toEqual(["/tasks", "/inbox?open=setup:x", "/inbox?open=proposal:p1"]);
});
