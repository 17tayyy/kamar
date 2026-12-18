import { Copy, ExternalLink, ListChecks, LogIn, MessageCircle, RotateCcw, UserRound } from "lucide-react";
import { useState } from "react";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { Chip } from "~/components/work/Chip";
import { contextMenu } from "~/components/work/ContextMenu";
import { Input, Switch } from "~/components/work/Form";
import { act } from "~/data/act";
import { api } from "~/data/api";
import type { Accounts, KnownAccount } from "~/data/work";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { ago, at } from "~/work/format";

// MostRoom is what Settings name for the tasks of a computer to go to the account with the most room in its plan.
const MostRoom = "auto";

// Window is one window of an account's plan: its name, a bar and the share used, which warns as it nears where kamar
// stops, and when it starts over.
function Window({ label, percent, pause, resets, over }: { label: string; percent: number; pause?: number; resets?: string; over?: boolean }) {
  const stop = pause || 100;
  const tone = percent >= stop ? "bg-destructive" : percent >= stop - 15 ? "bg-warning" : "bg-foreground/45";
  const when = over ? t("accounts.startedOver") : resets ? t("accounts.resets", { when: ago(resets) }) : "";
  return (
    <div className="flex flex-wrap items-center gap-x-2 text-muted-foreground text-xs">
      <span className="w-14 shrink-0 truncate">{label}</span>
      <span
        aria-label={label}
        aria-valuemax={100}
        aria-valuemin={0}
        aria-valuenow={percent}
        className="h-1 min-w-8 max-w-28 flex-1 overflow-hidden rounded-full bg-foreground/10"
        role="meter"
      >
        <span className={cn("block h-full rounded-full", tone)} style={{ width: Math.min(100, percent) + "%" }} />
      </span>
      <span className="w-9 shrink-0 text-end tabular-nums">{percent} %</span>
      {when && (
        <span className="w-full min-w-0 truncate ps-16 @xs:w-auto @xs:flex-1 @xs:ps-0" title={when}>
          {when}
        </span>
      )}
    </div>
  );
}

// Account is one Claude account of a computer's: whose it is, the folder it is kept in, how much of its plan is used,
// what of the computer's runs with it, and the buttons, also in its menu, that send its tasks or its chats to it.
function Account({
  k,
  tasks,
  chats,
  withTasks,
  busy,
  why,
  choose,
}: {
  k: KnownAccount;
  tasks: boolean;
  chats: boolean;
  withTasks: boolean;
  busy: boolean;
  why?: string;
  choose: (body: { tasks?: string; chats?: string }, says: string) => void;
}) {
  const who = k.email || k.folder;
  const toTasks = () => choose({ tasks: k.folder }, t("accounts.moved", { email: who }));
  const toChats = () => choose({ chats: k.folder }, t("accounts.chatsMoved", { email: who }));
  const item = (close: () => void, run: () => void) => ({
    role: "menuitem",
    onClick: () => {
      close();
      run();
    },
  });
  const copy = () =>
    navigator.clipboard?.writeText(k.folder).then(
      () => toast(t("common.copied")),
      () => {},
    );
  const u = k.usage;
  return (
    <div
      className="flex flex-wrap items-start gap-x-3 gap-y-2 px-3 py-2.5"
      data-account={k.folder}
      {...contextMenu((close) => (
        <>
          {k.signed_in && !tasks && (
            <button {...item(close, toTasks)} disabled={busy || !!why}>
              <ListChecks size={13} /> {t("accounts.useTasks")}
            </button>
          )}
          {k.signed_in && (!chats || withTasks) && (
            <button {...item(close, toChats)} disabled={busy}>
              <MessageCircle size={13} /> {t("accounts.useChats")}
            </button>
          )}
          <button {...item(close, copy)}>
            <Copy size={13} /> {t("accounts.copyFolder")}
          </button>
        </>
      ))}
    >
      <UserRound className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <div className="min-w-0 flex-1 basis-48">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">
          <span className={cn("min-w-0 truncate font-medium", !k.signed_in && "text-muted-foreground")}>{k.email || t("accounts.signedOut")}</span>
          {k.plan && <span className="text-muted-foreground text-xs capitalize">{k.plan}</span>}
          {tasks && <Chip tone="green">{t("accounts.tasks")}</Chip>}
          {chats && (
            <Chip title={withTasks ? t("accounts.chatsWithTasks") : undefined} tone="blue">
              {t("accounts.chats")}
            </Chip>
          )}
        </div>
        <div className="truncate font-mono text-muted-foreground text-xs">{k.folder}</div>
        {u ? (
          <div className="@container mt-1.5 flex flex-col gap-1">
            <Window label={t("plan.fiveHours")} over={u.five_hour_started_over} pause={u.five_hour_pause_percent} percent={u.five_hour_used_percent} resets={u.five_hour_resets} />
            <Window label={t("plan.week")} over={u.week_started_over} pause={u.week_pause_percent} percent={u.week_used_percent} resets={u.week_resets} />
          </div>
        ) : (
          k.signed_in && <div className="mt-1 text-muted-foreground text-xs">{t("accounts.noUsage")}</div>
        )}
        {tasks && u?.held_until && <p className="mt-1 text-warning-foreground text-xs">{t("accounts.held", { when: at(u.held_until) })}</p>}
        {k.problem && <p className="wrap-anywhere mt-1 text-destructive-foreground text-xs">{k.problem}</p>}
      </div>
      {k.signed_in && (!tasks || !chats) && (
        <div className="flex shrink-0 flex-wrap gap-1.5 max-sm:ps-7">
          {!tasks && (
            <Button disabled={busy || !!why} onClick={toTasks} size="sm" title={why} variant="outline">
              {t("accounts.useTasks")}
            </Button>
          )}
          {!chats && (
            <Button disabled={busy} onClick={toChats} size="sm" variant="ghost-muted">
              {t("accounts.useChats")}
            </Button>
          )}
        </div>
      )}
    </div>
  );
}

// SignIn is how signing in to another Claude account goes on a computer: Claude's page to open, the code it gives to
// paste, and what went wrong, if anything.
function SignIn({
  a,
  who,
  busy,
  sign,
  code,
  setCode,
}: {
  a: Accounts;
  who: string;
  busy: boolean;
  sign: (what: "start" | "code" | "cancel") => void;
  code: string;
  setCode: (c: string) => void;
}) {
  const login = a.login!;
  const failed = login.stage === "failed";
  return (
    <div className="flex flex-col gap-2 border-t px-3 py-2.5 text-xs" role="status">
      <p className="font-medium text-sm">{t(`accounts.${login.stage}`, { who })}</p>
      {login.stage === "code" && login.url?.startsWith("https://") && (
        <>
          <p className="text-muted-foreground leading-normal">{t("accounts.codeHow")}</p>
          <form
            className="flex flex-wrap items-center gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              if (code.trim() && !busy) sign("code");
            }}
          >
            <Button render={<a href={login.url} rel="noreferrer" target="_blank" />} size="sm">
              {t("accounts.open")}
              <ExternalLink />
            </Button>
            <Input
              aria-label={t("accounts.paste")}
              autoComplete="off"
              className="h-8 min-w-40 flex-1 font-mono"
              onChange={(e) => setCode(e.target.value)}
              placeholder={t("accounts.paste")}
              value={code}
            />
            <Button disabled={busy || !code.trim()} size="sm" type="submit" variant="outline">
              {t("accounts.finish")}
            </Button>
          </form>
        </>
      )}
      {failed && login.error && <p className="wrap-anywhere text-muted-foreground">{login.error}</p>}
      <div className="flex flex-wrap gap-1.5">
        {failed && (
          <Button disabled={busy} onClick={() => sign("start")} size="sm" variant="outline">
            <RotateCcw />
            {t("accounts.again")}
          </Button>
        )}
        <Button disabled={busy} onClick={() => sign("cancel")} size="sm" variant="ghost-muted">
          {failed ? t("accounts.close") : t("accounts.cancel")}
        </Button>
      </div>
    </div>
  );
}

// AccountsOf are the Claude accounts of a computer, or of kamar's server when name is empty: each with how much of its
// plan is used and whether its tasks or its chats run with it, one click to send them to another, kamar choosing the
// one with the most room on its own, and signing in to one more. A change takes from the next step of each task.
export function AccountsOf({ name, who, a, online = true }: { name: string; who: string; a: Accounts; online?: boolean }) {
  const [busy, setBusy] = useState(false);
  const [code, setCode] = useState("");
  const tasks = a.next || a.in_use || "";
  const chats = a.chats || tasks;
  const auto = a.tasks === MostRoom;
  const why = !a.takes ? t("accounts.old", { who }) : undefined;
  async function choose(body: { tasks?: string; chats?: string }, says: string) {
    setBusy(true);
    if (await act(() => api("/machines/accounts", { name, ...body }))) toast(says);
    setBusy(false);
  }
  async function sign(what: "start" | "code" | "cancel") {
    setBusy(true);
    if ((await act(() => api("/machines/accounts/login", { name, do: what, code: what === "code" ? code.trim() : undefined }))) && what === "code") setCode("");
    setBusy(false);
  }
  const signedIn = a.known.filter((k) => k.signed_in).length;
  return (
    <div className="mt-3 overflow-hidden rounded-lg border" data-accounts={name || "server"}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 bg-muted/40 px-3 py-2">
        <span className="shrink-0 font-medium text-xs">{t("accounts.title")}</span>
        {(signedIn > 1 || auto) && (
          <label className="ms-auto flex items-center gap-2 text-muted-foreground text-xs" title={t("accounts.autoDesc")}>
            {t("accounts.auto")}
            <Switch
              disabled={busy || !!why}
              label={t("accounts.auto")}
              on={auto}
              onChange={(on) => choose({ tasks: on ? MostRoom : tasks }, on ? t("accounts.autoOn") : t("accounts.autoOff"))}
            />
          </label>
        )}
      </div>
      {auto && <p className="border-t px-3 py-2 text-muted-foreground text-xs leading-normal">{t("accounts.autoDesc")}</p>}
      {why && <p className="border-t px-3 py-2 text-muted-foreground text-xs">{why}</p>}
      {a.problem && <p className="wrap-anywhere border-t px-3 py-2 text-destructive-foreground text-xs">{a.problem}</p>}
      <div className="divide-y border-t">
        {a.known.length === 0 && <p className="px-3 py-2.5 text-muted-foreground text-xs">{t("accounts.none", { who })}</p>}
        {a.known.map((k) => (
          <Account busy={busy} chats={k.folder === chats} choose={choose} k={k} key={k.folder} tasks={k.folder === tasks} why={why} withTasks={!a.chats} />
        ))}
      </div>
      {a.login ? (
        <SignIn a={a} busy={busy} code={code} setCode={setCode} sign={sign} who={who} />
      ) : (
        <div className="border-t px-1.5 py-1.5">
          <Button disabled={busy || !!why || !online} onClick={() => sign("start")} size="sm" title={!online ? t("accounts.off", { who }) : why} variant="ghost-muted">
            <LogIn />
            {t("accounts.signIn")}
          </Button>
        </div>
      )}
    </div>
  );
}
