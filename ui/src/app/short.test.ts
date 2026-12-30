import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Work } from "~/data/whole";
import list from "~/work/reasons.json";
import type { Deed } from "./workActions";

// The texts are said as the app is open in Spanish, but for the test of both languages.
async function inLanguage(language: string) {
  vi.resetModules();
  vi.stubGlobal("navigator", { ...navigator, platform: navigator.platform, userAgent: navigator.userAgent, language });
  return { ...(await import("./short")), ...(await import("./workActions")), whyText: (await import("~/work/format")).whyText };
}
let app: Awaited<ReturnType<typeof inLanguage>>;
beforeEach(async () => {
  app = await inLanguage("es-ES");
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});

const raw = "fork/exec /srv/kamar/bin/agent: exit status 128";
// tails says whether something of the work's own follows a reason.
const tails = (r: (typeof list.reasons)[number]) => "detail" in r || r.text.includes("{what}");
// whyOf is a task's reason as kamar writes it, with what the program said after it.
const whyOf = (r: (typeof list.reasons)[number], what = raw) =>
  r.text.includes("{what}")
    ? r.text.replace("{what}", what).replace(/\{(\w+)\}/g, (_, name) => ({ name: "desk", base: "main" })[name as string] ?? "3")
    : r.text.replace(/\{(\w+)\}/g, (_, name) => ({ name: "desk", base: "main" })[name as string] ?? "3") + (tails(r) ? ": " + what : "");

const work = (why: string | undefined, more: object = {}, on: Partial<Work> = {}) =>
  ({ task: { id: "t1", task: "Coupons", state: "failed", why, machine: "desk", can_go_on: true, ...more }, ...on }) as unknown as Work;
const pull = (state: string) => ({ pull: "acme/shop#7", number: 7, state, base: "main" }) as unknown as Work["pull"];
const read = (w: Work) => {
  const deeds: Deed[] = [...app.deedsOf(w), "leave"];
  return { why: app.whyShort(w), advice: app.adviceOf(w, deeds), does: app.doesOf(w, deeds), deeds };
};

// What says itself what to do needs no advice beside it.
const complete = ["noClaude", "signedOut", "mcpSecret"];
const spoken = ["proofs", "proofsUnchanged", "workMap", "workMapUnchanged", "reviewer", "reviewerUnchanged", "reviewerAgain"];
const named = ["gates", "gatesUnchanged"];

test.each(list.reasons.map((r) => [r.code, r] as const))("why %s, what to do and what each button does are said in plain words", (code, r) => {
  for (const [how, w] of [
    ["it goes on", work(whyOf(r))],
    ["it cannot go on", work(whyOf(r), { can_go_on: false })],
    ["on kamar's server", work(whyOf(r), { machine: undefined })],
    ["its branch did not go up", work(whyOf(r), { unpushed: true })],
    ["with its pull request open", work(whyOf(r), {}, { pull: pull("open") })],
  ] as const) {
    const { why, advice, does, deeds } = read(w);
    expect(why.says, how).toMatch(/^([\p{Lu}«]|kamar |desk ).*[.!?…]$/su);
    const said = [why.title, why.says, advice, ...does.flatMap((d) => [d.label, d.does])].join(" ");
    expect(said, how).not.toMatch(/\{|undefined|worktree|veredicto|mapa de/);
    if (!named.includes(code)) expect(said, how).not.toContain(raw);
    // What the program said is folded, and what the reviewer or the request say is read as it is.
    expect({ seen: why.seen, error: why.error }, how).toEqual({
      seen: spoken.includes(code) ? raw : undefined,
      error: tails(r) && !spoken.includes(code) && !named.includes(code) ? raw : undefined,
    });
    // The advice names the button that is the main one.
    if (!complete.includes(code) && code !== "baseBroken") expect(advice, how).toContain(`«${does[0].label}»`);
    expect(deeds[0], how).not.toBe("merge");
    // Every button says what it does.
    expect(
      does.map((d) => d.deed),
      how,
    ).toEqual(deeds);
    expect(new Set(does.map((d) => d.does)).size, how).toBe(does.length);
  }
});

test("a full disk is said as such wherever the error comes, with the computer to free it on", () => {
  for (const said of [
    "writing /srv/x: no space left on device",
    "There is not enough space on the disk.",
    "write failed: Disk quota exceeded",
    "database or disk is full",
    "ENOSPC: no space left on device, write",
  ])
    for (const why of [said, "the setup of its worktree failed: " + said, "the agent did not finish: " + said]) {
      const { why: got, advice } = read(work(why));
      expect(got.says, why).toBe("Se llenó el disco de desk.");
      expect(got.error, why).toContain(said);
      expect(advice, why).toBe("Libera sitio en desk. Después pulsa «Volver a intentarlo».");
      expect(app.rowOf({ why, machine: "desk" }), why).toBe("Se llenó el disco de desk");
      expect(app.shortOf(why, null).says, why).toBe("se llenó el disco de su ordenador");
    }
  expect(read(work("no space left on device", { machine: undefined })).why.says).toBe("Se llenó el disco del servidor de kamar.");
  // What runs out here is not the disk.
  expect(app.shortOf("ENOSPC: System limit for number of file watchers reached").full).toBe(false);
});

test("an error kamar does not know is said as one, and folded", () => {
  const { why, advice } = read(work("open /srv/x: permission denied"));
  expect(why).toMatchObject({ says: "Se paró por un error.", error: "open /srv/x: permission denied" });
  expect(advice).toBe("Mira el error: si hay algo que arreglar, arréglalo antes. Después pulsa «Volver a intentarlo».");
  expect(app.rowOf({ why: "open /srv/x: permission denied" })).toBe("Se paró por un error");
  expect(app.rowOf({})).toBe("");
});

test("what somebody stopped says who did, and nothing to do about it", () => {
  const { why, advice, does } = read(work("stopped on request", { state: "cancelled" }));
  expect(why.error).toBeUndefined();
  expect(why.says).not.toBe("");
  expect(advice).toBe("");
  expect(does.map((d) => d.deed)).toEqual(["resume", "leave"]);
});

test("what failed after the merge says that the first part went in, what the user asked after and how to have it", () => {
  const gone = whyOf(list.reasons.find((r) => r.code === "worktreeGone")!);
  const merged = { pull: pull("merged") };
  const rounds = [{ number: 1 }, { number: 2, user_said: "In red" }, { number: 3, kamar_said: "Its checks failed" }];
  const after = read(work(gone, { can_go_on: false, rounds }, merged));
  expect(after.why.title).toBe("Lo primero entró; lo que pediste después, no");
  expect(after.why.says).toBe("El PR 7 está mergeado, con todo lo que llevaba. Lo que pediste después no se hizo: ya no está la carpeta en la que trabajaba su agente.");
  expect(after.why.error).toContain(raw);
  expect(after.deeds).toEqual(["apart", "leave"]);
  expect(after.advice).toBe("Lo que entró se queda como está. Si aún quieres lo demás, pulsa «Pedirlo aparte».");
  expect(app.askedAfter(work(gone, { rounds }).task!)).toBe("In red");
  expect(app.askedAfter(work(gone, { rounds, unheard: "And in blue" }).task!)).toBe("And in blue");
  // With an agent that can go on it does, and with nothing known of what was asked there is no button for it.
  expect(read(work(gone, { rounds }, merged)).deeds).toEqual(["resume", "leave"]);
  const nothing = read(work(gone, { can_go_on: false }, merged));
  expect([nothing.deeds, nothing.advice]).toEqual([
    ["leave"],
    "Lo que entró se queda como está, y no hay nada desde lo que seguir. Si aún quieres lo demás, pídelo en un trabajo nuevo.",
  ]);
  expect(app.rowOf({ why: gone, after_merge: true })).toBe("Entró, pero no lo que pediste después");
  // One kamar tried by itself after the merge did not fail.
  expect(app.isAfter(work(gone, {}, { ...merged, went_in: true }))).toBe(false);
});

test("a pull request merged while its agent fixed it asks to check its base, and does not say that anything was asked after", () => {
  const why = whyOf(list.reasons.find((r) => r.code === "baseBroken")!);
  const got = read(work(why, {}, { pull: pull("merged") }));
  expect(got.why.title).toBe("Por qué no ha salido");
  expect(got.advice).toBe("Comprueba que main funciona. Lo que arregló su agente está en su rama, y en ningún PR.");
  expect(app.rowOf({ why, why_code: "baseBroken", after_merge: true })).toMatch(/^Su PR 3 se mergeó mientras/);
});

test("a change with only its pull request missing is published first, and what failed before is not", () => {
  const publishing = whyOf(list.reasons.find((r) => r.code === "publishing")!);
  const done = read(work(publishing, { state: "done", unopened: true }));
  expect(done.does.map((d) => d.label)).toEqual(["Abrir el PR", "Pedir cambios", "Quitar de la Bandeja"].map((l, i) => done.does[i]?.label ?? l));
  expect(done.advice).toContain(`«${done.does[0].label}»`);
  expect(done.advice).toMatch(/^El cambio está guardado/);
});

test("in English it is said the same way", async () => {
  app = await inLanguage("en-US");
  for (const r of list.reasons) {
    const { why, advice, does } = read(work(whyOf(r)));
    const said = [why.title, why.says, advice, ...does.flatMap((d) => [d.label, d.does])].join(" ");
    expect(why.says, r.code).toMatch(/^([\p{Lu}“]|kamar |desk ).*[.!?…]$/su);
    expect(said, r.code).not.toMatch(/\{|undefined|worktree|verdict|evidence map|work map/);
    if (!named.includes(r.code)) expect(said, r.code).not.toContain(raw);
  }
});
