import {
  AppWindow,
  Bell,
  BookOpen,
  Bot,
  Bug,
  CalendarClock,
  ChevronRight,
  CircleDot,
  Factory as FactoryIcon,
  FileQuestion,
  FolderGit2,
  FolderKanban,
  Gauge,
  GitMerge,
  Globe,
  KeyRound,
  ListChecks,
  LockKeyhole,
  MessageCircle,
  Monitor,
  Search,
  Server,
  ShieldCheck,
  Smartphone,
  SunMoon,
  type LucideIcon,
} from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { Failure } from "~/components/work/Form";
import { NotUpdated } from "~/components/work/NotUpdated";
import { Box, Field, Section } from "~/components/work/SetField";
import { Skeleton } from "~/components/work/Skeleton";
import { Topbar } from "~/components/work/Topbar";
import { seldom, useData } from "~/data/api";
import type { Settings } from "~/data/work";
import { t, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, navigate, useAddress, useHash } from "~/router";
import { anchor, search, switchOf, textOf } from "~/work/options";
import { usePhone } from "~/work/phone";
import { Message } from "./Message";
import { Agents } from "./settings/Agents";
import { Brain } from "./settings/Brain";
import { Computers } from "./settings/Computers";
import { GitHub, Linear, Trackers } from "./settings/Connections";
import { Devices } from "./settings/Devices";
import { AutoMerge, Factory } from "./settings/Factory";
import { Notifications } from "./settings/Notifications";
import { FileProblem, lang, useOptions } from "./settings/Opt";
import { ChatRuns, Diffs, InboxReview, Language, Projects, ServerVersion, WindowsApp } from "./settings/Others";
import { Performance } from "./settings/Performance";
import { RepoPage } from "./settings/RepoPage";
import { Repos } from "./settings/Repos";
import { Secrets } from "./settings/Secrets";
import { ThemeChoice } from "./ThemeChoice";

interface Page {
  id: string;
  label: Key | "Linear" | "GitHub";
  icon: LucideIcon;
  // show is the page here.
  show?: (s: Settings) => ReactNode;
  // to is the section of the app that has it, for one that is not a page of the settings.
  to?: string;
}

// The pages of the settings, by what the user wants to do.
const groups: { group: Key; pages: Page[] }[] = [
  {
    group: "settings.groupRepos",
    pages: [
      { id: "repos", label: "settings.repos", icon: FolderGit2, show: (s) => <Repos s={s} /> },
      { id: "secrets", label: "secrets.title", icon: LockKeyhole, show: (s) => <Secrets s={s} /> },
      { id: "projects", label: "settings.projects", icon: FolderKanban, show: (s) => <Projects s={s} /> },
    ],
  },
  {
    group: "settings.groupWhere",
    pages: [
      { id: "computers", label: "where.computers", icon: Monitor, show: (s) => <Computers s={s} /> },
      { id: "server", label: "server.title", icon: Server, show: (s) => <ServerVersion s={s} /> },
      { id: "chat", label: "nav.chat", icon: MessageCircle, show: (s) => <ChatRuns s={s} /> },
    ],
  },
  {
    group: "settings.groupFactory",
    pages: [
      { id: "factory", label: "settings.pageAlone", icon: FactoryIcon, show: (s) => <Factory s={s} /> },
      { id: "schedules", label: "nav.schedules", icon: CalendarClock, to: "/schedules" },
      { id: "guards", label: "nav.guards", icon: ShieldCheck, to: "/guards" },
      { id: "automerge", label: "settings.pageAutomerge", icon: GitMerge, show: (s) => <AutoMerge s={s} /> },
      { id: "agents", label: "nav.agents", icon: Bot, show: (s) => <Agents s={s} /> },
      { id: "performance", label: "settings.pagePerformance", icon: Gauge, show: (s) => <Performance s={s} /> },
    ],
  },
  {
    group: "settings.groupKnows",
    pages: [{ id: "brain", label: "nav.memory", icon: BookOpen, show: (s) => <Brain s={s} /> }],
  },
  {
    group: "settings.groupConnections",
    pages: [
      { id: "github", label: "GitHub", icon: KeyRound, show: (s) => <GitHub s={s} /> },
      { id: "linear", label: "Linear", icon: CircleDot, show: (s) => <Linear s={s} /> },
      { id: "errors", label: "trackers.title", icon: Bug, show: (s) => <Trackers s={s} /> },
    ],
  },
  {
    group: "settings.groupYou",
    pages: [
      { id: "devices", label: "settings.devices", icon: Smartphone, show: () => <Devices /> },
      { id: "appearance", label: "theme.title", icon: SunMoon, show: (s) => <Appearance s={s} /> },
      { id: "notifications", label: "notify.title", icon: Bell, show: (s) => <Notifications s={s} /> },
      { id: "language", label: "settings.pageLanguage", icon: Globe, show: (s) => <Language s={s} /> },
      { id: "inbox", label: "inboxReview.settings", icon: ListChecks, show: (s) => <InboxReview s={s} /> },
      { id: "app", label: "app.title", icon: AppWindow, show: () => <WindowsApp /> },
    ],
  },
];

const pages = groups.flatMap((g) => g.pages);
const labelOf = (p: Page) => (p.label === "Linear" || p.label === "GitHub" ? p.label : t(p.label));

// settingsPages are the pages of the settings by their names, for what searches the whole app.
export const settingsPages = () => pages.map((p) => ({ label: labelOf(p), to: p.to || "/settings/" + p.id }));

function Appearance({ s }: { s: Settings }) {
  return (
    <>
      <Section title={t("theme.title")}>
        <Box>
          <Field desc={t("settings.themeDesc")} label={t("theme.title")}>
            <ThemeChoice />
          </Field>
        </Box>
      </Section>
      <Diffs s={s} />
    </>
  );
}

// reveal brings a setting into view once its page shows it, opening what it is folded in, and marks it a moment.
function reveal(id: string, tries = 40) {
  const row = document.getElementById(id);
  if (!row) {
    if (tries > 0) requestAnimationFrame(() => reveal(id, tries - 1));
    return;
  }
  const fold = row.closest("details");
  if (fold) fold.open = true;
  row.scrollIntoView({ block: "center" });
  row.classList.add("bg-warning/14");
  window.setTimeout(() => row.classList.remove("bg-warning/14"), 1600);
}

const item =
  "flex h-8 items-center gap-2.5 rounded-md px-2 text-sm outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring aria-[current=page]:bg-accent aria-[current=page]:font-medium max-md:h-11 max-md:gap-3 max-md:px-3 [&>svg:first-child]:size-4 [&>svg:first-child]:shrink-0 [&>svg:first-child]:text-muted-foreground";

// PageLink opens a page of the settings.
function PageLink({ p, current }: { p: Page; current?: boolean }) {
  return (
    <a aria-current={current ? "page" : undefined} className={item} {...link(p.to || "/settings/" + p.id)}>
      <p.icon />
      <span className="min-w-0 flex-1 truncate">{labelOf(p)}</span>
      <ChevronRight className="size-3.5 text-muted-foreground md:hidden" />
    </a>
  );
}

// Found are the pages and the settings that have the words, each opening where it is.
function Found({ q, onPick }: { q: string; onPick: () => void }) {
  const options = useOptions();
  const found = search(
    options || [],
    pages.map((p) => ({ id: p.id, label: labelOf(p) })),
    q,
    lang,
  );
  if (options && !found.options.length && !found.pages.length) return <p className="px-2 py-3 text-muted-foreground text-sm">{t("settings.searchNone")}</p>;
  return (
    <div onClick={onPick}>
      {found.pages.map((id) => (
        <PageLink key={id} p={pages.find((p) => p.id === id)!} />
      ))}
      {found.options.slice(0, 40).map((o) => {
        const p = pages.find((x) => x.id === o.page);
        return (
          <a
            className="block rounded-md px-2 py-1.5 outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring max-md:px-3"
            key={o.key}
            {...link(`/settings/${o.page}#${anchor(switchOf(o.key))}`)}
          >
            <span className="block truncate text-sm">{textOf(o, lang).label}</span>
            <span className="block truncate text-muted-foreground text-xs">
              {p ? labelOf(p) : o.page} · {textOf(o, lang).desc}
            </span>
          </a>
        );
      })}
    </div>
  );
}

function Nav({ current, className }: { current?: string; className?: string }) {
  const [q, setQ] = useState("");
  return (
    <nav aria-label={t("nav.settings")} className={cn("overflow-y-auto p-3", className)}>
      <label className="mb-2 flex h-8 items-center gap-2 rounded-lg border border-input px-2.5 focus-within:border-ring max-md:h-10">
        <Search className="size-3.5 shrink-0 text-muted-foreground" />
        <input
          aria-label={t("settings.search")}
          className="min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground max-md:text-base"
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => e.key === "Escape" && setQ("")}
          placeholder={t("settings.search")}
          type="search"
          value={q}
        />
      </label>
      {q.trim() ? (
        <Found onPick={() => setQ("")} q={q} />
      ) : (
        groups.map((g) => (
          <section aria-label={t(g.group)} className="mb-2" key={g.group}>
            <h2 className="px-2 pt-2 pb-1 text-muted-foreground text-xs max-md:px-3">{t(g.group)}</h2>
            {g.pages.map((p) => (
              <PageLink current={p.id === current} key={p.id} p={p} />
            ))}
          </section>
        ))
      )}
    </nav>
  );
}

// SettingsPage is one page of the settings beside the list of them all; on a phone, the list is a page of its own.
export function SettingsPage({ page, repo, tab }: { page?: string; repo?: string; tab?: string }) {
  useAddress();
  const phone = usePhone();
  const { data: s, error } = useData<Settings>("/settings", seldom);
  const shown = pages.find((p) => p.id === page) || pages[0];
  const hash = useHash();
  useEffect(() => {
    if (s && hash.startsWith("#opt-")) reveal(hash.slice(1));
  }, [!!s, hash, page]);
  // Scheduled tasks and guards are in the list, and have a section of their own.
  useEffect(() => {
    if (page && shown.to) navigate(shown.to, true);
  }, [page]);

  const r = repo && s?.repos.find((x) => x.name === repo || x.source === repo);
  if (phone && !page)
    return (
      <>
        <Topbar crumbs={[t("nav.settings")]} />
        <Nav className="min-h-0 flex-1" />
      </>
    );
  const body = !s ? error ? <Failure>{t("common.error", { why: error })}</Failure> : <Skeleton rows={6} /> : shown.show?.(s);
  return (
    <div className="flex min-h-0 flex-1">
      <Nav className="w-60 shrink-0 border-r max-lg:w-52 max-md:hidden" current={shown.id} />
      <div className="flex min-w-0 flex-1 flex-col">
        {r ? (
          <RepoPage key={r.source} r={r} s={s!} tab={tab} />
        ) : repo && s ? (
          <Message icon={FileQuestion} text={t("page.notFoundText")} title={t("repo.unknown", { name: repo })} />
        ) : (
          <>
            <Topbar back="/settings" crumbs={[{ to: "/settings", label: t("nav.settings") }, labelOf(shown)]} />
            {error && s && <NotUpdated why={error} />}
            <div className="min-h-0 flex-1 overflow-y-auto" key={shown.id}>
              <div className="mx-auto max-w-3xl px-6 py-6 max-md:px-4">
                <FileProblem s={s} />
                {body}
              </div>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
