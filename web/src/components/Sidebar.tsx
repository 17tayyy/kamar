import { ArrowLeft, Ellipsis, Pause, Search, Settings as SettingsIcon, SquarePen } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, changed, useData, type AutostartLook, type Plan, type Status } from "../api";
import { ago, at } from "../format";
import { t, tn } from "../i18n";
import { link } from "../router";
import { sections } from "../sections";
import { SettingsNav } from "../pages/Settings";
import { ProjectSwitcher } from "./ProjectSwitcher";
import { useProject } from "../project";
import { warm } from "../warm";
import { setPaused } from "./Queue";
import { machineName } from "./StartPanel";
import { toast } from "./Toast";

// Sidebar is the app on a computer, the same on every page: the project, search and a new task on top, the sections,
// and at its foot what kamar is doing now and who you are. In the settings it holds their pages instead, as Linear's.
export function Sidebar({
  section,
  settingsPage,
  waiting,
  chats = 0,
  status,
  onSearch,
  onNewTask,
  backTo,
}: {
  section: string;
  settingsPage?: string;
  waiting: number;
  chats?: number;
  status?: Status;
  onSearch: () => void;
  onNewTask: () => void;
  backTo: string;
}) {
  const { data: me } = useData<{ name?: string }>("/me");
  const project = useProject();
  const name = me?.name || "";
  if (section === "settings")
    return (
      <nav className="sb sb-settings" aria-label={t("nav.settings")}>
        <a className="sb-back" {...link(backTo)}>
          <ArrowLeft size={15} />
          {t("sb.back")}
        </a>
        <div className="sb-scroll">
          <SettingsNav page={settingsPage} />
        </div>
      </nav>
    );
  return (
    <nav className="sb" aria-label="Kamar">
      <div className="sb-head">
        <ProjectSwitcher />
        <button className="sb-icon" onClick={onSearch} title={t("palette.search") + " (Ctrl K)"} aria-label={t("palette.search")}>
          <Search size={15} />
        </button>
        <button className="sb-icon" onClick={onNewTask} title={t("task.new") + " (C)"} aria-label={t("task.new")}>
          <SquarePen size={15} />
        </button>
      </div>
      <div className="sb-nav">
        {sections.map((s) => {
          const on = section === s.section;
          return (
            <a
              key={s.to}
              className={"sb-item" + (on ? " on" : "")}
              {...link(s.to)}
              aria-current={on ? "page" : undefined}
              title={t(s.key) + " · G " + s.jump.toUpperCase()}
              onPointerEnter={() => warm(s.section, project)}
            >
              <s.icon size={16} strokeWidth={1.8} />
              <span className="sb-label">{t(s.key)}</span>
              {s.section === "" && waiting > 0 && <span className="sb-count">{waiting}</span>}
              {s.section === "chat" && chats > 0 && <span className="sb-dot" role="img" aria-label={t("chat.railWaits")} />}
            </a>
          );
        })}
      </div>
      <div className="sb-foot">
        <Now status={status} />
        <div className="sb-me">
          <a className="sb-avatar" {...link("/settings/devices")} title={name ? t("rail.me", { name }) : t("settings.devices")}>
            {(name.trim()[0] || "·").toUpperCase()}
          </a>
          <span className="sb-name">{name || "Kamar"}</span>
          <a className="sb-icon" {...link("/settings")} title={t("nav.settings") + " (Ctrl ,)"} aria-label={t("nav.settings")}>
            <SettingsIcon size={15} />
          </a>
        </div>
      </div>
    </nav>
  );
}

// Now is what kamar is doing, at the sidebar's foot: what runs and waits in line, and how much of the plan is used. It
// opens the factory: whether it starts work alone, each computer's slots and where the plan stops it.
function Now({ status }: { status?: Status }) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", away);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", away);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);
  if (!status) return <div className="sb-now sb-now-empty" />;
  const running = status.running.length;
  const queued = status.queued.length;
  const paused = !!status.queue_paused_since;
  const plan = status.plan;
  return (
    <div className="sb-now-wrap" ref={box}>
      {open && <Factory status={status} onClose={() => setOpen(false)} />}
      <button className={"sb-now" + (open ? " on" : "")} onClick={() => setOpen(!open)} aria-expanded={open}>
        <span className="sb-now-line">
          {paused ? <Pause size={12} className="sb-paused" /> : running ? <span className="sb-pulse" /> : <span className="sb-idle" />}
          <span className="sb-now-text">
            {paused ? t("queue.paused") : running ? tn("activity.running", running) : t("activity.idle")}
            {queued > 0 && <span className="faint"> · {tn("activity.queued", queued)}</span>}
          </span>
        </span>
        {plan && (
          <span className="sb-plan">
            <Meter label={t("plan.fiveHourShort")} percent={plan.five_hour_used_percent} pause={plan.five_hour_pause_percent} />
            <Meter label={t("plan.weekShort")} percent={plan.week_used_percent} pause={plan.week_pause_percent} />
          </span>
        )}
      </button>
    </div>
  );
}

function tone(percent: number, pause?: number): string {
  const stop = pause || 100;
  return percent >= stop ? "red" : percent >= stop - 15 ? "orange" : "";
}

// Meter is one window of the plan: its name, a thin bar and the share used.
function Meter({ label, percent, pause }: { label: string; percent: number; pause?: number }) {
  return (
    <span className={"sb-meter " + tone(percent, pause)}>
      <span className="sb-meter-label">{label}</span>
      <span className="sb-meter-bar">
        <span style={{ width: Math.min(100, percent) + "%" }} />
      </span>
      <span className="sb-meter-n">{percent} %</span>
    </span>
  );
}

// Factory is the factory at a glance, over the sidebar's foot: its switch, its computers and the plan.
function Factory({ status, onClose }: { status: Status; onClose: () => void }) {
  const { data: look, reload } = useData<AutostartLook>("/autostart");
  const [busy, setBusy] = useState(false);
  const plan: Plan | undefined = status.plan;
  const on = !!look?.settings.on;
  async function toggle() {
    if (busy || !look) return;
    setBusy(true);
    try {
      await api("/settings", { autostart: { ...look.settings, on: !on } });
      changed();
      reload();
      toast(on ? t("factory.turnedOff") : t("factory.turnedOn"));
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  const paused = !!status.queue_paused_since;
  return (
    <div className="sb-pop" role="dialog" aria-label={t("factory.title")}>
      <div className="sb-pop-row">
        <span className="sb-pop-title">{t("factory.title")}</span>
        <button role="switch" aria-checked={on} aria-label={t("factory.title")} className={"rp-switch" + (on ? " on" : "")} disabled={busy || !look} onClick={toggle}>
          <span />
        </button>
      </div>
      <p className="sb-pop-sub">{on ? (look?.settings.manual ? t("factory.onAll") : t("factory.on")) : t("factory.off")}</p>
      {look && look.slots.length > 0 && (
        <div className="sb-pop-block">
          <div className="sb-pop-label">{t("sb.computers")}</div>
          {look.slots.map((s) => (
            <div key={s.machine} className="sb-pop-line">
              <span className={"sb-state " + (s.online ? (s.updating || s.taken >= s.slots ? "busy" : "ok") : "off")} />
              <span className="sb-pop-name">{machineName(s.machine)}</span>
              <span className="faint">{s.online ? (s.updating ? t("sb.updating") : t("sb.slots", { n: s.taken, of: s.slots })) : t("sb.offline")}</span>
            </div>
          ))}
        </div>
      )}
      {plan && (
        <div className="sb-pop-block">
          <div className="sb-pop-label">{t("plan.title")}</div>
          <div className="sb-pop-line plan">
            <span className="sb-pop-name">{t("plan.fiveHourShort")}</span>
            <span className="sb-pop-n num">{plan.five_hour_used_percent} %</span>
            <span className="faint">{t("sb.resets", { when: at(plan.five_hour_resets) })}</span>
          </div>
          <div className="sb-pop-line plan">
            <span className="sb-pop-name">{t("plan.weekShort")}</span>
            <span className="sb-pop-n num">{plan.week_used_percent} %</span>
            <span className="faint">{t("sb.resets", { when: at(plan.week_resets) })}</span>
          </div>
          {look?.held_until && <p className="sb-pop-sub warn">{t("sb.held", { at: at(look.held_until) })}</p>}
          {plan.stale && <p className="sb-pop-sub">{t("plan.stale", { when: ago(plan.as_of) })}</p>}
        </div>
      )}
      <div className="sb-pop-actions">
        <button className="btn quiet" onClick={() => setPaused(!paused)}>
          {paused ? t("queue.resume") : t("sb.pause")}
        </button>
        <a className="btn quiet" {...link("/settings/factory")} onClickCapture={onClose}>
          {t("sb.factorySettings")}
        </a>
      </div>
    </div>
  );
}

const extra = ["memory", "settings"];

// Tabbar is the sections on a phone: the four most used, and More with the brain and the settings; More and the chat in
// it are marked while a conversation waits for the user.
export function Tabbar({ section, waiting, chats = 0 }: { section: string; waiting: number; chats?: number }) {
  const [more, setMore] = useState(false);
  const sheet = useRef<HTMLDivElement>(null);
  useEffect(() => setMore(false), [section]);
  useEffect(() => {
    if (!more) return;
    const close = (e: PointerEvent) => !sheet.current?.contains(e.target as Node) && setMore(false);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setMore(false);
    window.addEventListener("pointerdown", close);
    window.addEventListener("keydown", esc);
    return () => {
      window.removeEventListener("pointerdown", close);
      window.removeEventListener("keydown", esc);
    };
  }, [more]);
  const inMore = extra.includes(section);
  return (
    <div className="tabbar-wrap" ref={sheet}>
      {more && (
        <div className="more-sheet" role="menu">
          {sections
            .filter((s) => !s.phone)
            .map((s) => (
              <a key={s.to} role="menuitem" className={section === s.section ? "on" : ""} {...link(s.to)} onClickCapture={() => setMore(false)}>
                <s.icon size={19} strokeWidth={1.8} />
                {t(s.key)}
              </a>
            ))}
          <div className="more-sep" />
          <a role="menuitem" className={section === "settings" ? "on" : ""} {...link("/settings")} onClickCapture={() => setMore(false)}>
            <SettingsIcon size={19} strokeWidth={1.8} />
            {t("nav.settings")}
          </a>
        </div>
      )}
      <nav className="tabbar">
        {sections
          .filter((s) => s.phone)
          .map((s) => {
            const on = section === s.section && !more;
            return (
              <a key={s.to} className={on ? "on" : ""} {...link(s.to)}>
                <span className="tab-icon">
                  <s.icon size={22} strokeWidth={on ? 2 : 1.75} />
                  {s.section === "" && waiting > 0 && <span className="count">{waiting}</span>}
                  {s.section === "chat" && chats > 0 && <span className="rail-dot" role="img" aria-label={t("chat.railWaits")} />}
                </span>
                {t(s.short || s.key)}
              </a>
            );
          })}
        <button className={inMore || more ? "on" : ""} onClick={() => setMore(!more)} aria-expanded={more} aria-haspopup="menu">
          <span className="tab-icon">
            <Ellipsis size={22} strokeWidth={inMore || more ? 2 : 1.75} />
          </span>
          {t("nav.more")}
        </button>
      </nav>
    </div>
  );
}
