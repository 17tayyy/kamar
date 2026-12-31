import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { Markdown } from "./Markdown";

let box: HTMLElement;
let root: Root;
beforeEach(() => {
  (globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true;
  box = document.createElement("div");
  document.body.append(box);
  root = createRoot(box);
});
afterEach(() => {
  vi.restoreAllMocks();
  act(() => root.unmount());
  box.remove();
});

const show = (text: string) => {
  act(() => root.render(<Markdown text={text} />));
  return box;
};
const all = (what: string) => [...box.querySelectorAll(what)];
const words = (of: Element = box) => of.textContent!.replace(/\s+/g, " ").trim();

// As Linear writes in a pull request the issue it is of.
const linear = `<!-- linear-linkback -->
<details>
<summary><a href="https://linear.app/acme/issue/ENG-12/retry-the-webhook">ENG-12 Retry the webhook</a></summary>
<p>

A webhook that fails is **lost**.

* It is tried \`three\` times.
* Then it waits.

+++ Agent notes

* See \`hooks/retry.go\`.

+++
</p>
</details>
<!-- linear-review-link -->
<p><a href="https://linear.app/acme/review/retry-1">Review in Linear</a></p>`;

test("a comment of Linear is a fold with the issue on top, and its notes another inside", () => {
  show(linear);
  expect(words()).not.toMatch(/[<>]|\+\+\+|linkback/);
  const [issue, notes] = all("details");
  expect(all("details")).toHaveLength(2);
  expect(issue.hasAttribute("open")).toBe(false);
  const title = issue.querySelector("summary a")!;
  expect([words(title), title.getAttribute("href"), title.getAttribute("target")]).toEqual([
    "ENG-12 Retry the webhook",
    "https://linear.app/acme/issue/ENG-12/retry-the-webhook",
    "_blank",
  ]);
  expect(words(issue.querySelector("strong")!)).toBe("lost");
  expect(issue.contains(notes)).toBe(true);
  expect(words(notes.querySelector("summary")!)).toBe("Agent notes");
  expect(words(notes.querySelector("li")!)).toBe("See hooks/retry.go.");
  const review = all("a").at(-1)!;
  expect(words(review)).toBe("Review in Linear");
  expect(issue.contains(review)).toBe(false);
});

// As Dependabot describes its pull requests, cut where kamar or GitHub cuts them.
const dependabot = `Bumps [left-pad](https://example.com/left-pad) from 1.0.0 to 1.1.0.
<details>
<summary>Release notes</summary>
<p><em>Sourced from <a href="https://example.com/left-pad/releases">left-pad's releases</a>.</em></p>
<blockquote>
<h2>v1.1.0</h2>
<ul>
<li><strong>Faster</strong>: <code>pad&lt;T&gt;</code> takes a <kbd>Tab</kbd></li>
</ul>
<pre lang="diff"><code>- left-pad = &quot;1.0&quot;
+ left-pad = &quot;1.1&quot;
</code></pre>
</blockquote>
</details>
<br />

<details>
<summary>Commits</summary>
<ul>
<li><a href="https://example.com/left-pad/commit/1"><code>6e9c318</code></a> Release 1.1.0</li>
<b...

_Description has been truncated_`;

test("the description of a bot shows its headings, lists, quotes and code, also cut", () => {
  show(dependabot);
  const [notes, commits] = all("details");
  expect(words(notes.querySelector("summary")!)).toBe("Release notes");
  expect(words(notes.querySelector("blockquote h2")!)).toBe("v1.1.0");
  expect(words(notes.querySelector("li")!)).toBe("Faster: pad<T> takes a Tab");
  expect(notes.querySelector("pre code")!.textContent).toBe('- left-pad = "1.0"\n+ left-pad = "1.1"\n');
  expect(words(commits.querySelector("li")!)).toContain("6e9c318 Release 1.1.0");
  expect(words()).toContain("Description has been truncated");
  expect(words()).not.toMatch(/<\/?(details|summary|ul|li|h2|p|br)/);
});

test("nothing that runs, styles, frames or asks goes on the page", () => {
  show(`<script>alert("ran")</script>

<style>body { display: none }</style>

<iframe src="https://example.com/frame">framed</iframe>

<svg onload="alert(1)"><title>drawn</title><script>alert(2)</script></svg>

<form action="https://example.com/steal"><input name="password" type="password" value="typed"><button>Sign in</button></form>

<p style="position: fixed" class="fixed inset-0" id="root" onclick="alert(3)" data-deed="merge">Said <b onmouseover="alert(4)">loud</b> <script>alert("inline")</script>and clear</p>

<img src="https://example.com/pixel.png" onerror="alert(5)" alt="A chart">

<object data="https://example.com/o"></object><embed src="https://example.com/e"><link rel="stylesheet" href="https://example.com/c.css"><meta http-equiv="refresh" content="0"><base href="https://example.com/">`);
  expect(all("script, style, iframe, svg, form, button, img, object, embed, link, meta, base")).toEqual([]);
  expect(all("input").map((i) => [i.getAttribute("type"), i.hasAttribute("disabled"), i.hasAttribute("value"), i.hasAttribute("name")])).toEqual([
    ["checkbox", true, false, false],
  ]);
  const kept = all("p, p *, li, span").flatMap((e) => e.getAttributeNames());
  expect(kept).toEqual([]);
  expect(words()).toBe("Sign in Said loud and clear A chart");
});

test("a link only goes to a page, to a mail or to a place of the app", () => {
  const goes = (text: string) => show(text).querySelector("a")?.getAttribute("href");
  for (const bad of [
    "javascript:alert(1)",
    "JaVaScRiPt:alert(1)",
    "java&#10;script:alert(1)",
    "&#1;javascript:alert(1)",
    "data:text/html,hi",
    "vbscript:x",
    "file:///etc/passwd",
    "/\\example.com/x",
    "#there",
    "docs/setup.md",
  ]) {
    expect([bad, goes(`<a href="${bad}">press</a>`), words()]).toEqual([bad, undefined, "press"]);
  }
  for (const bad of ["javascript:alert(1)", "data:text/html,hi", "#there"]) expect([bad, goes(`[press](${bad})`), words()]).toEqual([bad, undefined, "press"]);
  expect(goes('<a href="https://example.com/a?b=1">press</a>')).toBe("https://example.com/a?b=1");
  expect(goes("[press](mailto:ada@example.com)")).toBe("mailto:ada@example.com");
  expect(goes("[press](/tasks)")).toBe("/tasks");
  // One of a page there was goes where it is now.
  expect(goes("[press](/pulls/acme/shop/7)")).toBe("/tasks?pulls=all&work=acme/shop/7");
  expect(box.querySelector("a")!.hasAttribute("target")).toBe(false);
  goes('<a href="//example.com/x">press</a>');
  expect(box.querySelector("a")!.getAttribute("target")).toBe("_blank");
});

test("what only looks like HTML is read as it was written", () => {
  const same = (text: string, seen = text) => expect(words(show(text))).toBe(seen);
  same("A List<String> or a Map<K, V> goes to --repo <name>, and </other> ends it.");
  same("Fix the <details> of a comment, not its <script> or <title>, and go on with the rest.");
  same("Use <Fold /> here and <input> there.");
  same("Reads 2 < 3 && 5 > 4 &amp; more", "Reads 2 < 3 && 5 > 4 & more");
  same("Write `<details>` and `<!-- this -->` in it.", "Write <details> and <!-- this --> in it.");
  same("Before\n\n<script>\nand all the rest", "Before <script> and all the rest");
  show("Fix the <details> of a comment.\n\nThen **this**.");
  expect(all("details")).toEqual([]);
  expect(words(box.querySelector("strong")!)).toBe("this");
});

test("a section of +++ is a fold, whatever is on its last line, and a diff is not one", () => {
  const folds = (text: string) =>
    (show(text), all("details")).map((d) => [
      words(d.querySelector("summary")!),
      words(d)
        .slice(words(d.querySelector("summary")!).length)
        .trim(),
    ]);
  expect(folds("Why.\n+++ Notes for `ada`\n- one\n- two\n+++\nAfter.")).toEqual([["Notes for ada", "one two"]]);
  expect(words(box.firstElementChild!.lastElementChild!)).toBe("After.");
  expect(folds("+++ One\r\n\r\na\r\n\r\n+++ Two\r\n\r\nb\r\n\r\n+++\r\n\r\n+++\r\n").map(([title]) => title)).toEqual(["One", "Two"]);
  const diff = "```diff\n--- a/api.go\n+++ b/api.go\n+++\n```";
  expect(folds(diff)).toEqual([]);
  expect(box.querySelector("pre")!.textContent).toBe("--- a/api.go\n+++ b/api.go\n+++\n");
  expect(folds("+++ Never closed\n\nText")).toEqual([]);
  expect(words()).toBe("+++ Never closed Text");
});

test("a text made to choke the page is still read, and soon", () => {
  vi.spyOn(console, "error").mockImplementation(() => {});
  for (const text of ["<b x>".repeat(6000) + "deep", ">".repeat(6000) + " deep", "<div>\n<a " + "a".repeat(60000) + "\n\ndeep"]) {
    expect(words(show(text))).toMatch(/deep$/);
  }
  show("**Then** this");
  expect(words(box.querySelector("strong")!)).toBe("Then");
}, 5000);

test("the Markdown of before stays the same", () => {
  show("# One\n\n| a | b |\n| --- | :-: |\n| 1 | ~~2~~ |\n\n- [x] done\n- [ ] left\n\n3. three\n\nSaid[^1]. https://example.com\n\n[^1]: At the foot.");
  expect(words(box.querySelector("h1")!)).toBe("One");
  expect(all("th, td").map((c) => words(c))).toEqual(["a", "b", "1", "2"]);
  expect((all("td")[1] as HTMLElement).style.textAlign).toBe("center");
  expect(all("input").map((i) => (i as HTMLInputElement).checked)).toEqual([true, false]);
  expect(box.querySelector("ol")!.getAttribute("start")).toBe("3");
  expect(all("a").map((a) => a.getAttribute("href"))).toEqual(["https://example.com"]);
  expect(words()).toMatch(/Said1\. .*At the foot\.$/);
});
