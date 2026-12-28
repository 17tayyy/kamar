import { expect, test } from "vitest";
import { onTasks } from "./act";
import { itemOf, workAddress, workPath, type Work } from "./whole";

test("a change of a task shows in the work that is open too", () => {
  const work = { task: { id: "a1", state: "waiting" } } as Work;
  const change = onTasks(["a1"], (x) => ({ ...x, state: "queued" }));
  expect((change("/work/a1", work) as Work).task?.state).toBe("queued");
  expect(change("/work/b2", { task: { id: "b2" } })).toEqual({ task: { id: "b2" } });
});

test("an idea, an issue of each source and a proposal have an address of their own", () => {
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
});
