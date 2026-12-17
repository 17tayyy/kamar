import { Bell, BellOff, BellRing } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { Chip } from "~/components/work/Chip";
import { Input, Switch } from "~/components/work/Form";
import { Select } from "~/components/work/Select";
import { Box, Field, Kept, Row, Section } from "~/components/work/SetField";
import { act } from "~/data/act";
import { api, useData } from "~/data/api";
import type { NotifySettings, Settings } from "~/data/work";
import { locale, t, type Key } from "~/i18n";
import { disable, enable, subscription, support, webSubscription, whileOpen } from "~/notifications";
import { ago } from "~/work/format";
import { anchor } from "~/work/options";
import { keep, NumberOpt, SwitchOpt, TextOpt } from "./fields";
import { Advanced, Opt } from "./Opt";

interface PushState {
  ready: boolean;
  key?: string;
  subscriptions: { endpoint: string; service: string; created: string; sent?: string; error?: string }[];
}

// Here is whether this device takes notifications, and how to turn them on, off or try one.
function Here({ ready }: { ready: boolean }) {
  const { data: push, reload } = useData<PushState>("/push");
  const [sub, setSub] = useState<PushSubscription | null>();
  // atWeb says the device takes them through the web at /, which they open.
  const [atWeb, setAtWeb] = useState(false);
  const [busy, setBusy] = useState(false);
  const look = async () => {
    setSub(await subscription().catch(() => null));
    setAtWeb(!!(await webSubscription().catch(() => null)));
  };
  useEffect(() => void look(), []);

  async function doing(f: () => Promise<void>) {
    setBusy(true);
    try {
      await f();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
      await look();
      reload();
    }
  }
  const turnOn = () => doing(async () => void toast((await enable(push!.key!)) === "push" ? t("notify.enabledPush") : t("notify.enabledOpen")));
  const turnOff = () => doing(async () => void (await disable(), toast(t("notify.disabled"))));
  const test = () => doing(async () => void (await api("/push/test", {}), toast(t("notify.tested"))));

  const can = support();
  const registered = sub ? push?.subscriptions.find((x) => x.endpoint === sub.endpoint) : undefined;
  const mode = registered ? "push" : whileOpen() ? "open" : "off";
  let title = t("notify.off");
  let says: ReactNode = t("notify.offSub");
  let end: ReactNode = null;
  const off = (
    <Button disabled={busy} onClick={turnOff} variant="ghost-muted">
      {t("notify.disable")}
    </Button>
  );
  if (!ready || push?.ready === false) says = t("notify.noKeys");
  else if (registered) {
    title = t("notify.onPush");
    says = registered.error ? (
      <span className="text-destructive-foreground">{t("notify.failed", { why: registered.error })}</span>
    ) : (
      [t("notify.via", { service: registered.service }), registered.sent && t("notify.lastSent", { when: ago(registered.sent) })].filter(Boolean).join(" · ")
    );
    end = (
      <>
        <Button disabled={busy} onClick={test} variant="outline">
          <BellRing /> {t("notify.test")}
        </Button>
        {off}
      </>
    );
  } else if (mode === "open") {
    title = t("notify.onOpen");
    says = t("notify.onOpenSub");
    end = off;
  } else if ("Notification" in window && Notification.permission === "denied") says = t("notify.blocked");
  else if (can === "install" || can === "insecure" || can === "none") says = t(`notify.${can}`);
  else {
    if (atWeb) says = t("notify.atWeb");
    end = (
      <Button disabled={busy || !push?.key} onClick={turnOn}>
        <Bell /> {atWeb ? t("notify.bring") : t("notify.enable")}
      </Button>
    );
  }
  return (
    <Box>
      <Row
        className="[&>div]:max-sm:flex-wrap"
        end={end}
        icon={mode === "off" ? <BellOff /> : <Bell />}
        sub={says}
        title={
          <>
            {title} <Chip>{t("notify.here")}</Chip>
          </>
        }
      />
    </Box>
  );
}

const weekDays = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
// The first of January of 2024 was a Monday.
const dayName = (d: string) => new Date(2024, 0, 1 + weekDays.indexOf(d)).toLocaleDateString(locale, { weekday: "long" });
const time = (v: string) => /^\d\d:\d\d$/.test(v);

// Notifications are whether this device takes them, what kamar tells about and when, and where else it tells it.
export function Notifications({ s }: { s: Settings }) {
  const n = s.notify;
  const hook = n.webhook ?? { url: "", secret: "" };
  const desk = n.desktop ?? { on: false, command: "" };
  const [secret, setSecret] = useState("");
  const put = (next: Partial<NotifySettings>) => keep({ notify: { off: n.off, contact: n.contact, summary: n.summary, release: n.release, ...next } });
  // What carries a secret stays out of the settings on screen, which never have it.
  const putHook = (webhook: object) => act(() => api("/settings", { notify: { off: n.off, contact: n.contact, summary: n.summary, release: n.release, webhook } }));
  const [summaryAt, setSummaryAt] = useState("09:00");
  useEffect(() => {
    if (n.summary && n.summary !== "off") setSummaryAt(n.summary);
  }, [n.summary]);
  const summaryOn = n.summary !== "off";
  const r = n.release;
  const setRelease = (change: Partial<typeof r>) => put({ release: { ...r, ...change } });
  const quiet = n.off.includes("releases");
  return (
    <>
      <Section desc={t("notify.desc")} title={t("notify.title")}>
        <Here ready={n.ready} />
      </Section>
      <Section title={t("notify.what")}>
        <Box id={anchor("notify.off")}>
          {n.kinds.map((k) => {
            const label = t(("notify.kind." + k) as Key);
            const on = !n.off.includes(k);
            return (
              <Field desc={t(("notify.kind." + k + "Desc") as Key)} key={k} label={label}>
                <Switch label={label} on={on} onChange={(next) => put({ off: next ? n.off.filter((x) => x !== k) : [...n.off, k] })} />
              </Field>
            );
          })}
          <Opt k="notify.summary">
            <div className="flex items-center gap-2.5">
              {summaryOn && <Kept aria-label={t("notify.summaryAt")} className="w-auto" ok={time} onKeep={(summary) => put({ summary })} type="time" value={summaryAt} />}
              <Switch label={t("notify.summary")} on={summaryOn} onChange={(on) => put({ summary: on ? summaryAt : "off" })} />
            </div>
          </Opt>
          <Opt k="notify.release.day">
            <div className="flex flex-wrap items-center gap-2">
              <Select
                align="right"
                label={t("notify.releaseWeekly")}
                onChange={(day) => setRelease({ day })}
                options={[...weekDays.map((d) => ({ value: d, label: dayName(d) })), { value: "off", label: t("notify.releaseNever") }]}
                value={r.day}
              />
              {r.day !== "off" && <Kept aria-label={t("notify.releaseAt")} className="w-auto" ok={time} onKeep={(at) => setRelease({ at })} type="time" value={r.at} />}
            </div>
          </Opt>
          <NumberOpt disabled={quiet} hi={999} k="notify.release.pulls" lo={0} now={r.pulls} set={(pulls) => setRelease({ pulls })} />
          <NumberOpt disabled={quiet} hi={999} k="notify.release.days" lo={0} now={r.days} set={(days) => setRelease({ days })} />
        </Box>
        <p className="mt-2.5 text-muted-foreground text-xs">{t("settings.zoneIs", { zone: s.strange.zone || Intl.DateTimeFormat().resolvedOptions().timeZone })}</p>
      </Section>
      <Section title={t("notify.channels")}>
        <Box>
          <TextOpt k="notify.webhook.url" mono now={hook.url} ok={(v) => !v || /^https?:\/\//.test(v)} placeholder="https://" set={(url) => putHook({ url, secret: "" })} wide />
          <SwitchOpt k="notify.desktop.on" on={desk.on} set={(on) => put({ desktop: { ...desk, on } })} />
        </Box>
        <Advanced n={3}>
          <Opt k="notify.webhook.secret">
            <form
              className="flex items-center gap-2"
              onSubmit={(e) => {
                e.preventDefault();
                if (secret.trim()) putHook({ url: hook.url, secret: secret.trim() }).then((took) => took && setSecret(""));
              }}
            >
              <Input
                aria-label={t("notify.secret")}
                autoComplete="off"
                className="w-44 font-mono text-xs"
                onChange={(e) => setSecret(e.target.value)}
                placeholder={hook.signed ? "••••••••" : ""}
                type="password"
                value={secret}
              />
              {secret.trim() ? (
                <Button type="submit">{t("settings.save")}</Button>
              ) : (
                hook.signed && (
                  <Button onClick={() => putHook({ url: hook.url, secret: "", remove_secret: true })} variant="ghost-muted">
                    {t("notify.secretRemove")}
                  </Button>
                )
              )}
            </form>
          </Opt>
          <TextOpt k="notify.desktop.command" mono now={desk.command} set={(command) => put({ desktop: { ...desk, command } })} wide />
          <TextOpt k="notify.contact" mono now={n.contact} placeholder={n.default_contact} set={(contact) => put({ contact })} wide />
        </Advanced>
      </Section>
    </>
  );
}
