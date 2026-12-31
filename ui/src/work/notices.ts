import { retryAlert, type Alert, type AlertFix } from "~/data/work";
import { t, tn, type Key } from "~/i18n";
import { diskSize } from "~/work/disk";
import { at as clockAt, shortRepo } from "~/work/format";
import { healthPath } from "~/work/notes";
import { act } from "~/data/act";
import { type Words } from "~/work/librarian";
import type { Change } from "~/data/live";
import { prsAddress } from "~/data/prs";
import type { Inside } from "~/data/settingsAt";

// Where is a place of the settings that a step names: its section, and the row and what is inside it.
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

// The steps that name a place of the settings.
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

// stepOf is a step to fix something, and where it is done: the step has {place} where it names it.
export function stepOf(fix: string, source?: string, vars: Record<string, string> = {}): { text: string; where?: Where } {
  if (!(fix in placed)) return { text: t(("alert.fix." + fix) as "alert.fix.retry", vars) };
  return { text: t(`alert.now.${fix as Placed}`, { ...vars, place: "{place}" }), where: placeOf(placed[fix as Placed], source) };
}

// stepSays is a step in words.
function stepSays(fix: Placed | AlertFix, vars?: Record<string, string>): string {
  const { text, where } = stepOf(fix, undefined, vars);
  return text.replace("{place}", where?.says ?? "");
}

// longest is how much of what failed an alert tells before it leaves the rest for who asks for it.
const longest = 140;

// startOf is a text in one line, up to a word near the longest, and whether that is not all of it.
function startOf(text: string): [string, boolean] {
  const line = text.replace(/\s+/g, " ").trim();
  if (line.length <= longest) return [line, false];
  return [line.slice(0, longest + 1).replace(/[\s.,:;·]+\S*$/, "") + "…", true];
}

interface Said {
  title: string;
  detail?: string;
  what: string;
  // whole is all of what failed as it came, when what has only its start.
  whole?: string;
  steps: string[];
  to: string;
}

// alertSays is what an alert of something kamar stopped tells: its title, what happened, what to do step by step, and
// where in the app to do it. Its detail, when there is one, goes beside the title in place of the last error.
export function alertSays(a: Alert): Said {
  const [why, more] = startOf(a.why);
  return { ...saysOf({ ...a, why }), whole: more ? a.why.trim() : undefined };
}

function saysOf(a: Alert): Said {
  const [repo, number] = (a.name || "").split("#");
  const pull = prsAddress({}, { work: repo && number && `${repo}/${number}` });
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
      to: healthPath(),
    };
  }
  if (a.kind === "secret_leak") {
    const setup = !a.ref;
    return {
      title: setup ? t("alert.leak.setupTitle", { repo: a.name || "" }) : t("alert.leak.title", { task: a.ref || "" }),
      what: tn(setup ? "alert.leak.setupWhatN" : "alert.leak.whatN", a.times, { why: a.why }),
      steps: [t(setup ? "alert.leak.setupFix" : "alert.fix.leak"), stepSays("hosts"), t(setup ? "alert.leak.setupThen" : "alert.leak.then")],
      to: setup ? "/settings/repos/" + encodeURIComponent(a.source || a.name || "") + "/secrets" : "/tasks/" + a.ref,
    };
  }
  const where = a.machine || t("alert.server");
  if (a.kind === "setup") {
    return {
      title: t("alert.setup.title", { name: shortRepo(a.name || ""), where }),
      what: tn("alert.setup.what", a.times, { where, since: clockAt(a.since), why: a.why }),
      steps: [stepSays("setup", { where }), t("alert.setup.then", { where })],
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
      detail: stepSays("expires"),
      what: t(over ? "alert.githubToken.whatOver" : "alert.githubToken.what", when),
      steps: [stepSays("renew"), t("alert.githubToken.then")],
      to: "/settings/github",
    };
  }
  if (a.kind === "no_room") {
    const names = [where, ...(a.also ?? [])].join(t("alert.noRoom.and"));
    const { free = 0, total = 0, enough = 0 } = a.disk ?? {};
    return {
      title: t("alert.noRoom.title", { where: names }),
      what: t("alert.noRoom.what", { free: diskSize(free), total: diskSize(total) }),
      steps: [t("alert.fix.room"), t("alert.noRoom.then", { enough: diskSize(enough) })],
      to: "/settings/computers",
    };
  }
  const guard = "/guards" + (a.ref ? "?open=" + a.ref : "");
  // Without its repository the list of them is the page, as the secrets of another would take the token.
  const secrets = a.source ? "/settings/secrets?repo=" + encodeURIComponent(a.source) : "/settings/repos";
  const to = { tracker: "/settings/errors", search: "/settings/errors", secret: secrets, token: secrets, github: "/settings/github" }[a.fix as string] || guard;
  return {
    title: t("alert.guard.title", { name: a.name || "" }),
    what: t("alert.guard.what", { n: a.times, since: clockAt(a.since), why: a.why }),
    steps: [stepSays(a.fix), t("alert.then")],
    to,
  };
}

// goesTo is where what an alert asks for is done, by its name: a place of the settings, or an address.
export function goesTo(a: Alert): { says: string; where?: Where; to?: string } | undefined {
  const at = (place: Place, source?: string) => {
    const where = placeOf(place, source);
    return { says: where.says, where };
  };
  switch (a.kind) {
    case "merge_check": {
      const [repo, number] = (a.name || "").split("#");
      return { says: t("alert.goes.pull"), to: prsAddress({}, { work: repo && number && `${repo}/${number}` }) };
    }
    case "no_computer":
    case "no_room":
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
