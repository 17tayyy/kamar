import { expect, test } from "vitest";
import { repoApart, repoName, type FrameProject } from "./frame";

const project = (name: string, ...repos: string[]): FrameProject => ({ name, repos, running: 0 });
const projects = [project("shop", "acme/web", "acme/api"), project("blog", "acme/blog"), project("studio", "studio/web")];

test("a repository goes in short, and with its owner only where another has the same name", () => {
  expect(["acme/api", "acme/web", "studio/web", "acme/old"].map((r) => repoName(projects, r))).toEqual(["api", "acme/web", "studio/web", "old"]);
});

test("a row names the repository only where its project does not say it already", () => {
  expect(["acme/api", "acme/web", "acme/blog", "studio/web"].map((r) => repoApart(projects, r))).toEqual(["api", "acme/web", "", ""]);
  // One in no project has nothing else that says where it is from.
  expect([repoApart(projects, "acme/old"), repoApart(projects)]).toEqual(["old", ""]);
});
