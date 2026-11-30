import { test } from "node:test";
import assert from "node:assert/strict";
import { hasRoom, roomMachines, roomState, serverName } from "../src/room.ts";

const words = { off: "off", updating: (n: number) => `updating, ${n} running`, used: (n: number, of: number) => `${n} of ${of} slots` };

test("a computer that drains shows as updating with what runs there, not with no slots", () => {
  const [m] = roomMachines([{ name: "desk", online: true, running: 3, slots: 3, updating: true, worker: true }], () => 0);
  assert.equal(roomState(m, words), "updating, 3 running");
  assert.equal(hasRoom(m), false);
});

test("a computer that stopped asking for work while it updates shows as updating, not off", () => {
  const [m] = roomMachines([{ name: "desk", online: false, running: 0, slots: 2, updating: true, worker: true }], () => 0);
  assert.equal(roomState(m, words), "updating, 0 running");
  assert.equal(hasRoom(m), false);
});

test("a computer connected only for Claude Code's sessions is not where a conversation may run", () => {
  const ms = roomMachines(
    [
      { name: "laptop", online: true, running: 0, slots: 0, worker: false },
      { name: "desk", online: true, running: 1, slots: 2, worker: true },
    ],
    (name) => (name === "desk" ? 1 : 0),
  );
  assert.deepEqual(
    ms.map((m) => m.name),
    ["desk"],
  );
  assert.equal(roomState(ms[0], words), "2 of 2 slots");
  assert.equal(hasRoom(ms[0]), false);
});

test("a server that says nothing of its workers still lists those with slots and those updating", () => {
  const ms = roomMachines(
    [
      { name: "a", online: true, running: 0, slots: 0 },
      { name: "b", online: true, running: 0, slots: 0, updating: true },
      { name: "c", online: false, running: 0, slots: 1 },
    ],
    () => 0,
  );
  assert.deepEqual(
    ms.map((m) => m.name),
    ["b", "c"],
  );
  assert.equal(roomState(ms[1], words), "off");
});

test("kamar's server goes by another name when a computer is called as it is", () => {
  assert.equal(serverName([{ name: "desk" }], "Server", "kamar's server"), "Server");
  assert.equal(serverName([{ name: "server " }], "Server", "kamar's server"), "kamar's server");
  assert.equal(serverName([{ name: "Servidor" }], "Servidor", "Servidor de kamar"), "Servidor de kamar");
});
