import { expect, test } from "vitest";
import { fill, t } from "./i18n";

test("a text takes its variables, and keeps the ${name} it says as it is", () => {
  expect(fill("{n} of {all}", { n: 2, all: 3 })).toBe("2 of 3");
  expect(fill("set ${HOME} and {what}", { HOME: "no", what: "$&" })).toBe("set ${HOME} and $&");
  expect(fill("no {such}", {})).toBe("no ");
  expect(t("gate.failed", { status: 4 })).toContain("4");
});
