import { Copy, ExternalLink, Link2, Trash2 } from "lucide-react";
import { api, changed, type NoteUtility } from "../../api";
import { Chip, type Tone } from "../../components/Chip";
import { copyLink } from "../../components/Menu";
import { Select as KamarSelect } from "../../components/Select";
import { dismiss, toast } from "../../components/Toast";
import { ago } from "../../format";
import { t, type Key } from "../../i18n";
import { link, navigate } from "../../router";

// What wong's pages share: the shapes the server sends, and how a note, a change or a status reads.

export interface WongFinding {
  severity: string;
  ref: string;
  message: string;
  deploy?: boolean;
}

export interface Change {
  seq: number;
  path: string;
  name: string;
  shelf: string;
  action: string;
  machine: string;
  at: string;
  plus?: number;
  minus?: number;
  also?: number;
  latest: boolean;
  deleted?: boolean;
  count?: number;
  machines?: string[];
}

export interface LibNote {
  path: string;
  shelf: string;
  name: string;
  description: string;
  kind?: string;
  tags?: string[];
  verified?: string;
  written: string;
  archived?: boolean;
  pending?: string;
  local?: boolean;
  error?: string;
  links?: string[];
  mentions?: string[];
  superseded_by?: string[];
  supersedes?: string[];
  status?: "stale" | "review" | "verified";
  findings?: WongFinding[];
  changed?: Change;
  learned?: LearnedBy;
  utility?: NoteUtility;
}

// LearnedBy is the task that learned a note, and who let it into the brain: the notes' reviewer (kept) or the user.
export interface LearnedBy {
  task: string;
  issue?: string;
  outcome: "kept" | "accepted";
  why?: string;
  at: string;
}

export interface Library {
  waiting?: number;
  notes: LibNote[];
  tags: { tag: string; n: number }[];
  edition?: Change;
  checked?: string;
}

export const kinds = ["preference", "project", "decision", "pitfall", "reference", "person", "client"] as const;

export function shelfName(id: string) {
  return id === "me" ? t("memory.me") : id;
}

export function kindName(kind?: string) {
  if (!kind) return "";
  const key = ("memory.kind." + kind) as Key;
  const said = t(key);
  return said === key ? kind : said;
}

export function KindTag({ kind }: { kind?: string }) {
  if (!kind) return <span className="faint">{t("wong.empty")}</span>;
  return <span className={"tag tint kind-" + (kinds.includes(kind as never) ? kind : "other")}>{kindName(kind)}</span>;
}

export const kindTone: Record<string, Tone> = {
  preference: "gray",
  project: "yellow",
  decision: "purple",
  reference: "blue",
  pitfall: "red",
  person: "green",
  client: "green",
};

export function KindChip({ kind }: { kind?: string }) {
  if (!kind) return <span className="faint">{t("wong.empty")}</span>;
  return <Chip tone={kindTone[kind] || "gray"}>{kindName(kind)}</Chip>;
}

// taskLabel is how a task that learned a note reads: its issue, or else its id.
export function taskLabel(l: { task: string; issue?: string }) {
  return l.issue || l.task;
}

export function notePath(path: string) {
  return "/memory?note=" + encodeURIComponent(path);
}

// pagePath is a note as a page of its own, to edit it, rather than beside the list.
export function pagePath(path: string) {
  return notePath(path) + "&full=1";
}

export function StatusPill({ status, n }: { status?: string; n?: number }) {
  if (status === "stale")
    return (
      <span className="tag tint red">
        {t("wong.stale")}
        {n && n > 1 ? <span className="pill-n">{n}</span> : null}
      </span>
    );
  if (status === "review")
    return (
      <span className="tag tint yellow">
        {t("wong.review")}
        {n && n > 1 ? <span className="pill-n">{n}</span> : null}
      </span>
    );
  if (status === "verified") return <span className="tag tint green">{t("wong.verifiedPill")}</span>;
  return null;
}

const actionColor: Record<string, string> = { created: "green", deleted: "red", undone: "", restored: "blue", verified: "green" };

export function ActionPill({ action }: { action: string }) {
  const key = ("wong.action." + action) as Key;
  const said = t(key);
  return <span className={"tag tint " + (actionColor[action] ?? "blue")}>{said === key ? action : said}</span>;
}

export function Delta({ plus, minus }: { plus?: number; minus?: number }) {
  if (!plus && !minus) return null;
  return (
    <span className="wong-delta">
      {plus ? <span className="plus">+{plus}</span> : null}
      {minus ? <span className="minus">−{minus}</span> : null}
    </span>
  );
}

export function day(iso?: string) {
  if (!iso) return "";
  return new Date(iso).toLocaleDateString(undefined, { day: "numeric", month: "short", year: new Date(iso).getFullYear() === new Date().getFullYear() ? undefined : "numeric" });
}

export function daysAgo(iso: string) {
  return Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 86400000));
}

export function When({ at }: { at: string }) {
  return <span title={new Date(at).toLocaleString()}>{ago(at)}</span>;
}

// asOf is when a note was last confirmed: verified, else last written.
export function asOf(n: LibNote) {
  return n.verified || n.written;
}

// linked turns the brain's [[name]] links into links to those notes.
export function linked(body: string) {
  return body.replace(
    /\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|([^\]]+))?\]\]/g,
    (_, name: string, label?: string) => `[${label || name}](/memory?find=${encodeURIComponent(name.trim())})`,
  );
}

// Source is where a note's claims come from: a file, a commit, an issue, another note, or a page.
export function Source({ s }: { s: string }) {
  if (/^https?:\/\//.test(s))
    return (
      <a className="chip link" href={s} target="_blank" rel="noreferrer">
        {s.replace(/^https?:\/\//, "")}
      </a>
    );
  const [kind, ...rest] = s.split(":");
  const what = rest.join(":");
  if (kind === "note")
    return (
      <a className="chip link" {...link("/memory?find=" + encodeURIComponent(what))}>
        {what}
      </a>
    );
  return (
    <span className="chip">
      <span className="faint">{kind}:</span>
      {what}
    </span>
  );
}

// noteOp asks for an operation on a note and says it is done, with a way to undo it when the server gave one.
export async function noteOp<T extends { op?: string; path?: string; sha?: string }>(op: string, body: object, done?: string, sub?: string): Promise<T> {
  const out = await api<T>("/wong/notes/" + op, body);
  changed();
  if (done) {
    const id: number = toast(done, {
      sub,
      undo: out.op
        ? () => {
            dismiss(id);
            api("/wong/ops/" + encodeURIComponent(out.op!) + "/undo", {})
              .then(() => {
                changed();
                toast(t("wong.undone"));
              })
              .catch((e) => toast((e as Error).message, { kind: "error" }));
          }
        : undefined,
    });
  }
  return out;
}

export { Menu } from "../../components/Menu";

export function Select({ value, options, onChange, label }: { value: string; options: { value: string; label: string }[]; onChange: (v: string) => void; label: string }) {
  return <KamarSelect value={value} options={options} onChange={onChange} label={label} />;
}

// NoteItems are what a note can do, on a right click on it wherever it is listed.
export function NoteItems({ n, close }: { n: { path: string; name: string }; close: () => void }) {
  return (
    <>
      <button
        role="menuitem"
        onClick={() => {
          close();
          navigate(notePath(n.path));
        }}
      >
        <ExternalLink size={13} /> {t("ctx.open")}
      </button>
      <button
        role="menuitem"
        onClick={() => {
          close();
          copyLink(notePath(n.path), () => toast(t("common.linkCopied")));
        }}
      >
        <Link2 size={13} /> {t("common.copyLink")}
      </button>
      <button
        role="menuitem"
        onClick={() => {
          close();
          navigator.clipboard?.writeText(n.path).then(
            () => toast(t("ctx.pathCopied")),
            () => {},
          );
        }}
      >
        <Copy size={13} /> {t("ctx.copyPath")}
      </button>
      <div className="menu-sep" />
      <button
        role="menuitem"
        className="danger"
        onClick={async () => {
          close();
          try {
            await noteOp("delete", { path: n.path }, t("wong.deleted"), n.name);
          } catch (e) {
            toast((e as Error).message, { kind: "error" });
          }
        }}
      >
        <Trash2 size={13} /> {t("memory.remove")}
      </button>
    </>
  );
}

// uses says what tasks and sessions did with a note, the older the less, in a line: what it helped, confused, was read,
// given and repeated, the counts rounded.
export function uses(u: NoteUtility): string {
  const n = (x: number) => Math.round(x * 10) / 10;
  const parts: string[] = [];
  if (u.helped >= 0.05) parts.push(t("cb.use.helped", { n: n(u.helped) }));
  if (u.confused >= 0.05) parts.push(t("cb.use.confused", { n: n(u.confused) }));
  if (u.unused >= 0.05) parts.push(t("cb.use.unused", { n: n(u.unused) }));
  if (u.repeated >= 0.05) parts.push(t("cb.use.repeated", { n: n(u.repeated) }));
  if (u.read >= 0.05) parts.push(t("cb.use.read", { n: n(u.read) }));
  if (u.shown >= 0.05) parts.push(t("cb.use.shown", { n: n(u.shown) }));
  return parts.join(" · ");
}

// confuses says whether a task said lately that the note confused it.
export const confuses = (u?: NoteUtility) => !!u && u.confused >= 0.5;
