import { toast } from "~/components/Toast";
import { act } from "~/data/act";
import { api, ApiError } from "~/data/api";
import type { Change } from "~/data/live";
import { onName, onProject, onRepo, withKey, withPart, type KeyPart, type RepoPart } from "~/data/projectSettings";
import { t, type Key } from "~/i18n";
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
  send(
    source,
    "/settings/repo",
    { source, ...part },
    onRepo(source, (r) => withPart(r, part)),
    sub,
  );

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
