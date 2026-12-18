import { expect, test } from "vitest";
import { sealEnds } from "./PageView";

test("the address of a page's version says when it stops serving it", () => {
  const end = Math.floor(Date.UTC(2026, 11, 18, 17) / 1000);
  expect(sealEnds(`/p/ab12/2/${end.toString(36)}-0123456789abcdef0123456789abcdef/`)).toBe(end * 1000);
  expect(sealEnds("/p/ab12/2/")).toBe(0);
});
