import { Check, ChevronRight, ChevronsDownUp, ChevronsUpDown, Columns2, ExternalLink, FileCode2, GitCommitHorizontal, Rows2, Search } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useData } from "../api";
import { ago } from "../format";
import { t } from "../i18n";
import { Skeleton } from "./Skeleton";

// What a pull request changes, as a code review app shows it: the files in a tree, each with its diff, unified or
// side by side, the ones the user has looked at marked as viewed until a new commit comes, and its commits.

export interface Patch {
  path: string;
  previous?: string;
  status: string;
  additions: number;
  deletions: number;
  patch?: string;
}

export interface Commit {
  sha: string;
  message: string;
  author: string;
  date: string;
}

interface Line {
  op: "same" | "added" | "removed" | "hunk";
  text: string;
  left?: number;
  right?: number;
}

// lines reads a unified diff's hunks into lines with the numbers they have on each side.
function lines(patch: string): Line[] {
  const out: Line[] = [];
  let left = 0;
  let right = 0;
  for (const raw of patch.split("\n")) {
    const m = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)$/.exec(raw);
    if (m) {
      left = +m[1];
      right = +m[2];
      out.push({ op: "hunk", text: raw });
      continue;
    }
    if (raw.startsWith("\\")) continue;
    const c = raw[0];
    const text = raw.slice(1);
    if (c === "+") out.push({ op: "added", text, right: right++ });
    else if (c === "-") out.push({ op: "removed", text, left: left++ });
    else out.push({ op: "same", text, left: left++, right: right++ });
  }
  return out;
}

interface Row {
  left?: Line;
  right?: Line;
  hunk?: string;
}

// split pairs each run of removed lines with the added lines that replaced it, for a side by side view.
function split(ls: Line[]): Row[] {
  const rows: Row[] = [];
  for (let i = 0; i < ls.length; ) {
    const l = ls[i];
    if (l.op === "hunk") {
      rows.push({ hunk: l.text });
      i++;
      continue;
    }
    if (l.op === "same") {
      rows.push({ left: l, right: l });
      i++;
      continue;
    }
    const del: Line[] = [];
    const add: Line[] = [];
    while (i < ls.length && (ls[i].op === "removed" || ls[i].op === "added")) {
      (ls[i].op === "removed" ? del : add).push(ls[i]);
      i++;
    }
    for (let j = 0; j < Math.max(del.length, add.length); j++) rows.push({ left: del[j], right: add[j] });
  }
  return rows;
}

const generated = /(^|\/)(go\.sum|package-lock\.json|pnpm-lock\.yaml|yarn\.lock|Cargo\.lock|poetry\.lock|uv\.lock)$|(^|\/)(dist|vendor|node_modules|build)\/|\.min\.(js|css)$|\.snap$/;

function anchor(path: string) {
  return "f-" + path.replace(/[^a-zA-Z0-9]+/g, "-");
}

function Unified({ ls }: { ls: Line[] }) {
  return (
    <table className="cd-table">
      <tbody>
        {ls.map((l, i) =>
          l.op === "hunk" ? (
            <tr key={i} className="hunk">
              <td colSpan={3}>{l.text}</td>
            </tr>
          ) : (
            <tr key={i} className={l.op}>
              <td className="num">{l.left ?? ""}</td>
              <td className="num">{l.right ?? ""}</td>
              <td className="code">
                <span className="sign">{l.op === "added" ? "+" : l.op === "removed" ? "−" : " "}</span>
                {l.text}
              </td>
            </tr>
          ),
        )}
      </tbody>
    </table>
  );
}

function Split({ ls }: { ls: Line[] }) {
  const rows = useMemo(() => split(ls), [ls]);
  return (
    <table className="cd-table split">
      <colgroup>
        <col className="numc" />
        <col className="codec" />
        <col className="numc" />
        <col className="codec" />
      </colgroup>
      <tbody>
        {rows.map((r, i) =>
          r.hunk ? (
            <tr key={i} className="hunk">
              <td colSpan={4}>{r.hunk}</td>
            </tr>
          ) : (
            <tr key={i}>
              <td className={"num " + (r.left?.op || "blank")}>{r.left?.left ?? ""}</td>
              <td className={"code " + (r.left ? r.left.op : "blank")}>{r.left?.text ?? ""}</td>
              <td className={"num " + (r.right?.op || "blank")}>{r.right?.right ?? ""}</td>
              <td className={"code " + (r.right ? r.right.op : "blank")}>{r.right?.text ?? ""}</td>
            </tr>
          ),
        )}
      </tbody>
    </table>
  );
}

const statusLetter: Record<string, string> = { added: "A", removed: "D", modified: "M", renamed: "R", copied: "C", changed: "M" };

function FileDiff({
  f,
  mode,
  open,
  viewed,
  onToggle,
  onViewed,
  url,
}: {
  f: Patch;
  mode: "unified" | "split";
  open: boolean;
  viewed: boolean;
  onToggle: () => void;
  onViewed: (v: boolean) => void;
  url?: string;
}) {
  const ls = useMemo(() => lines(f.patch || ""), [f.patch]);
  const [big, setBig] = useState(ls.length > 600);
  return (
    <section className={"cd-file" + (viewed ? " viewed" : "")} id={anchor(f.path)}>
      <header className="cd-file-head">
        <button className="cd-fold" onClick={onToggle} aria-expanded={open}>
          <ChevronRight size={13} className={"chev" + (open ? " open" : "")} />
        </button>
        <span className={"cd-status s-" + f.status}>{statusLetter[f.status] || "M"}</span>
        <span className="cd-path" onClick={onToggle}>
          {f.previous && f.previous !== f.path && <span className="faint">{f.previous} → </span>}
          {f.path}
        </span>
        <span className="cd-stat">
          {f.additions > 0 && <span className="plus">+{f.additions}</span>}
          {f.deletions > 0 && <span className="minus">−{f.deletions}</span>}
        </span>
        <label className="cd-viewed">
          <input type="checkbox" className="check" checked={viewed} onChange={(e) => onViewed(e.target.checked)} /> {t("changes.viewed")}
        </label>
        {url && (
          <a className="icon-btn" href={url} target="_blank" rel="noreferrer" title="GitHub">
            <ExternalLink size={13} />
          </a>
        )}
      </header>
      {open &&
        (!f.patch ? (
          <p className="cd-empty faint">{f.status === "renamed" && !f.additions && !f.deletions ? t("changes.onlyRenamed") : t("changes.noPatch")}</p>
        ) : big ? (
          <button className="cd-big" onClick={() => setBig(false)}>
            {t("changes.showBig", { n: ls.length })}
          </button>
        ) : (
          <div className="cd-body">{mode === "split" ? <Split ls={ls} /> : <Unified ls={ls} />}</div>
        ))}
    </section>
  );
}

function readViewed(key: string): Record<string, boolean> {
  try {
    return JSON.parse(localStorage.getItem(key) || "{}");
  } catch {
    return {};
  }
}

// ChangesView is a change's files and diffs, with a tree to jump between them, and its commits.
export function ChangesView({ files: all, commits, viewedKey, commitURL, fileURL }: { files: Patch[]; commits: Commit[]; viewedKey: string; commitURL?: (sha: string) => string; fileURL?: string }) {
  const [mode, setMode] = useState<"unified" | "split">(() => {
    try {
      return (localStorage.getItem("kamar:diff-mode") as "split") || "unified";
    } catch {
      return "unified";
    }
  });
  // Side by side does not fit a phone.
  const narrow = typeof window !== "undefined" && window.matchMedia("(max-width: 820px)").matches;
  const key = viewedKey;
  const [viewed, setViewed] = useState<Record<string, boolean>>(() => readViewed(key));
  const [closed, setClosed] = useState<Record<string, boolean>>({});
  const [q, setQ] = useState("");
  const main = useRef<HTMLDivElement>(null);
  useEffect(() => setViewed(readViewed(key)), [key]);
  useEffect(() => {
    try {
      localStorage.setItem("kamar:diff-mode", mode);
    } catch {
      /* the choice just does not stay */
    }
  }, [mode]);
  const data = { files: all, commits };
  const files = data.files.filter((f) => !q || f.path.toLowerCase().includes(q.toLowerCase()));
  const isOpen = (f: Patch) => (f.path in closed ? !closed[f.path] : !(viewed[f.path] || generated.test(f.path)));
  const mark = (path: string, v: boolean) => {
    const next = { ...viewed, [path]: v };
    if (!v) delete next[path];
    setViewed(next);
    if (v) setClosed({ ...closed, [path]: true });
    try {
      localStorage.setItem(key, JSON.stringify(next));
    } catch {
      /* viewed marks stay for this visit only */
    }
  };
  const seen = data.files.filter((f) => viewed[f.path]).length;
  const go = (path: string) => {
    setClosed({ ...closed, [path]: false });
    window.setTimeout(() => document.getElementById(anchor(path))?.scrollIntoView({ block: "start", behavior: "smooth" }), 0);
  };
  return (
    <div className="cd">
      <aside className="cd-tree">
        <label className="cd-find">
          <Search size={13} className="faint" />
          <input placeholder={t("changes.find")} value={q} onChange={(e) => setQ(e.target.value)} />
        </label>
        <div className="cd-progress faint">
          {t("changes.progress", { n: seen, of: data.files.length })}
          <span className="cd-bar">
            <span style={{ width: (data.files.length ? (seen / data.files.length) * 100 : 0) + "%" }} />
          </span>
        </div>
        <ul>
          {files.map((f) => {
            const i = f.path.lastIndexOf("/");
            return (
              <li key={f.path}>
                <button onClick={() => go(f.path)} className={viewed[f.path] ? "viewed" : ""} title={f.path}>
                  {viewed[f.path] ? <Check size={12} className="ok" /> : <FileCode2 size={12} className="faint" />}
                  <span className="name">{f.path.slice(i + 1)}</span>
                  {i > 0 && <span className="dir faint">{f.path.slice(0, i)}</span>}
                  <span className={"cd-status s-" + f.status}>{statusLetter[f.status] || "M"}</span>
                </button>
              </li>
            );
          })}
        </ul>
        {data.commits.length > 0 && (
          <div className="cd-commits">
            <div className="cd-commits-head">
              <GitCommitHorizontal size={13} /> {t("changes.commits")} <span className="faint">{data.commits.length}</span>
            </div>
            {data.commits.map((c) => (
              <a key={c.sha} className="cd-commit" href={commitURL ? commitURL(c.sha) : undefined} target="_blank" rel="noreferrer" title={c.message}>
                <span className="mono faint">{c.sha.slice(0, 7)}</span>
                <span className="msg">{c.message.split("\n")[0]}</span>
                <span className="faint who">
                  {c.author} · {ago(c.date)}
                </span>
              </a>
            ))}
          </div>
        )}
      </aside>
      <div className="cd-main" ref={main}>
        <div className="cd-bar-top">
          <div className="seg desktop-only" role="group" aria-label={t("changes.view")}>
            <button className={mode === "unified" ? "on" : ""} onClick={() => setMode("unified")}>
              <Rows2 size={13} /> {t("changes.unified")}
            </button>
            <button className={mode === "split" ? "on" : ""} onClick={() => setMode("split")}>
              <Columns2 size={13} /> {t("changes.split")}
            </button>
          </div>
          <button className="btn quiet" title={t("changes.openAll")} onClick={() => setClosed(Object.fromEntries(data.files.map((f) => [f.path, false])))}>
            <ChevronsUpDown size={13} /> <span className="cd-label">{t("changes.openAll")}</span>
          </button>
          <button className="btn quiet" title={t("changes.closeAll")} onClick={() => setClosed(Object.fromEntries(data.files.map((f) => [f.path, true])))}>
            <ChevronsDownUp size={13} /> <span className="cd-label">{t("changes.closeAll")}</span>
          </button>
        </div>
        {files.map((f) => (
          <FileDiff
            key={f.path}
            f={f}
            mode={narrow ? "unified" : mode}
            open={isOpen(f)}
            viewed={!!viewed[f.path]}
            onToggle={() => setClosed({ ...closed, [f.path]: isOpen(f) })}
            onViewed={(v) => mark(f.path, v)}
            url={fileURL}
          />
        ))}
        {files.length === 0 && <p className="faint cd-empty">{t("changes.none")}</p>}
      </div>
    </div>
  );
}

// Changes is a pull request's files and diffs, read from GitHub when the user opens them.
export function Changes({ repo, number, head, url }: { repo: string; number: string; head: string; url: string }) {
  const { data, error } = useData<{ files: Patch[]; commits: Commit[] }>(`/pulls/${repo}/${number}/changes`);
  if (error) return <div className="error" style={{ margin: 18 }}>{t("common.error", { why: error })}</div>;
  if (!data)
    return (
      <div className="cd-loading">
        <Skeleton rows={10} />
      </div>
    );
  return <ChangesView files={data.files} commits={data.commits} viewedKey={`kamar:viewed:${repo}#${number}@${head}`} commitURL={(sha) => `https://github.com/${repo}/commit/${sha}`} fileURL={`${url}/files`} />;
}

// TaskChanges is what a task's branch changed, as its run left it.
export function TaskChanges({ id, repo }: { id: string; repo?: string }) {
  const { data, error } = useData<{ files: Patch[]; commits: { sha: string; subject: string; author: string; date: string }[] }>(`/tasks/${id}/changes`);
  if (error) return <div className="error" style={{ margin: 18 }}>{t("common.error", { why: error })}</div>;
  if (!data)
    return (
      <div className="cd-loading">
        <Skeleton rows={10} />
      </div>
    );
  const commits = data.commits.map((c) => ({ sha: c.sha, message: c.subject, author: c.author, date: c.date }));
  const head = data.commits[data.commits.length - 1]?.sha || "";
  return <ChangesView files={data.files} commits={commits} viewedKey={`kamar:viewed:task:${id}@${head}`} commitURL={repo ? (sha) => `https://github.com/${repo}/commit/${sha}` : undefined} />;
}
