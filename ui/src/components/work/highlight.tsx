import type { ReactNode } from "react";
import { cn } from "~/lib/utils";

// A light highlighter for diff lines: keywords, strings, comments and numbers, by the file's extension, line by line
// and without a library, which is all a review needs to read code at a glance.

type Lang = { keywords: Set<string>; comment: RegExp };

const words = (s: string) => new Set(s.split(/\s+/).filter(Boolean));

const slash: RegExp = /\/\/.*$/;
const hash: RegExp = /#.*$/;
const dash: RegExp = /--.*$/;

const langs: Record<string, Lang> = {
  go: {
    comment: slash,
    keywords: words(`break case chan const continue default defer else fallthrough for func go goto if import interface map package range return
      select struct switch type var nil true false error string int int64 bool byte rune any`),
  },
  ts: {
    comment: slash,
    keywords: words(`abstract as async await break case catch class const continue default delete do else enum export extends false finally for
      from function if implements import in instanceof interface let new null of private protected public readonly return static super switch
      this throw true try type typeof undefined var void while yield string number boolean`),
  },
  py: {
    comment: hash,
    keywords: words(`and as assert async await break class continue def del elif else except False finally for from global if import in is
      lambda None nonlocal not or pass raise return True try while with yield self`),
  },
  sh: { comment: hash, keywords: words(`if then else elif fi for while do done case esac in function return export local set echo exit`) },
  sql: {
    comment: dash,
    keywords: words(`select from where and or not insert into values update set delete create table index alter add drop primary key foreign
      references null default join left right inner on group by order limit as unique if exists begin commit SELECT FROM WHERE AND OR NOT INSERT
      INTO VALUES UPDATE SET DELETE CREATE TABLE INDEX ALTER ADD DROP PRIMARY KEY FOREIGN REFERENCES NULL DEFAULT JOIN LEFT RIGHT INNER ON GROUP BY
      ORDER LIMIT AS UNIQUE IF EXISTS BEGIN COMMIT TEXT INTEGER`),
  },
  yaml: { comment: hash, keywords: words(`true false null yes no on off`) },
  css: { comment: /\/\*.*?\*\//, keywords: words(`important inherit initial none auto var calc`) },
};

const byExt: Record<string, string> = {
  go: "go",
  ts: "ts",
  tsx: "ts",
  js: "ts",
  jsx: "ts",
  mjs: "ts",
  cjs: "ts",
  py: "py",
  sh: "sh",
  bash: "sh",
  zsh: "sh",
  sql: "sql",
  yml: "yaml",
  yaml: "yaml",
  toml: "yaml",
  json: "ts",
  css: "css",
  scss: "css",
};

export function langOf(path: string): Lang | undefined {
  const name = path.slice(path.lastIndexOf("/") + 1);
  if (name === "Makefile" || name === "Dockerfile") return langs.sh;
  return langs[byExt[name.slice(name.lastIndexOf(".") + 1).toLowerCase()]];
}

const token = /("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|`(?:[^`\\]|\\.)*`)|\b(\d[\d_.]*(?:e\d+)?)\b|([A-Za-z_][\w]*)/g;

// highlight colours a line of code, its comment, strings, numbers and keywords.
export function highlight(text: string, lang?: Lang): ReactNode {
  if (!lang || text.length > 2000) return text;
  let code = text;
  let comment = "";
  const m = lang.comment.exec(text);
  // A comment marker inside a string is not one: only take it when no quote opens before it.
  if (m && !/["'`]/.test(text.slice(0, m.index))) {
    code = text.slice(0, m.index);
    comment = text.slice(m.index);
  }
  const out: ReactNode[] = [];
  let last = 0;
  let k = 0;
  for (const t of code.matchAll(token)) {
    const [whole, str, num, word] = t;
    const at = t.index ?? 0;
    if (str || num || (word && lang.keywords.has(word))) {
      if (at > last) out.push(code.slice(last, at));
      out.push(
        <span
          key={k++}
          className={cn(str ? "text-[color-mix(in_oklch,_var(--success-foreground)_80%,_var(--foreground))]" : num ? "text-warning-foreground" : "text-merged-foreground")}
        >
          {whole}
        </span>,
      );
      last = at + whole.length;
    }
  }
  if (last < code.length) out.push(code.slice(last));
  if (comment)
    out.push(
      <span key={k++} className="text-muted-foreground italic">
        {comment}
      </span>,
    );
  return out;
}
