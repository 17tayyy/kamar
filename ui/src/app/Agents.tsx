import { ChevronRight, FileText, FlaskConical, GraduationCap, Hammer, ListChecks, ScanEye, StickyNote, type LucideIcon } from "lucide-react";
import { useEffect, useRef, type MouseEvent } from "react";
import { flushSync } from "react-dom";
import { modelName } from "~/components/chat/ModelPicker";
import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import type { FrameData } from "~/data/frame";
import { idOf, isRow } from "~/data/history";
import { followed, performanceAddress, viewOf, type AgentName, type AgentRow, type AgentWork, type Did, type DidWhat, type Performance } from "~/data/performance";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useAddress, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { usd } from "~/work/format";
import { usePhone } from "~/work/phone";
import { BoardMenu } from "./BoardMenu";
import { Mark } from "./History";
import { standingOfKind } from "./historyView";
import { box, focus, heading } from "./look";
import { actionsOfTop, unfoldAgent } from "./performanceView";
import { choiceName } from "./SettingsFields";
import { settingsLink } from "./settingsNav";
import { pullStanding, StateIcon } from "./StateIcon";

type Says = Exclude<DidWhat, "asked" | "reviewed">;
type Counted = "works" | Exclude<DidWhat, "asked" | "approved" | "minors" | "invalid">;

// Each agent's icon, its three figures, and what its line and those of its works say it did, in their order.
const looks: Record<AgentName, { icon: LucideIcon; figures: Counted[]; says: Says[] }> = {
  plan: { icon: ListChecks, figures: ["works", "ready", "waited"], says: ["ready", "waited", "invalid"] },
  task: { icon: Hammer, figures: ["works", "rounds", "extra"], says: ["rounds", "extra"] },
  trial: { icon: FlaskConical, figures: ["works", "tried", "not_run"], says: ["tried", "not_run"] },
  reviewer: { icon: ScanEye, figures: ["reviewed", "sent_back", "no_verdict"], says: ["approved", "minors", "sent_back", "no_verdict"] },
  learn: { icon: GraduationCap, figures: ["described", "proposed", "nothing"], says: ["described", "proposed", "nothing"] },
  notes: { icon: StickyNote, figures: ["kept", "dropped", "waiting"], says: ["kept", "dropped", "waiting"] },
  briefs: { icon: FileText, figures: ["open", "fresh", "overlap"], says: ["fresh", "overlap"] },
};

const saysOf = (agent: AgentName, did: Did = {}) =>
  looks[agent].says
    .filter((what) => did[what])
    .map((what) => tn(`perf.agent.did.${what}`, did[what]!))
    .join(", ");

// lineOf is what an agent did in the week, in few words. What it did only in cancelled work costs, and does not count.
function lineOf({ agent, works, did, cost_usd: cost }: AgentRow): string {
  if (agent === "briefs") return did.open ? [tn("perf.agent.did.open", did.open), saysOf(agent, did)].filter(Boolean).join(" · ") : t("perf.agent.noPulls");
  if (!works) return t(cost ? "perf.agent.cancelled" : "perf.agent.none");
  return [tn("perf.agent.works", works), saysOf(agent, did)].filter(Boolean).join(" · ");
}

function Latest({ agent, work: w, open, frame }: { agent: AgentName; work: AgentWork; open: boolean; frame: FrameData }) {
  const phone = usePhone();
  const view = viewOf(useAddress());
  const own = w.brief ? t(`perf.agent.brief.${w.brief}`) : saysOf(agent, w.did);
  const mark = <Mark frame={frame} name={w.project} />;
  return (
    <a
      aria-current={open || undefined}
      className={cn(
        "flex min-h-10 w-full min-w-0 items-center gap-2.5 border-app-line border-b px-3.5 py-1.75 text-start last:border-b-0 hover:bg-app-hov aria-[current=true]:bg-app-sel phone:min-h-13 phone:items-start phone:px-3.25 phone:py-2.75",
        focus,
        "focus-visible:-outline-offset-2",
      )}
      data-row={w.key}
      {...link(performanceAddress(view, idOf(w), agent))}
      {...contextMenu(() => <BoardMenu actions={actionsOfTop(w)} close={closeMenu} />)}
    >
      <span className="grid shrink-0 phone:mt-1">
        <StateIcon standing={w.kind ? standingOfKind(w.kind) : pullStanding({ state: "open", task: w.task, own: w.mine })} />
      </span>
      <span className="flex min-w-0 flex-1 items-center gap-3 @max-[760px]:flex-col @max-[760px]:items-stretch @max-[760px]:gap-0.5">
        <span className="min-w-0 flex-1 truncate font-medium phone:line-clamp-2 phone:whitespace-normal phone:text-app-touch" data-title="">
          {unmarked(w.title)}
        </span>
        <span className="flex min-w-0 max-w-[58%] shrink-0 items-center gap-1.5 text-app-mut text-app-sm tabular-nums @max-[760px]:max-w-none" data-own="">
          {phone && mark}
          <span className="min-w-0 truncate" title={own}>
            {own}
          </span>
        </span>
      </span>
      {!phone && mark}
    </a>
  );
}

const note = "text-app-mut text-app-sm";

function Inside({ row: { agent, works, did, model, effort, latest }, data, frame }: { row: AgentRow; data: Performance; frame: FrameData }) {
  const work = useQuery("work");
  const here = followed(data, useAddress()).from === agent;
  const level = effort && choiceName(`agents.${agent}.effort`, effort);
  return (
    <div className="border-app-line border-t bg-app-soft" data-agent-inside={agent} id={`agent-${agent}`}>
      <dl className="grid grid-cols-3 gap-3 px-3.5 pt-3 phone:px-3.25">
        {looks[agent].figures.map((what) => (
          <div className="flex min-w-0 flex-col-reverse justify-end" data-figure={what} key={what}>
            <dt className={note}>{t(`perf.agent.figure.${what}`)}</dt>
            <dd className="font-semibold text-[15px] tabular-nums">{what === "works" ? works : (did[what] ?? 0)}</dd>
          </div>
        ))}
      </dl>
      <div className="border-app-line border-b px-3.5 py-3 phone:px-3.25">
        <p className="text-app-fg2" data-may="">
          {t(`perf.agent.may.${agent}`)}
        </p>
        <a
          className={cn("mt-1 inline-flex items-center gap-1 font-medium text-app-mut text-app-sm hover:text-app-fg phone:min-h-app-touch [&>svg]:size-3.5", focus)}
          data-model=""
          {...settingsLink("agents", `agents-${agent}-model`)}
        >
          {t("perf.agent.runs", { with: [model ? modelName(model) : t("model.default"), level].filter(Boolean).join(" · ") })}
          <ChevronRight aria-hidden="true" />
        </a>
        {agent === "briefs" && <p className={note}>{t("perf.agent.noCost")}</p>}
      </div>
      {latest.length ? (
        <>
          <h4 className={cn(note, "px-3.5 pt-2.5 pb-1 font-medium phone:px-3.25")}>{t(agent === "briefs" ? "perf.agent.latestPulls" : "perf.agent.latest")}</h4>
          {latest.map((w) => (
            <Latest agent={agent} frame={frame} key={w.key} open={here && isRow(w, work)} work={w} />
          ))}
        </>
      ) : (
        <p className={cn(note, "px-3.5 py-3 phone:px-3.25")} data-none="">
          {t(agent === "briefs" ? "perf.agent.noPulls" : "perf.agent.none")}
        </p>
      )}
    </div>
  );
}

// press unfolds an agent, or folds it, and leaves its button where it was as the one over it folds.
function press(e: MouseEvent<HTMLElement>, agent?: AgentName) {
  const button = e.currentTarget;
  const { top } = button.getBoundingClientRect();
  flushSync(() => unfoldAgent(agent));
  const page = button.closest("[data-performance]");
  if (page) page.scrollTop += button.getBoundingClientRect().top - top;
}

function Row({ row: r, data, frame }: { row: AgentRow; data: Performance; frame: FrameData }) {
  const open = viewOf(useAddress()).agent === r.agent;
  const Icon = looks[r.agent].icon;
  return (
    <section className="border-app-line border-b last:border-b-0" data-agent={r.agent}>
      <div className="flex min-h-9.5 items-center gap-2.25 px-3.5 py-1.75 phone:px-3.25 phone:py-2.75">
        <Icon aria-hidden="true" className="size-3.5 shrink-0 text-app-mut" />
        <div className="min-w-0 flex-1">
          <h3 className="font-medium phone:text-app-touch" id={`agent-${r.agent}-name`}>
            {t(`perf.agent.${r.agent}`)}
          </h3>
          <p className="break-words text-app-mut text-app-xs phone:text-app" data-did="">
            {lineOf(r)}
          </p>
        </div>
        <span className="shrink-0 text-end text-app-sm tabular-nums" data-cost="">
          {usd(r.cost_usd)}
        </span>
        <button
          aria-controls={open ? `agent-${r.agent}` : undefined}
          aria-describedby={`agent-${r.agent}-name`}
          aria-expanded={open}
          // As wide with either word, or the text beside it would wrap anew as the row unfolds.
          className={cn(
            "h-6.75 min-w-16 shrink-0 cursor-pointer whitespace-nowrap rounded-app-row border border-app-line bg-app-card px-2.25 font-medium text-app-sm shadow-app hover:bg-app-hov phone:h-app-touch phone:min-w-18 phone:px-3",
            focus,
          )}
          data-unfold=""
          onClick={(e) => press(e, open ? undefined : r.agent)}
          type="button"
        >
          {t(open ? "perf.slow.close" : "perf.agent.see")}
        </button>
      </div>
      {open && <Inside data={data} frame={frame} row={r} />}
    </section>
  );
}

// Agents is what each of kamar's agents did in the week and what it cost. One that did nothing says so.
export function Agents({ rows, data, frame }: { rows: AgentRow[]; data: Performance; frame: FrameData }) {
  const all = useRef<HTMLElement>(null);
  const { agent } = viewOf(useAddress());
  // An address that opens an agent shows it, as it is under what the page starts with. One unfolded by hand is in sight.
  const first = useRef(agent);
  useEffect(() => {
    if (first.current) all.current?.querySelector(`[data-agent="${first.current}"]`)?.scrollIntoView?.({ block: "start" });
  }, []);
  return (
    <section data-agents="" ref={all}>
      <h2 className={heading}>{t("perf.agents")}</h2>
      <div className={box}>
        {rows.map((r) => (
          <Row data={data} frame={frame} key={r.agent} row={r} />
        ))}
      </div>
    </section>
  );
}
