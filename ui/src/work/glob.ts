// globs turns globs of paths, where * stays within a folder and ** crosses folders, into one test of a path.
export function globs(patterns: string[]): (path: string) => boolean {
  const parts = patterns
    .filter((p) => p.trim())
    .map((p) => {
      let re = "";
      const g = p.trim();
      for (let i = 0; i < g.length; i++) {
        const c = g[i];
        if (c === "*" && g[i + 1] === "*") {
          if (g[i + 2] === "/") {
            re += "(?:.*/)?";
            i += 2;
          } else {
            re += ".*";
            i++;
          }
        } else if (c === "*") re += "[^/]*";
        else if (c === "?") re += "[^/]";
        else re += c.replace(/[.+^${}()|[\]\\]/g, "\\$&");
      }
      return re;
    });
  if (!parts.length) return () => false;
  const all = new RegExp("^(?:" + parts.join("|") + ")$");
  return (path) => all.test(path);
}
