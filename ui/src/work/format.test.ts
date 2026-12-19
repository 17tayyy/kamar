import { afterEach, expect, test, vi } from "vitest";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});

// whyIn is whyText of the apps open in a language.
async function whyIn(language: string, why: string): Promise<string> {
  vi.resetModules();
  vi.stubGlobal("navigator", { ...navigator, language });
  const { whyText } = await import("./format");
  return whyText(why);
}

test("why a task a person stopped with kamar worker ended is said in the apps' language", async () => {
  expect(await whyIn("es-ES", "kamar worker was stopped by hand on desk, and its tasks with it")).toBe("se paró a mano kamar worker en desk, y sus tareas con él");
  expect(await whyIn("es-ES", "kamar worker was stopped on desk")).toBe("se paró kamar worker en desk");
  expect(await whyIn("en-US", "kamar worker was stopped by hand on desk, and its tasks with it")).toBe("kamar worker was stopped by hand on desk, and its tasks with it");
});
