// parsePairs reads headers as "Name: value" lines, or env as "NAME=value" lines; a line without the separator or a name is left out.
export function parsePairs(text: string, sep: ":" | "="): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const i = line.indexOf(sep);
    const k = i < 0 ? "" : line.slice(0, i).trim();
    if (k) out[k] = line.slice(i + 1).trim();
  }
  return out;
}

// splitArgs reads a command's arguments as a shell would split simple ones: by spaces, with quotes keeping spaces in.
export function splitArgs(text: string): string[] {
  const out: string[] = [];
  const re = /"([^"]*)"|'([^']*)'|(\S+)/g;
  for (const m of text.matchAll(re)) out.push(m[1] ?? m[2] ?? m[3]);
  return out;
}

export function joinArgs(args: string[] | null | undefined): string {
  return (args || []).map((a) => (a === "" || /\s/.test(a) ? (a.includes('"') ? `'${a}'` : `"${a}"`) : a)).join(" ");
}
