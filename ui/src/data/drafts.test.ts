import { afterEach, beforeEach, expect, test, vi } from "vitest";

// open is the app opened again: what it keeps on this device is still there, and nothing of what it had in memory.
async function open() {
  vi.resetModules();
  return import("./drafts");
}

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
});
afterEach(() => vi.restoreAllMocks());

const why = "kamar.draft:issue:SHO-4:why";
const point = "kamar.draft:issue:SHO-4:what:new";
const note = "kamar.draft:note";
const onItsWay = () => Object.keys(localStorage).filter((k) => k.startsWith("kamar.sending:"));

for (const [name, order] of [
  ["the older first", [0, 1]],
  ["the newer first", [1, 0]],
] as const) {
  test(`the last of two changes of a field is what is left when both fail, ${name}`, async () => {
    const { draftOf, send } = await open();
    const settle = [send(why, "Y"), send(why, "Z")];
    order.forEach((i) => settle[i](false));
    expect(draftOf(why)).toBe("Z");
    expect(onItsWay()).toEqual([]);
  });

  test(`what was written after two changes of a field stays when both fail, ${name}`, async () => {
    const { draftOf, send, setDraft } = await open();
    const settle = [send(why, "Y"), send(why, "Z")];
    setDraft(why, "W");
    order.forEach((i) => settle[i](false));
    expect(draftOf(why)).toBe("W");
  });

  test(`a change of a field that fails is not offered when kamar took a later one, ${name}`, async () => {
    const { draftOf, send } = await open();
    const settle = [send(why, "Y"), send(why, "Z")];
    order.forEach((i) => settle[i](i === 1));
    expect(draftOf(why)).toBe("");
  });

  test(`two of a list that fail wait beside each other, ${name}`, async () => {
    const { draftOf, send, setDraft } = await open();
    const settle = [send(point, "One.", "more"), send(point, "Two.", "more")];
    setDraft(point, "Three.");
    order.forEach((i) => settle[i](false));
    expect([draftOf(point), draftOf(point + 2), draftOf(point + 3)].sort()).toEqual(["One.", "Three.", "Two."]);
  });
}

test("the last of two changes of a field is what comes back when the app opens again", async () => {
  // Many in the same instant still have an order.
  vi.spyOn(Date, "now").mockReturnValue(1_800_000_000_000);
  const first = await open();
  for (let i = 1; i <= 11; i++) first.send(why, "Version " + i);
  expect(onItsWay()).toHaveLength(11);
  const { draftOf } = await open();
  expect(draftOf(why)).toBe("Version 11");
  expect(onItsWay()).toEqual([]);
});

test("the last of two changes comes back too when the app closed after the first one failed", async () => {
  const first = await open();
  const failed = first.send(why, "Y");
  first.send(why, "Z");
  failed(false);
  expect((await open()).draftOf(why)).toBe("Z");
});

test("what was written after two changes of a field stays when the app opens again", async () => {
  const first = await open();
  first.send(why, "Y");
  first.send(why, "Z");
  first.setDraft(why, "W");
  const { draftOf } = await open();
  expect(draftOf(why)).toBe("W");
  expect(onItsWay()).toEqual([]);
});

test("a change that fails gives way to a later one another tab is still sending", async () => {
  const [one, other] = [await open(), await open()];
  const settle = one.send(why, "Y");
  vi.spyOn(Date, "now").mockReturnValue(Date.now() + 5);
  const later = other.send(why, "Z");
  settle(false);
  later(false);
  expect(other.draftOf(why)).toBe("Z");
});

test("what comes back is not put twice in a box that says the same", async () => {
  const { draftOf, giveBack, send, setDraft } = await open();
  for (const [key, as] of [
    [why, "version"],
    [note, "apart"],
    [point, "more"],
  ] as const) {
    const settle = send(key, "Y", as);
    setDraft(key, "Y");
    settle(false);
    expect([draftOf(key), draftOf(key + 2)]).toEqual(["Y", ""]);
  }
  setDraft("1f", "Yes");
  giveBack("1f", "Yes");
  expect(draftOf("1f")).toBe("Yes");
});

test("two notes that fail are both there, for they are two things", async () => {
  const { draftOf, send, setDraft } = await open();
  const settle = [send(note, "Loyalty points", "apart"), send(note, "A shorter menu", "apart")];
  setDraft(note, "Gift cards");
  settle[1](false);
  settle[0](false);
  expect(draftOf(note)).toBe("Loyalty points\n\nA shorter menu\n\nGift cards");
});

test("one more of a list waits once, whether it was set aside or comes back", async () => {
  const { draftOf, draftsUnder, send, setAside, setDraft } = await open();
  const settle = send(point, "Y", "more");
  for (let i = 0; i < 2; i++) {
    setDraft(point, "Y");
    setAside(point);
  }
  settle(false);
  expect(draftsUnder(point).map(draftOf)).toEqual(["Y"]);
});

test("a draft kept off the device stays in its box, and out of the device also when it is sent and not taken", async () => {
  const { draftOf, keepOff, send, setDraft } = await open();
  const has = () => JSON.stringify({ ...localStorage });
  setDraft(note, "The key is x");
  keepOff(note);
  expect([draftOf(note), has()]).toEqual(["The key is x", "{}"]);
  setDraft(note, "The key is y");
  const settle = send(note, "The key is y");
  expect(draftOf(note)).toBe("");
  expect(has()).not.toContain("The key");
  settle(false);
  expect([draftOf(note), has()]).toEqual(["The key is y", "{}"]);
  // Once taken, the box keeps on the device what is written next.
  send(note, "The key is y")(true);
  setDraft(note, "Short mails");
  expect(localStorage.getItem(note)).toBe("Short mails");
});

test("a draft that moves to another box goes before what that one has, and off the device if it was", async () => {
  const { draftOf, keepOff, moveDraft, setDraft } = await open();
  setDraft(why, "One.");
  setDraft(note, "Two.");
  moveDraft(why, note);
  expect([draftOf(why), draftOf(note), localStorage.getItem(note)]).toEqual(["", "One.\n\nTwo.", "One.\n\nTwo."]);
  setDraft(why, "The key is x");
  keepOff(why);
  moveDraft(why, note);
  expect(draftOf(note)).toBe("The key is x\n\nOne.\n\nTwo.");
  expect(JSON.stringify({ ...localStorage })).toBe("{}");
});

test("what is only in memory is in its box when the page loads again, and nowhere else then", async () => {
  const first = await open();
  first.setDraft("1a2b", "Those with children");
  first.setDraft("3c4d", "Sent since");
  first.setDraft("3c4d", "");
  window.dispatchEvent(new Event("pagehide"));
  expect(localStorage).toHaveLength(0);
  const { draftOf } = await open();
  expect([draftOf("1a2b"), draftOf("3c4d")]).toEqual(["Those with children", ""]);
  // Another tab opened from this one has none of it.
  expect(sessionStorage).toHaveLength(0);
});

test("what must not stay on this device does not when the page loads again", async () => {
  const first = await open();
  first.setDraft(note, "The password is 1234");
  first.keepOff(note);
  expect(first.draftOf(note)).toBe("The password is 1234");
  window.dispatchEvent(new Event("pagehide"));
  expect(JSON.stringify([{ ...localStorage }, { ...sessionStorage }])).not.toContain("1234");
  expect((await open()).draftOf(note)).toBe("");
});

test("what left its box and was not sent yet is back in it when its page goes, before what was written since", async () => {
  const first = await open();
  first.send("w1", "Those with children");
  first.send("w1", "And the elderly");
  first.setDraft("w1", "Half a thought");
  first.send("w2", "Taken")(true);
  const refused = first.send("w3", "Refused");
  refused(false);
  refused(false);
  window.dispatchEvent(new Event("pagehide"));
  // The page may come back and send it: its boxes are as they were.
  expect(first.draftOf("w1")).toBe("Half a thought");
  expect(onItsWay()).toEqual([]);

  const { draftOf } = await open();
  expect(["w1", "w2", "w3"].map(draftOf)).toEqual(["Those with children\n\nAnd the elderly\n\nHalf a thought", "", "Refused"]);
});
