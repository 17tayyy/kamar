import { test } from "node:test";
import assert from "node:assert/strict";
import { gateSpec, parseGate } from "../src/gate.ts";

test("a gate reads its paths from between brackets after its name", () => {
  assert.deepEqual(parseGate("back[backend/**, integrations/**]=make test"), {
    name: "back",
    command: "make test",
    paths: ["backend/**", "integrations/**"],
    bare: false,
  });
  assert.deepEqual(parseGate("test=go test ./...").paths, []);
  assert.deepEqual(parseGate('[ -f x ] && echo "a=b"'), { name: "[", command: '[ -f x ] && echo "a=b"', paths: [], bare: true });
});

test("a gate written back reads the same", () => {
  for (const spec of ["back[backend/**,integrations/**]=make test", "test=go test ./...", "go vet ./..."]) {
    const g = parseGate(spec);
    assert.equal(gateSpec(g.bare ? "" : g.name, g.command, g.paths), spec);
  }
  assert.equal(gateSpec("", "pnpm test", ["frontend/**"]), "pnpm[frontend/**]=pnpm test");
  assert.equal(gateSpec("", "FOO=1 make", ["backend/**"]), "gate[backend/**]=FOO=1 make");
  assert.equal(gateSpec("web", "pnpm test", []), "web=pnpm test");
});
