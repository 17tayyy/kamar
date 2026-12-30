const heading = /^\s*(?:#{1,6}\s*)?(?:\*\*|__)?\s*(?:hecho cuando|done when)\s*:?\s*(?:\*\*|__)?\s*:?\s*$/i;
const another = /^\s*(?:#{1,6}\s+\S|(?:\*\*|__)[^*_]+(?:\*\*|__)\s*:?\s*$)/;
const bullet = /^(\s*)(?:[-*+•]|\d{1,3}[.)])\s+(.*)$/;

// doneWhen are the points of when a task is done, from the list its text has under "Done when": each at the outermost
// level, with those nested in it. None when it has no such list. internal/factory/proofs.go reads them for its agent.
export function doneWhen(asked: string): string[] {
  const lines = asked.split("\n");
  const start = lines.findIndex((line) => heading.test(line));
  const points: string[] = [];
  let outer = -1;
  for (const line of start < 0 ? [] : lines.slice(start + 1)) {
    if (another.test(line)) break;
    const [, indent, what] = bullet.exec(line) ?? [];
    if (what !== undefined && (outer < 0 || indent.length <= outer)) {
      outer = indent.length;
      points.push(what.trim());
    } else if (what !== undefined || (/^\s/.test(line) && line.trim())) {
      if (points.length) points[points.length - 1] += " " + (what ?? line).trim();
    } else if (line.trim() && points.length) break;
  }
  return points;
}
