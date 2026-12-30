import { expect, test } from "vitest";
import type { Alert } from "~/data/work";
import { alertSays, goesTo } from "./notices";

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

test("the reviewer of the notes that stopped says what failed and sends to how the brain stands", () => {
  const said = alertSays(alert({ key: "notes_reviewer", kind: "notes_reviewer", ref: undefined, name: "the reviewer of the notes", why: "the agent gave no answer" }));
  expect(said.title).toBe("The reviewer of the notes stopped");
  expect(said.what).toContain("3 times in a row");
  expect(said.what).toContain("the agent gave no answer");
  expect(said.steps.join(" ")).not.toMatch(/kamar (approve|reject)/);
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

test("a disk with no room says how much is left, what to do and that it goes on by itself", () => {
  const gb = 1024 ** 3;
  const room = {
    key: "no_room:desk@1",
    kind: "no_room",
    ref: undefined,
    name: undefined,
    fix: "room",
    why: "",
    times: 0,
    disk: { total: 147 * gb, free: 5.28 * gb, enough: 12 * gb },
  } as const;
  const words = (text: string) => text.replace(/\u00a0/g, " ");
  const said = alertSays(alert({ ...room, machine: "desk" }));
  expect(said.title).toBe("No room on the disk of desk");
  expect(words(said.what)).toContain("5.2 GB of 147 GB left");
  expect(said.steps).toHaveLength(2);
  expect(words(said.steps[1])).toContain("With 12 GB free");
  expect(goesTo(alert({ ...room, machine: "desk" }))?.where?.section).toBe("computers");
  // One disk, one notice, with everything on it.
  expect(alertSays(alert({ ...room, also: ["desk", "attic"] })).title).toBe("No room on the disk of kamar's server and desk and attic");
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

test("an alert tells the start of a long failure, and gives all of it as it came apart", () => {
  const why = "You are using your subscription\n\nCurrent session: 16% used\n" + "Last 24h · 209 requests · 80 sessions\n".repeat(20);
  const said = alertSays(alert({ key: "plan_usage:desk:~/.claude", kind: "plan_usage", ref: undefined, name: "~/.claude", fix: "claude", why }));
  expect(said.what).toContain("You are using your subscription Current session: 16% used");
  expect(said.what).toMatch(/…$/);
  expect(said.what.length).toBeLessThan(520);
  expect(said.whole).toBe(why.trim());
  expect(alertSays(alert({ why: "it failed" })).whole).toBeUndefined();
});

test("a GitHub token about to expire says whose and, once it did, that it expired", () => {
  const token = { key: "github_token:github-token-acme", kind: "github_token", name: "acme", fix: "renew", why: "" } as const;
  const soon = alertSays(alert({ ...token, ref: new Date(Date.now() + 3 * 86_400_000).toISOString() }));
  expect(soon.title).toMatch(/^The GitHub token of acme expires on /);
  expect(soon.to).toBe("/settings/github");
  expect(alertSays(alert({ ...token, ref: "2020-01-02T00:00:00Z" })).title).toBe("The GitHub token of acme has expired");
  expect(alertSays(alert({ ...token, name: undefined, ref: "2020-01-02T00:00:00Z" })).title).toBe("kamar's GitHub token has expired");
});

test("the steps of an alert name the places of the settings' window", () => {
  const token = { kind: "github_token", fix: "renew", ref: "2030-01-02T00:00:00Z" } as const;
  const setup = { kind: "setup", fix: "setup", name: "acme/api" } as const;
  const leak = { kind: "secret_leak", fix: "leak", why: "API_KEY to evil.example.net" } as const;
  for (const [more, now] of [
    [{ fix: "tracker" }, "in Settings › Connections › Errors in production:"],
    [{ fix: "search" }, "in Settings › Connections › Errors in production."],
    [{ fix: "secret" }, "in Settings › Projects › Keys."],
    [{ fix: "token" }, "in Settings › Projects › Keys."],
    [{ fix: "github" }, "in Settings › Connections › GitHub."],
    [token, "in Settings › Connections › GitHub;"],
    [setup, "in Settings › Projects,"],
    [leak, "in Settings › Projects › Keys."],
  ] as [Partial<Alert>, string][]) {
    const said = alertSays(alert(more)).steps.join(" ");
    expect(said).toContain(now);
    expect(said).not.toMatch(/Error trackers|Repositories|\{/);
  }
  expect(alertSays(alert(token)).detail).toBe("Renew it in Settings › Connections › GitHub.");
});
