import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";
import { App } from "./App";
import { keep } from "./data/kept";
import { t } from "./i18n";
import { newAppKey } from "./lib/stored";
import { navigate } from "./router";

// Apart from the other tests of the app without kamar, as what the app was answered stays for the whole file.
test("without kamar, no page nor what opens beside it goes on loading for ever", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  localStorage.setItem(newAppKey, "on");
  keep("/frame", { projects: [], waiting: 0, pulls: 0, computers: [], accounts: [] });
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal("fetch", async () => new Response("", { status: 502, statusText: "" }));
  const works = ["/pulls?work=a1", "/tasks?work=release:acme/shop@v1", "/tasks?work=event:1", "/schedules?work=schedule:s1", "/tasks/a1"];
  for (const address of ["/", "/pulls", "/tasks", "/schedules", "/brain", "/settings/performance", "/?settings=projects", "/pages", ...works]) {
    navigate(address);
    const box = document.body.appendChild(document.createElement("div"));
    const root = createRoot(box);
    await act(async () => root.render(<App />));
    for (let i = 0; i < 50 && (!box.textContent?.includes(t("gate.away")) || document.querySelector("[data-slot=loading]")); i++)
      await act(() => new Promise<void>((done) => setTimeout(done, 20)));
    expect(box.textContent, address).toContain(t("gate.away"));
    expect(document.querySelector("[data-slot=loading]"), address).toBeNull();
    await act(async () => root.unmount());
    box.remove();
  }
});
