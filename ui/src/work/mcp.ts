// An MCP server the agents of a repository's tasks may use, as kamar.yaml keeps it: by HTTP at url, with headers, or
// started with command and args, with env. Header and env values name the repository's secrets as ${NAME}.
export interface McpServer {
  name: string;
  type: "http" | "stdio";
  url?: string;
  command?: string;
  args?: string[] | null;
  headers?: Record<string, string> | null;
  env?: Record<string, string> | null;
}

// pairsText writes headers as "Name: value" lines, or env as "NAME=value" lines.
export function pairsText(pairs: Record<string, string> | null | undefined, sep: ":" | "="): string {
  return Object.entries(pairs || {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => (sep === ":" ? `${k}: ${v}` : `${k}=${v}`))
    .join("\n");
}

// parsePairs reads what pairsText writes; a line without the separator or a name is left out.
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

// secretsOf are the secrets a server names, once each.
export function secretsOf(s: McpServer): string[] {
  const out: string[] = [];
  for (const v of [...Object.values(s.headers || {}), ...Object.values(s.env || {})]) {
    for (const m of v.matchAll(/\$\{([^}]*)\}/g)) if (!out.includes(m[1])) out.push(m[1]);
  }
  return out;
}

// McpRow is a server as the settings edit it: its address or command as target, its args as one line, and its
// headers or env as lines.
export interface McpRow {
  name: string;
  type: "http" | "stdio";
  target: string;
  args: string;
  pairs: string;
}

export function rowOf(s?: McpServer): McpRow {
  if (s?.type === "stdio") return { name: s.name, type: "stdio", target: s.command || "", args: joinArgs(s.args), pairs: pairsText(s.env, "=") };
  return { name: s?.name || "", type: "http", target: s?.url || "", args: "", pairs: pairsText(s?.headers, ":") };
}

// retype is the row with the other type: its address or command goes, and its headers become env or the other way.
export function retype(row: McpRow, type: McpRow["type"]): McpRow {
  if (type === row.type) return row;
  const pairs = type === "http" ? pairsText(parsePairs(row.pairs, "="), ":") : pairsText(parsePairs(row.pairs, ":"), "=");
  return { ...row, type, target: "", args: "", pairs };
}

// mcpServer is the server a row of the settings says: only what its type uses, or null when it says nothing.
export function mcpServer(row: McpRow): McpServer | null {
  const name = row.name.trim();
  const target = row.target.trim();
  if (!name && !target) return null;
  if (row.type === "http") {
    const headers = parsePairs(row.pairs, ":");
    return { name, type: "http", url: target, ...(Object.keys(headers).length ? { headers } : {}) };
  }
  const args = splitArgs(row.args);
  const env = parsePairs(row.pairs, "=");
  return { name, type: "stdio", command: target, ...(args.length ? { args } : {}), ...(Object.keys(env).length ? { env } : {}) };
}
