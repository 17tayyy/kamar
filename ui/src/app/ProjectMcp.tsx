import { useState } from "react";
import type { McpChange, McpNow, RepoNow } from "~/data/projectSettings";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { joinArgs, parsePairs, splitArgs } from "~/work/mcp";
import { askSure } from "./askSure";
import { Segs } from "./AutoFields";
import { focus, plainButton } from "./look";
import { Deeds, Item, Named, NewOne, Typed } from "./ProjectForm";
import { refused, savePart } from "./projectSave";
import { Written } from "./SettingsFields";
import { Says, SetLine } from "./SettingsRow";
import { useSteady } from "./steady";

type Kind = McpNow["type"];
const sameServer = [
  (a: McpNow, b: McpNow) => a.name === b.name,
  (a: McpNow, b: McpNow) => !!a.url && a.url === b.url,
  (a: McpNow, b: McpNow) => !!a.command && a.command === b.command,
];

// The words of what a server gets with each request, or in its environment.
const pairs = {
  http: { sep: ":", label: "set.p.mcpHeaders", add: "set.p.mcpHeadersSet", hint: "Authorization: Bearer ${ERRORS_TOKEN}" },
  stdio: { sep: "=", label: "set.p.mcpEnv", add: "set.p.mcpEnvSet", hint: "API_KEY=${DOCS_KEY}" },
} as const;

// pairsIn reads what is written, one in each line, or says that one of them is not a name with its value.
function pairsIn(text: string, kind: Kind): Record<string, string> | undefined {
  const lines = text.split("\n").filter((l) => l.trim());
  const read = lines.map((l) => Object.entries(parsePairs(l, pairs[kind].sep))[0]);
  return read.every((p) => p?.[1]) ? Object.fromEntries(read) : undefined;
}

// McpServers are those the agents of a repository may use. Of their headers and variables only the names are known here:
// one is changed by writing it whole again.
export function McpServers({ r }: { r: RepoNow }) {
  const [adding, setAdding] = useState(false);
  const keys = useSteady(r.mcp, sameServer);
  const save = (mcp: McpChange, name: string) => savePart(r.source, { mcp }, name);
  return (
    <>
      {r.mcp.map((m, i) => (
        <Server key={keys[i]} m={m} save={(change) => save({ was: m.name, ...change }, m.name)} />
      ))}
      {adding ? (
        <NewServer
          add={async (mcp) => {
            const took = await save(mcp, mcp.name || t("set.p.mcp"));
            if (took) setAdding(false);
            return took;
          }}
          cancel={() => setAdding(false)}
        />
      ) : (
        <SetLine id="mcp" label={t(r.mcp.length ? "set.p.mcpOther" : "set.p.mcpFirst")} says={<Says>{t("set.p.mcpSays")}</Says>}>
          <button className={cn(plainButton, focus)} data-deed="new-mcp" onClick={() => setAdding(true)} type="button">
            {t("set.p.addOne")}
          </button>
        </SetLine>
      )}
    </>
  );
}

function Server({ m, save }: { m: McpNow; save: (change: McpChange) => Promise<boolean> }) {
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const words = pairs[m.type];
  const mono = "font-mono";
  const keep = async () => {
    const set = pairsIn(text, m.type);
    if (!set) return refused(t("set.p.no.mcp_pair"), m.name);
    setBusy(true);
    // What was written stays in its field until kamar has it.
    if (await save({ set })) setText("");
    setBusy(false);
  };
  const remove = () => askSure({ title: t("set.p.mcpRemove", { name: m.name }), says: t("set.p.mcpRemoveSays"), yes: t("common.remove"), run: () => save({ remove: true }) });
  return (
    <Item
      data-mcp={m.name}
      row={
        <SetLine
          id={"mcp-" + m.name}
          label={m.name}
          says={
            <>
              <Says>
                <span className={mono}>{m.type === "http" ? m.url : [m.command, joinArgs(m.args)].filter(Boolean).join(" ")}</span>
              </Says>
              {!!m.names.length && (
                <Says name="names">
                  {t(words.label)}: <span className={mono}>{m.names.join(", ")}</span>
                </Says>
              )}
              {!!m.missing.length && (
                <Says name="missing">
                  <span className="text-app-amber">{t("set.p.mcpMissing", { names: m.missing.join(", ") })}</span>
                </Says>
              )}
            </>
          }
        >
          <Deeds change={() => setOpen(!open)} name={m.name} open={open} remove={remove} />
        </SetLine>
      }
    >
      {open && (
        <>
          <Named label={t("set.p.mcpName")}>
            <Written className={mono} label={t("set.p.mcpName")} save={(name) => void save({ name: name.trim() })} value={m.name} />
          </Named>
          {m.type === "http" ? (
            <Named label={t("set.p.mcpUrl")}>
              <Written className={mono} label={t("set.p.mcpUrl")} save={(url) => void save({ url: url.trim() })} value={m.url ?? ""} />
            </Named>
          ) : (
            <>
              <Named label={t("set.p.mcpCommand")}>
                <Written className={mono} label={t("set.p.mcpCommand")} save={(command) => void save({ command: command.trim() })} value={m.command ?? ""} />
              </Named>
              <div className="col-span-full">
                <Named label={t("set.p.mcpArgs")}>
                  <Written className={mono} label={t("set.p.mcpArgs")} save={(args) => void save({ args: splitArgs(args) })} value={joinArgs(m.args)} />
                </Named>
              </div>
            </>
          )}
          {!!m.names.length && (
            <div className="col-span-full flex min-w-0 flex-wrap items-center gap-1.5">
              {m.names.map((name) => (
                <span
                  className="inline-flex h-7.5 max-w-full items-center rounded-app-row bg-app-soft ps-2.5 pe-1 font-mono text-app-sm phone:h-app-touch"
                  data-pair={name}
                  key={name}
                >
                  <span className="truncate">{name}</span>
                  <button
                    aria-label={t("common.remove") + " " + name}
                    className={cn("grid size-6 shrink-0 cursor-pointer place-items-center rounded-app-badge text-app-mut hover:text-app-fg phone:size-app-touch", focus)}
                    onClick={() => void save({ unset: [name] })}
                    type="button"
                  >
                    ×
                  </button>
                </span>
              ))}
            </div>
          )}
          <form
            className="col-span-full"
            onSubmit={(e) => {
              e.preventDefault();
              void keep();
            }}
          >
            <Named label={t(words.add)} says={t("set.p.mcpPairsSays", { ref: "${NAME}" })}>
              <Typed label={t(words.add)} lines={2} placeholder={words.hint} set={setText} value={text} />
            </Named>
            <button className={cn(plainButton, "mt-2.5 phone:w-full", focus)} data-deed="save-pairs" disabled={!text.trim() || busy} type="submit">
              {t("set.p.mcpPairsSave")}
            </button>
          </form>
        </>
      )}
    </Item>
  );
}

function NewServer({ add, cancel }: { add: (mcp: McpChange) => Promise<boolean>; cancel: () => void }) {
  const [type, setType] = useState<Kind>("http");
  const [name, setName] = useState("");
  const [target, setTarget] = useState("");
  const [args, setArgs] = useState("");
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const words = pairs[type];
  const http = type === "http";
  const send = async () => {
    const set = pairsIn(text, type);
    if (!set) return refused(t("set.p.no.mcp_pair"), name);
    setBusy(true);
    const where = http ? { url: target.trim() } : { command: target.trim(), args: splitArgs(args) };
    if (!(await add({ name: name.trim(), type, ...where, set }))) setBusy(false);
  };
  const where = t(http ? "set.p.mcpUrl" : "set.p.mcpCommand");
  return (
    <NewOne add={() => void send()} cancel={cancel} label={t("set.p.mcpAdd")} ready={!!name.trim() && !!target.trim() && !busy}>
      <div className="col-span-full">
        <Segs
          label={t("set.p.mcpType")}
          now={type}
          options={[
            ["http", t("set.p.mcpHttp")],
            ["stdio", t("set.p.mcpStdio")],
          ]}
          pick={(to) => {
            setType(to);
            setTarget("");
          }}
        />
      </div>
      <Named label={t("set.p.mcpName")}>
        <Typed label={t("set.p.mcpName")} placeholder="errors" set={setName} start value={name} />
      </Named>
      <Named label={where}>
        <Typed label={where} placeholder={http ? "https://errors.example.com/mcp" : "npx"} set={setTarget} value={target} />
      </Named>
      {!http && (
        <div className="col-span-full">
          <Named label={t("set.p.mcpArgs")}>
            <Typed label={t("set.p.mcpArgs")} placeholder="-y some-mcp-server --read-only" set={setArgs} value={args} />
          </Named>
        </div>
      )}
      <div className="col-span-full">
        <Named label={t(words.label)} says={t("set.p.mcpPairsSays", { ref: "${NAME}" })}>
          <Typed label={t(words.label)} lines={2} placeholder={words.hint} set={setText} value={text} />
        </Named>
      </div>
    </NewOne>
  );
}
