// parseGate reads a gate as kamar does: NAME=COMMAND, NAME[GLOB,GLOB]=COMMAND for one that runs only when a task
// touches those paths, or a bare command named after its first word.
export function parseGate(spec: string): { name: string; command: string; paths: string[]; bare: boolean } {
  const i = spec.indexOf("=");
  let name = i < 0 ? "" : spec.slice(0, i);
  let paths: string[] = [];
  const open = name.indexOf("[");
  if (open > 0 && name.endsWith("]")) {
    paths = splitPaths(name.slice(open + 1, -1));
    name = name.slice(0, open);
  }
  if (i < 0 || /[ \t'"[\]]/.test(name)) return { name: (spec + " gate").trim().split(/\s+/)[0], command: spec.trim(), paths: [], bare: true };
  return { name, command: spec.slice(i + 1).trim(), paths, bare: false };
}

export function splitPaths(text: string): string[] {
  return text
    .split(",")
    .map((p) => p.trim())
    .filter(Boolean);
}

// gateSpec writes a gate as kamar reads it; one with paths needs a name, and without one takes its command's first word.
export function gateSpec(name: string, command: string, paths: string[]) {
  name = name.trim();
  command = command.trim();
  if (paths.length) {
    const first = command.split(/\s+/)[0];
    return (name || (/^[\w.-]+$/.test(first) ? first : "gate")) + "[" + paths.join(",") + "]=" + command;
  }
  return name ? name + "=" + command : command;
}
