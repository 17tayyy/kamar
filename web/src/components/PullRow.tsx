import type { PullLine } from "../api";
import { ago, hoursSince } from "../format";
import { t, tn } from "../i18n";
import { link } from "../router";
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

// PullRow is a pull request in a list: what it is, its brief in a line, what to mind, how big, whose and how old;
// the age turns amber after a day waiting and red after three.
export function PullRow({ p, verb, sel }: { p: PullLine; verb?: string; sel?: Selection }) {
  const waiting = p.state === "open" || p.state === "draft";
  const age = hoursSince(p.created);
  const late = waiting && age > 72 ? " late" : waiting && age > 24 ? " warn" : "";
  return (
    <a className={"row tall" + (sel?.has(p.pull) ? " selected" : "")} {...link("/pulls/" + p.pull.replace("#", "/"))}>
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
        <span className={"date" + late}>{ago(p.merged || p.created)}</span>
      </div>
    </a>
  );
}
