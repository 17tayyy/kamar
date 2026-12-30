import { expect, test } from "vitest";
import { doneWhen } from "./done";

test("the points of when a task is done are those of its list, each with what is nested in it", () => {
  const list = "- The cart stays\n  after a reload\n- It is empty once paid\n    1. in the shop\n\nThe rest is up to you.\n- Not this";
  for (const head of ["## Done when", "**Hecho cuando:**", "Done when:", "hecho cuando"])
    expect(doneWhen(`# Carts\n\nThey go away.\n\n${head}\n${list}`)).toEqual(["The cart stays after a reload", "It is empty once paid in the shop"]);
});

test("another part ends them, and a text without the list has none", () => {
  expect(doneWhen("Done when:\n1. It works\n\n## Leave alone\n- The prices")).toEqual(["It works"]);
  expect(doneWhen("It is done when it works\n- One")).toEqual([]);
  expect(doneWhen("")).toEqual([]);
});
