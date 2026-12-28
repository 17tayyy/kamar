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

test("the reviewer of the notes that stopped says what failed and sends to the brain's settings", () => {
  const said = alertSays(alert({ key: "notes_reviewer", kind: "notes_reviewer", ref: undefined, name: "the reviewer of the notes", why: "the agent gave no answer" }));
  expect(said.title).toBe("The reviewer of the notes stopped");
  expect(said.what).toContain("3 times in a row");
  expect(said.what).toContain("the agent gave no answer");
  expect(said.steps.join(" ")).not.toMatch(/kamar (approve|reject)/);
  expect(said.to).toBe("/settings/brain");
});

test("in the new app the reviewer of the notes that stopped sends to how the brain stands", () => {
  localStorage.setItem("kamar.app.new", "on");
  const said = alertSays(alert({ key: "notes_reviewer", kind: "notes_reviewer", ref: undefined, name: "the reviewer of the notes" }));
  localStorage.clear();
  expect(said.to).toBe("/brain?view=health");
});

test("a secret sent elsewhere says where it went and opens its task", () => {
  const said = alertSays(alert({ key: "secret_leak:t1", kind: "secret_leak", ref: "t1", fix: "leak", why: "API_KEY to evil.example.net", times: 1 }));
  expect(said.title).toContain("t1");
  expect(said.what).toContain("API_KEY to evil.example.net");
  expect(said.to).toBe("/tasks/t1");
});

test("a secret the setup of a repository sent elsewhere names the repository and no task", () => {
  const said = alertSays(
    alert({ key: "secret_leak:ready:/code/api", kind: "secret_leak", ref: undefined, name: "api", source: "/code/api", fix: "leak", why: "API_KEY to evil.example.net", times: 2 }),
  );
  expect(said.title).toBe("The setup of api sent a secret elsewhere");
  expect(said.what).toContain("cut 2 requests");
  expect(said.steps.join(" ")).not.toContain("task");
  expect(said.to).toBe("/settings/repos/%2Fcode%2Fapi/secrets");
});

test("a setup that always fails says on which computer, and sends to its repository", () => {
  const setup = { key: "setup:desk:/src/api", kind: "setup", ref: undefined, name: "acme/api", source: "/src/api", fix: "setup", why: "terraform: not found" } as const;
  const said = alertSays(alert({ ...setup, machine: "desk" }));
  expect(said.title).toBe("The setup of api always fails on desk");
  expect(said.what).toContain("on desk failed 3 times in a row");
  expect(said.what).toContain("terraform: not found");
  expect(said.to).toBe("/settings/repos/%2Fsrc%2Fapi");
  expect(alertSays(alert(setup)).title).toBe("The setup of api always fails on kamar's server");
  expect(alertSays(alert(setup)).what).toContain("on kamar's server");
  expect(alertSays(alert({ ...setup, times: 1 })).what).toContain("failed again");
});

test("a /usage kamar cannot read says on which computer and of which account", () => {
  const usage = { key: "plan_usage:desk:~/.claude", kind: "plan_usage", ref: undefined, name: "~/.claude", fix: "claude", why: "Your plan is fine." } as const;
  const said = alertSays(alert({ ...usage, machine: "desk" }));
  expect(said.title).toContain("on desk");
  expect(said.what).toContain("~/.claude");
  expect(said.what).toContain("Your plan is fine.");
  expect(alertSays(alert(usage)).what).toContain("spends no run");
});

test("a GitHub token about to expire says whose and, once it did, that it expired", () => {
  const token = { key: "github_token:github-token-acme", kind: "github_token", name: "acme", fix: "renew", why: "" } as const;
  const soon = alertSays(alert({ ...token, ref: new Date(Date.now() + 3 * 86_400_000).toISOString() }));
  expect(soon.title).toMatch(/^The GitHub token of acme expires on /);
  expect(soon.to).toBe("/settings/github");
  expect(alertSays(alert({ ...token, ref: "2020-01-02T00:00:00Z" })).title).toBe("The GitHub token of acme has expired");
  expect(alertSays(alert({ ...token, name: undefined, ref: "2020-01-02T00:00:00Z" })).title).toBe("kamar's GitHub token has expired");
});

test("the steps of an alert name the places of the app that is on", () => {
  const token = { kind: "github_token", fix: "renew", ref: "2030-01-02T00:00:00Z" } as const;
  const setup = { kind: "setup", fix: "setup", name: "acme/api" } as const;
  const leak = { kind: "secret_leak", fix: "leak", why: "API_KEY to evil.example.net" } as const;
  for (const [more, before, now] of [
    [{ fix: "tracker" }, "in Settings › Error trackers:", "in Settings › Connections › Errors in production:"],
    [{ fix: "search" }, "in Settings › Error trackers.", "in Settings › Connections › Errors in production."],
    [{ fix: "secret" }, "in Settings › Repositories › Secrets.", "in Settings › Projects › Keys."],
    [{ fix: "token" }, "in Settings › Repositories › Secrets.", "in Settings › Projects › Keys."],
    [{ fix: "github" }, "in Settings › GitHub.", "in Settings › Connections › GitHub."],
    [token, "in Settings › GitHub;", "in Settings › Connections › GitHub;"],
    [setup, "in the repository's settings", "in Settings › Projects,"],
    [leak, "in Settings › Repositories › Secrets.", "in Settings › Projects › Keys."],
  ] as [Partial<Alert>, string, string][]) {
    const said = (inNew?: boolean) => alertSays(alert(more), inNew).steps.join(" ");
    expect(said()).toContain(before);
    expect(said(true)).toContain(now);
    expect(said(true)).not.toMatch(/Error trackers|Repositories|\{/);
  }
  expect(alertSays(alert(token)).detail).toBe("Renew it in Settings › GitHub.");
  expect(alertSays(alert(token), true).detail).toBe("Renew it in Settings › Connections › GitHub.");
  // Those that name no place say the same in both.
  for (const fix of ["guard", "retry"] as const) expect(alertSays(alert({ fix }), true)).toEqual(alertSays(alert({ fix })));
});
