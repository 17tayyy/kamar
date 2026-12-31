const heading = /^\s*(?:#{1,6}\s*)?(?:\*\*|__)?\s*(?:hecho cuando|done when|listo cuando)\s*(?:$|:\s*(?:\*\*|__)?\s*(.*)$|(?:\*\*|__)\s*:?\s*(.*)$)/i;
const another = /^\s*(?:#{1,6}\s+\S|(?:\*\*|__)[^*_]+(?:\*\*|__)\s*:?\s*$)/;
const bullet = /^(\s*)(?:[-*+•]|\d{1,3}[.)])\s+(.*)$/;
const presents = /^[\s*_]*,|(?::|\b(?:que|that))[\s*_]*$|^[\s*_]*\([^()]*\)[\s*_]*$/i;

// doneWhen are the points of when a task is done, as its text says them under "Done when": those of its list, each at the
// outermost level with those nested in it, after what the line of the heading says unless it only presents them; or the
// whole part when it has no list. internal/factory/proofs.go reads them for its agent, and both have the same tests.
export function doneWhen(asked: string): string[] {
  const lines = asked.split(/\r?\n/);
  const start = lines.findIndex((line) => heading.test(line));
  if (start < 0) return [];
  const [, colon = "", bold = ""] = heading.exec(lines[start])!;
  const inline = (colon + bold).trim();
  const points: string[] = [];
  const paragraph: string[] = [];
  let outer = -1;
  for (const line of lines.slice(start + 1)) {
    if (another.test(line)) break;
    if (!line.trim()) continue;
    const [, indent, what] = bullet.exec(line) ?? [];
    if (what !== undefined && (outer < 0 || indent.length <= outer)) {
      outer = indent.length;
      points.push(what.trim());
    } else if (!points.length) paragraph.push(line.trim());
    else if (what !== undefined || /^[ \t]/.test(line)) points[points.length - 1] += " " + (what ?? line).trim();
    else break;
  }
  if (!points.length) return inline || paragraph.length ? [[inline, ...paragraph].join(" ").trim()] : [];
  return inline && !presents.test(inline) ? [inline, ...points] : points;
}
