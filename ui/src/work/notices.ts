import { retryAlert, type Alert, type AlertFix, type GuardKind, type GuardRun } from "~/data/work";
import { t, tn, type Key } from "~/i18n";
import { at as clockAt, shortRepo } from "~/work/format";
import { healthPath } from "~/work/notes";
import { type Tone } from "~/components/work/Chip";
import { act } from "~/data/act";
import { type Words } from "~/work/librarian";
import { newAppKey, stored } from "~/lib/stored";
import type { Change } from "~/data/live";
import type { Inside } from "~/data/settingsAt";

// guardNoticeText is the title and detail of a time a guard went off, as the Inbox tells it.
export function guardNoticeText(n: GuardRun & { kind: GuardKind; days?: number }, cap?: number): { title: string; detail?: string; tone: Tone } {
  const repo = shortRepo(n.repo || "");
  if (n.kind === "stale_pulls")
    return {
      title: t("inbox.guard.stale", { title: n.subject || "" }),
      detail: [tn("inbox.guard.staleDetail", n.days || 3, { who: n.who || "" }), n.detail].filter(Boolean).join(" · "),
      tone: "orange",
    };
  const after =
    n.outcome === "task"
      ? t("inbox.guard.taskDetail", { id: n.task || "" })
      : n.outcome === "added"
        ? t("inbox.guard.addedDetail", { id: n.task || "" })
        : n.outcome === "waiting"
          ? t("inbox.guard.waitingDetail")
          : n.outcome === "capped"
            ? t("inbox.guard.cappedDetail", { n: cap || 1 })
            : undefined;
  if (n.kind === "errors") {
    const title = n.cause === "regression" ? "inbox.guard.errorBack" : n.cause === "burst" ? "inbox.guard.errorBurst" : "inbox.guard.error";
    return { title: t(title, { source: n.who || "", title: n.subject || "" }), detail: after || n.detail, tone: "red" };
  }
  switch (n.outcome) {
    case "flaky":
      return { title: t("inbox.guard.ciFlaky", { repo }), detail: t("inbox.guard.flakyDetail", { what: n.detail || n.subject || "" }), tone: "yellow" };
    case "billing":
      return { title: t("inbox.guard.ciBilling", { repo }), detail: n.detail, tone: "gray" };
    case "told":
      return { title: t("inbox.guard.ciTold", { repo }), detail: n.detail || n.subject, tone: "red" };
  }
  return { title: t("inbox.guard.ciRed", { repo }), detail: [n.detail, after].filter(Boolean).join(" · "), tone: "red" };
}

// Where is a place of the settings of the new app that a step names: its section, and the row and what is inside it.
export interface Where {
  says: string;
  section: string;
  row?: string;
  inside?: Inside;
}

type Place = "errors" | "github" | "keys" | "projects" | "computers" | "agents";

const placeOf = (place: Place, source?: string): Where => {
  const says = (...names: Key[]) => ["nav.settings" as const, ...names].map((k) => t(k)).join(" › ");
  const inside = source ? { repo: source } : undefined;
  if (place === "keys") return { says: says("set.s.projects", "set.p.keys"), section: "projects", row: inside && "keys", inside };
  if (place === "projects") return { says: says("set.s.projects"), section: "projects", inside };
  if (place === "computers") return { says: says("set.s.computers"), section: place };
  // What reviews the notes is among what the agents do.
  if (place === "agents") return { says: says("set.s.agents"), section: place, row: "review_notes" };
  return { says: says("set.s.connections", `set.c.${place}`), section: "connections/" + place };
};

// The steps that name a place, which the new app has under another name than the one of before.
const placed = {
  tracker: "errors",
  search: "errors",
  secret: "keys",
  token: "keys",
  hosts: "keys",
  github: "github",
  renew: "github",
  expires: "github",
  setup: "projects",
} as const;
type Placed = keyof typeof placed;
const before: Record<Placed, Key> = {
  tracker: "alert.fix.tracker",
  search: "alert.fix.search",
  secret: "alert.fix.secret",
  token: "alert.fix.token",
  hosts: "alert.leak.hosts",
  github: "alert.fix.github",
  renew: "alert.fix.renew",
  expires: "alert.githubToken.detail",
  setup: "alert.fix.setup",
};

const isNew = () => stored(newAppKey) === "on";

// stepOf is a step to fix something, and in the new app where it is done: the step has {place} where it names it.
export function stepOf(fix: string, source?: string, vars: Record<string, string> = {}): { text: string; where?: Where } {
  if (!(fix in placed)) return { text: t(("alert.fix." + fix) as "alert.fix.retry", vars) };
  return { text: t(`alert.now.${fix as Placed}`, { ...vars, place: "{place}" }), where: placeOf(placed[fix as Placed], source) };
}

// stepSays is a step in words, with the names of the app that is on.
function stepSays(fix: Placed | AlertFix, inNew: boolean, vars?: Record<string, string>): string {
  if (!inNew) return t(fix in before ? before[fix as Placed] : (("alert.fix." + fix) as "alert.fix.retry"), vars);
  const { text, where } = stepOf(fix, undefined, vars);
  return text.replace("{place}", where?.says ?? "");
}

// alertSays is what an alert of something kamar stopped tells: its title, what happened, what to do step by step, and
// where in the app to do it, by the names of the app that is on. Its detail, when there is one, goes beside the title in
// place of the last error.
export function alertSays(a: Alert, inNew = isNew()): { title: string; detail?: string; what: string; steps: string[]; to: string } {
  const [repo, number] = (a.name || "").split("#");
  const pull = repo && number ? `/pulls/${repo}/${number}` : "/pulls";
  if (a.kind === "merge_check") {
    return {
      title: t("alert.mergeCheck.title", { name: a.name || "" }),
      what: t("alert.mergeCheck.what", { n: a.times, since: clockAt(a.since), why: a.why }),
      steps: [t("alert.fix.retry"), t("alert.then")],
      to: pull,
    };
  }
  if (a.kind === "no_computer") {
    return {
      title: t("alert.noComputer.title", { name: a.name || "" }),
      what: t("alert.noComputer.what", { name: a.name || "", machine: a.machine || "" }),
      steps: [t("alert.fix.computer", { machine: a.machine || "" }), t("alert.then")],
      to: "/settings/computers",
    };
  }
  if (a.kind === "notes_reviewer") {
    return {
      title: t("alert.notesReviewer.title"),
      what: t("alert.notesReviewer.what", { n: a.times, since: clockAt(a.since), why: a.why }),
      steps: [t("alert.fix.retry"), t("alert.then")],
      to: inNew ? healthPath(inNew) : "/settings/brain",
    };
  }
  if (a.kind === "secret_leak") {
    const setup = !a.ref;
    return {
      title: setup ? t("alert.leak.setupTitle", { repo: a.name || "" }) : t("alert.leak.title", { task: a.ref || "" }),
      what: tn(setup ? "alert.leak.setupWhatN" : "alert.leak.whatN", a.times, { why: a.why }),
      steps: [t(setup ? "alert.leak.setupFix" : "alert.fix.leak"), stepSays("hosts", inNew), t(setup ? "alert.leak.setupThen" : "alert.leak.then")],
      to: setup ? "/settings/repos/" + encodeURIComponent(a.source || a.name || "") + "/secrets" : "/tasks/" + a.ref,
    };
  }
  const where = a.machine || t("alert.server");
  if (a.kind === "setup") {
    return {
      title: t("alert.setup.title", { name: shortRepo(a.name || ""), where }),
      what: tn("alert.setup.what", a.times, { where, since: clockAt(a.since), why: a.why }),
      steps: [stepSays("setup", inNew, { where }), t("alert.setup.then", { where })],
      to: a.source ? "/settings/repos/" + encodeURIComponent(a.source) : "/settings/repos",
    };
  }
  if (a.kind === "plan_usage") {
    return {
      title: t("alert.planUsage.title", { where }),
      what: t(a.machine ? "alert.planUsage.what" : "alert.planUsage.whatServer", { where, folder: a.name || "", n: a.times, since: clockAt(a.since), why: a.why }),
      steps: [t("alert.fix.claude", { where }), t("alert.planUsage.then")],
      to: "/settings/computers",
    };
  }
  if (a.kind === "github_token") {
    const over = !!a.ref && new Date(a.ref).getTime() <= Date.now();
    const when = { name: a.name || "", when: a.ref ? clockAt(a.ref) : "" };
    return {
      title: a.name ? t(over ? "alert.githubToken.titleOverOf" : "alert.githubToken.titleOf", when) : t(over ? "alert.githubToken.titleOver" : "alert.githubToken.title", when),
      detail: stepSays("expires", inNew),
      what: t(over ? "alert.githubToken.whatOver" : "alert.githubToken.what", when),
      steps: [stepSays("renew", inNew), t("alert.githubToken.then")],
      to: "/settings/github",
    };
  }
  const guard = "/guards" + (a.ref ? "?open=" + a.ref : "");
  // Without its repository the list of them is the page, as the secrets of another would take the token.
  const secrets = a.source ? "/settings/secrets?repo=" + encodeURIComponent(a.source) : "/settings/repos";
  const to = { tracker: "/settings/errors", search: "/settings/errors", secret: secrets, token: secrets, github: "/settings/github" }[a.fix as string] || guard;
  return {
    title: t("alert.guard.title", { name: a.name || "" }),
    what: t("alert.guard.what", { n: a.times, since: clockAt(a.since), why: a.why }),
    steps: [stepSays(a.fix, inNew), t("alert.then")],
    to,
  };
}

// goesTo is where in the new app what an alert asks for is done, by its name: a place of the settings, or an address.
export function goesTo(a: Alert): { says: string; where?: Where; to?: string } | undefined {
  const at = (place: Place, source?: string) => {
    const where = placeOf(place, source);
    return { says: where.says, where };
  };
  switch (a.kind) {
    case "merge_check": {
      const [repo, number] = (a.name || "").split("#");
      return { says: t("alert.goes.pull"), to: "/pulls" + (repo && number ? `?work=${repo}/${number}` : "") };
    }
    case "no_computer":
    case "plan_usage":
      return at("computers");
    case "notes_reviewer":
      return at("agents");
    case "setup":
      return at("projects", a.source);
    case "github_token":
      return at("github");
    case "secret_leak":
      return a.ref ? { says: t("alert.goes.work"), to: "/tasks/" + a.ref } : at("keys", a.source);
    case "guard":
      return { says: t("alert.goes.guard"), to: "/guards" + (a.ref ? "?open=" + a.ref : "") };
  }
}

// tryAgain has kamar try again what it stopped, and says so.
export function tryAgain(a: Alert, change?: Change) {
  if (a.kind === "secret_leak") return act(() => retryAlert(a.key), { change, says: t("alert.leak.seenSaid") });
  if (a.kind === "setup" || a.kind === "plan_usage" || a.kind === "github_token") return act(() => retryAlert(a.key), { change, says: t("alert.retriedLater") });
  const name = a.kind === "notes_reviewer" ? t("alert.notesReviewer.name") : a.name || "";
  return act(() => retryAlert(a.key), { change, says: t("alert.retried", { name }) });
}

// librarianWords say the librarian's summary in the user's language.
export const librarianWords: Words = {
  t: (key, vars) => t(key as Key, vars),
  tn: (key, n, vars) => tn(key as Key, n, vars),
};
