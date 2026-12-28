import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";
import { App } from "./App";
import { t } from "./i18n";
import { navigate } from "./router";
import { page } from "./version";

// The session of a work comes apart from the rest of the app; here its file does not load, as one of the build kamar ran
// before it updated itself.
vi.mock("./components/work/TaskSession", () => ({
  default: () => {
    throw new Error("Failed to fetch dynamically imported module");
  },
}));

const answers: Record<string, unknown> = {
  "/me": {},
  "/frame": { projects: [], waiting: 0, pulls: 0, computers: [], accounts: [] },
  "/board": { ideas: [], issues: [], working: [], waiting: [], ended: [], ended_yesterday: 0, github: { state: "ok" }, linear: { state: "none" } },
  "/work/a1": {
    task: { id: "a1", state: "running", task: "A job", asked: "A job", repo: "acme/shop", source: "", created: "2026-01-01T00:00:00Z", started: "2026-01-01T00:00:00Z" },
  },
  "/prs": { yours: [], others: [], bots: [], working: [], merged: [], recent: 0, repos: [], authors: [] },
};

test("a part whose file does not load says so and offers to load the app again, and the rest of the app stays", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal("fetch", async (url: string) => Response.json(answers[url.replace("/api", "").split("?")[0]] ?? []));
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  // React says what the page threw, which is what this test makes it do.
  vi.spyOn(console, "error").mockImplementation(() => {});
  const reload = vi.spyOn(page, "reload").mockImplementation(() => {});
  navigate("/?work=a1&tab=session");
  const box = document.body.appendChild(document.createElement("div"));
  const root = createRoot(box);
  await act(async () => root.render(<App />));
  for (let i = 0; i < 100 && !box.textContent?.includes(t("broken.title")); i++) await act(() => new Promise<void>((done) => setTimeout(done, 20)));
  expect(box.textContent).toContain(t("broken.title"));
  expect(box.querySelector("nav")).not.toBeNull();

  const again = [...box.querySelectorAll("button")].find((b) => b.textContent?.includes(t("broken.reload")));
  await act(async () => again!.click());
  expect(reload).toHaveBeenCalledTimes(1);

  // Another page draws again.
  await act(async () => navigate("/pulls"));
  expect(box.textContent).not.toContain(t("broken.title"));
  await act(async () => root.unmount());
});
