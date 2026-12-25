import { KeyRound } from "lucide-react";
import { useState } from "react";
import { HiddenSecret } from "~/components/work/HiddenSecret";
import type { KeyNow, KeyPart, RepoNow } from "~/data/projectSettings";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { hiddenFromAgent } from "~/work/claudeenv";
import { ago } from "~/work/format";
import { askSure } from "./askSure";
import { focus, plainButton } from "./look";
import { Deeds, Item, Named, NewOne, Typed } from "./ProjectForm";
import { saveKey } from "./projectSave";
import { Written } from "./SettingsFields";
import { Says, SetLine } from "./SettingsRow";

const hostsIn = (text: string) => text.split(/[\s,]+/).filter(Boolean);

// hostsSay is what a key does with addresses and without them, which is whether the agents get its value.
const hostsSay = (checksOnly?: boolean) => t(checksOnly ? "set.p.keyHostsChecks" : "set.p.keyHostsSays");

// Keys are those of a repository by their name. What one is goes to kamar once, and is never shown again nor kept here.
export function Keys({ r, header }: { r: RepoNow; header: string }) {
  const [adding, setAdding] = useState(false);
  return (
    <>
      {r.keys.map((k) => (
        <OneKey header={header} k={k} key={k.name} source={r.source} />
      ))}
      {adding ? (
        <NewKey close={() => setAdding(false)} header={header} source={r.source} />
      ) : (
        <SetLine id="keys" label={t(r.keys.length ? "set.p.keyOther" : "set.p.keyFirst")} says={<Says>{t("set.p.keysSays")}</Says>}>
          <button className={cn(plainButton, focus)} data-deed="new-key" onClick={() => setAdding(true)} type="button">
            {t("set.p.addOne")}
          </button>
        </SetLine>
      )}
    </>
  );
}

function OneKey({ source, k, header }: { source: string; k: KeyNow; header: string }) {
  const [open, setOpen] = useState(false);
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const save = (part: Omit<KeyPart, "name">) => saveKey(source, { name: k.name, ...part });
  const keep = async () => {
    if (!value.trim() || busy) return;
    setBusy(true);
    // What was written stays in its field until kamar has it.
    if (await save({ value: value.trim() })) setValue("");
    setBusy(false);
  };
  const sendTo = (hosts: string[]) => {
    if (hosts.length || !k.hosts.length || k.checks_only) return void save({ hosts });
    // Its field emptied, as to copy another address there, is not yet a value given to the agents.
    askSure({ title: t("set.p.keyOpen", { name: k.name }), says: t("set.p.keyOpenSays"), yes: t("set.p.keyOpenYes"), icon: <KeyRound />, run: () => save({ hosts }) });
  };
  const remove = () => askSure({ title: t("set.p.keyRemove", { name: k.name }), says: t("set.p.keyRemoveSays"), yes: t("common.remove"), run: () => save({ remove: true }) });
  return (
    <Item
      data-key={k.name}
      row={
        <SetLine
          id={"key-" + k.name}
          label={<span className="font-mono">{k.name}</span>}
          says={
            <>
              <Says>{k.hosts.length ? t("secrets.goesTo", { hosts: k.hosts.join(", "), header: k.header || header }) : !k.checks_only && t("set.p.keyAnywhere")}</Says>
              {k.checks_only && <Says name="checks-only">{t("set.p.keyChecks")}</Says>}
              <Says name="updated">{k.updated ? t("set.p.keyUpdated", { when: ago(k.updated) }) : t("set.p.keyNoValue")}</Says>
            </>
          }
        >
          <Deeds change={() => setOpen(!open)} name={k.name} open={open} remove={remove} />
        </SetLine>
      }
    >
      {open && (
        <>
          <form
            className="col-span-full flex items-end gap-2 phone:flex-col phone:items-stretch"
            onSubmit={(e) => {
              e.preventDefault();
              void keep();
            }}
          >
            <div className="min-w-0 flex-1">
              <Named label={t("set.p.keyNew")}>
                <Typed label={t("set.p.keyNew")} secret set={setValue} value={value} />
              </Named>
            </div>
            <button className={cn(plainButton, focus)} data-deed="save-value" disabled={!value.trim() || busy} type="submit">
              {t("set.p.keySave")}
            </button>
          </form>
          <Named label={t("set.p.keyHosts")} says={hostsSay(k.checks_only)}>
            <Written className="font-mono" label={t("set.p.keyHosts")} placeholder="api.example.com" save={(text) => sendTo(hostsIn(text))} value={k.hosts.join(", ")} />
          </Named>
          <Named label={t("set.p.keyHeader")} off={!k.hosts.length}>
            <Written className="font-mono" label={t("set.p.keyHeader")} placeholder={header} save={(text) => void save({ header: text.trim() })} value={k.header} />
          </Named>
        </>
      )}
    </Item>
  );
}

function NewKey({ source, header: usual, close }: { source: string; header: string; close: () => void }) {
  const [name, setName] = useState("");
  const [value, setValue] = useState("");
  const [hosts, setHosts] = useState("");
  const [header, setHeader] = useState("");
  const [busy, setBusy] = useState(false);
  const to = hostsIn(hosts);
  const add = async () => {
    setBusy(true);
    const where = to.length ? { hosts: to, header: header.trim() } : {};
    if (await saveKey(source, { new: true, name, value: value.trim(), ...where })) close();
    else setBusy(false);
  };
  return (
    <NewOne add={() => void add()} cancel={close} label={t("set.p.keyAdd")} ready={!!name && !!value.trim() && !busy}>
      <Named label={t("set.p.keyName")}>
        <Typed label={t("set.p.keyName")} placeholder="API_KEY" set={(text) => setName(text.toUpperCase().replace(/[^A-Z0-9_]/g, "_"))} start value={name} />
      </Named>
      <Named label={t("set.p.keyValue")}>
        <Typed label={t("set.p.keyValue")} secret set={setValue} value={value} />
      </Named>
      <Named label={t("set.p.keyHosts")} says={hostsSay(hiddenFromAgent(name))}>
        <Typed label={t("set.p.keyHosts")} placeholder="api.example.com" set={setHosts} value={hosts} />
      </Named>
      <Named label={t("set.p.keyHeader")} off={!to.length}>
        <Typed label={t("set.p.keyHeader")} placeholder={usual} set={setHeader} value={header} />
      </Named>
      {hiddenFromAgent(name) && (
        <div className="col-span-full">
          <HiddenSecret name={name} onRename={setName} />
        </div>
      )}
    </NewOne>
  );
}
