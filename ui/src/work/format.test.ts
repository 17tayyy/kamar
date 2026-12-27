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
  expect(await whyIn("es-ES", "kamar worker was stopped by hand on desk, and its tasks with it")).toBe("se paró a mano kamar worker en desk, y sus trabajos con él");
  expect(await whyIn("es-ES", "kamar worker was stopped on desk")).toBe("se paró kamar worker en desk");
  expect(await whyIn("en-US", "kamar worker was stopped by hand on desk, and its tasks with it")).toBe("kamar worker was stopped by hand on desk, and its work with it");
});

test("why a task stopped with rounds left is said in the apps' language", async () => {
  expect(await whyIn("es-ES", "the reviewer still finds problems and the last round changed nothing: a.go:3 nil map")).toBe(
    "el revisor sigue viendo problemas y la última ronda no cambió nada: a.go:3 nil map",
  );
  expect(await whyIn("es-ES", "the reviewer finds again a problem the agent had a round to fix")).toBe(
    "el revisor vuelve a ver un problema que el agente ya tuvo una ronda para arreglar",
  );
  expect(await whyIn("es-ES", "the evidence map still lacks proofs and the last round added none: point 1")).toBe(
    "al mapa de pruebas le siguen faltando pruebas y la última ronda no añadió ninguna: point 1",
  );
  expect(await whyIn("es-ES", "the work map still lacks points and the last round added none")).toBe(
    "al mapa de trabajo le siguen faltando puntos y la última ronda no añadió ninguno",
  );
  expect(await whyIn("en-US", "the gates still fail and the last round changed nothing: lint")).toBe("the checks still fail and the last round changed nothing: lint");
});

test("why a task failed is said in kamar's own words alone, without the error of a program", async () => {
  vi.stubGlobal("navigator", { ...navigator, language: "es-ES" });
  const { whyWords } = await import("./format");
  expect(whyWords("the agent did not finish: exit status 2")).toBe("el agente no terminó");
  expect(whyWords("the gates still fail after 3 rounds: lint, test")).toBe("las comprobaciones siguen fallando tras 3 rondas: lint, test");
  expect(whyWords("it broke; updating its pull request: refused")).toBe("no se pudo actualizar su pull request");
  expect(whyWords("writing the config of its MCP servers: permission denied")).toBe("");
  expect(whyWords(undefined)).toBe("");
});
