import { useAuiState, type ToolCallMessagePartProps } from "@assistant-ui/react";
import { Bot, Check, ChevronRight, FileText, Globe, MessageCircleQuestionMark, Pencil, Plug, Search, SquareTerminal, Wrench, X } from "lucide-react";
import { useState, type PropsWithChildren, type ReactNode } from "react";
import { useData, type TaskLine } from "../api";
import { askTool, diffOf, kamarRef, mcpName, questionsOf, toolCounts, toolKind, toolSubject, turnOf, type Decided, type ToolKind, type Turn } from "../chat";
import { t, tn, type Key } from "../i18n";
import { usePhone } from "../pages/Settings";
import { link } from "../router";
import { toolItems } from "./ChatMenu";
import { contextMenu } from "./ContextMenu";
import { Markdown } from "./Markdown";
import { StatusIcon } from "./Status";

const icons: Record<ToolKind, typeof Wrench> = {
  command: SquareTerminal,
  read: FileText,
  edit: Pencil,
  search: Search,
  web: Globe,
  agent: Bot,
  kamar: Plug,
  mcp: Plug,
  other: Wrench,
};

function useTurn(): Turn | undefined {
  return useAuiState((s) => turnOf(s.message));
}

const seconds = (s: number) => (s < 10 ? s.toLocaleString(undefined, { maximumFractionDigits: 1 }) : String(Math.round(s))) + " s";

export function TextPart({ text }: { text: string }) {
  return <Markdown text={text} />;
}

export function ReasoningPart({ text }: { text: string }) {
  return (
    <div className="ch-thought">
      <Markdown text={text} />
    </div>
  );
}

// ReasoningGroup is what Claude thought, folded under how long it took.
export function ReasoningGroup({ startIndex, endIndex, children }: PropsWithChildren<{ startIndex: number; endIndex: number }>) {
  const [open, setOpen] = useState(false);
  const turn = useTurn();
  const live = useAuiState((s) => s.message.status?.type === "running" && s.message.parts.length - 1 === endIndex);
  const took = turn?.thought[startIndex];
  return (
    <div className={"ch-fold" + (open ? " open" : "")}>
      <button className="ch-fold-head" onClick={() => setOpen(!open)} aria-expanded={open}>
        <ChevronRight size={13} />
        {live ? t("chat.thinking") : took ? t("chat.thought", { n: took }) : t("chat.thoughtShort")}
      </button>
      {open && <div className="ch-fold-body">{children}</div>}
    </div>
  );
}

// ToolGroup is the tools Claude used one after another: a few show as they are, more fold under what they did, unless
// one of them changed something, which stays in sight.
export function ToolGroup({ startIndex, endIndex, children }: PropsWithChildren<{ startIndex: number; endIndex: number }>) {
  const names = useAuiState((s) =>
    s.message.parts
      .slice(startIndex, endIndex + 1)
      .map((p) => (p.type === "tool-call" ? p.toolName : ""))
      .join("\n"),
  );
  const running = useAuiState((s) => s.message.status?.type === "running" && s.message.parts.length - 1 === endIndex);
  const [open, setOpen] = useState<boolean | null>(null);
  const phone = usePhone();
  const tools = names.split("\n").filter(Boolean);
  if (phone)
    return (
      <ToolChips tools={tools} open={!!open} toggle={() => setOpen(!open)}>
        {children}
      </ToolChips>
    );
  if (tools.length < 3 || tools.some((n) => ["edit", "kamar", "agent"].includes(toolKind(n)))) return <>{children}</>;
  const shown = open ?? running;
  return (
    <div className={"ch-fold" + (shown ? " open" : "")}>
      <button className="ch-fold-head" onClick={() => setOpen(!shown)} aria-expanded={shown}>
        <ChevronRight size={13} />
        {summary(tools)}
      </button>
      {shown && <div className="ch-fold-body ch-tools">{children}</div>}
    </div>
  );
}

const kinds: ToolKind[] = ["command", "read", "edit", "search", "web", "agent", "kamar", "mcp", "other"];

// ToolChips is a run of tools on a phone: a chip for each kind of thing they did, which opens them all.
function ToolChips({ tools, open, toggle, children }: PropsWithChildren<{ tools: string[]; open: boolean; toggle: () => void }>) {
  const counts = toolCounts(tools);
  const kamar = tools.filter((n) => toolKind(n) === "kamar").map((n) => mcpName(n)!.tool);
  return (
    <div className={"ch-chips" + (open ? " open" : "")}>
      <div className="ch-chips-row">
        {kinds
          .filter((k) => counts[k])
          .map((k) => {
            const Icon = k === "kamar" ? null : icons[k];
            const label = k === "kamar" && new Set(kamar).size === 1 ? kamar[0] : tn(("chat.chip." + k) as Key, counts[k]!);
            return (
              <button key={k} className="ch-chip-btn" onClick={toggle} aria-expanded={open}>
                {Icon ? <Icon size={13} /> : <img src="/icon.svg" alt="" />}
                {label}
                <ChevronRight size={12} className="ch-chev" />
              </button>
            );
          })}
      </div>
      {open && <div className="ch-fold-body ch-tools">{children}</div>}
    </div>
  );
}

// summary says what a run of tools did, as "Ran 4 commands and read 3 files".
export function summary(tools: string[]): string {
  const counts = toolCounts(tools);
  const order: ToolKind[] = ["command", "read", "edit", "search", "web", "agent", "kamar", "mcp", "other"];
  const parts = order.filter((k) => counts[k]).map((k) => tn(("chat.did." + k) as Key, counts[k]!));
  if (parts.length === 0) return "";
  const said = parts.length === 1 ? parts[0] : parts.slice(0, -1).join(", ") + t("chat.and") + parts[parts.length - 1];
  return said[0].toUpperCase() + said.slice(1);
}

// ToolCard is a call to a tool, folded to its name and what it is about, open to its input and its result: a command
// and what it printed, an edit as its diff, a call to kamar as the task or pull request it is about.
export function ToolCard(props: ToolCallMessagePartProps) {
  const { toolName, toolCallId, args, result, isError, status } = props;
  const kind = toolKind(toolName);
  const turn = useTurn();
  const waiting = useAuiState((s) => !!turnOf(s.message)?.waiting && s.message.status?.type === "running");
  const [open, setOpen] = useState<boolean | null>(null);
  const phone = usePhone();
  const done = result !== undefined;
  const failed = !!isError;
  const running = !done && status.type === "running";
  const a = (args || {}) as Record<string, unknown>;
  const output = typeof result === "string" ? result : result === undefined ? "" : JSON.stringify(result, null, 2);
  const mcp = mcpName(toolName);
  const decided = turn?.decided[toolCallId];
  if (toolName === askTool) return done || decided ? <Asked args={a} decided={decided} failed={failed} /> : null;
  if (kind === "kamar" && mcp) {
    const ref = kamarRef(mcp.tool, a, result);
    if (ref.task || ref.pull) return <KamarCard tool={mcp.tool} task={ref.task} pull={ref.pull} failed={failed} />;
  }
  const diff = diffOf(toolName, a);
  const long = typeof a.command === "string" && (a.command.length > 90 || a.command.includes("\n"));
  const shown = open ?? (failed || (!phone && kind === "command" && (output !== "" || long)));
  const Icon = icons[kind];
  const subject = toolSubject(toolName, a);
  const took = turn?.took[toolCallId];
  const added = diff?.filter((l) => l.sign === "+").length || 0;
  const removed = diff?.filter((l) => l.sign === "-").length || 0;
  return (
    <div className={"ch-tool" + (shown ? " open" : "") + (failed ? " failed" : "")} {...contextMenu(toolItems(toolName, a, output), { touch: false })}>
      <button className="ch-tool-head" onClick={() => setOpen(!shown)} aria-expanded={shown}>
        <ChevronRight size={13} className="ch-chev" />
        <Icon size={14} />
        <b>{mcp ? mcp.server + " · " + mcp.tool : toolLabel(toolName)}</b>
        <span className="ch-tool-sub">{subject}</span>
        <span className="ch-tool-end">
          {decided && <span className={"ch-decided" + (decided.decision === "deny" ? " denied" : "")}>{decidedText(decided)}</span>}
          {diff && (
            <span className="ch-diffstat">
              <span className="add">+{added}</span> <span className="del">−{removed}</span>
            </span>
          )}
          {took !== undefined && took >= 0.05 && <span>{seconds(took)}</span>}
          {failed ? <X size={14} className="ch-bad" /> : done ? <Check size={14} className="ch-ok" /> : running && !waiting ? <span className="ch-spin" /> : null}
        </span>
      </button>
      {shown && (
        <div className="ch-tool-body">
          {kind === "command" && long && <pre className="ch-cmd">{a.command as string}</pre>}
          {diff ? (
            <pre className="ch-diff">
              {diff.slice(0, 400).map((l, i) => (
                <div key={i} className={l.sign === "+" ? "add" : "del"}>
                  <span>{l.sign}</span>
                  {l.text || " "}
                </div>
              ))}
            </pre>
          ) : (
            kind !== "command" && Object.keys(a).length > 0 && <pre className="ch-args">{JSON.stringify(a, null, 2)}</pre>
          )}
          {output && kind !== "edit" && <pre className={"ch-out" + (failed ? " failed" : "")}>{output}</pre>}
          {output && kind === "edit" && failed && <pre className="ch-out failed">{output}</pre>}
        </div>
      )}
    </div>
  );
}

function toolLabel(name: string): string {
  return name === "Task" || name === "Agent" ? t("chat.subagent") : name;
}

const kamarVerbs: Record<string, Key> = {
  add_task: "chat.kamar.add_task",
  start_task: "chat.kamar.start_task",
  set_machine: "chat.kamar.set_machine",
  cancel_task: "chat.kamar.cancel_task",
  answer_task: "chat.kamar.answer_task",
  publish_task: "chat.kamar.publish_task",
};

// KamarCard is a call to one of kamar's tools as the task or the pull request it is about.
function KamarCard({ tool, task, pull, failed }: { tool: string; task?: string; pull?: string; failed: boolean }) {
  const { data } = useData<TaskLine>(task ? "/tasks/" + task : null);
  const verb = kamarVerbs[tool] ? t(kamarVerbs[tool]) : pull ? t("chat.kamar.pull") : t("chat.kamar.task");
  const to = task ? "/tasks/" + task : pull!;
  return (
    <div className={"ch-kamar" + (failed ? " failed" : "")}>
      <div className="ch-kamar-head">
        <img src="/icon.svg" alt="" />
        <b>kamar</b> · {verb}
      </div>
      <a className="ch-kamar-body" {...link(to)}>
        {data ? <StatusIcon state={data.state} /> : <span className="ch-kamar-dot" />}
        <span className="ch-kamar-text">
          <b>{data?.task.split("\n")[0] || (task ? task : pull)}</b>
          {data && (
            <span>
              {task} · {data.repo}
              {data.machine ? " · " + data.machine : ""}
            </span>
          )}
        </span>
        <span className="ch-kamar-open">{t("chat.open")}</span>
      </a>
    </div>
  );
}

// Asked is a question Claude asked with AskUserQuestion, once it is answered: each question with what the user said.
function Asked({ args, decided, failed }: { args: Record<string, unknown>; decided?: Decided; failed: boolean }) {
  const qs = questionsOf(args);
  if (!qs.length) return null;
  const declined = decided?.decision === "deny" || (!decided && failed);
  return (
    <div className="ch-asked">
      {qs.map((q) => {
        const a = decided?.answers?.[q.question];
        const name = q.options.find((o) => o.label === a)?.name || a;
        return (
          <div key={q.question} className="ch-asked-row">
            <MessageCircleQuestionMark size={14} />
            <span className="ch-asked-q">{q.question}</span>
            {name ? <b className="ch-asked-a">{name}</b> : declined ? <span className="ch-asked-a faint">{t("chat.ask.declined")}</span> : null}
          </div>
        );
      })}
    </div>
  );
}

// decidedText is how the user answered a permission, as a tool's card says it.
function decidedText(d: Decided): string {
  if (d.decision === "allow_always") return t("chat.perm.allowedAlways");
  if (d.decision === "deny") return d.text ? t("chat.perm.deniedSaying", { text: d.text }) : t("chat.perm.denied");
  return t("chat.perm.allowed");
}

export function Notices({ turn }: { turn: Turn }): ReactNode {
  return turn.notices.map((n, i) => (
    <div key={i} className="ch-notice">
      {noticeText(n.code, n.text)}
    </div>
  ));
}

function noticeText(code?: string, text?: string): string {
  switch (code) {
    case "ended":
      return t("chat.notice.ended") + (text ? ": " + text : "");
    case "restarted":
      return t("chat.notice.restarted");
    case "not_started":
      return t("chat.notice.notStarted") + (text ? ": " + text : "");
    case "lost":
      return t("chat.notice.lost", { machine: text || "" });
    case "no_files":
      return t("chat.notice.noFiles", { files: text || "" });
  }
  return text || "";
}
