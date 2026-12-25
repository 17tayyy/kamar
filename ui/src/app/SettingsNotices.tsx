import { useEffect, useRef, useState, type ReactNode } from "react";
import { toast } from "~/components/Toast";
import { api, changed } from "~/data/api";
import type { Push, SettingNow } from "~/data/settingsWindow";
import { t } from "~/i18n";
import { disable, enable, subscription, support, whileOpen } from "~/notifications";
import { ago } from "~/work/format";
import { Switch } from "./AutoBits";
import { SecretForm } from "./SecretForm";
import { Do, Line, Mark } from "./SettingsBits";
import { Written } from "./SettingsFields";
import { Says } from "./SettingsRow";
import { removeSetting, saveSetting } from "./settingsSave";

// Taking is whether this device takes notices, or why it cannot.
type Taking = "push" | "open" | "off" | "offOpen" | "noKeys" | "blocked" | "insecure" | "install" | "none";

function takingOf(ready: boolean, subscribed: boolean): Taking {
  if (!ready) return "noKeys";
  if (subscribed) return "push";
  const can = support();
  if (can === "insecure" || can === "install" || can === "none") return can;
  if (whileOpen()) return "open";
  if (Notification.permission === "denied") return "blocked";
  return can === "open" ? "offOpen" : "off";
}

// ThisDevice is whether this device takes notices, with what can be done: turning them on, trying them or turning them off.
export function ThisDevice({ push }: { push: Push }) {
  const [sub, setSub] = useState<{ endpoint: string } | null>();
  const [made, setMade] = useState("");
  const [busy, setBusy] = useState(false);
  const look = async () => setSub(await subscription().catch(() => null));
  useEffect(() => void look(), []);
  // Until the browser says which one it has, it is the one kamar knows of.
  const known = sub === undefined ? push.subscriptions[0] : push.subscriptions.find((x) => x.endpoint === sub?.endpoint);
  const on = known ?? (sub && sub.endpoint === made ? { service: new URL(made).host, sent: undefined, error: undefined } : undefined);
  const taking = takingOf(push.ready, !!on);

  async function doing(run: () => Promise<string>) {
    setBusy(true);
    try {
      toast(await run());
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      await look();
      setBusy(false);
      changed();
    }
  }
  // The browser only asks for its permission in answer to a press.
  const turnOn = () =>
    doing(async () => {
      if ((await enable(push.key!)) !== "push") return t("notify.enabledOpen");
      setMade((await subscription())?.endpoint ?? "");
      return t("notify.enabledPush");
    });
  const turnOff = () =>
    doing(async () => {
      await disable();
      setMade("");
      return t("notify.disabled");
    });
  const tryIt = () =>
    doing(async () => {
      if (taking === "open") new Notification(t("set.device.try"), { body: t("set.device.tryBody"), icon: "/icon-192.png", tag: "test" });
      else await api("/push/test", {});
      return t("notify.tested");
    });

  const works = taking === "push" || taking === "open";
  let says: ReactNode = t(`set.device.${taking}`);
  if (on?.error) says = <span className="text-app-red">{t("notify.failed", { why: on.error })}</span>;
  else if (on) says = [t("notify.via", { service: on.service }), on.sent && t("notify.lastSent", { when: ago(on.sent) })].filter(Boolean).join(" · ");
  return (
    <div data-taking={taking}>
      <Line
        end={
          works ? (
            <>
              <Do disabled={busy} name="try" run={tryIt}>
                {t("notify.test")}
              </Do>
              <Do disabled={busy} name="off" run={turnOff}>
                {t("notify.disable")}
              </Do>
            </>
          ) : taking === "off" || taking === "offOpen" ? (
            <Do disabled={busy || !push.key} name="on" run={turnOn}>
              {t("notify.enable")}
            </Do>
          ) : undefined
        }
        id="device"
        says={<Says>{says}</Says>}
        title={
          <>
            {t("set.device")}
            {works ? <Mark tone="good">{t(taking === "push" ? "set.device.on" : "set.device.onOpen")}</Mark> : <Mark>{t("set.device.no")}</Mark>}
          </>
        }
      />
    </div>
  );
}

const off = "off";
// The hour kamar gives it when it is turned on, as config.DefaultSummary says.
const usual = "09:00";

// Morning is the summary of the day: whether it comes, and at what time.
export function Morning({ s }: { s: SettingNow }) {
  const at = String(s.value ?? off);
  const on = at !== off;
  const had = useRef(usual);
  if (on) had.current = at.padStart(5, "0");
  return (
    <>
      {on && (
        <Written
          className="w-auto min-w-24 tabular-nums"
          label={t("set.morning.at")}
          save={(text) => void (text && text !== at && saveSetting(s, text))}
          type="time"
          value={had.current}
        />
      )}
      <Switch label={t("set.morning")} on={on} set={(next) => void saveSetting(s, next ? had.current : off)} />
    </>
  );
}

// Hidden is what kamar does not say whole: the address of the webhook, of which it says the server, and its secret. To
// change it, it is written again. The secret goes with the address.
export function Hidden({ s, label, secret }: { s: SettingNow; label: string; secret?: SettingNow }) {
  const [writing, setWriting] = useState(false);
  const address = s.key === "notify.webhook.url";
  const remove = () => {
    if (!address) removeSetting(s, t("set.hook.secretGoing"));
    else if (secret?.value) removeSetting(s, t("set.hook.goingBoth"), secret);
    else removeSetting(s, t("set.hook.going"));
  };
  if (writing) return <SecretForm close={() => setWriting(false)} hint={address ? "https://" : undefined} label={label} plain={address} save={(value) => saveSetting(s, value)} />;
  return (
    <>
      {!!s.value && <span className="wrap-anywhere text-app-mut">{address ? String(s.value) : t("set.kept")}</span>}
      <Do name="write" run={() => setWriting(true)}>
        {t(s.value ? "settings.keyChange" : "settings.keyAdd")}
      </Do>
      {!!s.value && (
        <Do name="remove" run={remove}>
          {t("common.remove")}
        </Do>
      )}
    </>
  );
}
