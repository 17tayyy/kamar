import { toast } from "~/components/Toast";
import { act, undoable } from "~/data/act";
import { api, ApiError, apply } from "~/data/api";
import { base64 } from "~/data/files";
import type { Change } from "~/data/live";
import { mostLogo, onDrawing, onLogo } from "~/data/logos";
import {
  gateOf,
  onAdded,
  onMoved,
  onName,
  onProject,
  onRemoved,
  onRepo,
  withKey,
  withPart,
  type AddedRepo,
  type KeyPart,
  type RepoNow,
  type RepoPart,
} from "~/data/projectSettings";
import { t, tn, type Key } from "~/i18n";
import { projectKey, store, stored } from "~/lib/stored";

// whyNotTaken says in the language of the app why kamar did not take a change of a project, by its code.
function whyNotTaken(e: unknown): string {
  if (!(e instanceof ApiError)) return t("set.no.lost");
  if (e.data.code === "file") return t("set.no.file");
  const key = `set.p.no.${e.data.code}` as Key;
  const said = t(key, (e.data.data || {}) as Record<string, string>);
  return said === key ? t("set.no.other", { why: e.message }) : said;
}

export const refused = (why: string, sub: string) => void toast(why, { kind: "error", sub });

// The changes of a repository, or of a project, go to kamar one after another, for each to be made over the one before.
const last = new Map<string, Promise<unknown>>();

function send(of: string, path: string, body: object, change: Change, sub: string): Promise<boolean> {
  const run = () =>
    api(path, body).catch((e) => {
      throw new Error(whyNotTaken(e));
    });
  const sent = (last.get(of) ?? Promise.resolve()).then(run);
  last.set(
    of,
    sent.catch(() => {}),
  );
  return act(() => sent, { change, sub });
}

export const savePart = (source: string, part: RepoPart, sub: string) =>
  send(source, "/settings/repo", { source, ...part }, part.project ? onMoved(source, part.project) : onRepo(source, (r, all) => withPart(r, part, all.deps)), sub);

const told = (path: string, body: object) =>
  api<{ added?: AddedRepo[] }>(path, body).catch((e) => {
    throw new Error(whyNotTaken(e));
  });

// askProposal has an agent read a repository and propose how to ready and check it.
export const askProposal = (source: string, sub: string) =>
  act(() => told("/settings/repos/detect", { source }), { change: onRepo(source, (r) => ({ ...r, proposal: "detecting", proposed: undefined })), sub });

const decided = (source: string, left: Partial<Pick<RepoNow, "setup" | "verify" | "gates">> = {}) =>
  onRepo(source, (r) => ({ ...r, ...left, proposal: undefined, proposed: undefined }));

export const dismissProposal = (source: string, sub: string) =>
  act(() => told("/settings/repos/suggestion", { source, action: "dismiss" }), { change: decided(source), says: t("suggest.dismissed"), sub });

// acceptProposal sets a repository up as its proposal was left. It goes from sight only once kamar took it, for what was
// changed in it not to be lost.
export async function acceptProposal(source: string, left: { setup: string; verify: string; gates: string[] }, sub: string): Promise<boolean> {
  const took = await act(() => told("/settings/repos/suggestion", { source, action: "accept", ...left }), { sub });
  if (!took) return false;
  apply(decided(source, { ...left, gates: left.gates.map((spec) => gateOf(spec)) })).done();
  toast(t("suggest.accepted"), { sub });
  return true;
}

// addRepos adds the repositories and gives them back as the window has them, or why kamar did not take them.
export async function addRepos(sources: string[]): Promise<AddedRepo[] | string> {
  try {
    const { added = [] } = await told("/settings/repos/add", { sources });
    apply(onAdded(added)).done();
    toast(tn("settings.reposAdded", added.length));
    return added;
  } catch (e) {
    return (e as Error).message;
  }
}

// removeRepo takes a repository out once the time to undo it is over.
export const removeRepo = (source: string, name: string) =>
  undoable(t("settings.removing", { name }), () => told("/settings/repos/drop", { source }), { change: onRemoved(source) });

// saveKey keeps a key, or part of where it goes. Its value goes only to kamar.
export const saveKey = (source: string, part: KeyPart) =>
  send(
    source,
    "/settings/key",
    { source, ...part },
    onRepo(source, (r) => withKey(r, part)),
    part.name,
  );

export const saveAuthor = (name: string, author: string) => send("project", "/settings/project", { name, author }, onProject(name, { author }), t("set.p.author"));

// renameProject changes the name of a project, also of the one the app has chosen.
export async function renameProject(name: string, rename: string) {
  const chosen = stored(projectKey) === name;
  const sent = send("project", "/settings/project", { name, rename }, onName(name, rename), t("set.p.name"));
  if (chosen) store(projectKey, rename);
  const took = await sent;
  // Not taken, the app may have left the one chosen, as none has that name.
  if (!took && chosen && ["", rename].includes(stored(projectKey))) store(projectKey, name);
  return took;
}

// pickLogo has a project told by the logo of its repositories, by one Claude drew or by its initial.
export const pickLogo = (project: string, from: "repo" | "drawn" | "letter", logo?: string) =>
  send("logo " + project, "/settings/logo", { project, pick: from === "drawn" ? logo : from }, onLogo(project, from, logo), t("logo.change"));

export async function uploadLogo(project: string, file: File) {
  if (file.size > mostLogo) return refused(t("set.p.no.logo_big"), file.name);
  const data = await base64(file).catch(() => "");
  if (!data) return refused(t("set.p.no.logo_type"), file.name);
  await act(() => told("/settings/logo", { project, data }), { sub: file.name });
}

export const drawLogos = (project: string, wish: string) => act(() => told("/settings/logo/draw", { project, wish }), { change: onDrawing(project, wish), sub: t("logo.draw") });
