import { ArrowUpRight, Copy, MessageCircle, Monitor, Pencil, Plus, RotateCcw, TriangleAlert } from "lucide-react";
import { useState } from "react";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { contextMenu } from "~/components/work/ContextMenu";
import { Failure, Hint, Input } from "~/components/work/Form";
import { MachinePicker } from "~/components/work/MachinePicker";
import { Box, Kept, Row, Section } from "~/components/work/SetField";
import { Skeleton } from "~/components/work/Skeleton";
import { act } from "~/data/act";
import { api, useData } from "~/data/api";
import type { Accounts, Machine, MemoryState, Settings } from "~/data/work";
import { t, tn } from "~/i18n";
import { desktop } from "~/lib/desktop";
import { cn } from "~/lib/utils";
import { ago, at } from "~/work/format";
import { anchor } from "~/work/options";
import { AccountsOf } from "./Accounts";
import { PauseForm, resume } from "./PauseComputer";
import { Advanced, Opt } from "./Opt";
import { Places } from "./Places";
import { onSettings } from "./save";
import { ThisComputer } from "./ThisComputer";

// memoryOK says whether v is an amount of memory kamar takes, such as 10G or 512M: at least 512M.
function memoryOK(v: string): boolean {
  const m = /^(\d+(?:\.\d+)?)\s*([KMGT]?)B?$/i.exec(v.trim());
  if (!m) return false;
  return Number(m[1]) * 1024 ** " KMGT".indexOf((m[2] || " ").toUpperCase()) >= 512 * 1024 ** 2;
}

export function Command({ text }: { text: string }) {
  return (
    <div className="mt-2 flex items-start gap-1 rounded-lg bg-muted py-1.5 ps-3 pe-1.5">
      <code className="wrap-anywhere min-w-0 flex-1 py-0.5 font-mono text-foreground text-xs leading-5">{text}</code>
      <Button
        aria-label={t("common.copy")}
        onClick={() =>
          navigator.clipboard?.writeText(text).then(
            () => toast(t("common.copied")),
            () => {},
          )
        }
        size="icon-sm"
        title={t("common.copy")}
        variant="ghost-muted"
      >
        <Copy />
      </Button>
    </div>
  );
}

// MemoryProblem says why the tasks of a computer, or of kamar's server, run with no memory limit, and how to fix it.
function MemoryProblem({ m, who }: { m: MemoryState; who: string }) {
  const p = m.problem;
  if (!p) return null;
  const command = p.kind === "manager" ? "sudo loginctl enable-linger " + (p.user || "$USER") : p.kind === "systemd" ? "systemctl --user status kamar.slice" : "";
  return (
    <div className="mt-2.5 flex gap-2 rounded-lg bg-warning/8 px-3 py-2.5 text-xs leading-normal" role="note">
      <TriangleAlert className="mt-0.5 size-3.5 shrink-0 text-warning-foreground" />
      <div className="min-w-0 flex-1">
        <p className="font-medium">{t(`mem.problem.${p.kind}`, { who, limit: m.limit || "" })}</p>
        <p className="text-muted-foreground">{t(`mem.fix.${p.kind}`)}</p>
        {command && <Command text={command} />}
        {p.detail && <p className="wrap-anywhere mt-1.5 font-mono text-muted-foreground">{p.detail}</p>}
      </div>
    </div>
  );
}

function stateOf(m: Machine): string {
  const when = m.seen ? ago(m.seen) : "";
  const limit = m.memory?.limit;
  return [
    m.paused && (m.paused.until ? t("where.pausedUntil", { when: at(m.paused.until) }) : t("where.paused")),
    m.updating ? t("where.updating") : m.slots === 0 ? t("where.noTasks", { when }) : m.online ? t("where.on", { slots: m.slots }) : t("where.offSince", { when }),
    m.running > 0 && tn("where.running", m.running),
    m.waiting > 0 && tn("where.waiting", m.waiting),
    m.memory && (limit ? t("mem.limit", { limit }) : t("mem.none")),
  ]
    .filter(Boolean)
    .join(" · ");
}

// ChatsOf says which Claude account the conversations of a computer run with, and leads to the web at /, where it is
// connected or changed.
function ChatsOf({ a }: { a: NonNullable<Machine["chats"]> }) {
  const now = !a.folder ? t("acct.same") : a.signed_in ? t("acct.as", { who: a.email || t("acct.someone") }) : a.problem ? t("acct.broken") : t("acct.nobody");
  return (
    <div className="mt-2 flex items-center gap-2 text-muted-foreground text-xs" data-chat-account="">
      <MessageCircle className="size-3.5 shrink-0" />
      <span className="min-w-0 flex-1">
        {now}
        {a.folder && <span className="ms-1.5 font-mono">{a.folder}</span>}
      </span>
      <Button render={<a href="/settings/computers" />} size="sm" title={t("web.open")} variant="outline">
        {t(a.signed_in && a.folder ? "acct.change" : "acct.connect")}
        <ArrowUpRight />
      </Button>
    </div>
  );
}

// Computer is one of the user's computers: whether it is on, what it runs, how its tasks are held to a memory limit,
// and, for one that runs tasks, how many at once and their memory to change, which it takes with no restart.
function Computer({ m }: { m: Machine }) {
  const [editing, setEditing] = useState(false);
  const [pausing, setPausing] = useState(false);
  const [slots, setSlots] = useState("");
  const [memory, setMemory] = useState("");
  const [busy, setBusy] = useState(false);
  const runs = m.worker || m.slots > 0 || !!m.settings;
  const n = Number(slots);
  const ok = Number.isInteger(n) && n >= 1 && n <= 32 && (memory.trim() === "" || memoryOK(memory));
  function edit() {
    setSlots(String(m.settings?.slots || m.slots || 1));
    setMemory(m.settings ? m.settings.memory : m.memory?.limit || "");
    setEditing(true);
  }
  async function send(path: string, body: object, says: string) {
    setBusy(true);
    if (await act(() => api(path, body))) {
      toast(says);
      setEditing(false);
    }
    setBusy(false);
  }
  const store = () => send("/machines/settings", { name: m.name, slots: n, memory: memory.trim() }, t("mem.saved", { name: m.name }));
  const forget = () => send("/machines/settings/forget", { name: m.name }, t("mem.forgotten", { name: m.name }));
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
        runs &&
        !editing &&
        !pausing && (
          <div className="flex gap-1.5">
            <Button onClick={() => (m.paused ? resume(m.name) : setPausing(true))} variant="outline">
              {t(m.paused ? "pause.resume" : "pause.pause")}
            </Button>
            <Button onClick={edit} variant="outline">
              {t("mem.edit")}
            </Button>
          </div>
        )
      }
      icon={<Monitor />}
      sub={stateOf(m)}
      title={
        <>
          <span className="truncate">{m.name}</span>
          <span
            aria-label={t(m.online ? "mem.online" : "computers.offline")}
            className={cn("size-1.75 shrink-0 rounded-full", m.online ? "bg-success" : "bg-muted-foreground/50")}
            role="img"
          />
        </>
      }
      {...contextMenu(
        runs
          ? (close) => (
              <>
                <button {...item(close, edit)}>
                  <Pencil size={13} /> {t("mem.editMenu")}
                </button>
                {m.settings && (
                  <button {...item(close, forget)}>
                    <RotateCcw size={13} /> {t("mem.forget")}
                  </button>
                )}
              </>
            )
          : null,
      )}
    >
      {m.memory && <MemoryProblem m={m.memory} who={m.name} />}
      {runs && m.accounts && (m.accounts.takes || m.accounts.known.length > 0) ? (
        <AccountsOf a={m.accounts} name={m.name} online={m.online} who={m.name} />
      ) : (
        runs && m.chats && <ChatsOf a={m.chats} />
      )}
      {pausing && <PauseForm name={m.name} onClose={() => setPausing(false)} />}
      {editing && (
        <form
          className="mt-3 flex flex-col gap-2.5"
          onSubmit={(e) => {
            e.preventDefault();
            if (ok && !busy) store();
          }}
        >
          <div className="flex flex-wrap items-end gap-3 [&>label]:flex [&>label]:flex-col [&>label]:gap-1 [&>label]:text-muted-foreground [&>label]:text-xs">
            <label>
              {t("mem.slots")}
              <Input autoFocus className="w-28" max={32} min={1} onChange={(e) => setSlots(e.target.value)} type="number" value={slots} />
            </label>
            <label>
              {t("mem.memory")}
              <Input className="w-36 font-mono" onChange={(e) => setMemory(e.target.value)} placeholder={t("mem.noLimit")} value={memory} />
            </label>
            <div className="flex flex-wrap gap-1.5">
              <Button disabled={busy || !ok} type="submit">
                {t("mem.save")}
              </Button>
              <Button onClick={() => setEditing(false)} variant="ghost-muted">
                {t("mem.cancel")}
              </Button>
              {m.settings && (
                <Button disabled={busy} onClick={forget} variant="ghost-muted">
                  {t("mem.forget")}
                </Button>
              )}
            </div>
          </div>
          <Hint>{t("mem.formNote")}</Hint>
        </form>
      )}
    </Row>
  );
}

// Connect gives the command that connects another computer of the user's, to paste in its terminal: it installs kamar
// there, connects it and brings kamar's plugin for Claude Code.
function Connect() {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [made, setMade] = useState<{ command: string; access?: boolean }>();
  async function create() {
    if (!name.trim() || busy) return;
    setBusy(true);
    await act(async () => setMade(await api<{ command: string; access?: boolean }>("/machines/join", { name: name.trim() })));
    setBusy(false);
  }
  return (
    <Row
      end={
        !open && (
          <Button onClick={() => setOpen(true)} variant="outline">
            {t("where.connectStart")}
          </Button>
        )
      }
      icon={<Plus />}
      sub={t("where.connectOtherDesc")}
      title={t("where.connectOther")}
    >
      {open && !made && (
        <form
          className="mt-3 flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            create();
          }}
        >
          <Input aria-label={t("where.connectName")} autoFocus className="max-w-72" onChange={(e) => setName(e.target.value)} placeholder={t("where.connectName")} value={name} />
          <Button disabled={busy || !name.trim()} type="submit">
            {t("where.connectCreate")}
          </Button>
        </form>
      )}
      {made && (
        <>
          <Command text={made.command} />
          <p className="mt-1.5 text-muted-foreground text-xs leading-normal">{t(made.access ? "where.connectNoteAccess" : "where.connectNote")}</p>
        </>
      )}
    </Row>
  );
}

// Computers are the user's computers that run tasks for kamar, and where new tasks go: kamar's server, which is always
// on, or one of them, which runs them while it is on. Each lists its Claude accounts, which its tasks and chats run
// with; connecting the account of the conversations of one whose kamar is older is still in the web at /.
export function Computers({ s }: { s: Settings }) {
  const { data, error } = useData<Machine[]>("/machines");
  const { data: server } = useData<{ memory: MemoryState; accounts?: Accounts }>("/machines/server");
  const save = (change: Partial<Settings>, body: object = change) => void act(() => api("/settings", body), { change: onSettings((x) => ({ ...x, ...change })) });
  const whole = (lo: number, hi: number, set: (n: number) => void) => (v: string) => {
    if (v.trim() && !Number.isNaN(Number(v))) set(Math.min(Math.max(Math.round(Number(v)), lo), hi));
  };
  return (
    <Section desc={t("where.computersDesc")} title={t("where.computers")}>
      <Box className="mb-3 overflow-visible">
        <Opt k="machine">
          <div className="w-56">
            <MachinePicker align="right" onChange={(machine) => save({ machine }, { machine: machine || "server" })} value={s.machine} />
          </div>
        </Opt>
        <Opt k="memory">
          <Kept
            aria-label={t("mem.memory")}
            className="w-28 font-mono"
            ok={(v) => v.trim() === "" || memoryOK(v)}
            onKeep={(v) => save({ memory: v.trim() })}
            placeholder="4G"
            value={s.memory || ""}
          />
        </Opt>
        {server?.memory.problem && (
          <div className="px-4 pb-3.5">
            <MemoryProblem m={server.memory} who={t("mem.theServer")} />
          </div>
        )}
        {server?.accounts && (server.accounts.takes || server.accounts.known.length > 0) && (
          <Opt k="claude_config" wide>
            <AccountsOf a={server.accounts} name="" who={t("mem.theServer")} />
          </Opt>
        )}
        <Opt k="chat.claude_config">
          <Button render={<a href={"/settings/computers#" + anchor("chat.claude_config")} />} variant="outline">
            {t("web.open")}
            <ArrowUpRight />
          </Button>
        </Opt>
      </Box>
      {desktop && <ThisComputer machines={data} />}
      {error && !data && <Failure>{t("common.error", { why: error })}</Failure>}
      <Box>
        {!data && !error && <Skeleton rows={1} />}
        {data?.map((m) => (
          <Computer key={m.name} m={m} />
        ))}
        <Connect />
      </Box>
      <Places repos={s.repos} />
      <Advanced n={2}>
        <Opt k="ready_every">
          <Kept className="w-24" max={1440} min={1} onKeep={whole(1, 1440, (ready_every) => save({ ready_every }))} type="number" value={String(s.ready_every)} />
        </Opt>
        <Opt k="oom_score_adj">
          <Kept className="w-24" max={1000} min={0} onKeep={whole(0, 1000, (oom_score_adj) => save({ oom_score_adj }))} step={50} type="number" value={String(s.oom_score_adj)} />
        </Opt>
      </Advanced>
    </Section>
  );
}
