import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, expect, test, vi } from "vitest";
import { CardChat, KamarCard } from "./KamarCard";

afterEach(() => vi.unstubAllGlobals());

test("a task's card has the conversation follow it, and stop", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  let following = false;
  const posted: unknown[] = [];
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    if (url.endsWith("/chats/c1/follow")) {
      const body = JSON.parse(String(init?.body));
      posted.push(body);
      following = body.follow;
    }
    if (url.includes("/chats/c1/follow")) return new Response(JSON.stringify({ tasks: following ? ["t1"] : [] }));
    if (url.endsWith("/tasks/t1")) return new Response(JSON.stringify({ id: "t1", state: "done", repo: "acme/api", task: "Fix the login" }));
    return new Response("{}");
  });
  const box = document.body.appendChild(document.createElement("div"));
  await act(async () =>
    createRoot(box).render(
      <CardChat.Provider value="c1">
        <KamarCard card={{ type: "task", id: "t1" }} />
      </CardChat.Provider>,
    ),
  );
  const follow = () => box.querySelector<HTMLButtonElement>('[data-action="follow"]');
  await vi.waitFor(() => expect(follow()?.textContent).toBe("Follow here"));
  await act(async () => follow()!.click());
  await vi.waitFor(() => expect(follow()?.textContent).toBe("Following"));
  expect(follow()?.getAttribute("aria-pressed")).toBe("true");
  await act(async () => follow()!.click());
  await vi.waitFor(() => expect(follow()?.textContent).toBe("Follow here"));
  expect(posted).toEqual([
    { task: "t1", follow: true },
    { task: "t1", follow: false },
  ]);
});

test("the card of a task the agent queued just now says the conversation follows it", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const followed: string[] = [];
  vi.stubGlobal("fetch", async (url: string) => {
    if (url.includes("/chats/c2/follows")) return new Response(JSON.stringify({ tasks: [...followed] }));
    const id = url.match(/\/tasks\/(\w+)$/)?.[1];
    if (id) return new Response(JSON.stringify({ id, state: "queued", repo: "acme/api", task: "Fix " + id }));
    return new Response("{}");
  });
  const box = document.body.appendChild(document.createElement("div"));
  const root = createRoot(box);
  const cards = (ids: string[]) =>
    act(async () =>
      root.render(
        <CardChat.Provider value="c2">
          {ids.map((id) => (
            <KamarCard card={{ type: "task", id }} key={id} />
          ))}
        </CardChat.Provider>,
      ),
    );
  await cards(["a1"]);
  await vi.waitFor(() => expect(box.querySelectorAll('[data-action="follow"]')).toHaveLength(1));
  followed.push("a2");
  await cards(["a1", "a2"]);
  await vi.waitFor(() => expect([...box.querySelectorAll('[data-action="follow"]')].map((b) => b.textContent)).toEqual(["Follow here", "Following"]));
});

test("the cards of one task in a thread say the same", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  let followed: string[] = [];
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    if (url.endsWith("/chats/c3/follow")) {
      const body = JSON.parse(String(init?.body));
      followed = body.follow ? [body.task] : [];
    }
    if (url.includes("/chats/c3/follow")) return new Response(JSON.stringify({ tasks: followed }));
    if (url.endsWith("/tasks/t3")) return new Response(JSON.stringify({ id: "t3", state: "running", repo: "acme/api", task: "Fix the login" }));
    return new Response("{}");
  });
  const box = document.body.appendChild(document.createElement("div"));
  await act(async () =>
    createRoot(box).render(
      <CardChat.Provider value="c3">
        <KamarCard card={{ type: "task", id: "t3" }} />
        <KamarCard card={{ type: "task", id: "t3" }} />
      </CardChat.Provider>,
    ),
  );
  const says = () => [...box.querySelectorAll('[data-action="follow"]')].map((b) => b.textContent);
  const button = (n: number) => box.querySelectorAll<HTMLButtonElement>('[data-action="follow"]')[n];
  await vi.waitFor(() => expect(says()).toEqual(["Follow here", "Follow here"]));
  await act(async () => button(0).click());
  await vi.waitFor(() => expect(says()).toEqual(["Following", "Following"]));
  await act(async () => button(1).click());
  await vi.waitFor(() => expect(says()).toEqual(["Follow here", "Follow here"]));
});

test("a card says what kamar answers after the click, as when the agent stops following the task", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
  try {
    let followed: string[] = [];
    vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
      if (url.endsWith("/chats/c4/follow")) followed = JSON.parse(String(init?.body)).follow ? ["t4"] : [];
      if (url.includes("/chats/c4/follow")) return new Response(JSON.stringify({ tasks: followed }));
      if (url.endsWith("/tasks/t4")) return new Response(JSON.stringify({ id: "t4", state: "done", repo: "acme/api", task: "Fix the login" }));
      return new Response("{}");
    });
    const box = document.body.appendChild(document.createElement("div"));
    await act(async () =>
      createRoot(box).render(
        <CardChat.Provider value="c4">
          <KamarCard card={{ type: "task", id: "t4" }} />
        </CardChat.Provider>,
      ),
    );
    const follow = () => box.querySelector<HTMLButtonElement>('[data-action="follow"]');
    await vi.waitFor(() => expect(follow()?.textContent).toBe("Follow here"));
    await act(async () => follow()!.click());
    await vi.waitFor(() => expect(follow()?.textContent).toBe("Following"));
    followed = [];
    await act(async () => void (await vi.advanceTimersByTimeAsync(25_000)));
    await vi.waitFor(() => expect(follow()?.textContent).toBe("Follow here"));
  } finally {
    vi.useRealTimers();
  }
});

// Its task is of its own: the cards of the tests before stay on the page, and have theirs asked for again as this one runs.
test("a task that ended asks what to change only once the user presses to ask for changes", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal("fetch", async (url: string) => {
    if (url.includes("/chats/c5/follow")) return new Response(JSON.stringify({ tasks: [] }));
    if (url.endsWith("/tasks/t5")) return new Response(JSON.stringify({ id: "t5", state: "done", repo: "acme/api", task: "Fix the login" }));
    return new Response("{}");
  });
  const box = document.body.appendChild(document.createElement("div"));
  await act(async () =>
    createRoot(box).render(
      <CardChat.Provider value="c5">
        <KamarCard card={{ type: "task", id: "t5" }} />
      </CardChat.Provider>,
    ),
  );
  const ask = () => box.querySelector<HTMLButtonElement>('[data-action="ask-changes"]');
  await vi.waitFor(() => expect(ask()?.textContent).toBe("Ask for changes"));
  expect(box.querySelector("textarea")).toBeNull();
  await act(async () => ask()!.click());
  expect(box.querySelector("textarea")).not.toBeNull();
  expect(ask()?.getAttribute("aria-expanded")).toBe("true");
});
