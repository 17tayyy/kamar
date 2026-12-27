import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Machine } from "~/data/work";

// What kamar answers, by address; a number is the status of a failure.
let answers: (path: string, sent?: any) => unknown;
let root: Root;
let live: typeof import("~/data/api");
let pages: { NowPage: () => React.ReactNode; TasksPage: () => React.ReactNode; TaskPage: (p: { id: string }) => React.ReactNode };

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
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    const said = await answers(url.replace("/api", ""), init?.body ? JSON.parse(init.body as string) : undefined);
    return new Response(JSON.stringify(typeof said === "number" ? { error: "bad gateway" } : (said ?? [])), { status: typeof said === "number" ? said : 200 });
  });
  document.body.innerHTML = '<div id="root"></div>';
  live = await import("~/data/api");
  pages = { ...(await import("./NowPage")), ...(await import("./TasksPage")), ...(await import("./TaskPage")) };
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

test("an address that names a group of tasks opens on it", async () => {
  answers = work;
  vi.stubGlobal("CSS", { escape: (text: string) => text });
  const seen: (string | undefined)[] = [];
  HTMLElement.prototype.scrollIntoView = function (this: HTMLElement) {
    seen.push(this.dataset.group);
  };
  for (const view of ["board", "list"]) {
    localStorage.setItem("kamar.tasks.view", view);
    history.replaceState(null, "", "/tasks#done");
    await show(<pages.TasksPage key={view} />);
  }
  expect(seen).toEqual(["done", "done"]);
  history.replaceState(null, "", "/");
  delete (HTMLElement.prototype as Partial<HTMLElement>).scrollIntoView;
});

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

test("J and K go over the tasks of the board and of the list, and no longer once the page closes", async () => {
  Element.prototype.scrollIntoView = () => {};
  const key = (k: string) => act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  answers = (path) => (path.includes("state=active") ? [task("a1", "needs_human"), task("a2", "needs_human")] : work(path));
  for (const view of ["board", "list"]) {
    localStorage.setItem("kamar.tasks.view", view);
    await show(<pages.TasksPage />);
    const tasks = [...document.querySelectorAll('a[href^="/tasks/"]')];
    await key("j");
    expect(document.activeElement).toBe(tasks[0]);
    await key("j");
    expect(document.activeElement).toBe(tasks[1]);
    await key("k");
    expect(document.activeElement).toBe(tasks[0]);
    await show(null);
  }
  await show(<a href="/tasks/t1" data-list-row="" />);
  await key("j");
  expect(document.activeElement).toBe(document.body);
});

test("a task moved down stays just under the next one shown, whatever the backlog has that the page does not show", async () => {
  const { ContextMenuHost } = await import("~/components/work/ContextMenu");
  for (const view of ["board", "list"]) {
    localStorage.setItem("kamar.tasks.view", view);
    // The one order of what waits, as kamar keeps it: BLO-1 is an issue, and x and y are tasks of another project.
    let order = ["a", "BLO-1", "b", "x", "c", "y"];
    const sent: unknown[] = [];
    const ofTasks = () => order.filter((id) => id !== "BLO-1");
    answers = (path, body) => {
      if (path.endsWith("/start-mode")) {
        sent.push(body);
        const id = path.split("/")[2];
        const from = order.indexOf(id);
        order = order.filter((x) => x !== id);
        order.splice(
          body.below ? order.indexOf(body.below) + 1 : body.before ? order.indexOf(body.before) : { top: 0, down: from + 1, bottom: order.length }[body.move as "top"],
          0,
          id,
        );
        return {};
      }
      if (path.startsWith("/autostart")) return { tasks: ofTasks().map((id) => ({ task: id })) };
      return path.includes("state=active") ? ["a", "b", "c"].map((id) => task(id, "backlog", { position: order.indexOf(id) + 1 })) : work(path);
    };
    await show(
      <>
        <pages.TasksPage />
        <ContextMenuHost />
      </>,
    );
    const shown = () => [...document.querySelectorAll('[data-group="backlog"] a[href^="/tasks/"]')].map((a) => a.getAttribute("href")!.slice(7));
    const items = async (id: string) => {
      await act(async () => void document.querySelector(`a[href="/tasks/${id}"]`)!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
      return [...document.querySelectorAll<HTMLElement>('[role="menuitem"]')];
    };
    const down = async (id: string) => {
      const item = (await items(id)).find((x) => x.textContent?.trim() === "Move down")!;
      await act(async () => item.click());
      const once = shown();
      await again();
      expect(shown()).toEqual(once);
      return once;
    };
    expect(shown()).toEqual(["a", "b", "c"]);
    expect(await down("a")).toEqual(["b", "a", "c"]);
    expect(order).toEqual(["BLO-1", "b", "a", "x", "c", "y"]);
    expect(await down("a")).toEqual(["b", "c", "a"]);
    expect(order).toEqual(["BLO-1", "b", "x", "c", "a", "y"]);
    expect(sent).toEqual([{ below: "b" }, { below: "c" }]);
    expect((await items("a")).map((x) => x.textContent?.trim())).not.toContain("Move down");
    await show(null);
  }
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

test("the findings of the review that stands take marks when the round after it changed nothing", async () => {
  const review = (problem: string) => ({ approved: false, findings: [{ severity: "major", file: "a.go", line: 3, problem }] });
  answers = (path) =>
    path === "/tasks/t1"
      ? {
          ...task("t1", "needs_human", { ended: "2026-01-01T11:00:00Z", can_go_on: true, judged_round: 2 }),
          asked: "Task t1",
          rounds: [
            { number: 1, turns: 9, ended: "2026-01-01T10:02:00Z", review: review("It loses a line.") },
            { number: 2, turns: 9, ended: "2026-01-01T10:04:00Z", review: review("It reads twice.") },
            { number: 3, turns: 2, ended: "2026-01-01T10:06:00Z" },
          ],
        }
      : work(path);
  history.replaceState(null, "", "/tasks/t1?tab=reviewer");
  await show(<pages.TaskPage id="t1" />);
  const marks = [...document.querySelectorAll("button")].filter((b) => b.textContent!.trim() === "Not real");
  expect(marks).toHaveLength(1);
  expect(marks[0].closest("section")!.textContent).toContain("It reads twice.");
  history.replaceState(null, "", "/");
});

test("a finding a second reading did not confirm is not open, and the reviewer's tab still shows it with why", async () => {
  const dropped = { severity: "minor", was: "blocker", unconfirmed: "a.go:3 checks it", file: "a.go", problem: "A nil map." };
  const minor = { severity: "minor", file: "b.go", problem: "A typo." };
  let findings: object[] = [dropped];
  answers = (path) =>
    path === "/tasks/t1"
      ? {
          ...task("t1", "done", { ended: "2026-01-01T11:00:00Z", can_go_on: true }),
          asked: "Task t1",
          rounds: [{ number: 1, turns: 9, ended: "2026-01-01T10:02:00Z", review: { approved: true, summary: "Fine.", findings } }],
        }
      : work(path);
  const text = () => document.body.textContent!;
  const mark = (name: string) => [...document.querySelectorAll("button")].filter((b) => b.textContent!.trim() === name);
  history.replaceState(null, "", "/tasks/t1?tab=reviewer");
  await show(<pages.TaskPage id="t1" />);
  expect(text()).not.toContain("1 open");
  expect(text()).toContain("approved the change with no open findings · 1 not confirmed");
  expect(text()).toContain("A nil map.");
  expect(text()).toContain("did not confirm it: a.go:3 checks it");
  await act(async () => mark("Fix")[0].click());

  // Beside another that is open, the summary shows only that one, with its own mark.
  findings = [dropped, minor];
  history.replaceState(null, "", "/tasks/t1");
  await show(null);
  await again();
  await show(<pages.TaskPage id="t1" />);
  expect(text()).toContain("1 open");
  expect(text()).toContain("1 finding unresolved");
  expect(text()).not.toContain("A nil map.");
  expect(mark("Fix").map((b) => b.getAttribute("aria-pressed"))).toEqual(["false"]);
  expect(text()).not.toContain("to the agent");
  history.replaceState(null, "", "/");
});

test("the session counts apart the findings a second reading did not confirm, and lists them all", async () => {
  const dropped = { severity: "minor", was: "blocker", unconfirmed: "a.go:3 checks it", file: "a.go", problem: "A nil map." };
  const minor = { severity: "minor", file: "b.go", problem: "A typo." };
  const reviews = [[dropped], [dropped, minor], [minor]];
  answers = (path) => {
    if (path.startsWith("/tasks/t1/log")) return { steps: reviews.map((_, i) => ({ name: `review-${i + 1}`, from: 0, size: 1, events: [] })) };
    if (path !== "/tasks/t1") return work(path);
    const rounds = reviews.map((findings, i) => ({ number: i + 1, turns: 9, ended: "2026-01-01T10:02:00Z", review: { approved: true, summary: "Fine.", findings } }));
    return { ...task("t1", "done", { ended: "2026-01-01T11:00:00Z" }), asked: "Task t1", rounds };
  };
  history.replaceState(null, "", "/tasks/t1?tab=session");
  await show(<pages.TaskPage id="t1" />);
  await vi.waitFor(() => expect(document.querySelectorAll("ul[aria-label]")).toHaveLength(3));
  const lists = [...document.querySelectorAll("ul[aria-label]")];
  expect(lists.map((l) => l.getAttribute("aria-label"))).toEqual(["1 not confirmed", "1 finding unresolved · 1 not confirmed", "1 finding unresolved"]);
  expect(lists.map((l) => l.children.length)).toEqual([1, 2, 1]);
  expect(lists[0].textContent).toContain("did not confirm it: a.go:3 checks it");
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

test("a task that waits for a person or for an answer can be cancelled from its page, and one that has ended cannot", async () => {
  const { StopTask } = await import("~/components/work/StopTask");
  for (const state of ["needs_human", "waiting"]) {
    const cancelled: string[] = [];
    answers = (path, sent) => {
      if (path === `/tasks/${state}/cancel`) {
        cancelled.push(sent.reason);
        return { id: state, state: "cancelled" };
      }
      return path === `/tasks/${state}` ? task(state, state, { asked: "A or B?" }) : work(path);
    };
    await show(
      <>
        <pages.TaskPage id={state} />
        <StopTask />
      </>,
    );
    const open = [...document.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.trim() === "Cancel the work");
    expect(open, state).toBeDefined();
    await act(async () => open!.click());
    const dialog = document.querySelector<HTMLElement>("[role=dialog]")!;
    expect(dialog.getAttribute("aria-label")).toBe("Cancel the work");
    expect([...dialog.querySelectorAll("button")].map((b) => b.textContent?.trim())).toContain("Keep it");
    await type(dialog.querySelector("textarea")!, "not worth it");
    await act(async () => {
      [...dialog.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.trim() === "Cancel the work")!.click();
      await vi.advanceTimersByTimeAsync(50);
    });
    expect(cancelled, state).toEqual(["not worth it"]);
  }
  answers = (path) => (path === "/tasks/t1" ? task("t1", "done", { ended: "2026-01-02T10:00:00Z", asked: "A or B?" }) : work(path));
  await show(<pages.TaskPage id="t1" />);
  expect([...document.querySelectorAll("button")].some((b) => b.textContent?.trim() === "Cancel the work")).toBe(false);
});

test("tasks that wait for a person or for an answer, picked in the list, are cancelled together", async () => {
  const { StopTask } = await import("~/components/work/StopTask");
  localStorage.setItem("kamar.tasks.view", "list");
  const cancelled: string[] = [];
  answers = (path) => {
    const id = path.match(/^\/tasks\/(\w+)\/cancel$/)?.[1];
    if (id) {
      cancelled.push(id);
      return { id, state: "cancelled" };
    }
    return path.includes("state=active") ? [task("h1", "needs_human"), task("w1", "waiting")] : work(path);
  };
  history.replaceState(null, "", "/tasks");
  await show(
    <>
      <pages.TasksPage />
      <StopTask />
    </>,
  );
  for (const id of ["h1", "w1"]) await act(async () => document.querySelector<HTMLElement>(`a[href="/tasks/${id}"] [role=checkbox]`)!.click());
  await act(async () => [...document.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.trim() === "Stop 2")!.click());
  const dialog = document.querySelector<HTMLElement>("[role=dialog]")!;
  expect(dialog.getAttribute("aria-label")).toBe("Stop 2 pieces of work");
  await act(async () => {
    [...dialog.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.trim() === "Stop 2")!.click();
    await vi.advanceTimersByTimeAsync(50);
  });
  expect(cancelled.sort()).toEqual(["h1", "w1"]);
  history.replaceState(null, "", "/");
});

const press = (name: string) =>
  act(async () => {
    [...document.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.trim() === name)!.click();
    await vi.advanceTimersByTimeAsync(0);
  });
const type = (box: HTMLInputElement | HTMLTextAreaElement, text: string) =>
  act(async () => {
    Object.getOwnPropertyDescriptor(Object.getPrototypeOf(box), "value")!.set!.call(box, text);
    box.dispatchEvent(new Event("input", { bubbles: true }));
  });
// held is an answer kamar takes a while to give.
const held = () => {
  let give!: (said: unknown) => void;
  return { said: new Promise((r) => (give = r)), give: (said: unknown) => act(async () => give(said)) };
};

for (const decision of [undefined, { question: "Which?", options: [{ option: 1, label: "One", does: "go" }] }])
  test(`an answer in words leaves as it is sent, and is back in its box when kamar does not take it${decision ? ", with options to pick" : ""}`, async () => {
    const asks = task("t1", "waiting", { question: "Which?", decision });
    const box = () => document.querySelector("textarea");
    for (const page of ["task", "now"]) {
      const answer = held();
      answers = (path) => {
        if (path === "/tasks/t1/answer") return answer.said;
        if (path === "/tasks/t1") return { ...asks, asked: "Task t1", can_go_on: true };
        return path.startsWith("/status") ? { ...(work(path) as object), waiting_for_user: [asks] } : work(path);
      };
      await show(page === "task" ? <pages.TaskPage id="t1" /> : <pages.NowPage />);
      if (decision) await press("Another answer");
      await type(box()!, "Yes, on " + page);
      await press("Answer");
      expect(box()).toBeNull();
      if (page === "now") expect(document.querySelector("[data-ib]")).toBeNull();
      await answer.give(502);
      expect(box()!.value).toBe("Yes, on " + page);
      await type(box()!, "");
      await show(null);
    }
  });

test("what was written to answer in words goes once an option answers, and stays while kamar does not take it", async () => {
  let state = "waiting";
  let question = "First?";
  let took = false;
  answers = (path) => {
    if (path === "/tasks/t1/answer") return took ? {} : 502;
    const decision = { question, options: [{ option: 1, label: "One", does: "go" }] };
    return path === "/tasks/t1" ? { ...task("t1", state, { started: "2026-01-01T10:00:00Z", question, decision }), asked: "Task t1", can_go_on: true } : work(path);
  };
  const box = () => document.querySelector("textarea");
  const pickOne = () =>
    act(async () => {
      document.querySelector<HTMLElement>("[role=group][aria-label='First?'] button")!.click();
      await vi.advanceTimersByTimeAsync(5500);
    });
  await show(<pages.TaskPage id="t1" />);
  await press("Another answer");
  await type(box()!, "For the first one");
  await pickOne();
  expect(box()!.value).toBe("For the first one");
  took = true;
  await pickOne();
  state = "running";
  await again();
  [state, question] = ["waiting", "Second?"];
  await again();
  expect(document.body.textContent).toContain("Second?");
  expect(box()).toBeNull();
  await press("Another answer");
  expect(box()!.value).toBe("");
});

test("the box to ask for changes is closed once they are made, and open again when kamar does not take them", async () => {
  let took = false;
  answers = (path) => {
    if (path === "/tasks/t1/answer") return took ? {} : 502;
    return path === "/tasks/t1" ? { ...task("t1", "done", { started: "2026-01-01T10:00:00Z", ended: "2026-01-01T11:00:00Z" }), asked: "Task t1", can_go_on: true } : work(path);
  };
  const box = () => document.querySelector("textarea");
  await show(<pages.TaskPage id="t1" />);
  await press("Ask for changes");
  await type(box()!, "Shorter");
  await press("Ask for changes");
  await again();
  expect(box()!.value).toBe("Shorter");
  took = true;
  await press("Ask for changes");
  await again();
  expect(document.body.textContent).toContain("Ask for changes");
  expect(box()).toBeNull();
});

test("Stop can be pressed again in a row when kamar did not stop its task", async () => {
  const { StopTask } = await import("~/components/work/StopTask");
  localStorage.setItem("kamar.tasks.view", "list");
  const stopped = held();
  answers = (path) => {
    if (path === "/tasks/r1/cancel") return stopped.said;
    return path.includes("state=active") ? [task("r1", "running", { started: "2026-01-01T10:00:00Z" })] : work(path);
  };
  await show(
    <>
      <pages.TasksPage />
      <StopTask />
    </>,
  );
  const stop = () => [...document.querySelectorAll<HTMLButtonElement>("a button")].find((b) => b.textContent?.includes("Stop"));
  await act(async () => stop()!.click());
  await act(async () => [...document.querySelectorAll<HTMLElement>("[role=dialog] button")].at(-1)!.click());
  expect(stop()).toBeUndefined();
  await stopped.give(502);
  expect(stop()!.disabled).toBe(false);
});

test("a notice kamar did not mark comes back alone, without those marked after it", async () => {
  const first = held();
  answers = (path, sent) => {
    if (path === "/inbox/marks" && sent) return sent.gone[0].includes("f1") ? first.said : { read: [], gone: [] };
    if (path === "/inbox/marks") return { read: [], gone: [] };
    const ended = ["f1", "f2", "f3"].map((id) => task(id, "failed", { ended: new Date().toISOString(), why: "It broke" }));
    return path.startsWith("/happened") ? { tasks_ended: ended, releases: [] } : work(path);
  };
  history.replaceState(null, "", "/?view=notices");
  await show(<pages.NowPage />);
  const rows = () => [...document.querySelectorAll("[data-ib]")].map((r) => r.getAttribute("data-ib")!).filter((k) => /f\d/.test(k));
  const takeOff = () => act(async () => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "e", bubbles: true })));
  await takeOff();
  await takeOff();
  expect(rows()).toEqual(["notice:end:f3"]);
  await first.give(502);
  expect(rows()).toEqual(["notice:end:f1", "notice:end:f3"]);
  history.replaceState(null, "", "/");
});

test("a done task kamar could not publish is told by the code of its reason, with what failed", async () => {
  const done = (id: string, more: object) => task(id, "done", { ended: new Date().toISOString(), wants_pr: true, ...more });
  answers = (path) => {
    if (path === "/inbox/marks") return { read: [], gone: [] };
    const ended = [done("p1", { why: "publishing: github is down", why_code: "publishing" }), done("p2", { why: "publishing: github is down" })];
    return path.startsWith("/happened") ? { tasks_ended: ended, releases: [] } : work(path);
  };
  history.replaceState(null, "", "/?view=notices");
  await show(<pages.NowPage />);
  expect(document.querySelector('[data-ib="notice:unpublished:p1"]')?.textContent).toContain("github is down");
  expect(document.querySelector('[data-ib="notice:unpublished:p2"]')).toBeNull();
  history.replaceState(null, "", "/");
});

test("the notice of a guard that made no task opens the guard, in this app", async () => {
  const told = { seq: 4, guard: "g1", name: "Red main", kind: "ci", repo: "acme/api", outcome: "flaky", subject: "test", at: new Date().toISOString() };
  answers = (path) => {
    if (path === "/inbox/marks") return { read: [], gone: [] };
    return path.startsWith("/status") ? { ...(work(path) as object), guard_notices: [told] } : work(path);
  };
  history.replaceState(null, "", "/?view=notices");
  await show(<pages.NowPage />);
  expect(document.querySelector('[data-ib="notice:guard:4"]')).not.toBeNull();
  expect([...document.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toContain("/guards?open=g1");
  history.replaceState(null, "", "/");
});

test("the alert of a guard without its secret opens the secrets of its repository, beside trying it again", async () => {
  const at = new Date().toISOString();
  const alert = { key: "guard:g1", kind: "guard", ref: "g1", name: "New error", source: "/src/shop", fix: "secret", why: "no secret", times: 3, since: at, at };
  answers = (path) => {
    if (path === "/inbox/marks") return { read: [], gone: [] };
    return path.startsWith("/status") ? { ...(work(path) as object), alerts: [alert] } : work(path);
  };
  history.replaceState(null, "", "/?view=notices");
  await show(<pages.NowPage />);
  expect([...document.querySelectorAll("button")].map((b) => b.textContent)).toContain("Try again");
  expect([...document.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toContain("/settings/secrets?repo=%2Fsrc%2Fshop");
  history.replaceState(null, "", "/");
});

test("the alert of a GitHub token says what to do, not the file and the date kamar keeps of it", async () => {
  const at = new Date().toISOString();
  const ref = "2030-01-02T00:00:00Z";
  const alert = { key: "github_token:github-user.json", kind: "github_token", ref, fix: "renew", why: "github-user.json: " + ref, times: 1, since: at, at };
  answers = (path) => {
    if (path === "/inbox/marks") return { read: [], gone: [] };
    return path.startsWith("/status") ? { ...(work(path) as object), alerts: [alert] } : work(path);
  };
  history.replaceState(null, "", "/?view=notices");
  await show(<pages.NowPage />);
  const says = document.body.textContent!;
  expect(says).toContain("kamar's GitHub token expires on");
  expect(says).toContain("Renew it in Settings › GitHub.");
  expect(says).not.toContain("github-user.json");
  expect(says).not.toContain(ref);
  history.replaceState(null, "", "/");
});

test("the decisions left of a pull request stay picked as one of them is settled", async () => {
  const ask = { options: [{ label: "Leave it", do: "keep" }], recommended: 1 };
  const decisions = (ids: string[]) => [
    {
      pull: "acme/api#8",
      repo: "acme/api",
      number: 8,
      title: "Greet",
      author: "ana",
      updated: "2026-01-01T10:00:00Z",
      questions: ids.map((id) => ({ id, decision: { what: "What " + id }, ask })),
    },
  ];
  let left = ["q1", "q2"];
  answers = (path) => {
    if (path === "/decisions") return decisions(left);
    if (path === "/inbox/marks") return { read: [], gone: [] };
    return path.startsWith("/status") ? { ...(work(path) as object), waiting_for_user: [task("t1", "waiting", { question: "Which?" })] } : work(path);
  };
  history.replaceState(null, "", "/");
  await show(<pages.NowPage />);
  await act(async () => document.querySelector<HTMLElement>('[data-ib^="decisions:"]')!.click());
  expect(document.querySelector("aside")!.textContent).toContain("What q1");
  left = ["q2"];
  await again();
  expect(document.querySelector("aside")!.textContent).toContain("What q2");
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

test("where a task runs is changed from its page, at once, and it says what that does", async () => {
  const { MoveTask } = await import("~/components/work/MoveTask");
  const sent: unknown[] = [];
  let line = task("w1", "waiting", { asked: "Task w1", machine: "desk", placed: true, worked_on: "desk", question: "Which?", can_go_on: true });
  const computer = (name: string) => ({ name, slots: 1, online: true, running: 0, waiting: 0 });
  answers = (path, body) => {
    if (path === "/tasks/w1/machine") return void sent.push(body);
    if (path === "/tasks/w1") return line;
    if (path === "/machines") return [computer("desk"), computer("laptop"), computer("shelf")];
    if (path === "/machines/places")
      return ["desk", "laptop", "shelf", "server"].map((name) => ({ name, repos: null, names: name === "shelf" ? ["acme/web"] : null, any: name !== "server" }));
    return work(path);
  };
  const button = (text: string, within: ParentNode = document) => [...within.querySelectorAll("button")].find((b) => b.textContent === text)!;
  const option = (text: string) => [...document.querySelectorAll<HTMLButtonElement>('[role="option"]')].find((b) => b.textContent!.startsWith(text))!;
  const press = (b: HTMLElement) =>
    act(async () => {
      b.click();
      await vi.advanceTimersByTimeAsync(10);
    });
  const page = (
    <>
      <pages.TaskPage id="w1" />
      <MoveTask />
    </>
  );
  await show(page);
  await press(button("Change"));
  expect(option("shelf").disabled).toBe(true);
  await press(option("laptop"));
  const dialog = () => document.querySelector('[role="dialog"]')!;
  expect(dialog().textContent).toContain("Nothing of it is published, so on another computer it starts from the beginning; what it did so far stays on: desk.");
  const whole = line;
  line = { ...line, rounds: [{ number: 1, machine: "laptop" }] } as typeof line;
  await again();
  expect(dialog().textContent).toContain("on laptop it goes on from what it did there before; what it did since stays on: desk.");
  line = whole;
  await again();
  await press(option("Any computer"));
  await press(button("Change", dialog()));
  expect(sent).toEqual([{ machine: "any", stop: false }]);
  expect(dialog()).toBeNull();
  expect(document.body.textContent).toContain("desk · its next round, on Any computer");

  // One that runs stops first, and the dialog asks for that, also when it starts with the dialog open.
  line = task("w1", "queued", { asked: "Task w1", machine: "desk", placed: true });
  await again();
  await press(button("Change"));
  await press(option("laptop"));
  expect(button("Change", dialog())).toBeTruthy();
  line = task("w1", "running", { asked: "Task w1", machine: "desk", placed: true, worked_on: "desk", started: "2026-01-01T10:00:00Z" });
  await again();
  expect(button("Change", dialog())).toBeUndefined();
  await press(button("Stop and change", dialog()));
  expect(sent).toEqual([
    { machine: "any", stop: false },
    { machine: "laptop", stop: true },
  ]);
  expect(document.body.textContent).toContain("desk · stopping, to go on on laptop");
});

test("a task another computer worked on says it waits for its new one to update kamar", async () => {
  let line = task("w1", "queued", { asked: "Task w1", machine: "laptop", placed: true, worked_on: "desk" });
  answers = (path) => {
    if (path === "/tasks/w1") return line;
    if (path === "/machines") return ["desk", "laptop"].map((name) => ({ name, slots: 1, online: true, running: 0, waiting: 0 }));
    if (path === "/machines/places") return ["desk", "laptop"].map((name) => ({ name, repos: null, names: null, any: true, stays: name === "laptop" }));
    return work(path);
  };
  await show(<pages.TaskPage id="w1" />);
  expect(document.body.textContent).toContain("waits until kamar is updated on laptop");
  line = task("w1", "queued", { asked: "Task w1", machine: "laptop", placed: true });
  await again();
  expect(document.body.textContent).not.toContain("waits until kamar is updated");
});

test("a queued task whose computer is paused says it waits for it", async () => {
  let paused: Machine["paused"] = { since: "2026-01-01T10:00:00Z", stop: true };
  answers = (path) => {
    if (path === "/tasks/w1") return task("w1", "queued", { asked: "Task w1", machine: "desk", placed: true });
    if (path === "/machines") return [{ name: "desk", slots: 1, online: true, running: 0, waiting: 1, paused }];
    return work(path);
  };
  await show(<pages.TaskPage id="w1" />);
  expect(document.body.textContent).toContain("Waiting for desk, which is paused");
  expect(document.body.textContent).toContain("Paused until you resume it");
  paused = undefined;
  await again();
  expect(document.body.textContent).toContain("Waiting for a free agent");
});

test("the rounds of a task its paused computer stopped say that kamar had it go on, not the user", async () => {
  const told = "Kamar: the user paused the computer running you before your last run finished, and it is resumed now.";
  const rounds = [
    { number: 1, turns: 0, cut: true },
    { number: 2, turns: 1, user_said: told },
  ];
  answers = (path) => (path === "/tasks/w1" ? { ...task("w1", "done", { asked: "Task w1", machine: "desk" }), rounds } : work(path));
  history.replaceState(null, "", "/tasks/w1?tab=rounds");
  await show(<pages.TaskPage id="w1" />);
  const says = document.body.textContent!;
  expect(says).toContain("stopped it, as you paused its computer, and had it go on once it was resumed");
  expect(says).toContain(told);
  expect(says).not.toContain("told the agent");
  history.replaceState(null, "", "/");
});

test("a task any computer may run is not shown as a computer's", async () => {
  localStorage.setItem("kamar.tasks.view", "list");
  answers = (path) => (path.includes("state=active") ? [task("a1", "queued", { machine: "any", placed: true })] : work(path));
  await show(<pages.TasksPage />);
  expect(document.querySelector('[title="Runs on: Any computer"]')).not.toBeNull();
});

test("the list of where a new task runs is drawn out of the dialog, whose blur would misplace it, and picks", async () => {
  const { MachinePicker } = await import("~/components/work/MachinePicker");
  answers = (path) => (path === "/machines" ? [{ name: "desk", slots: 1, online: true, running: 0, waiting: 0 }] : []);
  const picked: string[] = [];
  await show(
    <div role="dialog">
      <MachinePicker value="" onChange={(m) => picked.push(m)} />
    </div>,
  );
  const button = document.querySelector<HTMLElement>('[aria-haspopup="listbox"]')!;
  await act(async () => button.click());
  const any = [...document.querySelectorAll<HTMLElement>('[role="option"]')].find((o) => o.textContent!.startsWith("Any computer"))!;
  expect(any.closest('[role="dialog"]')).toBeNull();
  await act(async () => {
    any.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    any.click();
  });
  expect(picked).toEqual(["any"]);
  expect(document.querySelector('[role="listbox"]')).toBeNull();
});
