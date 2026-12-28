import { afterEach, expect, test } from "vitest";
import { link, navigate } from "./router";
import { notePath } from "./work/notes";

afterEach(() => history.replaceState(null, "", "/"));

test("a page of a task opens in the app with its tab, and a file of its evidence straight from kamar", () => {
  expect(link("/tasks/1a2b?tab=proofs").href).toBe("/tasks/1a2b?tab=proofs");
  navigate("/tasks/1a2b?tab=proofs");
  expect(location.pathname + location.search).toBe("/tasks/1a2b?tab=proofs");
  expect(link("/api/tasks/1a2b/evidence/1/page.png")).toEqual({ href: "/api/tasks/1a2b/evidence/1/page.png" });
});

test("a link to an address of before leads where it opens now, and goes there with no reload", () => {
  expect(link("/inbox?open=proposal:7").href).toBe("/?work=wait:proposal:7");
  expect(link("/settings/github").href).toBe("/?settings=connections/github");
  navigate("/chat/c1");
  expect(location.pathname + location.search).toBe("/");
  // The links of the search and the performance to a note.
  expect(notePath("me/a.md")).toBe("/brain?work=note:me/a.md");
});
