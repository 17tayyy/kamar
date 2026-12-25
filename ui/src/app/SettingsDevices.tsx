import { Bell, Monitor, Smartphone } from "lucide-react";
import { toast } from "~/components/Toast";
import { undoable } from "~/data/act";
import { api } from "~/data/api";
import { forgetKept } from "~/data/kept";
import { windowPath, type SettingsData } from "~/data/settingsWindow";
import type { Device } from "~/data/work";
import { t } from "~/i18n";
import { ago } from "~/work/format";
import { Do, Line, Mark } from "./SettingsBits";
import { block, h3, Says } from "./SettingsRow";

const seen = (d: Device) => (d.seen && !d.seen.startsWith("0001") ? d.seen : d.paired);

function remove(d: Device) {
  undoable(t("set.devices.removed", { name: d.name }), () => api(`/devices/${d.id}/remove`, {}), {
    change: (path, data) => {
      if (path !== windowPath) return data;
      const now = data as SettingsData;
      const left = (list: Device[]) => list.filter((x) => x.id !== d.id);
      return { ...now, devices: { devices: left(now.devices.devices), computers: left(now.devices.computers) } };
    },
  });
}

function leave() {
  undoable(t("settings.signingOut"), async () => {
    await api("/unpair", {});
    forgetKept();
    location.reload();
  });
}

const says = (d: Device) => [d.this ? t("set.devices.now") : t("set.devices.used", { when: ago(seen(d)) }), d.notified && t("set.devices.notified")].filter(Boolean).join(" · ");

// Devices are this one and the others that open kamar, and how to add another. The computers that work for it are apart
// until the settings have their section.
export function Devices({ devices: { devices, computers } }: { devices: SettingsData["devices"] }) {
  const address = location.origin + import.meta.env.BASE_URL;
  const copy = () => {
    const no = () => void toast(t("set.devices.noCopy"), { kind: "error" });
    if (!navigator.clipboard) return no();
    navigator.clipboard.writeText(address).then(() => void toast(t("set.devices.copied")), no);
  };
  return (
    <>
      <section className={block}>
        {devices.map((d) => (
          <Line
            end={
              d.this ? (
                <Do name="leave" run={leave}>
                  {t("set.devices.leave")}
                </Do>
              ) : (
                <Do name="remove" run={() => remove(d)}>
                  {t("common.remove")}
                </Do>
              )
            }
            id={"device-" + d.id}
            key={d.id}
            says={<Says>{says(d)}</Says>}
            title={
              <>
                {/iphone|ipad|android|phone/i.test(d.name) ? <Smartphone className="size-4 text-app-mut" /> : <Monitor className="size-4 text-app-mut" />}
                {d.name}
                {d.this && <Mark tone="good">{t("settings.thisDevice")}</Mark>}
                {d.notified && <Bell aria-hidden="true" className="size-3.5 text-app-mut" />}
              </>
            }
          />
        ))}
        {!devices.some((d) => !d.this) && <Says name="alone">{t("set.devices.alone")}</Says>}
      </section>
      <section className={block} data-add="">
        <h3 className={h3}>{t("set.devices.add")}</h3>
        <ol className="list-decimal space-y-2 ps-5 text-app-fg2">
          <li>
            {t("set.devices.open")}
            <span className="mt-1.5 flex flex-wrap items-center gap-2">
              <code className="wrap-anywhere rounded-app-badge bg-app-soft px-2 py-1 font-mono text-app-fg text-app-sm">{address}</code>
              <Do name="copy" run={copy}>
                {t("set.devices.copy")}
              </Do>
            </span>
          </li>
          <li>{t("set.devices.run")}</li>
        </ol>
      </section>
      {computers.length > 0 && (
        <section className={block} data-computers="">
          <h3 className={h3}>{t("set.devices.computers")}</h3>
          {computers.map((d) => (
            <Line
              end={
                <Do name="remove" run={() => remove(d)}>
                  {t("common.remove")}
                </Do>
              }
              id={"device-" + d.id}
              key={d.id}
              says={<Says>{t("set.devices.works", { when: ago(seen(d)) })}</Says>}
              title={d.name}
            />
          ))}
        </section>
      )}
    </>
  );
}
