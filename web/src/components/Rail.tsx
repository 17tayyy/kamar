import { Ellipsis, Settings as SettingsIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useData } from "../api";
import { t } from "../i18n";
import { link } from "../router";
import { sections } from "../sections";
import { ProjectSwitcher } from "./ProjectSwitcher";

// Rail is the app's sections on a computer, each with its icon and its name, and below, the settings and who you are.
// The inbox says how many things wait for the user, and the chat is marked while a conversation waits for them.
export function Rail({ section, waiting, chats = 0 }: { section: string; waiting: number; chats?: number }) {
  const { data: me } = useData<{ name?: string }>("/me");
  const name = me?.name || "";
  return (
    <nav className="rail" aria-label="Kamar">
      <ProjectSwitcher compact />
      <div className="rail-items">
        {sections.map((s) => {
          const on = section === s.section;
          return (
            <a key={s.to} className={"rail-item" + (on ? " on" : "")} {...link(s.to)} aria-current={on ? "page" : undefined}>
              <span className="rail-icon">
                <s.icon size={18} strokeWidth={on ? 2 : 1.75} />
                {s.section === "" && waiting > 0 && <span className="rail-count">{waiting}</span>}
                {s.section === "chat" && chats > 0 && <span className="rail-dot" role="img" aria-label={t("chat.railWaits")} />}
              </span>
              <span className="rail-name">{t(s.key)}</span>
            </a>
          );
        })}
      </div>
      <div className="rail-foot">
        <a
          className={"rail-item rail-gear" + (section === "settings" ? " on" : "")}
          {...link("/settings")}
          title={t("nav.settings")}
          aria-label={t("nav.settings")}
          aria-current={section === "settings" ? "page" : undefined}
        >
          <span className="rail-icon">
            <SettingsIcon size={18} strokeWidth={section === "settings" ? 2 : 1.75} />
          </span>
        </a>
        <a className="rail-me" {...link("/settings/devices")} title={name ? t("rail.me", { name }) : t("settings.devices")} aria-label={t("settings.devices")}>
          {(name.trim()[0] || "·").toUpperCase()}
        </a>
      </div>
    </nav>
  );
}

const extra = ["chat", "pulls", "agents", "memory", "settings"];

// Tabbar is the sections on a phone: the four most used, and More with the rest and the settings; More and the chat in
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
                {s.section === "chat" && chats > 0 && <span className="rail-dot inline" role="img" aria-label={t("chat.railWaits")} />}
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
                </span>
                {t(s.key)}
              </a>
            );
          })}
        <button className={inMore || more ? "on" : ""} onClick={() => setMore(!more)} aria-expanded={more} aria-haspopup="menu">
          <span className="tab-icon">
            <Ellipsis size={22} strokeWidth={inMore || more ? 2 : 1.75} />
            {chats > 0 && <span className="rail-dot" role="img" aria-label={t("chat.railWaits")} />}
          </span>
          {t("nav.more")}
        </button>
      </nav>
    </div>
  );
}
