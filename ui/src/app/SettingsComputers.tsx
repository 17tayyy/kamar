import { ArrowDown, ArrowUp, Cloud, Monitor, TriangleAlert } from "lucide-react";
import { useState, type ReactNode } from "react";
import { toast } from "~/components/Toast";
import { Select } from "~/components/work/Select";
import { api } from "~/data/api";
import { memoryOK, pauseEnds, runsAs, serverPlace, takesOf, takesWork, type ComputerNow, type ComputersNow, type Doing, type Lasts, type ServerNow } from "~/data/computers";
import type { SettingNow } from "~/data/settingsWindow";
import type { DiskNow, MemoryState, Place } from "~/data/work";
import { locale, t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { diskSize } from "~/work/disk";
import { ago, at } from "~/work/format";
import { Segs } from "./AutoFields";
import { forgetRuns, move, pause, removeComputer, resume, saveRuns, takeAll, takeRepo } from "./computersSave";
import { choices, focus, iconButton, mainButton } from "./look";
import { Do, Line, Mark } from "./SettingsBits";
import { picks, Written } from "./SettingsFields";
import { block, h3, Read, Says } from "./SettingsRow";
import { saveSetting } from "./settingsSave";
import { wordsOf } from "./settingsRows";
import { ThisDoes, ThisOn, ThisStarts, useThisComputer, type Here } from "./SettingsThisComputer";
import { field } from "./WorkParts";

export interface RepoName {
  source: string;
  name: string;
}

const most = 3;
const list = new Intl.ListFormat(locale, { type: "conjunction" });
const named = (doing: Doing[]) =>
  list.format([...doing.slice(0, most).map((d) => `«${d.task}»`), ...(doing.length > most ? [t("set.m.doing.more", { n: doing.length - most })] : [])]);

const Busy = ({ doing, waiting }: { doing: Doing[]; waiting: number }) => (
  <Says name="doing">{[doing.length ? t("set.m.doing", { tasks: named(doing) }) : t("set.m.idle"), waiting > 0 && tn("set.m.waiting", waiting)].filter(Boolean).join(" · ")}</Says>
);

export function Command({ text }: { text: string }) {
  const copy = () => {
    const no = () => void toast(t("set.devices.noCopy"), { kind: "error" });
    if (!navigator.clipboard) return no();
    navigator.clipboard.writeText(text).then(() => void toast(t("set.m.connect.copied")), no);
  };
  return (
    <div className="mt-2 flex flex-wrap items-center gap-2">
      <code className="min-w-0 flex-[1_1_240px] wrap-anywhere rounded-app-badge bg-app-soft px-2 py-1.5 font-mono text-app-fg text-app-sm">{text}</code>
      <Do name="copy" run={copy}>
        {t("common.copy")}
      </Do>
    </div>
  );
}

// MemoryProblem is why the tasks of a computer run with no limit of memory, and how to fix it.
function MemoryProblem({ memory, who }: { memory?: MemoryState; who: string }) {
  const p = memory?.problem;
  if (!p) return null;
  const command = p.kind === "manager" ? "sudo loginctl enable-linger " + (p.user || "$USER") : p.kind === "systemd" ? "systemctl --user status kamar.slice" : "";
  return (
    <div className="mt-2.5 flex gap-2 rounded-app-row bg-app-amber-soft px-3 py-2.5 text-app-sm phone:text-app" data-problem="memory" role="note">
      <TriangleAlert className="mt-0.5 size-4 shrink-0 text-app-amber" />
      <div className="min-w-0 flex-1">
        <p className="wrap-anywhere font-medium text-app-amber">{t(`mem.problem.${p.kind}`, { who, limit: memory.limit || "" })}</p>
        <p className="text-app-fg2">{t(`mem.fix.${p.kind}`)}</p>
        {command && <Command text={command} />}
        {p.detail && <p className="mt-1.5 wrap-anywhere font-mono text-app-mut">{p.detail}</p>}
      </div>
    </div>
  );
}

const gb = 1024 ** 3;

// Disk is the room left on a computer's disk, which stands out when it is little; off says it is the last it said.
function Disk({ disk, off }: { disk?: DiskNow; off?: boolean }) {
  if (!disk) return null;
  if (disk.none) {
    const said = { free: diskSize(disk.free), total: diskSize(disk.total) };
    return (
      <DiskProblem kind="no-room" says={t(off ? "set.m.disk.none.last" : "set.m.disk.none", said)}>
        {t("set.m.disk.none.says", { enough: diskSize(disk.enough ?? 0) })}
      </DiskProblem>
    );
  }
  const whole = (n: number) => n.toLocaleString(locale);
  const free = disk.free < gb ? t("set.m.disk.under") : t("set.m.disk.gb", { n: whole(Math.floor(disk.free / gb)) });
  const words = t(`set.m.disk${disk.low ? ".low" : ""}${off ? ".last" : ""}`, { free, total: t("set.m.disk.gb", { n: whole(Math.round(disk.total / gb)) }) });
  if (!disk.low) return <Says name="disk">{words}</Says>;
  return (
    <DiskProblem kind="disk" says={words}>
      {!off && t("set.m.disk.cleans")}
    </DiskProblem>
  );
}

function DiskProblem({ kind, says, children }: { kind: "disk" | "no-room"; says: string; children?: ReactNode }) {
  return (
    <div className="mt-2.5 flex gap-2 rounded-app-row bg-app-amber-soft px-3 py-2.5 text-app-sm phone:text-app" data-problem={kind} role="note">
      <TriangleAlert className="mt-0.5 size-4 shrink-0 text-app-amber" />
      <div className="min-w-0 flex-1">
        <p className="wrap-anywhere font-medium text-app-amber">{says}</p>
        {children && <p className="text-app-fg2">{children}</p>}
      </div>
    </div>
  );
}

function Server({ s }: { s: ServerNow }) {
  return (
    <Line
      end={s.slots > 0 && <Read>{t("set.m.slots.server", { n: s.slots })}</Read>}
      id="server"
      says={
        <>
          <Busy doing={s.doing} waiting={s.waiting} />
          <Says>{t("set.m.slots.server.says")}</Says>
          {!s.disk?.low && <Disk disk={s.disk} />}
          <MemoryProblem memory={s.memory} who={t("set.a.server")} />
        </>
      }
      title={
        <>
          <Cloud className="size-4 text-app-mut" />
          {t("computers.server")}
          {s.disk?.none ? <Mark>{t("set.m.noRoom")}</Mark> : <Mark tone="good">{t("set.m.always")}</Mark>}
        </>
      }
    >
      {s.disk?.low && <Disk disk={s.disk} />}
    </Line>
  );
}

function State({ m }: { m: ComputerNow }) {
  if (m.paused) return <Mark>{t("set.m.paused")}</Mark>;
  if (m.updating) return <Mark>{t("set.m.updating")}</Mark>;
  if (m.online && m.disk?.none) return <Mark>{t("set.m.noRoom")}</Mark>;
  return m.online ? <Mark tone="good">{t("set.m.on")}</Mark> : <Mark>{t("set.m.off")}</Mark>;
}

const Labelled = ({ label, children }: { label: string; children: ReactNode }) => (
  <span className="flex items-center gap-2 phone:w-full phone:justify-between">
    <span className="text-app-mut">{label}</span>
    {children}
  </span>
);

// Runs is how many tasks a computer runs at once and the most memory they take, each saved alone.
function Runs({ m }: { m: ComputerNow }) {
  const { slots, memory, slotsHere, memoryHere, goingBack } = runsAs(m);
  const saveSlots = (text: string) => {
    const n = Number(text.trim());
    if (!text.trim() || !Number.isInteger(n) || n < 1 || n > 32) return void toast(t("set.m.slots.no"), { kind: "error", sub: m.name });
    if (n !== slots || !slotsHere) void saveRuns(m, { slots: n });
  };
  const saveMemory = (text: string) => {
    const v = text.trim().toUpperCase();
    if (v && !memoryOK(v)) return void toast(t("set.m.memory.no"), { kind: "error", sub: m.name });
    if (v !== memory) void saveRuns(m, { memory: v });
  };
  const own = goingBack ? "set.m.back" : "set.m.file";
  return (
    <div>
      <div className="flex flex-wrap items-center gap-x-5 gap-y-2">
        <Labelled label={t("set.m.slots")}>
          <Written className="w-14 text-end tabular-nums" label={t("set.m.slots.of", { name: m.name })} mode="numeric" save={saveSlots} value={String(slots || "")} />
        </Labelled>
        <Labelled label={t("set.m.memory")}>
          <Written
            className="w-26 text-end font-mono phone:w-36"
            label={t("set.m.memory.of", { name: m.name })}
            placeholder={goingBack ? "…" : t("set.m.memory.none")}
            save={saveMemory}
            value={memory}
          />
        </Labelled>
      </div>
      <Says name="own">{t(slotsHere ? (memoryHere ? "set.m.here" : `${own}.memory`) : memoryHere ? `${own}.slots` : own)}</Says>
    </div>
  );
}

// Pausing pauses a computer: for how long, and what happens to what it is doing.
function Pausing({ m, close }: { m: ComputerNow; close: () => void }) {
  const [lasts, setLasts] = useState<Lasts>("while");
  const [hours, setHours] = useState("1");
  const [time, setTime] = useState("20:00");
  const [then, setThen] = useState<"finish" | "stop">("finish");
  const small = cn(field, "h-8 px-2.25 py-0 tabular-nums phone:h-app-touch");
  return (
    <form
      className="mt-3 space-y-2.5 rounded-app-row bg-app-soft p-3.5"
      data-pausing=""
      onSubmit={(e) => {
        e.preventDefault();
        const n = Number(hours.replace(",", "."));
        if (lasts === "while" && !(n >= 1 / 60 && n <= 24 * 365)) return void toast(t("set.m.pause.hours.no"), { kind: "error" });
        close();
        void pause(m.name, pauseEnds(lasts, n, time || "20:00"), then === "stop");
      }}
    >
      <div>
        <p className="mb-1 text-app-mut">{t("set.m.pause.lasts")}</p>
        <div className="flex flex-wrap items-center gap-2 [&_[role=group]]:bg-app-card">
          <Segs
            label={t("set.m.pause.lasts")}
            now={lasts}
            options={[
              ["while", t("set.m.pause.while")],
              ["until", t("set.m.pause.until")],
              ["forever", t("set.m.pause.forever")],
            ]}
            pick={setLasts}
          />
          {lasts === "while" && (
            <span className="flex items-center gap-2">
              <input aria-label={t("set.m.pause.hours")} className={cn(small, "w-14 text-end")} inputMode="decimal" onChange={(e) => setHours(e.target.value)} value={hours} />
              <span className="text-app-mut">{t("set.m.pause.hoursN")}</span>
            </span>
          )}
          {lasts === "until" && (
            <input aria-label={t("set.m.pause.time")} className={cn(small, "w-auto min-w-24")} onChange={(e) => setTime(e.target.value)} type="time" value={time} />
          )}
        </div>
      </div>
      <div className="[&_[role=group]]:bg-app-card">
        <p className="mb-1 text-app-mut">{t("set.m.pause.running")}</p>
        <Segs
          label={t("set.m.pause.running")}
          now={then}
          options={[
            ["finish", t("set.m.pause.finish")],
            ["stop", t("set.m.pause.stop")],
          ]}
          pick={setThen}
        />
      </div>
      <Says>{t("set.m.pause.note")}</Says>
      <div className="flex flex-wrap gap-2">
        <button className={cn(mainButton, focus)} data-do="pause-now" type="submit">
          {t("set.m.pause")}
        </button>
        <Do run={close}>{t("common.cancel")}</Do>
      </div>
    </form>
  );
}

// Removing says what a computer was doing before it is removed, which its notice still undoes.
function Removing({ m, close }: { m: ComputerNow; close: () => void }) {
  return (
    <div className="mt-3 rounded-app-row bg-app-soft p-3.5" data-removing="">
      <p className="wrap-anywhere">{m.doing.length ? t("set.m.remove.doing", { tasks: named(m.doing) }) : t("set.m.remove.idle")}</p>
      {m.waiting > 0 && <p>{tn("set.m.remove.waiting", m.waiting)}</p>}
      <div className="mt-2.5 flex flex-wrap gap-2">
        <button className={cn(mainButton, focus)} data-do="remove-now" onClick={() => removeComputer(m)} type="button">
          {t("set.m.remove.sure", { name: m.name })}
        </button>
        <Do run={close}>{t("common.cancel")}</Do>
      </div>
    </div>
  );
}

// lastSaid is what of a computer that is off is the last it said, and that what is set here waits for it to be on.
function lastSaid(m: ComputerNow): string[] {
  const { slotsHere, memoryHere, goingBack } = runsAs(m);
  const said = slotsHere ? (memoryHere ? "set.m.lastSaid.accounts" : "set.m.lastSaid.memory") : memoryHere ? "set.m.lastSaid.slots" : "set.m.lastSaid";
  return [...(goingBack ? [] : [t(said)]), ...(slotsHere || memoryHere ? [t("set.m.onceOn")] : [])];
}

function Computer({ m, here, needsAccess }: { m: ComputerNow; here?: Here; needsAccess: boolean }) {
  const [open, setOpen] = useState<"pause" | "remove">();
  const works = takesWork(m);
  const seen = m.seen ? t("set.m.seen", { when: ago(m.seen) }) : "";
  const toggle = (what: "pause" | "remove") => () => setOpen(open === what ? undefined : what);
  return (
    <Line
      end={
        works &&
        (m.paused ? (
          <Do name="resume" run={() => void resume(m)}>
            {t("set.m.resume")}
          </Do>
        ) : (
          <Do name="pause" run={toggle("pause")}>
            {t("set.m.pause")}
          </Do>
        ))
      }
      id={"computer-" + m.name}
      says={
        <>
          {m.paused && <Says name="paused">{m.paused.until ? t("set.m.pausedUntil", { when: at(m.paused.until) }) : t("set.m.pausedOpen")}</Says>}
          {m.updating && <Says name="updating">{t("set.m.updating.says")}</Says>}
          {works ? <Busy doing={m.doing} waiting={m.waiting} /> : <Says name="sessions">{[t("set.m.sessions"), seen].filter(Boolean).join(" · ")}</Says>}
          {works && !m.online && <Says name="last">{[seen, ...lastSaid(m)].filter(Boolean).join(". ")}</Says>}
          {here?.state?.enabled && <ThisDoes here={here} online={m.online} />}
          {!m.disk?.low && <Disk disk={m.disk} off={!m.online} />}
        </>
      }
      title={
        <>
          <Monitor className="size-4 text-app-mut" />
          <span className="min-w-0 wrap-anywhere">{m.name}</span>
          <State m={m} />
          {here && <Mark tone="good">{t("set.m.this")}</Mark>}
        </>
      }
    >
      {works && <Runs m={m} />}
      {m.disk?.low && <Disk disk={m.disk} off={!m.online} />}
      <MemoryProblem memory={m.memory} who={m.name} />
      {here && !here.state?.enabled && (
        <div className="mt-2.5">
          <ThisOn here={here} listed={m} needsAccess={needsAccess} />
        </div>
      )}
      <div className="mt-2.5 flex flex-wrap gap-2">
        {m.settings && (
          <Do name="forget" run={() => void forgetRuns(m)}>
            {t("set.m.forget")}
          </Do>
        )}
        <Do name="remove" run={toggle("remove")}>
          {t("set.m.remove")}
        </Do>
      </div>
      {open === "pause" && !m.paused && <Pausing close={() => setOpen(undefined)} m={m} />}
      {open === "remove" && <Removing close={() => setOpen(undefined)} m={m} />}
    </Line>
  );
}

// Machines are kamar's server and each computer, with what it is doing and how it runs tasks.
export function Machines({ now }: { now: ComputersNow }) {
  const here = useThisComputer();
  // It keeps its row when it is stopped from the app, to have it work again there.
  const mine = (m: ComputerNow) => (here?.state?.machine === m.name ? here : undefined);
  return (
    <section className={block} data-machines="">
      <Server s={now.server} />
      {now.machines.map((m) => (
        <Computer here={mine(m)} key={m.device} m={m} needsAccess={!!now.needs_access} />
      ))}
      {here && !now.machines.some(mine) && <ThisStarts here={here} needsAccess={!!now.needs_access} />}
    </section>
  );
}

// OneComputer is a setting whose value is a computer: any, kamar's server or one of the user's.
export function OneComputer({ s, now }: { s: SettingNow; now: ComputersNow }) {
  const { label } = wordsOf(s);
  const fallback = s.key === "autostart.fallback";
  const value = !fallback && s.value === serverPlace ? "" : String(s.value ?? "");
  const says = (o: string) => (o === "any" ? t("set.m.any") : o === serverPlace || !fallback ? t("set.m.server") : t("set.m.wait"));
  const names = now.machines.filter((m) => takesWork(m) || m.name === value).map((m) => m.name);
  const fixed = s.options ?? [""];
  const options = [...fixed.map((o) => ({ value: o, label: says(o) })), ...[...new Set([...names, value])].filter((n) => !fixed.includes(n)).map((n) => ({ value: n, label: n }))];
  return <Select align="right" className={picks} popup={choices} label={label} onChange={(v) => v !== value && void saveSetting(s, v)} options={options} value={value} />;
}

function Check({ on, set, name, children }: { on: boolean; set: () => void; name: string; children: ReactNode }) {
  return (
    <label className="flex w-fit max-w-full cursor-pointer items-center gap-2 py-1 phone:min-h-app-touch">
      <input checked={on} className="size-4 shrink-0 accent-app-primary" data-check={name} onChange={set} type="checkbox" />
      <span className="min-w-0 wrap-anywhere">{children}</span>
    </label>
  );
}

function PlaceRow({ p, i, places, repos }: { p: Place; i: number; places: Place[]; repos: RepoName[] }) {
  const [open, setOpen] = useState(false);
  const server = p.name === serverPlace;
  const name = server ? t("computers.server") : p.name;
  const every = repos.map((r) => r.source);
  const takes = takesOf(p);
  const has = (p.repos ?? (p.any ? every : [])).filter((s) => every.includes(s));
  const names = repos.filter((r) => has.includes(r.source)).map((r) => r.name);
  const arrow = cn(iconButton, "disabled:cursor-default disabled:opacity-42 phone:size-app-touch", focus);
  return (
    <Line
      end={
        <>
          <button aria-label={t("set.m.up", { name })} className={arrow} data-do="up" disabled={i === 0} onClick={() => void move(places, p.name, -1)} type="button">
            <ArrowUp />
          </button>
          <button
            aria-label={t("set.m.down", { name })}
            className={arrow}
            data-do="down"
            disabled={i === places.length - 1}
            onClick={() => void move(places, p.name, 1)}
            type="button"
          >
            <ArrowDown />
          </button>
          <Do name="repos" run={() => setOpen(!open)}>
            {t(open ? "common.close" : "set.m.repos")}
          </Do>
        </>
      }
      id={"place-" + p.name}
      says={<Says name="takes">{takes === "some" && names.length ? names.join(", ") : t(`set.m.takes.${takes === "some" ? "none" : takes}`)}</Says>}
      title={
        <>
          <span className="w-4 shrink-0 text-center text-app-mut tabular-nums">{i + 1}</span>
          {name}
        </>
      }
    >
      {open && (
        <div aria-label={t("set.m.repos.of", { name })} className="ps-6" role="group">
          {server && (
            <Check name="own" on={takes === "own"} set={() => void takeAll(p, takes === "own" ? "none" : "own")}>
              {t("set.m.takes.own")}
            </Check>
          )}
          <Check name="all" on={takes === "all"} set={() => void takeAll(p, takes === "all" ? "none" : "all")}>
            {t("set.m.takes.all")}
          </Check>
          {repos.map((r) => (
            <Check key={r.source} name={r.name} on={has.includes(r.source)} set={() => void takeRepo(p, r.source, !has.includes(r.source), every)}>
              <span className="font-mono text-app-sm">{r.name}</span>
            </Check>
          ))}
        </div>
      )}
    </Line>
  );
}

// Order is in which order the computers take what is for any of them, and the repositories each takes.
export function Order({ places, repos }: { places: Place[]; repos: RepoName[] }) {
  if (places.length < 2) return null;
  return (
    <section className={block} data-order="">
      <h3 className={h3}>{t("set.m.order")}</h3>
      <Says>{t("set.m.order.says")}</Says>
      {places.map((p, i) => (
        <PlaceRow i={i} key={p.name} p={p} places={places} repos={repos} />
      ))}
    </section>
  );
}

// Connect gives the command that connects another computer, to paste in its terminal.
export function Connect() {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [made, setMade] = useState<{ name: string; command: string; access?: boolean }>();
  const make = async () => {
    const asked = name.trim();
    if (!asked || busy) return;
    setBusy(true);
    try {
      setMade({ name: asked, ...(await api<{ command: string; access?: boolean }>("/machines/join", { name: asked })) });
    } catch (e) {
      toast((e as Error).message, { kind: "error", sub: asked });
    }
    setBusy(false);
  };
  const shut = () => {
    setOpen(!open);
    setMade(undefined);
    setName("");
  };
  return (
    <section className={block}>
      <Line
        end={
          <Do name="connect" run={shut}>
            {t(made ? "common.close" : open ? "common.cancel" : "set.m.connect.go")}
          </Do>
        }
        id="connect"
        says={<Says>{t("set.m.connect.says")}</Says>}
        title={t("set.m.connect")}
      >
        {open && !made && (
          <form
            className="flex flex-wrap gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              void make();
            }}
          >
            <input
              aria-label={t("set.m.connect.name")}
              autoFocus
              className={cn(field, "h-8 min-w-44 flex-1 px-2.25 py-0 phone:h-app-touch phone:basis-full")}
              onChange={(e) => setName(e.target.value)}
              placeholder={t("set.m.connect.name")}
              value={name}
            />
            <button className={cn(mainButton, focus)} data-do="make" disabled={busy || !name.trim()} type="submit">
              {t("set.m.connect.make")}
            </button>
          </form>
        )}
        {made && (
          <div data-command="">
            <Says>{[t("set.m.connect.paste", { name: made.name }), made.access && t("set.m.connect.access")].filter(Boolean).join(" ")}</Says>
            <Command text={made.command} />
          </div>
        )}
      </Line>
    </section>
  );
}
