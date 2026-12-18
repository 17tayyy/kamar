import { ArrowDown, ArrowUp, FolderGit2, Pencil } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Button } from "~/components/ui/button";
import { contextMenu } from "~/components/work/ContextMenu";
import { PlaceIcon, placeName } from "~/components/work/MachinePicker";
import { Box, Row, Section } from "~/components/work/SetField";
import { act } from "~/data/act";
import { api, useData } from "~/data/api";
import type { Place, RepoSetting } from "~/data/work";
import { t } from "~/i18n";

const path = "/machines/places";

// onPlaces changes the order of the computers, or what they take, where it is listed.
const onPlaces = (to: (places: Place[]) => Place[]) => (at: string, data: unknown) => (at === path ? to(data as Place[]) : data);

// Places is the order in which kamar's server and the user's computers take the tasks any of them may run, and the
// repositories whose tasks each takes, to change both.
export function Places({ repos }: { repos: RepoSetting[] }) {
  const { data: places } = useData<Place[]>(path);
  const [busy, setBusy] = useState(false);
  if (!places || places.length < 2) return null;

  async function move(from: number, to: number) {
    if (busy || !places || to < 0 || to >= places.length) return;
    const names = places.map((p) => p.name);
    names.splice(to, 0, ...names.splice(from, 1));
    setBusy(true);
    await act(() => api("/machines/order", { names }), {
      says: t("places.savedOrder"),
      change: onPlaces((now) => [...now].sort((a, b) => names.indexOf(a.name) - names.indexOf(b.name))),
    });
    setBusy(false);
  }

  return (
    <div className="mt-8">
      <Section desc={t("places.desc")} title={t("places.title")}>
        <Box>
          {places.map((p, i) => (
            <PlaceRow busy={busy} key={p.name} last={i === places.length - 1} move={(by) => move(i, i + by)} n={i + 1} p={p} repos={repos} />
          ))}
        </Box>
      </Section>
    </div>
  );
}

function Check({ on, onChange, icon, children }: { on: boolean; onChange: () => void; icon?: ReactNode; children: ReactNode }) {
  return (
    <label className="flex w-fit max-w-full cursor-pointer items-center gap-2 py-0.5 text-sm max-md:py-2 [&_svg]:size-3.5 [&_svg]:shrink-0 [&_svg]:text-muted-foreground">
      <input checked={on} className="size-4 shrink-0 accent-primary" onChange={onChange} type="checkbox" />
      {icon}
      <span className="wrap-anywhere min-w-0">{children}</span>
    </label>
  );
}

function PlaceRow({ p, n, last, repos, busy, move }: { p: Place; n: number; last: boolean; repos: RepoSetting[]; busy: boolean; move: (by: number) => void }) {
  const [open, setOpen] = useState(false);
  const name = placeName(p.name);
  const server = p.name === "server";
  const nameOf = (source: string) => repos.find((r) => r.source === source)?.name || source.split("/").pop() || source;
  const takes = p.repos ? p.repos.map(nameOf).join(", ") || t("places.none") : server && !p.any ? t("places.serverIdle") : t("places.all");

  // As it comes, kamar's server takes nothing of any computer: every repository with any set has it take them too.
  const put = (next: string[] | null, any?: boolean) =>
    void act(() => api("/machines/repos", { name: p.name, repos: next, any }), {
      says: t("places.savedRepos", { name }),
      change: onPlaces((now) => now.map((x) => (x.name === p.name ? { ...x, repos: next, names: next && next.map(nameOf), any: !server || !!next || !!any } : x))),
    });
  const sources = repos.map((r) => r.source);
  const had = (p.repos || (p.any ? sources : [])).filter((s) => sources.includes(s));
  const own = !p.repos && !p.any;
  const every = !p.repos && p.any;
  const item = (close: () => void, run: () => void) => ({
    role: "menuitem",
    onClick: () => {
      close();
      run();
    },
  });
  return (
    <Row
      end={
        <>
          <Button aria-label={t("places.up", { name })} disabled={busy || n === 1} onClick={() => move(-1)} size="icon-sm" title={t("places.upMenu")} variant="ghost-muted">
            <ArrowUp />
          </Button>
          <Button aria-label={t("places.down", { name })} disabled={busy || last} onClick={() => move(1)} size="icon-sm" title={t("places.downMenu")} variant="ghost-muted">
            <ArrowDown />
          </Button>
          <Button aria-expanded={open} onClick={() => setOpen(!open)} variant="outline">
            {open ? t("common.close") : t("places.repos")}
          </Button>
        </>
      }
      icon={<span className="w-4 shrink-0 text-center text-muted-foreground text-xs tabular-nums">{n}</span>}
      sub={takes}
      title={
        <>
          <span className="shrink-0 text-muted-foreground">
            <PlaceIcon machine={server ? "" : p.name} size={14} />
          </span>
          <span className="truncate">{name}</span>
        </>
      }
      {...contextMenu((close) => (
        <>
          <button {...item(close, () => setOpen(true))}>
            <Pencil size={13} /> {t("places.reposMenu")}
          </button>
          {n > 1 && (
            <button {...item(close, () => move(-1))}>
              <ArrowUp size={13} /> {t("places.upMenu")}
            </button>
          )}
          {!last && (
            <button {...item(close, () => move(1))}>
              <ArrowDown size={13} /> {t("places.downMenu")}
            </button>
          )}
        </>
      ))}
    >
      {open && (
        <div aria-label={t("places.reposMenu")} className="mt-3 flex flex-col gap-1 ps-7" role="group">
          {server && (
            <Check on={own} onChange={() => put(null, own)}>
              {t("places.ownServer")}
            </Check>
          )}
          <Check on={every} onChange={() => (every ? put([]) : put(null, true))}>
            {t("places.every")}
          </Check>
          {repos.map((r) => (
            <Check
              icon={<FolderGit2 />}
              key={r.source}
              on={had.includes(r.source)}
              onChange={() => put(had.includes(r.source) ? had.filter((s) => s !== r.source) : [...had, r.source])}
            >
              {r.name}
            </Check>
          ))}
        </div>
      )}
    </Row>
  );
}
