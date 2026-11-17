import { ExternalLink, LayoutGrid, Link2 } from "lucide-react";
import type { PullLine } from "../api";
import { hoursSince } from "../format";
import { t, tn } from "../i18n";
import { link, navigate } from "../router";
import { Ago } from "./Ago";
import { contextMenu } from "./ContextMenu";
import { copyLink } from "./Menu";
import { Orbit } from "./Orbit";
import { toast } from "./Toast";
import { Diffstat } from "./Diffstat";
import { Avatar } from "./People";
import { Pick, type Selection } from "./Selection";
import { BriefGlyph, OverlapGlyph, PullIcon, RiskGlyph } from "./Status";

export function highRisks(p: PullLine): number {
  return p.brief?.high_risks?.length || 0;
}

// needsLook says whether a pull request asks for a closer look before merging: a high risk, files shared with
// another, or a brief that is missing, failed or out of date.
export function needsLook(p: PullLine): boolean {
  return highRisks(p) > 0 || !!p.overlaps_with?.length || p.brief_status === "stale" || p.brief_status === "failed";
}

// PullItems are what a pull request can do, on a right click on it wherever it is listed.
export function PullItems({ p, close }: { p: PullLine; close: () => void }) {
  const page = "/pulls/" + p.pull.replace("#", "/");
  return (
    <>
      <button role="menuitem" onClick={() => { close(); navigate(page); }}>
        <ExternalLink size={13} /> {t("ctx.open")}
      </button>
      <a role="menuitem" className="menu-link" href={p.url} target="_blank" rel="noreferrer" onClick={close}>
        <ExternalLink size={13} /> {t("ctx.onGitHub")}
      </a>
      {p.task && (
        <button role="menuitem" onClick={() => { close(); navigate("/tasks/" + p.task); }}>
          <LayoutGrid size={13} /> {t("ctx.seeTask")}
        </button>
      )}
      <button
        role="menuitem"
        onClick={() => {
          close();
          navigate("/strange/new?ctx=" + encodeURIComponent(JSON.stringify([{ kind: "pull", ref: p.pull, title: p.title }])));
        }}
      >
        <Orbit size={13} /> {t("strange.ask")}
      </button>
      <div className="menu-sep" />
      <button role="menuitem" onClick={() => { close(); copyLink(page, () => toast(t("common.linkCopied"))); }}>
        <Link2 size={13} /> {t("common.copyLink")}
      </button>
    </>
  );
}

// PullRow is a pull request in a list: what it is, its brief in a line, what to mind, how big, whose and how old;
// the age turns amber after a day waiting and red after three.
export function PullRow({ p, verb, sel }: { p: PullLine; verb?: string; sel?: Selection }) {
  const waiting = p.state === "open" || p.state === "draft";
  const age = hoursSince(p.created);
  const late = waiting && age > 72 ? " late" : waiting && age > 24 ? " warn" : "";
  return (
    <a
      className={"row tall" + (sel?.has(p.pull) ? " selected" : "")}
      {...link("/pulls/" + p.pull.replace("#", "/"))}
      {...contextMenu((close) => <PullItems p={p} close={close} />)}
    >
      {verb && <span className="verb hot lead">{verb}</span>}
      <Pick id={p.pull} sel={sel}>
        <PullIcon state={p.state} size={14} />
      </Pick>
      <span className="id">#{p.pull.split("#")[1]}</span>
      <div className="lines">
        <div className="title">{p.title}</div>
        <div className="sub">{p.brief?.summary || (p.brief_status === "none" ? t("pulls.brief.none") : p.pull)}</div>
      </div>
      <div className="end">
        {!!p.brief?.new_risks && (
          <span className="tag tint blue" title={tn("pull.newRisks", p.brief.new_risks)}>
            {t("pull.new")}
          </span>
        )}
        {highRisks(p) > 0 && <RiskGlyph level="high" count={highRisks(p)} title={p.brief?.high_risks?.join("\n")} />}
        {p.overlaps_with?.length ? <OverlapGlyph with={p.overlaps_with} /> : null}
        <BriefGlyph status={p.brief_status} />
        <Diffstat add={p.additions} del={p.deletions} />
        <Avatar name={p.author} agent={!!p.task} />
        <Ago at={p.merged || p.created} className={late.trim()} />
      </div>
    </a>
  );
}
