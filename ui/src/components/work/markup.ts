import type { Options } from "react-markdown";
import rehypeRaw from "rehype-raw";
import rehypeSanitize, { defaultSchema, type Options as Schema } from "rehype-sanitize";

// How the HTML GitHub and Linear let people write inside their Markdown is read. Its texts are other people's.

// away is what goes with all it holds.
const away = "audio canvas iframe math noembed noframes object plaintext script select style svg template textarea title video xmp".split(" ");

const shown =
  "a b blockquote br code dd del details div dl dt em h1 h2 h3 h4 h5 h6 hr i img input ins kbd li ol p pre q s samp section span strike strong sub summary sup table tbody td tfoot th thead tr tt ul var".split(
    " ",
  );

const cell = ["align", "colSpan", "rowSpan"];

// clean is all a text may bring to the page, that of its Markdown included. What it does not name goes, and leaves its words.
export const clean: Schema = {
  tagNames: shown,
  attributes: { a: ["href"], details: ["open"], img: ["alt"], input: ["checked", ["disabled", true], ["type", "checkbox"]], ol: ["start"], td: cell, th: cell },
  protocols: { href: ["http", "https", "mailto"] },
  ancestors: defaultSchema.ancestors,
  required: { input: { disabled: true, type: "checkbox" } },
  strip: away,
};

interface Node {
  type: string;
  value?: string;
  children?: Node[];
}

// A tag, or a comment, whose tags are none.
const tags = /<!--[\s\S]*?(?:-->|$)|<(\/?)([a-z][\w-]*)((?:[^'"<>]|"[^"]*"|'[^']*')*)>/gi;

// These need no other to close them, and the ones in alone say nothing without an attribute.
const loose = new Set("br colgroup dd dt hr li option p tbody td tfoot th thead tr wbr".split(" "));
const alone = new Set("area base col embed img input link meta param source track".split(" "));

const blocks = new Set(["root", "blockquote", "listItem", "footnoteDefinition"]);

// asWritten leaves as text what only looks like HTML, as List<String>, --repo <name> or a <details> someone speaks of: a tag
// with no attributes that nothing closes, in the middle of a line or with a name of no use here. One of away nothing closes
// would take the rest of the text with it, so it is text too.
export function asWritten() {
  return (tree: Node) => {
    interface Tag {
      node: Node;
      at: number;
      name: string;
      text: boolean;
    }
    const open: Tag[] = [];
    const texts: Tag[] = [];
    const read = (node: Node, inLine: boolean) => {
      for (const m of node.value!.matchAll(tags)) {
        const name = m[2]?.toLowerCase();
        if (!name || loose.has(name)) continue;
        const bare = !m[3].replace(/\/$/, "").trim();
        const tag = { node, at: m.index, name, text: away.includes(name) || (bare && (inLine || !shown.includes(name))) };
        const opened = m[1] ? open.findLastIndex((o) => o.name === name) : -1;
        if (opened >= 0) open.splice(opened, 1);
        else (m[1] || alone.has(name) ? texts : open).push(tag);
      }
    };
    const walk = (node: Node, inLine: boolean) => {
      if (node.type === "html") read(node, inLine);
      node.children?.forEach((child) => walk(child, !blocks.has(node.type)));
    };
    walk(tree, false);
    // From the last to the first, so that what goes before stays where it was.
    for (const { node, at } of [...texts, ...open].filter((tag) => tag.text).sort((a, b) => b.at - a.at)) {
      node.value = node.value!.slice(0, at) + "&lt;" + node.value!.slice(at + 1);
    }
  };
}

const fences = /^\s*(`{3,}(?=[^`]*$)|~{3,})(.*)$/;

// folded has the sections Linear writes between two lines of +++, the first with their title, as the <details> GitHub has
// for the same. One with no end stays as it is, and so does a block of code, such as a diff.
export function folded(text: string): string {
  if (!/^\+\+\+[ \t]+\S/m.test(text)) return text;
  const lines = text.split("\n");
  const open: number[] = [];
  let fence = "";
  lines.forEach((line, i) => {
    const [, mark = "", after = ""] = fences.exec(line) ?? [];
    if (fence) {
      if (mark.startsWith(fence) && !after.trim()) fence = "";
    } else if (mark) fence = mark;
    else if (/^\+\+\+[ \t]+\S/.test(line)) open.push(i);
    else if (/^\+\+\+\s*$/.test(line) && open.length) {
      const from = open.pop()!;
      lines[from] = `<details>\n<summary>\n\n${lines[from].slice(3).trim()}\n\n</summary>\n`;
      lines[i] = "\n</details>\n";
    }
  });
  return lines.join("\n");
}

const plain: Options["rehypePlugins"] = [[rehypeSanitize, clean]];
const withHtml: Options["rehypePlugins"] = [rehypeRaw, ...plain!];

// cleaned are the steps that read the HTML of a text, if it has any, and clean all it brings.
export const cleaned = (text: string) => (/<[a-z/!]/i.test(text) ? withHtml : plain);
