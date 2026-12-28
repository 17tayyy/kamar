import { ChevronLeft, ChevronRight, PlugZap, Search as SearchIcon, TriangleAlert, X } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { again, often, useConnected, useSignedOut } from "~/data/api";
import { useKept } from "~/data/kept";
import { agentsWeek, insideOf, placeAt, whole, type Connection, type Section } from "~/data/settingsAt";
import { windowPath, type Catalogued, type SettingNow, type SettingsData } from "~/data/settingsWindow";
import { Lost } from "~/components/Lost";
import { toast } from "~/components/Toast";
import { t, tn, type Key } from "~/i18n";
import { desktop, updateDesktop } from "~/lib/desktop";
import { typing } from "~/lib/shortcuts";
import { cn } from "~/lib/utils";
import { Message } from "~/pages/Message";
import { link, navigate, useAddress, useHash } from "~/router";
import { setTheme, themes, useTheme } from "~/theme";
import type { ServerUpdate } from "~/data/work";
import { ago } from "~/work/format";
import { anchor } from "~/work/options";
import { sureNow } from "./askSure";
import { Segs } from "./AutoFields";
import { Loading } from "./Loading";
import { focus, iconButton, mainButton, plainButton, row as barRow, touchButton } from "./look";
import { ProjectMark } from "./ProjectMark";
import { choiceName, Control, isWide, valueName } from "./SettingsFields";
import { Projects, projectOpen } from "./Projects";
import { ChatAccounts, ChatsOf, chatWheres, ClaudeAccounts } from "./SettingsAccounts";
import { Connect, Machines, OneComputer, Order } from "./SettingsComputers";
import { Connections, GitHub, Linear, Trackers } from "./SettingsConnections";
import { Devices } from "./SettingsDevices";
import { cameBack, closeSettings, inWindow, openSettings, putBehind, settingsLink, toGeneral, toList, toListOf, useAsked } from "./settingsNav";
import { Hidden, Morning, ThisDevice } from "./SettingsNotices";
import { block, Fold, h3, Read, Says, SetLine, under, useWanted } from "./SettingsRow";
import { connectionName, hitsOf, rowsOf, sectionGroups, sectionName, wordsOf, type Group, type Hit, type Own, type Row } from "./settingsRows";

// waitsFor is what runs on kamar's server, which an update waits for, in words.
function waitsFor(here: ServerUpdate["here"]): string {
  const parts = Object.entries(here || {})
    .filter(([, n]) => n > 0)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([kind, n]) => {
      const key = ("update.here." + kind) as Key;
      return t(key) === key ? `${n} ${kind}` : tn(key, n);
    });
  return parts.length ? parts.join(", ") : t("update.here.nothing");
}

// isUnder says that something else is open over the window, such as a question or the list of a setting: Escape is its.
function isUnder(box: HTMLElement): boolean {
  if (sureNow()) return true;
  return [...document.querySelectorAll('[role="dialog"], [role="alertdialog"], [role="menu"]')].some((el) => box.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING);
}

// useWindow closes the window with Escape, keeps the focus in it while it is open and gives it back at the end.
function useWindow(box: React.RefObject<HTMLDivElement | null>) {
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    box.current?.focus();
    putBehind();
    const key = (e: globalThis.KeyboardEvent) => {
      const el = box.current;
      if (e.key !== "Escape" || e.defaultPrevented || !el || isUnder(el)) return;
      // A field is left first, by itself.
      if (typing(e.target) && el.contains(e.target)) return;
      e.preventDefault();
      e.stopPropagation();
      closeSettings();
    };
    window.addEventListener("keydown", key, true);
    return () => {
      window.removeEventListener("keydown", key, true);
      before?.focus?.();
    };
  }, []);
  return (e: KeyboardEvent<HTMLElement>) => {
    if (e.key !== "Tab" || !box.current?.contains(e.target as Node)) return;
    const all = [...box.current.querySelectorAll<HTMLElement>("a[href], button, input, textarea")].filter((el) => !el.closest("[inert]") && el.offsetParent);
    const [first, end] = [all[0], all[all.length - 1]];
    const at = document.activeElement;
    if (e.shiftKey ? at !== first && at !== box.current : at !== end) return;
    e.preventDefault();
    (e.shiftKey ? end : first)?.focus();
  };
}

// SettingsWindow is the settings over the page: the list of their sections and the one that is open, or on a phone one of
// both. All it shows comes in one answer.
export function SettingsWindow({ at, phone }: { at: string; phone: boolean }) {
  const { data, error, fresh } = useKept<SettingsData>(windowPath, often);
  const connected = useConnected();
  const lost = useSignedOut() || !connected;
  const [q, setQ] = useState("");
  const box = useRef<HTMLDivElement>(null);
  const [came, setCame] = useState("");
  // Before the window keeps the address it opened by.
  useEffect(() => setCame(cameBack()), []);
  const keys = useWindow(box);
  const asked = useAsked();
  const hash = useHash();
  const place = placeAt(at);
  const section: Section | undefined = place?.section ?? (phone ? undefined : "general");
  const connection = place?.inside;
  useEffect(() => {
    if (!came || !fresh || !data) return;
    setCame("");
    if (came === "connected" && data.connections.github.connected) toast(t("gh.done"));
    else toast(t("set.c.github.failed"), { kind: "error" });
  }, [came, fresh, data]);
  useLayoutEffect(() => {
    if (!inWindow(at) || (at === whole && !phone)) toGeneral();
  }, [at, phone]);
  // A section or a setting that is asked for, here or in the search of the app, shows in the place of what was found.
  useLayoutEffect(() => setQ(""), [asked, at, hash]);
  const inside = insideOf(useAddress());
  const opened = section === "projects" ? projectOpen(data?.projects.projects ?? [], inside) : undefined;
  const one = opened === "gone" ? undefined : opened;
  // listed is the section whose list has what is open, to go back to.
  const listed = section === "projects" && (inside.project || inside.repo) ? section : connection && "connections";
  // What was pressed goes with the list it was in: the focus stays in the window.
  useEffect(() => {
    if (document.activeElement === document.body) box.current?.focus();
  }, [at, listed, one?.repo.proposal]);

  const pick = (hit: Hit) => {
    if (hit.to) navigate(hit.to);
    else openSettings(hit.place ?? hit.section, hit.row, hit.inside);
  };
  const finding = !!q.trim();
  const hits = finding ? <Found hits={hitsOf(data, q)} pick={pick} /> : undefined;
  const list = (
    <nav
      aria-label={t("nav.settings")}
      className={cn(
        "flex flex-col gap-px overflow-y-auto overscroll-contain",
        phone ? "min-h-0 flex-1 px-3 pb-7.5" : "w-53.5 shrink-0 border-app-line border-e bg-app-side px-2.25 py-3",
      )}
    >
      <label className="mb-1 flex h-7.5 shrink-0 items-center gap-2.25 rounded-app-row border border-app-line bg-app-card px-2.25 shadow-app focus-within:border-app-mut phone:h-10.5">
        <SearchIcon className="size-4 shrink-0 text-app-mut" />
        <input
          aria-label={t("set.search")}
          autoComplete="off"
          className="h-full min-w-0 flex-1 bg-transparent outline-none placeholder:text-app-mut phone:text-base"
          data-passing=""
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key !== "Escape") return;
            e.preventDefault();
            e.stopPropagation();
            if (q) setQ("");
            else closeSettings();
          }}
          placeholder={t("set.search")}
          value={q}
        />
      </label>
      {phone && finding
        ? hits
        : sectionGroups.map((g) => (
            <div className="contents" key={g.group}>
              <h2 className="px-2 pt-3.25 pb-1.25 font-medium text-app-mut text-app-xs">{t(g.group)}</h2>
              {g.sections.map(({ id, icon: Icon }) => (
                <Nav current={!phone && !finding && section === id} id={id} key={id}>
                  <Icon />
                  <span className="min-w-0 flex-1 truncate">{sectionName(id)}</span>
                  {phone && <ChevronRight />}
                </Nav>
              ))}
            </div>
          ))}
    </nav>
  );
  const shut = (
    <button aria-label={t("common.close")} className={cn(phone ? touchButton : iconButton, focus)} data-close="" onClick={closeSettings} type="button">
      <X />
    </button>
  );
  const body = data ? (
    section === "projects" ? (
      <Projects data={data} error={error} fresh={fresh} inside={inside} seek={asked} />
    ) : section === "devices" ? (
      <Devices devices={data.devices} />
    ) : (
      section && <SectionRows connection={connection} data={data} fresh={fresh} key={at} section={section} seek={asked} />
    )
  ) : error ? (
    <Message icon={PlugZap} text={error} title={t("frame.failed")}>
      <button className={cn(mainButton, focus)} onClick={() => again(windowPath)} type="button">
        {t("gate.retry")}
      </button>
    </Message>
  ) : (
    <Loading />
  );
  return (
    <div
      className={cn("fixed inset-0 z-50 flex items-center justify-center bg-app-veil", !phone && "p-4")}
      onKeyDown={keys}
      onMouseDown={(e) => e.target === e.currentTarget && closeSettings()}
    >
      <div
        aria-label={t("nav.settings")}
        aria-modal="true"
        className={cn(
          "flex min-w-0 flex-col overflow-hidden bg-app-card text-app text-app-fg outline-none",
          phone
            ? "h-full w-full pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)]"
            : "h-[min(660px,calc(100dvh-48px))] w-app-settings max-w-full animate-app-pop rounded-app-dialog border border-app-line shadow-app-pop motion-reduce:animate-none",
        )}
        data-settings={section ?? whole}
        ref={box}
        role="dialog"
        tabIndex={-1}
      >
        {data?.problem && (
          <p className="flex shrink-0 items-start gap-2 wrap-anywhere border-app-line border-b bg-app-red-soft px-4 py-2.5 text-app-red" data-problem="" role="alert">
            <TriangleAlert className="mt-0.5 size-4 shrink-0" />
            {t("settings.problem", { why: data.problem })}
          </p>
        )}
        {data && (lost || error) && (
          <p className="flex shrink-0 flex-wrap gap-x-2 wrap-anywhere border-app-line border-b bg-app-amber-soft px-4 py-2 text-app-amber text-app-sm" role="status">
            {lost || error === t("gate.away") || error === t("gate.signedOut") ? <Lost /> : t("frame.old", { why: error || "" })}
          </p>
        )}
        {phone && !section ? (
          <>
            <header className="flex h-app-top-phone shrink-0 items-center ps-4.5 pe-1">
              <h1 className="flex-1 text-app-title">{t("nav.settings")}</h1>
              {shut}
            </header>
            {list}
          </>
        ) : (
          <div className="flex min-h-0 flex-1">
            {!phone && list}
            <div className="flex min-w-0 flex-1 flex-col">
              <header className={cn("flex h-14 shrink-0 items-center gap-2", phone ? "ps-1 pe-1" : "ps-7 pe-3.5")}>
                {(phone || (listed && !finding)) && (
                  <button
                    aria-label={t(listed === "projects" ? "set.p.back" : listed ? "set.c.back" : "set.back")}
                    className={cn(phone ? touchButton : iconButton, !phone && "-ms-2", focus)}
                    data-back=""
                    onClick={() => (listed ? toListOf(listed) : toList())}
                    type="button"
                  >
                    <ChevronLeft />
                  </button>
                )}
                <h1 className="flex min-w-0 flex-1 items-center gap-2 font-semibold text-base phone:text-lg">
                  {!finding && one && <ProjectMark at={one.at} name={one.project.name} />}
                  <span className="truncate">
                    {finding ? t("set.results") : (one?.project.name ?? (connection ? connectionName(connection) : section && sectionName(section)))}
                  </span>
                </h1>
                {shut}
              </header>
              <div className="relative flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain px-7 pb-9 phone:px-4">{hits && !phone ? hits : body}</div>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

const navRow = cn(barRow, "phone:h-11.5 phone:gap-3 phone:text-app-touch", focus);

function Nav({ id, current, children }: { id: Section; current: boolean; children: ReactNode }) {
  return (
    <button aria-current={current ? "page" : undefined} className={navRow} data-section={id} onClick={() => openSettings(id)} type="button">
      {children}
    </button>
  );
}

// Found are what the search finds, each opening where it is.
function Found({ hits, pick }: { hits: Hit[]; pick: (hit: Hit) => void }) {
  if (!hits.length)
    return (
      <p className="p-5.5 text-center text-app-mut" data-none="">
        {t("set.none")}
      </p>
    );
  const sections = [...new Set(hits.map((h) => h.section))];
  return (
    <div data-results="">
      {sections.map((s) => (
        <section aria-label={sectionName(s)} className={block} key={s}>
          <h3 className={h3}>{sectionName(s)}</h3>
          {hits
            .filter((h) => h.section === s)
            .map((h) => (
              <button
                className={cn(
                  "-mx-2.5 flex w-[calc(100%+20px)] cursor-pointer items-center gap-3 rounded-app-row px-2.5 py-2 text-start hover:bg-app-hov phone:min-h-app-touch phone:py-2.5",
                  focus,
                )}
                data-hit={h.key}
                key={h.key}
                onClick={() => pick(h)}
                type="button"
              >
                <span className="min-w-0 flex-1">
                  <span className="block wrap-anywhere font-medium phone:text-app-touch">{h.label}</span>
                  <span className="line-clamp-2 text-app-mut text-app-sm phone:text-sm">{h.says}</span>
                </span>
                <ChevronRight className="size-4 shrink-0 text-app-mut" />
              </button>
            ))}
        </section>
      ))}
    </div>
  );
}

const rowId = (key: string) => anchor(key).slice("opt-".length);

// Top is what the connections have that is no setting, over those of the one that is open.
function Top({ now, connection }: { now: SettingsData["connections"]; connection?: Connection }) {
  if (connection === "github") return <GitHub now={now} />;
  if (connection === "linear") return <Linear now={now} />;
  return connection ? <Trackers now={now} /> : <Connections now={now} />;
}

function SectionRows({ data, section, connection, fresh, seek }: { data: SettingsData; section: Catalogued; connection?: Connection; fresh: boolean; seek: number }) {
  const { groups, folded } = section === "connections" && !connection ? { groups: [], folded: [] } : rowsOf(data, section, connection);
  const hidden = folded.flatMap((g) => g.rows).flatMap((r) => r.setting ?? []);
  // The account of the conversations of each computer goes folded with that of the server.
  const chats = section === "accounts" ? chatWheres(data.computers) : [];
  const n = hidden.length + chats.length;
  const changed = hidden.filter((s) => s.changed).length + chats.filter((w) => w.accounts.chats).length;
  const box = useRef<HTMLDivElement>(null);
  const isFolded = (row: string) => folded.some((g) => g.rows.some((r) => rowId(r.key) === row));
  const [open, setOpen] = useState(false);
  // The one that was asked for opens what it is folded in.
  useWanted(box, seek, (row) => isFolded(row) && setOpen(true));
  return (
    <div ref={box}>
      {section === "connections" && <Top connection={connection} now={data.connections} />}
      {section === "accounts" && <ClaudeAccounts fresh={fresh} now={data.computers} />}
      {section === "computers" && <Machines now={data.computers} />}
      {section !== "accounts" && groups.map((g) => <Rows data={data} group={g} key={g.title ?? ""} section={section} />)}
      {section === "computers" && (
        <>
          <Order places={data.computers.places} repos={data.projects.projects.flatMap((p) => p.repos)} />
          <Connect />
        </>
      )}
      {folded.length > 0 && (
        <Fold changed={changed} n={n} open={open} setOpen={setOpen}>
          {folded.map((g) => (
            <Rows data={data} group={g} key={g.title ?? ""} section={section} />
          ))}
          {chats.length > 0 && <ChatAccounts now={data.computers} />}
        </Fold>
      )}
    </div>
  );
}

function Rows({ group, data, section }: { group: Group; data: SettingsData; section: Catalogued }) {
  return (
    <section className={block}>
      {group.title && <h3 className={h3}>{t(group.title)}</h3>}
      {group.rows.map((r) => (
        <SetRow data={data} key={r.key} row={r} section={section} />
      ))}
    </section>
  );
}

// needs are the settings that do nothing while another is off.
const needs: Record<string, (data: SettingsData) => boolean> = {
  "autostart.manual": (d) => isOn(d.auto.settings, "autostart.on"),
  "live_changes.every": (d) => isOn(d.general.settings, "live_changes.on"),
  "live_changes.max_mb": (d) => isOn(d.general.settings, "live_changes.on"),
  "pull_decisions.kinds": (d) => valueOf(d.agents.settings, "pull_decisions.mode") !== "off",
  "librarian.at": (d) => isOn(d.agents.settings, "librarian.on"),
  learn_notes: (d) => isOn(d.agents.settings, "learn"),
  "notify.release.day": (d) => isOn(d.notices.settings, "notify.on.releases"),
  "notify.release.at": (d) => isOn(d.notices.settings, "notify.on.releases") && valueOf(d.notices.settings, "notify.release.day") !== "off",
  "notify.release.pulls": (d) => isOn(d.notices.settings, "notify.on.releases"),
  "notify.release.days": (d) => isOn(d.notices.settings, "notify.on.releases"),
  "notify.webhook.secret": (d) => !!valueOf(d.notices.settings, "notify.webhook.url"),
  "notify.desktop.command": (d) => isOn(d.notices.settings, "notify.desktop.on"),
  "github.web": (d) => !d.connections.github.held,
  "github.api": (d) => !d.connections.github.held,
};
const valueOf = (settings: SettingNow[], key: string) => settings.find((s) => s.key === key)?.value;
const isOn = (settings: SettingNow[], key: string) => valueOf(settings, key) === true;

// sources are where the issues some settings are about come from.
const sources: Record<string, ["github" | "linear", string]> = {
  "autostart.linear": ["linear", "Linear"],
  "autostart.github": ["github", "GitHub"],
  "linear.plan": ["linear", "Linear"],
  "github.plan": ["github", "GitHub"],
};

function SetRow({ row, data, section }: { row: Row; data: SettingsData; section: Catalogued }) {
  const { setting: s, own } = row;
  if (own === "device") return <ThisDevice push={data.notices.push} />;
  const wide = isWide(s);
  const off = !!s && needs[s.key]?.(data) === false;
  const [from, name] = (s && sources[s.key]) || [];
  const server = data.computers.server.accounts;
  const chatsOfServer = s?.key === "chat.claude_config" && server?.known.length ? { name: "", online: true, accounts: server } : undefined;
  const missing = from && (section === "agents" || section === "auto") && data[section].sources[from].state === "missing";
  return (
    <SetLine
      id={rowId(row.key)}
      label={row.label}
      off={off}
      says={
        <>
          {own ? <OwnSays data={data} own={own} says={row.says} /> : <Says title={row.all}>{row.says}</Says>}
          {s?.changed && <Says name="default">{t("set.default", { value: defaultOf(s) })}</Says>}
          {missing && (
            <Says name="missing">
              <a className={cn(under, focus)} {...settingsLink("connections/" + from)}>
                {t("set.missing", { what: name! })}
              </a>
            </Says>
          )}
          {s?.key === "autostart.fallback" && <Says name="paused-is-not-off">{t("set.m.pausedIsNotOff")}</Says>}
          {off && (s.key === "github.web" || s.key === "github.api") && <Says name="held">{t("set.held")}</Says>}
        </>
      }
      wide={wide}
    >
      {!s ? (
        <OwnControl data={data} own={own!} />
      ) : s.key === "notify.summary" ? (
        <Morning s={s} />
      ) : s.key.startsWith("notify.webhook.") ? (
        <Hidden label={row.label} s={s} secret={data.notices.settings.find((o) => o.key === "notify.webhook.secret")} />
      ) : s.computers ? (
        <OneComputer now={data.computers} s={s} />
      ) : chatsOfServer ? (
        <ChatsOf w={chatsOfServer} />
      ) : (
        <Control s={s} />
      )}
    </SetLine>
  );
}

// defaultOf says how a setting comes, in words where its value alone says little.
function defaultOf(s: SettingNow): string {
  const { unit, default: words } = wordsOf(s);
  const v = s.default;
  // Its words may be the value as kamar.yaml has it, which its list says by a name.
  if (words && words !== v) return words[0].toLowerCase() + words.slice(1);
  if (typeof v === "boolean") return t(v ? "opt.on" : "opt.off").toLowerCase();
  if (s.key === "notify.summary") return t("opt.off").toLowerCase();
  if (Array.isArray(v)) return v.map((x) => choiceName(s.key, String(x))).join(", ") || t("opt.none");
  if (typeof v === "number") return s.percent ? `${Math.round(v * 100)} %` : [v, unit].filter(Boolean).join(" ");
  return v ? valueName(s, String(v)) : t("opt.none");
}

function OwnSays({ own, says, data: { general } }: { own: Own; says: string; data: SettingsData }) {
  const u = general.update;
  if (own === "windows") return <Says>{general.windows ? says : t("set.windows.none")}</Says>;
  if (own !== "version") return <Says>{says}</Says>;
  if (!u) return <Says>{t("server.none")}</Says>;
  return (
    <>
      <Says>{t(!u.on ? "set.version.off" : u.channel === "releases" ? "set.version.onReleases" : "set.version.on")}</Says>
      {u.waiting && (
        <Says name="waiting">
          <span className="text-app-fg2">{t("server.waiting", { version: u.waiting })}</span>
          {". "}
          {[t("server.waitsFor", { what: waitsFor(u.here) }), u.waiting_since && t("server.waitingSince", { when: ago(u.waiting_since) })].filter(Boolean).join(" · ")}
        </Says>
      )}
      {u.trying && <Says name="trying">{t("server.trying", { version: u.trying })}</Says>}
      {u.problem && (
        <Says name="problem">
          <span className="text-app-red">{[t("server.problem"), u.problem].join(": ")}</span>
          {u.problem_at && " · " + ago(u.problem_at)}
        </Says>
      )}
      {!!u.failed?.length && <Says name="failed">{t("set.version.failed", { versions: u.failed.join(", ") })}</Says>}
    </>
  );
}

function OwnControl({ own, data: { general, auto, file } }: { own: Own; data: SettingsData }) {
  const theme = useTheme();
  if (own === "look")
    return (
      // On a phone each is as wide as its name, as they have no room to be all as wide as the longest.
      <div className="phone:[&_button]:flex-auto phone:[&_button]:px-2.5">
        <Segs label={t("set.look")} now={theme} options={themes.map((name) => [name, t(`theme.${name}`)])} pick={setTheme} />
      </div>
    );
  if (own === "version") return <Read>{general.update?.version ?? "–"}</Read>;
  if (own === "file") return <Read>{file}</Read>;
  if (own === "looking") return <Read>{t("set.looking.always")}</Read>;
  if (own === "pauses") {
    const { five_hour_percent: five, week_percent: week } = auto.pauses;
    return <Read>{[five && t("set.pauses.five", { n: five }), week && t("set.pauses.week", { n: week })].filter(Boolean).join(" · ") || t("set.pauses.never")}</Read>;
  }
  if (own === "agents-week" || own === "automatic")
    return (
      <a className={cn(plainButton, focus)} {...link(own === "automatic" ? "/schedules" : agentsWeek)}>
        {t(`set.${own}.go`)}
      </a>
    );
  if (!general.windows) return null;
  const { version } = general.windows;
  if (desktop && desktop.version !== version && desktop.version !== "dev")
    return (
      <button className={cn(plainButton, focus)} onClick={() => updateDesktop(true)} type="button">
        {t("app.updateNow")}
      </button>
    );
  return (
    <>
      <Read>{t("set.windows.version", { version })}</Read>
      {!desktop && (
        <a className={cn(plainButton, focus)} download="Kamar.exe" href="/api/app/windows/download">
          {t("app.download")}
        </a>
      )}
    </>
  );
}
