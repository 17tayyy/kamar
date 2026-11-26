import assert from "node:assert/strict";
import { test } from "node:test";
import { oneInFlight } from "../src/flight.ts";

// slow is a server that answers each request when told, with how many it got by then.
function slow() {
  const pending: Array<() => void> = [];
  let asked = 0;
  const get = (key: string) =>
    new Promise<string>((resolve) => {
      const n = ++asked;
      pending.push(() => resolve(key + "#" + n));
    });
  return { get, pending, asked: () => asked };
}

const settle = () => new Promise((r) => setTimeout(r, 0));

test("many changes while a load is in flight ask once more when it ends, not once each", async () => {
  const server = slow();
  const load = oneInFlight(server.get);
  const first = load("/happened?since=7d");
  const again = Array.from({ length: 50 }, () => load("/happened?since=7d"));
  assert.equal(server.asked(), 1);
  server.pending.shift()!();
  assert.equal(await first, "/happened?since=7d#1");
  await settle();
  assert.equal(server.asked(), 2);
  server.pending.shift()!();
  for (const p of again) assert.equal(await p, "/happened?since=7d#2");
  await settle();
  assert.equal(server.asked(), 2);
  load("/happened?since=7d");
  assert.equal(server.asked(), 3, "a change after the loads ended asks at once");
});

test("each address has its own load in flight", async () => {
  const server = slow();
  const load = oneInFlight(server.get);
  load("/status");
  load("/tasks");
  load("/status");
  assert.equal(server.asked(), 2);
});

test("a page that opens while a load is in flight takes its answer, without asking again", async () => {
  const server = slow();
  const load = oneInFlight(server.get);
  const first = load("/status");
  const opened = load("/status", false);
  server.pending.shift()!();
  assert.equal(await opened, await first);
  await settle();
  assert.equal(server.asked(), 1);
});

test("a load that fails still lets the next one through", async () => {
  let asked = 0;
  let fail = true;
  const load = oneInFlight(async (key: string) => {
    asked++;
    await settle();
    if (fail) throw new Error("kamar is down");
    return key;
  });
  const first = load("/status");
  const again = load("/status");
  await assert.rejects(first, /kamar is down/);
  fail = false;
  assert.equal(await again, "/status");
  assert.equal(asked, 2);
  assert.equal(await load("/status"), "/status");
  assert.equal(asked, 3);
});
