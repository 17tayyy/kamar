import { useRef, useState } from "react";
import type { GateChange, GateNow, RepoNow } from "~/data/projectSettings";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { ago } from "~/work/format";
import { splitPaths } from "~/work/gate";
import { focus, plainButton } from "./look";
import { Deeds, Item, Named, NewOne, Typed } from "./ProjectForm";
import { savePart } from "./projectSave";
import { Written } from "./SettingsFields";
import { Says, SetLine, under } from "./SettingsRow";

// useSteady gives each check a key that stays when one of its parts changes, for the field in use not to be lost.
function useSteady(gates: GateNow[]): number[] {
  const had = useRef<{ key: number; g: GateNow }[]>([]);
  const next = useRef(0);
  const left = [...had.current];
  const take = (is: (g: GateNow) => boolean) => {
    const i = left.findIndex((x) => is(x.g));
    return i < 0 ? undefined : left.splice(i, 1)[0].key;
  };
  const same = gates.map((g) => take((x) => x.spec === g.spec));
  const keys = gates.map((g, i) => same[i] ?? take((x) => x.name === g.name) ?? take((x) => x.command === g.command) ?? next.current++);
  had.current = gates.map((g, i) => ({ key: keys[i], g }));
  return keys;
}

// Checks are those of a repository, each changed and taken out in its row, with those its files suggest and what readies
// a copy of it.
export function Checks({ r }: { r: RepoNow }) {
  const keys = useSteady(r.gates);
  const [adding, setAdding] = useState(false);
  const save = (gate: GateChange, name: string) => savePart(r.source, { gate }, name);
  return (
    <>
      {r.gates.map((g, i) => (
        <Check g={g} key={keys[i]} save={(change) => void save({ was: g.spec, ...change }, g.name)} />
      ))}
      {adding ? (
        <NewCheck
          add={async (gate) => {
            if (await save(gate, t("set.p.gates"))) setAdding(false);
          }}
          cancel={() => setAdding(false)}
        />
      ) : (
        <SetLine id="gates" label={t(r.gates.length ? "set.p.gateOther" : "set.p.gateFirst")} says={<Says>{t("set.p.gatesSays")}</Says>}>
          <button className={cn(plainButton, focus)} data-deed="new-gate" onClick={() => setAdding(true)} type="button">
            {t("set.p.addOne")}
          </button>
        </SetLine>
      )}
      {r.found.map((g) => (
        <SetLine
          id={"found-" + g.name}
          key={g.spec}
          label={g.name}
          says={
            <Says>
              <span className="font-mono">{g.command}</span> · {t("set.p.found")}
            </Says>
          }
        >
          <button
            aria-label={t("set.p.addNamed", { name: g.name })}
            className={cn(plainButton, focus)}
            data-found-gate={g.spec}
            onClick={() => void save({ name: g.bare ? "" : g.name, command: g.command, paths: g.paths }, g.name)}
            type="button"
          >
            {t("set.p.addOne")}
          </button>
        </SetLine>
      ))}
      <SetLine id="setup" label={t("set.p.setup")} says={<Says>{t("set.p.setupSays")}</Says>} wide>
        <Written
          className="h-auto py-2 font-mono text-app-sm phone:h-auto"
          label={t("set.p.setup")}
          lines={Math.min(8, Math.max(2, r.setup.split("\n").length))}
          placeholder={t("set.p.setupHint")}
          save={(text) => void (text.trim() !== r.setup && savePart(r.source, { setup: text.trim() }, t("set.p.setup")))}
          value={r.setup}
        />
      </SetLine>
    </>
  );
}

function Check({ g, save }: { g: GateNow; save: (change: GateChange) => void }) {
  const [open, setOpen] = useState(false);
  const { last } = g;
  const mono = "font-mono";
  return (
    <Item
      data-gate={g.name}
      row={
        <SetLine
          id={"gate-" + g.name}
          label={g.name}
          says={
            <>
              <Says>
                <span className="font-mono">{g.command}</span> · {g.paths.length ? t("set.p.in", { paths: g.paths.join(", ") }) : t("set.p.always.in")}
              </Says>
              <Says name="last">
                {last ? (
                  <a className={cn(under, !last.ok && "text-app-red", focus)} {...link("/tasks/" + last.task)}>
                    {t(last.ok ? (last.flaky ? "repo.gateFlaky" : "repo.gatePassed") : "repo.gateFailed")} · {ago(last.at)}
                  </a>
                ) : (
                  t("repo.gateNever")
                )}
              </Says>
            </>
          }
        >
          <Deeds change={() => setOpen(!open)} name={g.name} open={open} remove={() => save({ remove: true })} />
        </SetLine>
      }
    >
      {open && (
        <>
          <Named label={t("set.p.gateName")}>
            <Written className={mono} label={t("set.p.gateName")} placeholder={g.name} save={(name) => save({ name: name.trim() })} value={g.bare ? "" : g.name} />
          </Named>
          <Named label={t("set.p.gatePaths")}>
            <Written
              className={mono}
              label={t("set.p.gatePaths")}
              placeholder={t("repo.gatePathsAll")}
              save={(paths) => save({ paths: splitPaths(paths) })}
              value={g.paths.join(", ")}
            />
          </Named>
          <div className="col-span-full">
            <Named label={t("set.p.gateCommand")}>
              <Written className={mono} label={t("set.p.gateCommand")} save={(command) => save({ command: command.trim() })} value={g.command} />
            </Named>
          </div>
        </>
      )}
    </Item>
  );
}

function NewCheck({ add, cancel }: { add: (gate: GateChange) => void; cancel: () => void }) {
  const [name, setName] = useState("");
  const [command, setCommand] = useState("");
  const [paths, setPaths] = useState("");
  return (
    <NewOne add={() => add({ name: name.trim(), command: command.trim(), paths: splitPaths(paths) })} cancel={cancel} label={t("set.p.gateAdd")} ready={!!command.trim()}>
      <Named label={t("set.p.gateName")}>
        <Typed label={t("set.p.gateName")} placeholder="test" set={setName} start value={name} />
      </Named>
      <Named label={t("set.p.gatePaths")}>
        <Typed label={t("set.p.gatePaths")} placeholder={t("repo.gatePathsAll")} set={setPaths} value={paths} />
      </Named>
      <div className="col-span-full">
        <Named label={t("set.p.gateCommand")}>
          <Typed label={t("set.p.gateCommand")} placeholder="go test ./..." set={setCommand} value={command} />
        </Named>
      </div>
    </NewOne>
  );
}
