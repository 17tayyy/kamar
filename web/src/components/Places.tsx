import { ArrowDown, ArrowUp, FolderGit2, Pencil } from "lucide-react";
import { useEffect, useState } from "react";
import { api, useData, type Place, type RepoSetting } from "../api";
import { t } from "../i18n";
import { contextMenu } from "./ContextMenu";
import { PlaceIcon, placeName } from "./MachinePicker";
import { toast } from "./Toast";

// Places is the order in which kamar's server and the user's computers take the tasks any of them may run, and the
// repositories whose tasks each takes, to change both.
export function Places({ repos }: { repos: RepoSetting[] }) {
  const { data, reload } = useData<Place[]>("/machines/places");
  const [order, setOrder] = useState<string[]>();
  const [busy, setBusy] = useState(false);
  useEffect(() => setOrder(undefined), [data]);
  if (!data || data.length < 2) return null;
  // While an order is on its way, the list shows it already.
  const places = order ? order.map((n) => data.find((p) => p.name === n)).filter((p) => p !== undefined) : data;

  async function move(from: number, to: number) {
    if (busy || to < 0 || to >= places.length) return;
    const names = places.map((p) => p.name);
    names.splice(to, 0, ...names.splice(from, 1));
    setOrder(names);
    setBusy(true);
    try {
      await api("/machines/order", { names });
      reload();
      toast(t("places.savedOrder"));
    } catch (e) {
      setOrder(undefined);
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <h3 className="set-sub">{t("places.title")}</h3>
      <p className="places-desc">{t("places.desc")}</p>
      <div className="boxed">
        {places.map((p, i) => (
          <PlaceRow key={p.name} p={p} n={i + 1} last={i === places.length - 1} repos={repos} busy={busy} move={(by) => move(i, i + by)} saved={reload} />
        ))}
      </div>
    </>
  );
}

function PlaceRow({
  p,
  n,
  last,
  repos,
  busy,
  move,
  saved,
}: {
  p: Place;
  n: number;
  last: boolean;
  repos: RepoSetting[];
  busy: boolean;
  move: (by: number) => void;
  saved: () => unknown;
}) {
  const [open, setOpen] = useState(false);
  const name = placeName(p.name);
  const server = p.name === "server";
  const shown = p.repos?.map((s) => repos.find((r) => r.source === s)?.name || s.split("/").pop() || s);
  const takes = shown ? (shown.length ? shown.join(", ") : t("places.none")) : server && !p.any ? t("places.serverIdle") : t("places.all");

  async function put(next: string[] | null, any?: boolean) {
    try {
      await api("/machines/repos", { name: p.name, repos: next, any });
      saved();
      toast(t("places.savedRepos", { name }));
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }
  const sources = repos.map((r) => r.source);
  // As it comes, kamar's server takes nothing of any computer, so choosing its repositories starts from none.
  const had = p.repos || (p.any ? sources : []);
  const toggle = (source: string) => {
    put(had.includes(source) ? had.filter((s) => s !== source && sources.includes(s)) : [...had.filter((s) => sources.includes(s)), source]);
  };

  return (
    <div
      className="row tall machine-row"
      {...contextMenu((close) => (
        <>
          <button
            role="menuitem"
            onClick={() => {
              close();
              setOpen(true);
            }}
          >
            <Pencil size={13} /> {t("places.reposMenu")}
          </button>
          {n > 1 && (
            <button
              role="menuitem"
              onClick={() => {
                close();
                move(-1);
              }}
            >
              <ArrowUp size={13} /> {t("places.upMenu")}
            </button>
          )}
          {!last && (
            <button
              role="menuitem"
              onClick={() => {
                close();
                move(1);
              }}
            >
              <ArrowDown size={13} /> {t("places.downMenu")}
            </button>
          )}
        </>
      ))}
    >
      <span className="lead faint places-n">{n}</span>
      <span className="lines">
        <span className="title">
          <span className="places-icon">
            <PlaceIcon machine={server ? "" : p.name} size={14} />
          </span>
          {name}
        </span>
        <span className="sub wrap">{takes}</span>
        {open && (
          <span className="places-repos">
            {server && (
              <label className="places-repo">
                <input type="checkbox" className="check" checked={!p.repos && !p.any} onChange={() => (!p.repos && !p.any ? put(null, true) : put(null))} />
                <span>{t("places.ownServer")}</span>
              </label>
            )}
            <label className="places-repo">
              <input type="checkbox" className="check" checked={!p.repos && p.any} onChange={() => (!p.repos && p.any ? put([]) : put(null, true))} />
              <span>{t("places.every")}</span>
            </label>
            {repos.map((r) => (
              <label key={r.source} className="places-repo">
                <input type="checkbox" className="check" checked={had.includes(r.source)} onChange={() => toggle(r.source)} />
                <FolderGit2 size={13} className="faint" />
                <span>{r.name}</span>
              </label>
            ))}
          </span>
        )}
      </span>
      <span className="end">
        <button className="icon-btn" disabled={busy || n === 1} onClick={() => move(-1)} title={t("places.upMenu")} aria-label={t("places.up", { name })}>
          <ArrowUp size={14} />
        </button>
        <button className="icon-btn" disabled={busy || last} onClick={() => move(1)} title={t("places.downMenu")} aria-label={t("places.down", { name })}>
          <ArrowDown size={14} />
        </button>
        <button className="btn" onClick={() => setOpen(!open)} aria-expanded={open}>
          {open ? t("common.close") : t("places.repos")}
        </button>
      </span>
    </div>
  );
}
