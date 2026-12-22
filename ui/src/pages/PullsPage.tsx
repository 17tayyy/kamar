import { ListFilter, Search } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { Button } from "~/components/ui/button";
import { Empty } from "~/components/work/Empty";
import { More } from "~/components/work/More";
import { NotUpdated } from "~/components/work/NotUpdated";
import { needsLook, PullRow } from "~/components/work/PullRow";
import { Select } from "~/components/work/Select";
import { Skeleton } from "~/components/work/Skeleton";
import { PullIcon } from "~/components/work/Status";
import { Topbar } from "~/components/work/Topbar";
import { seldom, useData } from "~/data/api";
import { usePaged } from "~/data/paged";
import type { PullLine } from "~/data/work";
import { t } from "~/i18n";
import { useListKeys } from "~/lib/listKeys";
import { cn } from "~/lib/utils";
import { navigate, query, useAddress } from "~/router";
import { hoursSince } from "~/work/format";
import { scoped, useProject } from "~/work/project";

const tabs = ["inbox", "open", "merged", "closed", "all"] as const;

interface Group {
  key: string;
  title: string;
  icon?: PullLine["state"];
  items: PullLine[];
}

// byTurn sorts pull requests by who has to act next: the user's merge first, then what asks for a closer look, what
// agents are still working on, what waits for its turn to catch up with its base, others' drafts, and what merged in the
// last three days.
function byTurn(pulls: PullLine[]): Group[] {
  const unmerged = pulls.filter((p) => p.state === "open" || p.state === "draft");
  const open = unmerged.filter((p) => !p.waits_turn);
  const calm = open.filter((p) => !needsLook(p));
  const groups: Group[] = [
    { key: "merge", title: t("pulls.inbox.merge"), icon: "open", items: calm.filter((p) => p.state === "open") },
    { key: "look", title: t("pulls.inbox.look"), icon: "open", items: open.filter(needsLook) },
    { key: "agents", title: t("pulls.inbox.agents"), icon: "draft", items: calm.filter((p) => p.state === "draft" && p.task) },
    { key: "turn", title: t("pulls.inbox.turn"), icon: "draft", items: unmerged.filter((p) => p.waits_turn) },
    { key: "drafts", title: t("pulls.inbox.drafts"), icon: "draft", items: calm.filter((p) => p.state === "draft" && !p.task) },
    { key: "merged", title: t("pulls.inbox.merged"), icon: "merged", items: pulls.filter((p) => p.state === "merged" && hoursSince(p.merged) < 72) },
  ];
  return groups.filter((g) => g.items.length > 0);
}

const repoOf = (p: PullLine) => p.pull.split("#")[0];

function byRepo(pulls: PullLine[]): Group[] {
  return [...new Set(pulls.map(repoOf))].map((r) => ({ key: r, title: r, items: pulls.filter((p) => repoOf(p) === r) }));
}

function List({ data, error, groups, empty, children }: { data?: PullLine[]; error?: string; groups: Group[]; empty: { title: string; desc: string }; children?: ReactNode }) {
  return (
    <>
      {error && (data ? <NotUpdated why={error} /> : <p className="m-4 text-destructive-foreground text-sm">{t("common.error", { why: error })}</p>)}
      {!data && !error && <Skeleton />}
      {data && groups.length === 0 && <Empty kind="pulls" {...empty} />}
      <div className="min-h-0 flex-1 overflow-y-auto pb-3">
        {groups.map((g) => (
          <section aria-label={g.title} key={g.key}>
            <h2 className="sticky top-0 z-[2] flex h-9 items-center gap-2 border-b bg-background px-5 font-medium text-sm [background-image:linear-gradient(var(--muted),var(--muted))] max-md:px-4">
              {g.icon && <PullIcon size={14} state={g.icon} />}
              <span className="truncate">{g.title}</span> <span className="text-muted-foreground tabular-nums">{g.items.length}</span>
            </h2>
            {g.items.map((p) => (
              <PullRow key={p.pull} p={p} />
            ))}
          </section>
        ))}
        {children}
      </div>
    </>
  );
}

const afterPull = (p: PullLine) => p.pull;

// Paged is every pull request in a state, by repository, a page at a time.
function Paged({ path }: { path: string }) {
  const paged = usePaged(path, afterPull);
  return (
    <List data={paged.items} empty={{ title: t("pulls.none"), desc: t("pulls.noneHint") }} error={paged.error} groups={byRepo(paged.items || [])}>
      <More loading={paged.loading} more={!!paged.items && paged.more} onMore={paged.loadMore} />
    </List>
  );
}

export function PullsPage() {
  useAddress();
  useListKeys();
  const tab = tabs.find((x) => x === query("state")) || "inbox";
  const project = useProject();
  const [q, setQ] = useState("");
  const [words, setWords] = useState("");
  const [repo, setRepo] = useState("");
  const [author, setAuthor] = useState("");
  const [filtering, setFiltering] = useState(false);
  useEffect(() => {
    const timer = window.setTimeout(() => setWords(q.trim()), 250);
    return () => window.clearTimeout(timer);
  }, [q]);
  const { data: recent, error } = useData<PullLine[]>(scoped("/pulls?limit=200&state=all", project), seldom / 4);
  const pass = (p: PullLine) =>
    (!repo || repoOf(p) === repo) &&
    (!author || p.author.toLowerCase() === author.toLowerCase()) &&
    words
      .toLowerCase()
      .split(/\s+/)
      .every((w) => (p.title + " " + p.pull).toLowerCase().includes(w));
  const filtered = !!(q || repo || author);
  const repos = [...new Set((recent || []).map(repoOf))].sort();
  const authors = [...new Set((recent || []).map((p) => p.author))].sort();
  const filters = new URLSearchParams({ q: words, repo, author }).toString();
  const listed = recent?.filter(pass);
  return (
    <>
      <Topbar
        after={
          <div className="flex min-w-0 items-center gap-0.5 overflow-x-auto [scrollbar-width:none] max-md:order-last max-md:basis-full" role="tablist">
            {tabs.map((s) => (
              <button
                aria-selected={s === tab}
                className={cn(
                  "flex h-7 shrink-0 cursor-pointer items-center rounded-md px-2.5 text-sm outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring",
                  s === tab ? "bg-accent font-medium" : "text-muted-foreground",
                )}
                key={s}
                onClick={() => navigate("/pulls?state=" + s, true)}
                role="tab"
                type="button"
              >
                {t(`pulls.${s}`)}
              </button>
            ))}
          </div>
        }
        crumbs={[t("pulls.title")]}
      >
        <Button
          aria-expanded={filtering || filtered}
          aria-label={t("tasks.filter")}
          className={cn((filtering || filtered) && "bg-accent text-foreground")}
          onClick={() => setFiltering(!filtering)}
          size="icon"
          title={t("tasks.filter")}
          variant="ghost-muted"
        >
          <ListFilter />
        </Button>
      </Topbar>
      {(filtering || filtered) && (
        <div className="flex flex-wrap items-center gap-2 border-b px-5 py-2 max-md:px-3">
          <label className="flex h-8 min-w-45 max-w-90 flex-1 items-center gap-2 rounded-lg border border-input px-2.5 focus-within:border-ring max-md:max-w-none max-md:basis-full">
            <Search className="size-3.5 shrink-0 text-muted-foreground" />
            <input
              autoFocus
              className="min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
              onChange={(e) => setQ(e.target.value)}
              placeholder={t("pulls.search")}
              type="search"
              value={q}
            />
          </label>
          <Select label={t("prop.repo")} onChange={setRepo} options={[{ value: "", label: t("pulls.allRepos") }, ...repos.map((r) => ({ value: r, label: r }))]} value={repo} />
          <Select
            label={t("prop.author")}
            onChange={setAuthor}
            options={[{ value: "", label: t("pulls.allAuthors") }, ...authors.map((a) => ({ value: a, label: a }))]}
            value={author}
          />
          {filtered && (
            <Button
              onClick={() => {
                setQ("");
                setRepo("");
                setAuthor("");
                setFiltering(false);
              }}
              variant="ghost-muted"
            >
              {t("tasks.clearFilter")}
            </Button>
          )}
        </div>
      )}
      {tab === "inbox" ? (
        <List data={listed} empty={{ title: t("pulls.cleared"), desc: t("pulls.clearedHint") }} error={error} groups={byTurn(listed || [])} />
      ) : (
        <Paged path={scoped("/pulls?state=" + tab + "&" + filters, project)} />
      )}
    </>
  );
}
