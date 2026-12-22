import { ExternalLink, LayoutGrid, Link2 } from "lucide-react";
import { toast } from "~/components/Toast";
import { Ago } from "~/components/work/Ago";
import { Chip } from "~/components/work/Chip";
import { contextMenu } from "~/components/work/ContextMenu";
import { Diffstat } from "~/components/work/Diffstat";
import { copyLink } from "~/components/work/Menu";
import { Avatar } from "~/components/work/People";
import { BriefGlyph, OverlapGlyph, PullIcon, RiskGlyph } from "~/components/work/Status";
import type { PullLine } from "~/data/work";
import { t, tn } from "~/i18n";
import { listRow } from "~/lib/listKeys";
import { link, navigate } from "~/router";
import { plain } from "~/work/fold";
import { hoursSince } from "~/work/format";
import { turnText } from "~/work/pull";
import { pullPath } from "~/work/review";

const highRisks = (p: PullLine) => p.brief?.high_risks?.length || 0;

// needsLook says whether a pull request asks for a closer look before merging: a high risk, files shared with
// another, or a brief that failed or is out of date.
export function needsLook(p: PullLine): boolean {
  return highRisks(p) > 0 || !!p.overlaps_with?.length || p.brief_status === "stale" || p.brief_status === "failed";
}

// PullItems are what a pull request can do, on a right click on it.
function PullItems({ p, close }: { p: PullLine; close: () => void }) {
  const page = pullPath(p.pull);
  const go = (to: string) => () => {
    close();
    navigate(to);
  };
  return (
    <>
      <button onClick={go(page)} role="menuitem">
        <ExternalLink size={13} /> {t("ctx.open")}
      </button>
      <a href={p.url} onClick={close} rel="noreferrer" role="menuitem" target="_blank">
        <ExternalLink size={13} /> {t("ctx.onGitHub")}
      </a>
      {p.task && (
        <button onClick={go("/tasks/" + p.task)} role="menuitem">
          <LayoutGrid size={13} /> {t("ctx.seeTask")}
        </button>
      )}
      <div className="mx-2 my-1 h-px bg-border" />
      <button
        onClick={() => {
          close();
          copyLink(page, () => toast(t("common.linkCopied")));
        }}
        role="menuitem"
      >
        <Link2 size={13} /> {t("common.copyLink")}
      </button>
    </>
  );
}

// PullRow is a pull request in a list: what it is, its brief in a line, what to mind, how big, whose and how old;
// the age turns amber after a day waiting and red after three.
export function PullRow({ p }: { p: PullLine }) {
  const age = p.state === "open" || p.state === "draft" ? hoursSince(p.created) : 0;
  return (
    <a
      className="flex min-h-10 scroll-mt-9 items-start gap-3 px-5 py-2.5 outline-none hover:bg-accent/60 focus-visible:bg-accent max-md:min-h-12 max-md:px-4"
      {...listRow}
      {...link(pullPath(p.pull))}
      {...contextMenu((close) => <PullItems close={close} p={p} />)}
    >
      <span className="mt-0.5">
        <PullIcon size={14} state={p.state} />
      </span>
      <span className="mt-0.5 w-11 flex-none text-muted-foreground text-xs tabular-nums max-md:hidden">#{p.pull.split("#")[1]}</span>
      <div className="min-w-0 flex-1">
        <div className="truncate font-medium max-md:line-clamp-2 max-md:whitespace-normal">{p.title}</div>
        <div className="mt-px truncate text-muted-foreground text-xs">
          <span className="tabular-nums md:hidden">#{p.pull.split("#")[1]} · </span>
          {(p.brief?.summary && plain(p.brief.summary)) || (p.brief_status === "none" ? t("pulls.brief.none") : p.pull)}
        </div>
      </div>
      <div className="mt-0.5 flex flex-none items-center gap-2.5">
        {!!p.brief?.new_risks && (
          <span className="max-md:hidden">
            <Chip title={tn("pull.newRisks", p.brief.new_risks)} tone="blue">
              {t("pull.new")}
            </Chip>
          </span>
        )}
        {p.waits_turn && <Chip title={turnText(p.waits_turn)}>{t("pull.turn.short", { n: p.waits_turn.behind })}</Chip>}
        {highRisks(p) > 0 && <RiskGlyph count={highRisks(p)} level="high" title={p.brief?.high_risks?.join("\n")} />}
        {!!p.overlaps_with?.length && <OverlapGlyph with={p.overlaps_with} />}
        <BriefGlyph status={p.brief_status} />
        <Diffstat add={p.additions} className="max-md:hidden" del={p.deletions} />
        <Avatar agent={!!p.task} name={p.author} />
        <Ago at={p.merged || p.created} className={age > 72 ? "text-destructive-foreground" : age > 24 ? "text-warning-foreground" : ""} />
      </div>
    </a>
  );
}
