import { expect, test } from "vitest";
import { switchOf } from "~/work/options";

test("the search leads each type of notice to the switch of its kind", () => {
  for (const type of ["question", "secret", "pull", "failed", "report", "start"]) expect(switchOf("notify.on." + type)).toBe("notify.off.tasks");
  for (const type of ["serious", "other_guards"]) expect(switchOf("notify.on." + type)).toBe("notify.off.guards");
  for (const type of ["proposals", "chats", "releases"]) expect(switchOf("notify.on." + type)).toBe("notify.off." + type);
  expect(switchOf("notify.off")).toBe("notify.off");
  expect(switchOf("strange.zone")).toBe("strange.zone");
});
