// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { Children, isValidElement, type ReactNode } from "react";

// fenceLanguage is the language a fence says, which the block shows.
export function fenceLanguage(className: string | undefined): string {
  return /(?:^|\s)language-([^\s]+)/.exec(className || "")?.[1] ?? "text";
}

// fenceTitle is the file a fence says it is of: title="a.go", or a word that looks like a file.
export function fenceTitle(meta: string | undefined): string {
  if (!meta) return "";
  const said = /(?:^|\s)(?:title|file(?:name)?)=(?:"(?!\s*")([^"]+)"|'(?!\s*')([^']+)'|([^\s"']\S*))/i.exec(meta);
  return said?.[1] ?? said?.[2] ?? said?.[3] ?? meta.split(/\s+/).find((word) => /^[\w@][\w@./-]*\.[A-Za-z0-9]+$/.test(word)) ?? "";
}

export function plainText(node: ReactNode): string {
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(plainText).join("");
  return isValidElement<{ children?: ReactNode }>(node) ? plainText(node.props.children) : "";
}

// codeOf is the code of a <pre>, or null when it has anything else.
export function codeOf(children: ReactNode): { code: string; language: string; title: string } | null {
  const nodes = Children.toArray(children);
  const only = nodes[0];
  if (nodes.length !== 1 || !isValidElement<{ className?: string; children?: ReactNode; node?: { tagName?: string; data?: { meta?: string } } }>(only)) return null;
  if (only.type !== "code" && only.props.node?.tagName !== "code") return null;
  return { code: plainText(only.props.children), language: fenceLanguage(only.props.className), title: fenceTitle(only.props.node?.data?.meta) };
}
