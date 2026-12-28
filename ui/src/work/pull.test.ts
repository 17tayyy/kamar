import { expect, test } from "vitest";
import { pullIn } from "./pull";

test("the address of a pull request names it, on any GitHub", () => {
  expect(pullIn("https://github.com/acme/api/pull/12")).toEqual({ repo: "acme/api", home: "https://github.com/acme/api", number: "12" });
  expect(pullIn('{"url":"https://github.example.com:8443/acme/api/pull/7/files"}')).toEqual({ repo: "acme/api", home: "https://github.example.com:8443/acme/api", number: "7" });
  expect(pullIn("http://127.0.0.1:4040/acme/api/pull/3")).toEqual({ repo: "acme/api", home: "http://127.0.0.1:4040/acme/api", number: "3" });
  expect(pullIn("https://github.example.com/acme/api/issues/12")).toBeUndefined();
  expect(pullIn(undefined)).toBeUndefined();
});
