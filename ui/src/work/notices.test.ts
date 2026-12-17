import { expect, test } from "vitest";
import type { Alert } from "~/data/work";
import { alertSays } from "./notices";

const alert = (more: Partial<Alert>): Alert => ({
  key: "guard:g1",
  kind: "guard",
  ref: "g1",
  name: "New error",
  fix: "retry",
  why: "it failed",
  times: 3,
  since: "2030-03-04T09:00:00Z",
  at: "2030-03-04T10:00:00Z",
  ...more,
});

test("a guard whose token fails sends to the secrets of its repository, and to the repositories when it is not known", () => {
  for (const fix of ["secret", "token"] as const) {
    expect(alertSays(alert({ fix, source: "/src/my api" })).to).toBe("/settings/secrets?repo=%2Fsrc%2Fmy%20api");
    expect(alertSays(alert({ fix })).to).toBe("/settings/repos");
  }
  expect(alertSays(alert({})).to).toBe("/guards?open=g1");
});
