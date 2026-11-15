import { Rocket } from "lucide-react";
import { Orbit } from "../components/Orbit";
import { SelectionBar, useSelection } from "../components/Selection";
import { scoped, useProject } from "../project";
import { useState } from "react";
import { useData, type PullLine } from "../api";
import { Empty } from "../components/Empty";
import { needsLook, PullRow } from "../components/PullRow";
import { Skeleton } from "../components/Skeleton";
import { PullIcon } from "../components/Status";
import { Topbar } from "../components/Topbar";
import { hoursSince } from "../format";
import { t } from "../i18n";
import { link, navigate, query } from "../router";

const tabs = ["inbox", "open", "merged", "closed", "all"] as const;
type Tab = (typeof tabs)[number];

// inbox sorts pull requests by who has to act next: the user's merge first, then what asks for a closer look,
// what agents are still working on, others' drafts, and what merged in the last three days.
function inbox(pulls: PullLine[]) {
  const open = pulls.filter((p) => p.state === "open" || p.state === "draft");
  const look = open.filter(needsLook);
  return [
    { key: "merge", title: t("pulls.inbox.merge"), icon: "open" as const, items: open.filter((p) => p.state === "open" && !needsLook(p)) },
    { key: "look", title: t("pulls.inbox.look"), icon: "open" as const, items: look },
    { key: "agents", title: t("pulls.inbox.agents"), icon: "draft" as const, items: open.filter((p) => p.state === "draft" && p.task && !needsLook(p)) },
    { key: "drafts", title: t("pulls.inbox.drafts"), icon: "draft" as const, items: open.filter((p) => p.state === "draft" && !p.task && !needsLook(p)) },
    { key: "merged", title: t("pulls.inbox.merged"), icon: "merged" as const, items: pulls.filter((p) => p.state === "merged" && hoursSince(p.merged) < 72) },
  ].filter((g) => g.items.length > 0);
}

export function Pulls() {
  const [tab, setTab] = useState<Tab>((query("state") as Tab) || "inbox");
  const project = useProject();
  const { data, error } = useData<PullLine[]>(scoped("/pulls?limit=200&state=" + (tab === "inbox" ? "all" : tab), project));
  const groups =
    tab === "inbox"
      ? inbox(data || [])
      : Array.from(new Set((data || []).map((p) => p.pull.split("#")[0]))).map((r) => ({
          key: r,
          title: r,
          icon: undefined,
          items: (data || []).filter((p) => p.pull.startsWith(r + "#")),
        }));
  const sel = useSelection(groups.flatMap((g) => g.items.map((p) => p.pull)));
  const byID = new Map((data || []).map((p) => [p.pull, p]));
  return (
    <>
      <Topbar crumbs={[t("nav.pulls")]}>
        <div className="seg">
          {tabs.map((s) => (
            <button
              key={s}
              className={(s === tab ? "on" : "") + (s !== "inbox" && s !== "open" ? " desktop-only" : "")}
              onClick={() => {
                setTab(s);
                navigate("/pulls?state=" + s, true);
              }}
            >
              {t(("pulls." + s) as any)}
            </button>
          ))}
        </div>
        <a className="icon-btn mobile-only" {...link("/releases")} aria-label={t("nav.releases")}>
          <Rocket size={16} />
        </a>
      </Topbar>
      <div className="scroll">
        {error && <div className="error" style={{ margin: 14 }}>{t("common.error", { why: error })}</div>}
        {!data && !error && <Skeleton />}
        {data && groups.length === 0 && (
          <Empty kind="pulls" title={tab === "inbox" ? t("pulls.cleared") : t("pulls.none")} desc={tab === "inbox" ? t("pulls.clearedHint") : t("pulls.noneHint")} />
        )}
        <div className="list">
          {groups.map((g) => (
            <div key={g.key}>
              <div className="group">
                {g.icon && <PullIcon state={g.icon} size={14} />}
                {g.title} <span className="n">{g.items.length}</span>
              </div>
              {g.items.map((p) => (
                <PullRow key={p.pull} p={p} sel={sel} />
              ))}
            </div>
          ))}
        </div>
      </div>
      <SelectionBar sel={sel}>
        <button
          className="btn"
          onClick={() => askAbout(sel.ids.map((id) => ({ kind: "pull", ref: id, title: byID.get(id)?.title || id })))}
        >
          <Orbit size={14} /> {t("strange.ask")}
        </button>
      </SelectionBar>
    </>
  );
}

// askAbout opens a new conversation with Strange with these attached.
export function askAbout(items: { kind: string; ref: string; title: string }[]) {
  navigate("/strange/new?ctx=" + encodeURIComponent(JSON.stringify(items)));
}
