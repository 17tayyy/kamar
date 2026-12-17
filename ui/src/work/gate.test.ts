import { expect, test } from "vitest";
import { gateSpec, parseGate } from "./gate";

test("a gate reads its paths from between brackets after its name", () => {
  expect(parseGate("back[backend/**, integrations/**]=make test")).toEqual({
    name: "back",
    command: "make test",
    paths: ["backend/**", "integrations/**"],
    bare: false,
  });
  expect(parseGate("test=go test ./...").paths).toEqual([]);
  expect(parseGate('[ -f x ] && echo "a=b"')).toEqual({ name: "[", command: '[ -f x ] && echo "a=b"', paths: [], bare: true });
});

test("a gate written back reads the same", () => {
  for (const spec of ["back[backend/**,integrations/**]=make test", "test=go test ./...", "go vet ./..."]) {
    const g = parseGate(spec);
    expect(gateSpec(g.bare ? "" : g.name, g.command, g.paths)).toBe(spec);
  }
  expect(gateSpec("", "pnpm test", ["frontend/**"])).toBe("pnpm[frontend/**]=pnpm test");
  expect(gateSpec("", "FOO=1 make", ["backend/**"])).toBe("gate[backend/**]=FOO=1 make");
  expect(gateSpec("web", "pnpm test", [])).toBe("web=pnpm test");
});
