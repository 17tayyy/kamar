import { useEffect, useState } from "react";
import type { HighlighterCore } from "shiki/core";

// The languages the code of a conversation is usually in; another one is shown plain. Each is a file of its own the
// page asks for once it needs it.
const languages: Record<string, () => Promise<unknown>> = {
  bash: () => import("shiki/langs/bash.mjs"),
  c: () => import("shiki/langs/c.mjs"),
  cpp: () => import("shiki/langs/cpp.mjs"),
  csharp: () => import("shiki/langs/csharp.mjs"),
  css: () => import("shiki/langs/css.mjs"),
  diff: () => import("shiki/langs/diff.mjs"),
  docker: () => import("shiki/langs/docker.mjs"),
  go: () => import("shiki/langs/go.mjs"),
  html: () => import("shiki/langs/html.mjs"),
  ini: () => import("shiki/langs/ini.mjs"),
  java: () => import("shiki/langs/java.mjs"),
  javascript: () => import("shiki/langs/javascript.mjs"),
  json: () => import("shiki/langs/json.mjs"),
  jsx: () => import("shiki/langs/jsx.mjs"),
  kotlin: () => import("shiki/langs/kotlin.mjs"),
  markdown: () => import("shiki/langs/markdown.mjs"),
  php: () => import("shiki/langs/php.mjs"),
  python: () => import("shiki/langs/python.mjs"),
  ruby: () => import("shiki/langs/ruby.mjs"),
  rust: () => import("shiki/langs/rust.mjs"),
  sql: () => import("shiki/langs/sql.mjs"),
  swift: () => import("shiki/langs/swift.mjs"),
  toml: () => import("shiki/langs/toml.mjs"),
  tsx: () => import("shiki/langs/tsx.mjs"),
  typescript: () => import("shiki/langs/typescript.mjs"),
  yaml: () => import("shiki/langs/yaml.mjs"),
};
const others: Record<string, string> = {
  sh: "bash", shell: "bash", zsh: "bash", console: "bash", js: "javascript", mjs: "javascript", ts: "typescript", py: "python", rb: "ruby", rs: "rust", yml: "yaml",
  md: "markdown", cs: "csharp", "c++": "cpp", dockerfile: "docker", golang: "go", jsonc: "json", gitignore: "ini", kt: "kotlin", patch: "diff",
}; // prettier-ignore

let core: Promise<HighlighterCore> | undefined;
const loaded = new Map<string, Promise<unknown>>();
const done = new Map<string, string>();
const kept = 200;

// The engine is the one in JavaScript: kamar's policy lets no WebAssembly run.
async function highlight(code: string, language: string): Promise<string> {
  core ??= Promise.all([import("shiki/core"), import("shiki/engine/javascript"), import("shiki/themes/github-light.mjs"), import("shiki/themes/github-dark.mjs")]).then(
    ([shiki, engine, light, dark]) =>
      shiki.createHighlighterCore({ themes: [light.default, dark.default], langs: [], engine: engine.createJavaScriptRegexEngine({ forgiving: true }) }),
  );
  const shiki = await core;
  if (!loaded.has(language))
    loaded.set(
      language,
      languages[language]().then((l) => shiki.loadLanguage((l as { default: never }).default)),
    );
  await loaded.get(language);
  return shiki.codeToHtml(code, { lang: language, themes: { light: "github-light", dark: "github-dark" }, defaultColor: false });
}

// useHighlighted is the code with its colors as HTML, or nothing while it loads, for a language not known or with off,
// as while Claude still writes it.
export function useHighlighted(code: string, said: string, off: boolean): string {
  const name = said.toLowerCase();
  const language = others[name] || name;
  const key = language + ":" + code;
  const [, show] = useState(0);
  const wanted = !off && Object.hasOwn(languages, language) && code.length < 100_000;
  useEffect(() => {
    if (!wanted || done.has(key)) return;
    let here = true;
    highlight(code, language)
      .then((html) => {
        done.set(key, html);
        if (done.size > kept) done.delete(done.keys().next().value!);
        if (here) show((n) => n + 1);
      })
      .catch(() => {});
    return () => {
      here = false;
    };
  }, [wanted, key, code, language]);
  return wanted ? done.get(key) || "" : "";
}
