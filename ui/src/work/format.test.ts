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
  expect(await whyIn("es-ES", "kamar worker was stopped by hand on desk, and its tasks with it")).toBe("se paró a mano kamar en desk, y sus trabajos con él");
  expect(await whyIn("es-ES", "kamar worker was stopped on desk")).toBe("se paró kamar en desk");
  expect(await whyIn("en-US", "kamar worker was stopped by hand on desk, and its tasks with it")).toBe("kamar was stopped by hand on desk, and its work with it");
});

test("why a task stopped with rounds left is said in the apps' language", async () => {
  expect(await whyIn("es-ES", "the reviewer still finds problems and the last round changed nothing: a.go:3 nil map")).toBe(
    "el revisor sigue viendo problemas y la última ronda no cambió nada: a.go:3 nil map",
  );
  expect(await whyIn("es-ES", "the reviewer finds again a problem the agent had a round to fix")).toBe(
    "el revisor vuelve a ver un problema que el agente ya tuvo una ronda para arreglar",
  );
  expect(await whyIn("es-ES", "the evidence map still lacks proofs and the last round added none: point 1")).toBe(
    "siguen faltando pruebas de que funciona y la última ronda no añadió ninguna: point 1",
  );
  expect(await whyIn("es-ES", "the work map still lacks points and the last round added none")).toBe("quedan puntos del encargo sin hacer y la última ronda no añadió ninguno");
  expect(await whyIn("en-US", "the gates still fail and the last round changed nothing: lint")).toBe("the checks still fail and the last round changed nothing: lint");
});

test("why a task failed is said in kamar's own words alone, without the error of a program", async () => {
  vi.stubGlobal("navigator", { ...navigator, language: "es-ES" });
  const { whyWords } = await import("./format");
  expect(whyWords("the agent did not finish: exit status 2")).toBe("el agente no terminó");
  expect(whyWords("the gates still fail after 3 rounds: lint, test")).toBe("las comprobaciones siguen fallando tras 3 rondas: lint, test");
  expect(whyWords("it broke; updating its pull request: refused")).toBe("no se pudo subir el cambio a su PR");
  expect(whyWords("writing the config of its MCP servers: permission denied")).toBe("");
  expect(whyWords(undefined)).toBe("");
});

test("a title says neither its own reference nor what a commit begins by", async () => {
  const { titled, withoutRef } = await import("./format");
  expect([withoutRef("Keep the cart (ENG-1)", "ENG-1"), withoutRef("Keep the cart (ENG-1).", "ENG-1")]).toEqual(["Keep the cart", "Keep the cart"]);
  // That of another issue is not its own, and stays.
  expect([withoutRef("Keep the cart (ENG-2)", "ENG-1"), withoutRef("Keep the cart (all of it).", "ENG-1")]).toEqual(["Keep the cart (ENG-2)", "Keep the cart (all of it)."]);
  expect(titled("feat(cart)!: keep the cart (ENG-1)", "ENG-1")).toBe("Keep the cart");
  expect([titled("fix: useCart loses a line"), titled("docs: internal/api has a page")]).toEqual(["useCart loses a line", "internal/api has a page"]);
  expect(titled("Fixtures: keep them")).toBe("Fixtures: keep them");
});
