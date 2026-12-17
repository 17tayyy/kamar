import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

// What kamar answers, by address; a number is the status of a failure.
let answers: (path: string) => unknown;
let root: Root;
let live: typeof import("~/data/api");
let pages: { TasksPage: () => React.ReactNode; TaskPage: (p: { id: string }) => React.ReactNode };

const task = (id: string, state: string, more = {}) => ({ id, state, repo: "acme/api", task: "Task " + id, created: "2026-01-01T10:00:00Z", ...more });

beforeEach(async () => {
  vi.resetModules();
  vi.useFakeTimers();
  localStorage.clear();
  localStorage.setItem("kamar.tasks.view", "board");
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string) => {
    const said = answers(url.replace("/api", ""));
    return new Response(JSON.stringify(typeof said === "number" ? { error: "bad gateway" } : (said ?? [])), { status: typeof said === "number" ? said : 200 });
  });
  document.body.innerHTML = '<div id="root"></div>';
  live = await import("~/data/api");
  pages = { ...(await import("./TasksPage")), ...(await import("./TaskPage")) };
  root = createRoot(document.getElementById("root")!);
});
afterEach(async () => {
  await act(async () => root.unmount());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const show = (page: React.ReactNode) =>
  act(async () => {
    root.render(page);
    await vi.advanceTimersByTimeAsync(50);
  });
const again = () =>
  act(async () => {
    live.changed();
    await vi.advanceTimersByTimeAsync(500);
  });
const column = (name: string) => document.querySelector(`section[aria-label="${name}"]`)?.textContent || "";

const work = (path: string) => {
  const q = new URLSearchParams(path.split("?")[1]);
  if (path.startsWith("/tasks?")) {
    if (q.get("state") === "active") return [task("old1", "needs_human")];
    const from = q.get("after") ? Number(q.get("after")!.slice(1)) + 1 : 0;
    return Array.from({ length: Math.min(Number(q.get("limit")), 150 - from) }, (_, i) =>
      task("e" + (from + i), "done", { ended: "2026-01-02T10:00:00Z", pr: "https://github.com/acme/api/pull/7", pr_state: "merged" }),
    );
  }
  if (path.startsWith("/status")) return { repos: [{ repo: "acme/api" }], running: [], waiting_for_user: [], ended_last_day: [] };
  if (path.startsWith("/issues")) return { issues: [], repos: [], linear: { state: "off" }, github: { state: "off" } };
  return path.startsWith("/autostart") ? { tasks: [] } : [];
};

test("an old task that waits for the user is in its column from the start, and stays when the page opens again", async () => {
  answers = work;
  await show(<pages.TasksPage />);
  expect(column("Needs you")).toContain("Task old1");
  const first = document.body.textContent;
  await show(null);
  await act(async () => root.render(<pages.TasksPage />));
  expect(document.body.textContent).toBe(first);
  await again();
  expect(document.body.textContent).toBe(first);
});

test("a failure in passing leaves the work and a task's page as they were, and says so", async () => {
  answers = work;
  await show(<pages.TasksPage />);
  answers = () => 502;
  await again();
  expect(column("Needs you")).toContain("Task old1");
  expect(document.body.textContent).toContain("could not be updated");

  answers = (path) => (path === "/tasks/t1" ? { ...task("t1", "needs_human"), asked: "Task t1\n\nAll it asks" } : work(path));
  await show(<pages.TaskPage id="t1" />);
  expect(document.body.textContent).toContain("All it asks");
  answers = () => 502;
  await again();
  expect(document.body.textContent).toContain("All it asks");
  expect(document.body.textContent).toContain("could not be updated");
});

test("only kamar saying there is no such task takes its page away", async () => {
  answers = (path) => (path === "/tasks/t1" ? 404 : work(path));
  await show(<pages.TaskPage id="t1" />);
  expect(document.body.textContent).toContain("This task does not exist");
});

test("a task's page shows its texts whole, and the round under way as under way", async () => {
  const long = Array.from({ length: 80 }, (_, i) => `Line ${i} of what it did.`).join("\n\n");
  answers = (path) =>
    path === "/tasks/t1"
      ? {
          ...task("t1", "running", { started: "2026-01-01T10:00:00Z", phase: "work" }),
          asked: "Task t1",
          rounds: [
            { number: 1, turns: 9, worked: "2026-01-01T10:01:00Z", ended: "2026-01-01T10:02:00Z", agent_said: long },
            { number: 2, turns: 0 },
          ],
        }
      : work(path);
  history.replaceState(null, "", "/tasks/t1?tab=rounds");
  await show(<pages.TaskPage id="t1" />);
  const says = document.body.textContent!;
  expect(says).toContain("Line 79 of what it did.");
  expect(says).not.toContain("See more");
  expect(says).toContain("is on round 2");
  expect(says).not.toContain("finished round 2");
  history.replaceState(null, "", "/");
});

test("a tab of a task's page opens as it is pressed, with nothing new from kamar", async () => {
  answers = (path) =>
    path === "/tasks/t1"
      ? { ...task("t1", "done", { ended: "2026-01-01T11:00:00Z" }), asked: "Task t1", rounds: [{ number: 1, turns: 9, ended: "2026-01-01T10:02:00Z" }] }
      : work(path);
  history.replaceState(null, "", "/tasks/t1");
  await show(<pages.TaskPage id="t1" />);
  const tabs = () => [...document.querySelectorAll<HTMLElement>("[role=tab]")];
  for (const name of ["Rounds", "Reviewer", "Summary"]) {
    await act(async () =>
      tabs()
        .find((x) => x.textContent!.startsWith(name))!
        .click(),
    );
    expect(tabs().find((x) => x.ariaSelected === "true" || x.getAttribute("aria-selected") === "true")!.textContent).toContain(name);
  }
  history.replaceState(null, "", "/");
});

test("Stop in a row asks about its task and stays on the list, and Escape closes what it asks", async () => {
  const { StopTask } = await import("~/components/work/StopTask");
  localStorage.setItem("kamar.tasks.view", "list");
  answers = (path) => (path.includes("state=active") ? [task("r1", "running", { started: "2026-01-01T10:00:00Z" })] : work(path));
  history.replaceState(null, "", "/tasks");
  await show(
    <>
      <pages.TasksPage />
      <StopTask />
    </>,
  );
  const stop = [...document.querySelectorAll<HTMLElement>("a button")].find((b) => b.textContent?.includes("Stop"))!;
  await act(async () => stop.click());
  expect(location.pathname).toBe("/tasks");
  expect(document.querySelector("[role=dialog]")).not.toBeNull();
  (document.activeElement as HTMLElement).blur();
  await act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  expect(document.querySelector("[role=dialog]")).toBeNull();
  history.replaceState(null, "", "/");
});

test("a secret kamar has takes its form away at once, and one it did not take stays in its box", async () => {
  let took = false;
  answers = (path) => {
    if (path === "/tasks/t1/secret") return took ? {} : 502;
    return path === "/tasks/t1" ? { ...task("t1", "waiting", { secret: "A_KEY", question: "A_KEY" }), asked: "Task t1", can_go_on: true } : work(path);
  };
  history.replaceState(null, "", "/tasks/t1");
  await show(<pages.TaskPage id="t1" />);
  const box = () => document.querySelector<HTMLInputElement>("input[type=password]");
  const store = async () => {
    await act(async () => [...document.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.includes("Store and go on"))!.click());
  };
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(box()!, "made-up");
    box()!.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await store();
  expect(box()!.value).toBe("made-up");
  took = true;
  await store();
  expect(box()).toBeNull();
  history.replaceState(null, "", "/");
});
