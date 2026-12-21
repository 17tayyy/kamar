import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";
import { App } from "./App";
import { t } from "./i18n";
import { navigate } from "./router";
import { page } from "./version";

// The page of a new conversation comes apart from the rest of the app; here its file does not load, as one of the build
// kamar ran before it updated itself.
vi.mock("./pages/NewChat", () => {
  throw new Error("Failed to fetch dynamically imported module");
});

test("a page whose file does not load says so and offers to load the app again, and the rest of the app stays", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal("fetch", async (url: string) => {
    if (url.startsWith("/api/status")) return Response.json({ running: [], waiting_for_user: [], ended_last_day: [], repos: [] });
    return Response.json(url === "/api/me" || url === "/api/inbox/marks" ? {} : []);
  });
  vi.stubGlobal(
    "EventSource",
    class {
      close() {}
    },
  );
  // React says what the page threw, which is what this test makes it do.
  vi.spyOn(console, "error").mockImplementation(() => {});
  const reload = vi.spyOn(page, "reload").mockImplementation(() => {});
  navigate("/chat");
  const box = document.body.appendChild(document.createElement("div"));
  const root = createRoot(box);
  await act(async () => root.render(<App />));
  const main = () => box.querySelector("main");
  for (let i = 0; i < 150 && !main()?.textContent?.includes(t("broken.title")); i++) await act(() => new Promise<void>((done) => setTimeout(done, 20)));
  expect(main()?.textContent).toContain(t("broken.title"));
  expect(box.querySelector("nav")).not.toBeNull();

  const again = [...main()!.querySelectorAll("button")].find((b) => b.textContent?.includes(t("broken.reload")));
  await act(async () => again!.click());
  expect(reload).toHaveBeenCalledTimes(1);

  // Another page draws again.
  await act(async () => navigate("/pages"));
  expect(main()?.textContent).not.toContain(t("broken.title"));
  await act(async () => root.unmount());
});
