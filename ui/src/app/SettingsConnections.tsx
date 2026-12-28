import { ChevronRight, Plus } from "lucide-react";
import { useState, type ReactNode } from "react";
import { toast } from "~/components/Toast";
import { Select } from "~/components/work/Select";
import { act, undoable } from "~/data/act";
import { api, changed } from "~/data/api";
import { connections, settingsOver, type Connection } from "~/data/settingsAt";
import { hostOf, windowPath, type GitHubNow, type SettingsData, type Source, type Tracker } from "~/data/settingsWindow";
import { t, type Key } from "~/i18n";
import { desktop, openOutside } from "~/lib/desktop";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { alertSays, tryAgain } from "~/work/notices";
import { Whole } from "./KamarNotices";
import { choices, focus, mainButton } from "./look";
import { SecretForm } from "./SecretForm";
import { Do, Line, Mark } from "./SettingsBits";
import { openSettings } from "./settingsNav";
import { block, h3, Says, under } from "./SettingsRow";
import { connectionName } from "./settingsRows";
import { anew, removing, trackerRefused } from "./settingsSave";
import { field } from "./WorkParts";

type Now = SettingsData["connections"];

// change is what an action does to the connections on screen.
const change = (to: (now: Now) => Partial<Now>) => (path: string, data: unknown) => {
  if (path !== windowPath) return data;
  const all = data as SettingsData;
  return { ...all, connections: { ...all.connections, ...to(all.connections) } };
};

// how says how a key is, as kamar last knew.
function how(s: Source): { tone: "good" | "bad" | "plain"; mark: string; says?: string } {
  if (s.state === "missing") return { tone: "plain", mark: t("set.c.no") };
  if (s.state === "unknown") return { tone: "plain", mark: t("set.c.unknown"), says: s.problem || t("set.c.unknown.says") };
  if (s.state !== "saved" || s.problem) return { tone: "bad", mark: t("settings.keyProblem"), says: s.problem };
  return { tone: "good", mark: t("set.c.yes"), says: s.who ? t("settings.keyWho", { who: s.who }) : t("settings.keyOk") };
}

function gitHubHow(g: GitHubNow): ReturnType<typeof how> {
  if (g.connected)
    return g.problem ? { tone: "bad", mark: t("settings.keyProblem"), says: g.problem } : { tone: "good", mark: t("set.c.yes"), says: t("gh.connected", { login: g.login || "" }) };
  if (!g.keys.length) return { tone: "plain", mark: t("set.c.no"), says: t("set.c.github.says") };
  // As where the issues come from has it: the user's own key or, with keys only for some owners, one that works. How each
  // is, it says inside.
  const own = g.keys.find((k) => k.name === "github");
  const all = (own ? [own] : g.keys).map(how);
  return all.find((k) => k.tone === "good") ?? all.find((k) => k.tone === "bad") ?? all[0];
}

function trackersHow(all: Tracker[]): ReturnType<typeof how> {
  if (!all.length) return { tone: "plain", mark: t("set.c.none"), says: t("set.c.errors.says") };
  const says = all.map((e) => e.name).join(", ");
  return all.some((e) => e.alerts.length) ? { tone: "bad", mark: t("set.c.stopped"), says } : { tone: "plain", mark: String(all.length), says };
}

// Connections are what kamar works with outside, each opening inside.
export function Connections({ now }: { now: Now }) {
  const linear = how(now.linear);
  const hows = { github: gitHubHow(now.github), linear: { ...linear, says: linear.says ?? t("set.c.linear.says") }, errors: trackersHow(now.trackers) };
  return (
    <section>
      {connections.map((id: Connection) => (
        <button
          className={cn("flex min-h-13 w-full cursor-pointer items-center gap-3 border-app-line border-b py-2.75 text-start last:border-b-0 hover:bg-app-hov phone:py-3.25", focus)}
          data-connection={id}
          key={id}
          onClick={() => openSettings("connections/" + id)}
          type="button"
        >
          <span className="min-w-0 flex-1">
            <span className="block font-medium phone:text-app-touch">{connectionName(id)}</span>
            <Says>{hows[id].says}</Says>
          </span>
          <Mark tone={hows[id].tone}>{hows[id].mark}</Mark>
          <ChevronRight className="size-4 shrink-0 text-app-mut" />
        </button>
      ))}
    </section>
  );
}

// called is how a notice names a key, away from the row that says what it is of: "Linear", "GitHub" or "GitHub · acme".
function called(key: string): string {
  const [of, owner] = key.split(":");
  const site = connectionName(of as Connection);
  return owner ? site + " · " + owner : site;
}

const saveKey = (name: string) => (key: string) =>
  anew(name, () => act(async () => void (await api("/settings/keys", { name, key }), toast(t("settings.keySaved", { name: called(name) })))));

const NewKey = ({ href, name }: { href: string; name: string }) => (
  <a className={cn("w-full text-app-mut text-app-sm", under, focus)} href={href} rel="noreferrer" target="_blank">
    {t("settings.keyNew", { name })}
  </a>
);

// KeyLine is a key kamar keeps: whose it is, and how to change it or take it out. Its value never comes back.
function KeyLine({ name, title, source, href, says, forget }: { name: string; title: string; source: Source; href: string; says: string; forget: (now: Now) => Partial<Now> }) {
  const [writing, setWriting] = useState(false);
  const { tone, mark, says: state } = how(source);
  const missing = source.state === "missing";
  const remove = () => removing(name, t("settings.keyRemoving", { name: called(name) }), () => api("/settings/keys", { name, remove: true }), change(forget));
  return (
    <Line
      end={
        !writing && (
          <>
            <Do name="write" run={() => setWriting(true)}>
              {t(missing ? "settings.keyAdd" : "settings.keyChange")}
            </Do>
            {!missing && (
              <Do name="remove" run={remove}>
                {t("common.remove")}
              </Do>
            )}
          </>
        )
      }
      id={"key-" + name.replace(":", "-")}
      says={<Says>{state ?? says}</Says>}
      title={
        <>
          {title} <Mark tone={tone}>{mark}</Mark>
        </>
      }
    >
      {writing && (
        <SecretForm close={() => setWriting(false)} hint={t("settings.keyPaste")} label={title} save={saveKey(name)}>
          <NewKey href={href} name={called(name.split(":")[0])} />
        </SecretForm>
      )}
    </Line>
  );
}

// AddKey is a key of GitHub for the repositories of an owner or, with none, for all those it reaches. It never takes the
// place of one there is, which could not be read again: that one is changed in its row.
function AddKey({ href, keys }: { href: string; keys: GitHubNow["keys"] }) {
  const [adding, setAdding] = useState(false);
  const [owner, setOwner] = useState("");
  const [saving, setSaving] = useState(false);
  const close = () => {
    setAdding(false);
    setOwner("");
    setSaving(false);
  };
  const name = owner ? "github:" + owner.toLowerCase() : "github";
  // While one is being saved, the one there is may be that very one, of which the page hears before the answer.
  const there = !saving && keys.some((k) => k.name.toLowerCase() === name);
  const own = keys.some((k) => k.name === "github");
  const save = async (key: string) => {
    setSaving(true);
    const took = await saveKey(name)(key);
    if (!took) setSaving(false);
    return took;
  };
  const right = !there && (!owner || /^[A-Za-z0-9][A-Za-z0-9-]{0,38}$/.test(owner));
  return (
    <Line
      end={
        !adding && (
          <Do name="add-key" run={() => setAdding(true)}>
            <Plus /> {t("settings.keyAdd")}
          </Do>
        )
      }
      id="key-new"
      says={<Says>{t(keys.length ? "set.c.key.more" : "set.c.key.none")}</Says>}
      title={t("set.c.key.add")}
    >
      {adding && (
        <SecretForm
          before={
            <>
              <input
                aria-label={t(own ? "set.c.key.ownerOnly" : "set.c.key.owner")}
                autoComplete="off"
                autoFocus
                className={cn(field, "h-8 w-full px-2.25 py-0 phone:h-app-touch")}
                onChange={(e) => setOwner(e.target.value.trim())}
                placeholder={t(own ? "set.c.key.ownerOnly" : "set.c.key.owner")}
                spellCheck={false}
                value={owner}
              />
              {there && (
                <div className="w-full" role="status">
                  <Says name="there">{owner ? t("set.c.key.there", { owner }) : t("set.c.key.ownThere")}</Says>
                </div>
              )}
            </>
          }
          close={close}
          hint={t("settings.keyPaste")}
          label={t("set.c.key.value")}
          ready={right}
          save={save}
        >
          <NewKey href={href} name="GitHub" />
        </SecretForm>
      )}
    </Line>
  );
}

// GitHub connects without a key: kamar registers an app of the user's own there, which they install where they choose.
export function GitHub({ now }: { now: Now }) {
  const [busy, setBusy] = useState(false);
  const g = now.github;
  // The keys below say each how it is: this is only the account.
  const { tone, mark } = gitHubHow({ ...g, keys: [] });
  const newKey = g.web + "/settings/personal-access-tokens/new";
  async function connect() {
    setBusy(true);
    try {
      const here = location.pathname + location.search;
      const { url } = await api<{ url: string }>("/github/connect", { origin: location.origin, back: here.length > 900 ? settingsOver("/", "connections/github") : here });
      if (desktop) {
        openOutside(url);
        toast(t("gh.opened"), { sub: t("gh.openedSub") });
      } else location.assign(url);
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  const disconnect = () =>
    undoable(t("gh.disconnecting"), () => api("/github/disconnect", {}), {
      change: change((c) => ({ github: { ...c.github, connected: false, login: undefined, accounts: null, problem: undefined, held: c.github.keys.length > 0 } })),
    });
  const where = g.accounts === null ? t("set.c.accounts.unknown") : g.accounts.length ? t("gh.on", { accounts: g.accounts.join(", ") }) : t("gh.nowhere");
  return (
    <>
      <section className={block}>
        <Line
          end={
            <>
              <Do disabled={busy} name="connect" run={connect}>
                {t(!g.connected ? "gh.connect" : g.problem ? "gh.again" : "gh.add")}
              </Do>
              {g.connected && (
                <Do name="disconnect" run={disconnect}>
                  {t("gh.disconnect")}
                </Do>
              )}
            </>
          }
          id="github"
          says={
            <>
              <Says>{g.connected ? [t("gh.connected", { login: g.login || "" }), where].join(" · ") : t(g.keys.length ? "set.c.github.byKey" : "set.c.github.none")}</Says>
              {g.problem && (
                <Says name="problem">
                  <span className="text-app-red">{g.problem}</span>
                </Says>
              )}
              {!g.connected && !g.keys.length && <Says name="off">{t("set.c.github.off")}</Says>}
            </>
          }
          title={
            <>
              {t("set.c.account")} <Mark tone={tone}>{mark}</Mark>
            </>
          }
        />
      </section>
      <section className={block}>
        <h3 className={h3}>{t("set.c.keys")}</h3>
        {g.keys.map((k) => (
          <KeyLine
            forget={(c) => {
              const keys = c.github.keys.filter((x) => x.name !== k.name);
              return { github: { ...c.github, keys, held: c.github.connected || keys.length > 0 } };
            }}
            href={newKey}
            key={k.name}
            name={k.name}
            says={t("set.c.key.none")}
            source={k}
            title={k.owner || t("set.c.key.own")}
          />
        ))}
        <AddKey href={newKey} keys={g.keys} />
      </section>
    </>
  );
}

export const Linear = ({ now }: { now: Now }) => (
  <section className={block}>
    <KeyLine
      forget={() => ({ linear: { state: "missing" } })}
      href="https://linear.app/settings/account/security"
      name="linear"
      says={t("settings.linearKeyDesc")}
      source={now.linear}
      title={t("set.c.linear.key")}
    />
  </section>
);

type Written = Omit<Tracker, "guards" | "alerts">;
const blank: Written = { name: "", url: "", secret_name: "" };
const parts: { key: Exclude<keyof Written, "kind">; label: Key; hint?: Key; example?: string }[] = [
  { key: "name", label: "trackers.f.name" },
  { key: "url", label: "trackers.f.url", example: "https://errors.example.com" },
  { key: "secret_name", label: "set.t.secret", hint: "set.t.secret.says", example: "ERRORS_TOKEN" },
  { key: "project", label: "trackers.f.project" },
  { key: "environment", label: "trackers.f.environment", example: "production" },
  { key: "query", label: "trackers.f.query", example: "is:unresolved" },
  { key: "every", label: "trackers.f.every", example: "5m" },
];

// TrackerForm has a tracker as it is being written, which is saved whole, as half of one is of no use.
function TrackerForm({ was, kinds, close }: { was?: Tracker; kinds: string[]; close: () => void }) {
  const [now, setNow] = useState<Written>(() => {
    if (!was) return blank;
    const { guards: _, alerts: __, ...rest } = was;
    return rest;
  });
  const [wrong, setWrong] = useState<{ field?: string; why: string }>();
  const [busy, setBusy] = useState(false);
  const renamed = !!was?.guards.length && now.name.trim() !== was.name;
  async function save() {
    setBusy(true);
    setWrong(undefined);
    try {
      await api("/settings/tracker", { was: was?.name ?? "", tracker: now });
      toast(t("set.t.saved", { name: now.name.trim() }));
      changed();
      close();
    } catch (e) {
      setWrong(trackerRefused(e));
      setBusy(false);
    }
  }
  return (
    <form
      className="grid gap-3 rounded-app-card border border-app-line p-3.5"
      data-tracker-form=""
      onKeyDown={(e) => {
        if (e.key !== "Escape" || !(e.target instanceof HTMLInputElement)) return;
        e.preventDefault();
        e.stopPropagation();
        e.target.blur();
      }}
      onSubmit={(e) => {
        e.preventDefault();
        if (!busy) void save();
      }}
    >
      <div className="flex items-center justify-between gap-3">
        <span className="text-app-mut">{t("trackers.f.kind")}</span>
        <Select
          align="right"
          className="h-8 max-w-80 rounded-app-row border-app-line bg-app-card px-2.25 text-app shadow-none before:hidden hover:bg-app-hov phone:h-app-touch phone:text-sm"
          popup={choices}
          label={t("trackers.f.kind")}
          onChange={(kind) => setNow({ ...now, kind })}
          options={["", ...kinds].map((k) => ({ value: k, label: t(("trackers.kind." + (k || "auto")) as Key) }))}
          value={now.kind ?? ""}
        />
      </div>
      {parts.map((p) => (
        <label className="grid gap-1" key={p.key}>
          <span className="text-app-mut">{t(p.label)}</span>
          <input
            aria-invalid={wrong?.field === p.key || undefined}
            autoComplete="off"
            className={cn(field, "h-8 px-2.25 py-0 aria-invalid:border-app-red phone:h-app-touch")}
            name={p.key}
            onChange={(e) => setNow({ ...now, [p.key]: e.target.value })}
            placeholder={p.key === "query" && now.kind === "other" ? t("trackers.f.queryNone") : p.example}
            spellCheck={false}
            value={now[p.key] ?? ""}
          />
          {p.hint && <span className="text-app-mut text-app-sm">{t(p.hint)}</span>}
        </label>
      ))}
      {renamed && (
        <p className="rounded-app-row bg-app-amber-soft px-3 py-2 text-app-amber text-app-sm" data-renamed="">
          {t("set.t.renamed", { guards: was!.guards.join(", ") })}
        </p>
      )}
      {wrong && (
        <p className="wrap-anywhere text-app-red text-app-sm" role="alert">
          {wrong.why}
        </p>
      )}
      <div className="flex justify-end gap-2">
        <Do name="cancel" run={close}>
          {t("common.cancel")}
        </Do>
        <button className={cn(mainButton, focus)} data-save="" disabled={busy} type="submit">
          {t("settings.save")}
        </button>
      </div>
    </form>
  );
}

function TrackerLine({ tracker: e, kinds }: { tracker: Tracker; kinds: string[] }) {
  const [writing, setWriting] = useState(false);
  const read = e.guards.join(", ");
  const remove = () =>
    undoable(t("set.t.removed", { name: e.name }), () => api("/settings/tracker", { was: e.name, remove: true }), {
      change: change((c) => ({ trackers: c.trackers.filter((x) => x.name !== e.name) })),
      sub: read && t("set.t.left", { guards: read }),
    });
  let alerts: ReactNode;
  if (e.alerts.length)
    alerts = e.alerts.map((a) => {
      const { title, what, whole, steps, to } = alertSays(a);
      return (
        <div className="grid gap-1.5 wrap-anywhere rounded-app-row bg-app-red-soft px-3 py-2.5 text-app-sm not-first:mt-2" data-alert={a.fix} key={a.key} role="status">
          <strong className="font-semibold text-app-red">{title}</strong>
          <span>{what}</span>
          {whole && <Whole text={whole} />}
          <ol className="list-decimal ps-4.5">
            {steps.map((s) => (
              <li key={s}>{s}</li>
            ))}
          </ol>
          <span className="flex flex-wrap items-center gap-2">
            <Do name="again" run={() => void tryAgain(a)}>
              {t("set.t.again")}
            </Do>
            {to !== "/settings/errors" && (
              <a className={cn(under, focus)} {...link(to)}>
                {t("set.t.go")}
              </a>
            )}
          </span>
        </div>
      );
    });
  return (
    <Line
      end={
        !writing && (
          <>
            <Do name="write" run={() => setWriting(true)}>
              {t("settings.keyChange")}
            </Do>
            <Do name="remove" run={remove}>
              {t("common.remove")}
            </Do>
          </>
        )
      }
      id={"tracker-" + e.name}
      says={<Says>{[hostOf(e.url), e.project, e.environment, read ? t("set.t.read", { guards: read }) : t("set.t.unread")].filter(Boolean).join(" · ")}</Says>}
      title={
        <>
          {e.name}
          {!!e.alerts.length && <Mark tone="bad">{t("set.c.stopped")}</Mark>}
        </>
      }
    >
      {(alerts || writing) && (
        <div className="grid gap-2.5">
          {alerts && <div>{alerts}</div>}
          {writing && <TrackerForm close={() => setWriting(false)} kinds={kinds} was={e} />}
        </div>
      )}
    </Line>
  );
}

// Trackers are where the guards of new errors read them. kamar knows that one does not work only when a guard fails to.
export function Trackers({ now }: { now: Now }) {
  const [adding, setAdding] = useState(false);
  return (
    <section className={block}>
      <p className="pb-2 text-app-mut">{t("set.t.says")}</p>
      <div data-row="error_trackers">
        {now.trackers.map((e) => (
          <TrackerLine key={e.name} kinds={now.tracker_kinds} tracker={e} />
        ))}
        {!now.trackers.length && !adding && (
          <p className="py-4 text-center text-app-mut" data-none="">
            {t("trackers.none")}
          </p>
        )}
      </div>
      <div className="mt-3">
        {adding ? (
          <TrackerForm close={() => setAdding(false)} kinds={now.tracker_kinds} />
        ) : (
          <Do name="add-tracker" run={() => setAdding(true)}>
            <Plus /> {t("trackers.add")}
          </Do>
        )}
      </div>
    </section>
  );
}
