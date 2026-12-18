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
