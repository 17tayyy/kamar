import { ExternalLink } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { toast } from "~/components/Toast";
import { Select, type SelectOption } from "~/components/work/Select";
import { again } from "~/data/api";
import { accountsIn, mostRoom, takesWork, usedByTasks, wheresOf, type AccountNow, type ComputersNow, type Where } from "~/data/computers";
import { windowPath } from "~/data/settingsWindow";
import type { Accounts, KnownAccount } from "~/data/work";
import { locale, t } from "~/i18n";
import { cn } from "~/lib/utils";
import { at } from "~/work/format";
import { chooseAccount, signIn } from "./computersSave";
import { focus, mainButton, plainButton } from "./look";
import { Ring, Usage } from "./Plan";
import { Do, Line, Mark } from "./SettingsBits";
import { picks } from "./SettingsFields";
import { block, h3, Says, SetLine } from "./SettingsRow";
import { field } from "./WorkParts";

const all = new Intl.ListFormat(locale, { type: "conjunction" });
export const whereName = (name: string) => name || t("set.a.server");
const whoOf = (k?: KnownAccount) => k?.email || k?.folder || "";

function Account({ a }: { a: AccountNow }) {
  const where = a.at.map((w) => (w.online ? whereName(w.name) : t("set.a.off", { name: whereName(w.name) })));
  const says = [t("set.a.at", { where: all.format(where) }), a.tasks.length > 0 && t("set.a.spend", { where: all.format(a.tasks.map(whereName)) })];
  return (
    <Line
      id={"account-" + a.key}
      says={
        <>
          <Says name="at">{says.filter(Boolean).join(" · ")}</Says>
          {!a.signedIn && <Says name="signed-out">{t("set.a.signedOut")}</Says>}
          {a.problems.map((p) => (
            <Says key={p} name="problem">
              <span className="text-app-red">{p}</span>
            </Says>
          ))}
          {a.tasks.length > 0 && a.usage?.held_until && (
            <Says name="held">
              <span className="text-app-amber">{t("set.a.held", { when: at(a.usage.held_until) })}</span>
            </Says>
          )}
        </>
      }
      title={
        <>
          {a.signedIn && <Ring percent={a.usage?.week_used_percent} />}
          <span className={cn("min-w-0 wrap-anywhere", !a.email && "font-mono text-app-sm", !a.signedIn && "text-app-mut")}>{a.email || a.folder}</span>
          {a.plan && (
            <Mark>
              <span className="capitalize">{a.plan}</span>
            </Mark>
          )}
        </>
      }
    >
      {a.signedIn && (
        <div className="-mt-2 max-w-105">
          <Usage usage={a.usage} />
        </div>
      )}
    </Line>
  );
}

// TasksOf is which account the tasks of a computer use: one of its own, the one with the most room, or the one it started
// with.
function TasksOf({ w }: { w: Where }) {
  const { accounts: a } = w;
  const now = whoOf(a.known.find((k) => k.folder === usedByTasks(a))) || usedByTasks(a);
  const chosen = a.tasks ?? "";
  const label = w.name ? t("set.a.ofComputer", { name: w.name }) : t("set.a.ofServer");
  const known = a.known.filter((k) => k.signed_in || k.folder === chosen);
  const options: SelectOption[] = [
    { value: "", label: t("set.a.own") },
    { value: mostRoom, label: t("set.a.most") },
    ...known.map((k) => ({ value: k.folder, label: whoOf(k), hint: known.some((o) => o !== k && o.email === k.email) ? k.folder : undefined })),
  ];
  const pick = (folder: string) => {
    if (folder === chosen) return;
    const who = String(options.find((o) => o.value === folder)?.label);
    void chooseAccount(w.name, "tasks", folder, t("set.a.moved", { who }));
  };
  const off = !a.takes || !a.known.length;
  return (
    <SetLine
      id={w.name ? "tasks-" + w.name : "claude_config"}
      label={label}
      off={off}
      says={
        <>
          {(!chosen || chosen === mostRoom) && now && <Says name="now">{t("set.a.most.now", { who: now })}</Says>}
          {!a.takes ? <Says name="old">{t("set.a.old")}</Says> : !a.known.length && <Says name="unknown">{t("set.a.unknown")}</Says>}
          {!w.online && a.known.length > 0 && <Says name="last">{t("set.a.lastSaid")}</Says>}
          {a.problem && (
            <Says name="problem">
              <span className="text-app-red">{a.problem}</span>
            </Says>
          )}
        </>
      }
    >
      <Select align="right" className={picks} disabled={off} label={label} onChange={pick} options={options} value={chosen} />
    </SetLine>
  );
}

// ChatsOf is which account the conversations of a computer use, until they go.
export function ChatsOf({ w }: { w: Where }) {
  const { accounts: a } = w;
  const label = t("set.a.chats.of", { name: whereName(w.name) });
  const chosen = a.chats ?? "";
  const options: SelectOption[] = [
    { value: "", label: t("set.a.chats.same") },
    ...a.known.filter((k) => k.signed_in || k.folder === chosen).map((k) => ({ value: k.folder, label: whoOf(k) })),
  ];
  const pick = (folder: string) => {
    if (folder !== chosen) void chooseAccount(w.name, "chats", folder, t("set.a.chats.moved", { who: String(options.find((o) => o.value === folder)?.label) }));
  };
  return <Select align="right" className={picks} label={label} onChange={pick} options={options} value={chosen} />;
}

const later = 15_000;
const soon = 2_000;

// useFollow keeps up with signing in, which changes by itself on kamar's side, and says when one is done.
function useFollow(wheres: Where[]) {
  const stages = wheres.map((w) => [w.name, w.accounts.login?.stage ?? ""] as const);
  const now = JSON.stringify(stages);
  const before = useRef(new Map<string, string>());
  useEffect(() => {
    for (const [name, stage] of stages) {
      if (!stage && before.current.get(name) === "checking") toast(t("set.a.done", { name: whereName(name) }));
      before.current.set(name, stage);
    }
    const going = stages.filter(([, stage]) => stage && stage !== "failed");
    if (!going.length) return;
    const timer = window.setInterval(() => again(windowPath), going.every(([, stage]) => stage === "code") ? later : soon);
    return () => window.clearInterval(timer);
  }, [now]);
  // One that is cancelled while its code is checked did not end well.
  return (name: string) => before.current.set(name, "");
}

function SigningIn({ w, login, cancel }: { w: Where; login: NonNullable<Accounts["login"]>; cancel: () => void }) {
  const [code, setCode] = useState("");
  const { stage } = login;
  return (
    <div className="mt-2.5 rounded-app-row bg-app-soft p-3.5" data-login={w.name || "server"} data-stage={stage}>
      <p className="font-medium">{t("set.a.signing", { name: whereName(w.name) })}</p>
      <div role="status">
        <Says>{stage === "done" ? t("set.a.checking") : t(`set.a.${stage}`)}</Says>
        {stage === "failed" && login.error && (
          <Says name="why">
            <span className="text-app-red">{login.error}</span>
          </Says>
        )}
      </div>
      {stage === "code" && login.url?.startsWith("https://") && (
        <form
          className="mt-2.5 flex flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (!code.trim()) return;
            void signIn(w.name, { code: code.trim() });
            setCode("");
          }}
        >
          <a className={cn(mainButton, focus)} data-do="open" href={login.url} rel="noreferrer" target="_blank">
            {t("set.a.open")}
            <ExternalLink />
          </a>
          <input
            aria-label={t("set.a.paste")}
            autoComplete="off"
            className={cn(field, "h-8 min-w-44 flex-1 px-2.25 py-0 font-mono phone:h-app-touch")}
            onChange={(e) => setCode(e.target.value)}
            placeholder={t("set.a.paste")}
            spellCheck={false}
            value={code}
          />
          <button className={cn(plainButton, focus)} data-do="finish" disabled={!code.trim()} type="submit">
            {t("set.a.finish")}
          </button>
        </form>
      )}
      <div className="mt-2.5 flex flex-wrap items-center gap-2">
        {stage === "failed" && (
          <Do name="again" run={() => void signIn(w.name, "start")}>
            {t("set.a.again")}
          </Do>
        )}
        <Do
          name="cancel"
          run={() => {
            cancel();
            void signIn(w.name, "cancel");
          }}
        >
          {t(stage === "failed" ? "set.a.shut" : "common.cancel")}
        </Do>
        {stage !== "failed" && <span className="text-app-mut text-app-sm phone:text-app">{t("set.a.stays")}</span>}
      </div>
    </div>
  );
}

// SignIn has another account signed in to: on which computer first, and then how it goes there, which kamar keeps, so that
// closing the window does not cut it.
function SignIn({ wheres }: { wheres: Where[] }) {
  const [asking, setAsking] = useState(false);
  const cancel = useFollow(wheres);
  const whyNot = (w: Where) => (w.accounts.login ? t("set.a.where.busy") : !w.online ? t("set.a.where.off") : !w.accounts.takes ? t("set.a.where.old") : undefined);
  return (
    <section className={block}>
      <Line
        end={
          <Do name="sign-in" run={() => setAsking(!asking)}>
            {t(asking ? "common.cancel" : "set.a.add.go")}
          </Do>
        }
        id="sign-in"
        says={<Says>{t("set.a.add.says")}</Says>}
        title={t("set.a.add")}
      >
        {asking && (
          <div aria-label={t("set.a.where")} role="group">
            <p className="mb-1.5 text-app-fg2">{t("set.a.where")}</p>
            <div className="flex flex-wrap gap-2">
              {wheres.map((w) => {
                const no = whyNot(w);
                return (
                  <span className="flex flex-col gap-0.5" key={w.name}>
                    <button
                      className={cn(plainButton, focus)}
                      data-on={w.name || "server"}
                      disabled={!!no}
                      onClick={() => {
                        setAsking(false);
                        void signIn(w.name, "start");
                      }}
                      type="button"
                    >
                      {w.name || t("computers.server")}
                    </button>
                    {no && <span className="text-app-mut text-app-xs">{no}</span>}
                  </span>
                );
              })}
            </div>
          </div>
        )}
        {wheres.map((w) => w.accounts.login && <SigningIn cancel={() => cancel(w.name)} key={w.name} login={w.accounts.login} w={w} />)}
      </Line>
    </section>
  );
}

// ClaudeAccounts are each account once, with its plan, which one the tasks of each computer use, and signing in to another.
// What the device kept may have a sign-in that is over: it waits for kamar to answer.
export function ClaudeAccounts({ now, fresh }: { now: ComputersNow; fresh: boolean }) {
  const accounts = accountsIn(now);
  const wheres = wheresOf(now);
  const works = wheres.filter((w) => !w.name || now.machines.some((m) => m.name === w.name && takesWork(m)));
  return (
    <>
      <section className={block} data-accounts="">
        {accounts.map((a) => (
          <Account a={a} key={a.key} />
        ))}
        {!accounts.length && <Says name="none">{t("set.a.none")}</Says>}
        {wheres.some((w) => !w.online && w.accounts.known.length) && (
          <div className="mt-2">
            <Says name="off">{t("set.a.off.says")}</Says>
          </div>
        )}
      </section>
      {works.length > 0 && (
        <section className={block}>
          <h3 className={h3}>{t("set.a.tasks")}</h3>
          <Says>{t("set.a.tasks.says")}</Says>
          {works.map((w) => (
            <TasksOf key={w.name} w={w} />
          ))}
        </section>
      )}
      {fresh && works.length > 0 && <SignIn wheres={works} />}
    </>
  );
}

// ChatAccounts are the accounts of the conversations of each of the user's computers, folded beside that of the server.
export const chatWheres = (now: ComputersNow) => wheresOf(now).filter((w) => w.name && w.accounts.known.length);
export const ChatAccounts = ({ now }: { now: ComputersNow }) => (
  <section className={block}>
    {chatWheres(now).map((w) => (
      <SetLine id={"chats-" + w.name} key={w.name} label={t("set.a.chats.of", { name: w.name })}>
        <ChatsOf w={w} />
      </SetLine>
    ))}
  </section>
);
