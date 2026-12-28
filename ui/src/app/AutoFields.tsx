import { useRef, useState, type ComponentProps, type ReactNode } from "react";
import { toast } from "~/components/Toast";
import { anyMachine, placeName } from "~/components/work/MachinePicker";
import type { AutoOptions } from "~/data/auto";
import { send, setDraft } from "~/data/drafts";
import type { When } from "~/data/work";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { shortRepo } from "~/work/format";
import { dayName, week } from "~/work/schedules";
import type { Edit, GuardForm, ScheduleForm, Went } from "./autoEdit";
import { doesSays, whenSays } from "./autoView";
import type { Choice } from "./Choose";
import { Editable, Unsaved, useWritten } from "./Editable";
import { Pick as PickOne } from "./ItemPanel";
import { focus } from "./look";
import { repoChoices } from "./ownActions";
import { settingsLink } from "./settingsNav";
import { field } from "./WorkParts";

// Says is a thing one says under its name. With text it is words to read, whose first line is at the height of the name.
function Says({ label, text, children }: { label: string; text?: boolean; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[116px_minmax(0,1fr)] gap-2 py-1.5 phone:grid-cols-1 phone:gap-1 phone:py-2">
      <dt className="flex min-h-7 items-center self-start text-app-mut phone:min-h-0">{label}</dt>
      <dd className={cn("min-w-0 wrap-anywhere", text ? "py-1 phone:py-0" : "flex min-h-7 flex-col justify-center gap-2")}>{children}</dd>
    </div>
  );
}

// Segs is one of a few, kept as it is pressed.
export function Segs<V extends string>({ label, now, options, pick }: { label: string; now: V; options: [V, string][]; pick: (value: V) => void }) {
  return (
    <div aria-label={label} className="flex w-fit max-w-full gap-px rounded-app-row bg-app-soft p-0.5 phone:w-full" role="group">
      {options.map(([value, says]) => (
        <button
          aria-pressed={value === now}
          className={cn(
            "min-h-6 min-w-0 cursor-pointer rounded-app-badge px-2.25 font-medium text-app-mut text-app-sm hover:text-app-fg aria-pressed:bg-app-card aria-pressed:text-app-fg aria-pressed:shadow-app phone:min-h-app-touch phone:flex-auto phone:px-1.5",
            focus,
          )}
          data-set={value}
          key={value}
          onClick={() => value !== now && pick(value)}
          type="button"
        >
          {says}
        </button>
      ))}
    </div>
  );
}

interface SmallProps {
  name: string;
  type: "time" | "number";
  value: string;
  max?: number;
  // no is why what is written there is not taken.
  no: string;
  draft?: string;
  set: (said: string) => Promise<Went>;
}

// Small is an hour or a number, kept as its field is left. Empty, it has again what it had, and so it does, saying why, when
// what it says is not a whole number from 1 or kamar does not accept it; when kamar could not be told, what was written
// stays there to save it.
function Small({ name, type, value, max, no, draft = "", set }: SmallProps) {
  const written = useWritten(draft, (w) => w === value);
  const [text, setText] = useState<string>();
  const [focused, setFocused] = useState(false);
  // had is what a new one had before this was written, as there each good value is kept while it is written.
  const had = useRef(value);
  const number = type === "number";
  // kamar says when it is too much, but for a new one, which it does not know yet.
  const isGood = (said: string) => !number || (Number.isSafeInteger(Number(said)) && Number(said) >= 1 && (!!draft || !max || Number(said) <= max));
  const plain = (said: string) => (number ? String(Number(said)) : said);
  const forget = () => {
    setText(undefined);
    if (draft) setDraft(draft, "");
  };
  // unread says that there is something written which the browser cannot read, and gives as empty.
  const save = async (unread = false) => {
    const all = text ?? written;
    forget();
    const bad = all ? !isGood(all) : unread;
    if (bad) toast(no, { kind: "error" });
    if (!draft) {
      if ((bad || !all) && text !== undefined) void set(had.current);
      return;
    }
    if (bad || !all || plain(all) === value) return;
    const settle = send(draft, plain(all));
    settle((await set(plain(all))) !== "lost");
  };
  return (
    <>
      <input
        aria-label={name}
        className={cn(field, "inline-block h-7.5 px-2.25 py-0 tabular-nums phone:h-app-touch", number ? "w-17" : "w-auto min-w-24")}
        data-passing=""
        data-small={type}
        max={max}
        min={number ? 1 : undefined}
        onBlur={(e) => {
          setFocused(false);
          void save(e.currentTarget.validity.badInput);
        }}
        onChange={(e) => {
          const said = e.target.value;
          if (text === undefined) had.current = value;
          setText(said);
          if (draft) setDraft(draft, said);
          else if (said && isGood(said)) void set(plain(said));
        }}
        onFocus={() => setFocused(true)}
        onKeyDown={(e) => {
          if (e.key === "Enter") e.currentTarget.blur();
        }}
        type={type}
        value={text ?? (written || value)}
      />
      {written && !focused && <Unsaved forget={forget} save={() => void save()} />}
    </>
  );
}

// Pick is as wide as what it says, and not as its column.
const Pick = (props: ComponentProps<typeof PickOne>) => (
  <div className="flex min-w-0">
    <PickOne {...props} />
  </div>
);

const Row = ({ children }: { children: ReactNode }) => <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1.5">{children}</div>;

const toggle = "cursor-pointer border border-app-line font-medium text-app-mut text-app-sm hover:text-app-fg";
const dayLook =
  "grid size-7.5 place-items-center rounded-app-row aria-pressed:border-app-primary aria-pressed:bg-app-primary aria-pressed:text-app-primary-fg aria-pressed:hover:text-app-primary-fg phone:size-app-touch";

function Days({ edit }: { edit: Edit<ScheduleForm> }) {
  const days = edit.form.when.days ?? [];
  const press = (day: string) => {
    const now = edit.latest().when.days ?? [];
    const next = week.filter((d) => (d === day ? !now.includes(d) : now.includes(d)));
    if (!next.length) return void toast(t("auto.keep.day"), { kind: "info" });
    void edit.set({ when: { kind: "week", days: next } });
  };
  return (
    <div aria-label={t("auto.when.days")} className="flex gap-1" role="group">
      {week.map((d) => (
        <button
          aria-label={dayName(d, "long")}
          aria-pressed={days.includes(d)}
          className={cn(toggle, dayLook, focus)}
          data-weekday={d}
          key={d}
          onClick={() => press(d)}
          title={days.length === 1 && days[0] === d ? t("auto.keep.day") : dayName(d, "long")}
          type="button"
        >
          {dayName(d, "narrow")}
        </button>
      ))}
    </div>
  );
}

// normalWhen is a kind of when as it is at first, with the hour it had.
function normalWhen(kind: When["kind"], at = "09:00"): When {
  if (kind === "every") return { kind, every: "1d" };
  return kind === "week" ? { kind, days: ["mon"], at } : { kind, day: 1, at };
}

function WhenField({ edit }: { edit: Edit<ScheduleForm> }) {
  const { when } = edit.form;
  const { kind } = when;
  const set = (w: Omit<When, "kind">) => edit.set({ when: { kind, ...w } });
  const [n, unit] = [String(parseInt(when.every || "", 10) || 1), when.every?.endsWith("h") ? "h" : "d"] as const;
  const at = (
    <Small
      draft={edit.draft?.("at")}
      key="at"
      name={t("auto.when.at")}
      no={t("auto.no.at")}
      set={(said) => set({ at: said })}
      type="time"
      value={(when.at || "").padStart(5, "0")}
    />
  );
  return (
    <>
      <Segs
        label={t("auto.f.when")}
        now={kind}
        options={[
          ["week", t("auto.when.week")],
          ["month", t("auto.when.month")],
          ["every", t("auto.when.every")],
        ]}
        pick={(k) => void edit.set({ when: normalWhen(k, edit.latest().when.at) })}
      />
      {kind === "week" && (
        <Row>
          <Days edit={edit} />
          {at}
        </Row>
      )}
      {kind === "month" && (
        <Row>
          {t("auto.when.onDay")}
          <Small
            draft={edit.draft?.("day")}
            max={31}
            name={t("auto.when.day")}
            no={t("auto.no.day")}
            set={(said) => set({ day: Number(said) })}
            type="number"
            value={String(when.day || 1)}
          />
          {t("auto.when.atHour")}
          {at}
        </Row>
      )}
      {kind === "every" && (
        <Row>
          <Small draft={edit.draft?.("every")} name={t("auto.when.n")} no={t("auto.no.every")} set={(said) => set({ every: Number(said) + unit })} type="number" value={n} />
          <Segs
            label={t("auto.when.n")}
            now={unit}
            options={[
              ["h", t("auto.when.h")],
              ["d", t("auto.when.d")],
            ]}
            pick={(u) => void set({ every: (parseInt(edit.latest().when.every || "", 10) || 1) + u })}
          />
        </Row>
      )}
    </>
  );
}

function MachineField({ now = "", options, pick }: { now?: string; options: AutoOptions; pick: (machine: string) => void }) {
  const names = [...new Set(["", anyMachine, "server", ...options.machines, now])];
  const says = (name: string) => (name ? (name === "server" ? t("auto.where.server") : placeName(name)) : t("auto.where.settings"));
  const choices: Choice[] = names.map((value) => ({ value, label: says(value) }));
  return (
    <Says label={t("auto.f.where")}>
      <Pick choices={choices} name={t("auto.f.where")} now={now} pick={pick}>
        {says(now)}
      </Pick>
    </Says>
  );
}

const reposOf = (options: AutoOptions, had: string[]) => [...new Set([...options.repos.map((r) => r.repo), ...had])].filter(Boolean);

function RepoField({ label, now, options, pick }: { label: string; now: string; options: AutoOptions; pick: (repo: string) => void }) {
  return (
    <Says label={label}>
      <Pick choices={repoChoices(reposOf(options, [now]))} name={label} now={now} pick={pick}>
        {now || "–"}
      </Pick>
    </Says>
  );
}

// Repos are those a guard looks at, or all of them, which is chosen apart: taking the last one out would leave it looking
// at all with no word of it.
function Repos({ edit, options }: { edit: Edit<GuardForm>; options: AutoOptions }) {
  const { repos } = edit.form;
  const names = reposOf(options, repos);
  const press = (repo: string) => {
    const now = edit.latest().repos;
    const next = now.includes(repo) ? now.filter((r) => r !== repo) : [...now, repo];
    if (!next.length) return void toast(t("auto.keep.repo"), { kind: "info" });
    void edit.set({ repos: next });
  };
  const look = cn(toggle, "min-h-7 rounded-app-row px-2.25 aria-pressed:bg-app-sel aria-pressed:text-app-fg phone:min-h-app-touch phone:px-3", focus);
  return (
    <div aria-label={t("auto.f.repos")} className="flex flex-wrap gap-1.5" role="group">
      <button aria-pressed={!repos.length} className={look} data-repo="" onClick={() => edit.latest().repos.length && void edit.set({ repos: [] })} type="button">
        {t("auto.allRepos")}
      </button>
      {names.map((r) => (
        <button aria-pressed={repos.includes(r)} className={look} data-repo={r} key={r} onClick={() => press(r)} title={r} type="button">
          {names.some((o) => o !== r && shortRepo(o) === shortRepo(r)) ? r : shortRepo(r)}
        </button>
      ))}
    </div>
  );
}

// NameField is the name of a new one, with the one it gets when nobody says as its hint.
export function NameField({ edit, hint }: { edit: Edit<ScheduleForm> | Edit<GuardForm>; hint: string }) {
  return (
    <Says label={t("auto.f.name")}>
      <input
        aria-label={t("auto.f.name")}
        className={cn(field, "h-7.5 py-0 phone:h-app-touch")}
        data-new-name=""
        onChange={(e) => void edit.set({ name: e.target.value })}
        placeholder={hint}
        value={edit.form.name}
      />
    </Says>
  );
}

function Does({ edit, children }: { edit: Edit<ScheduleForm>; children?: ReactNode }) {
  const { text } = edit.form;
  if (edit.draft)
    return (
      <Editable draft={edit.draft("text")} name={t("auto.f.does")} needed onSave={async (said) => (await edit.set({ text: said })) === "took"} value={text}>
        {children}
      </Editable>
    );
  return (
    <textarea
      aria-label={t("auto.f.does")}
      autoFocus
      className={cn(field, "field-sizing-content min-h-20 max-h-[60dvh]")}
      data-new-text=""
      onChange={(e) => void edit.set({ text: e.target.value })}
      placeholder={t("auto.doesHint")}
      rows={4}
      value={text}
    />
  );
}

// ScheduleFields is all a scheduled task says, changed where it is read. children is its text as it is read, and named what
// a new one has for its name.
export function ScheduleFields({ edit, options, named, children }: { edit: Edit<ScheduleForm>; options: AutoOptions; named?: ReactNode; children?: ReactNode }) {
  const f = edit.form;
  const does = (
    <Says label={t("auto.f.does")} text={!!edit.draft}>
      <Does edit={edit}>{children}</Does>
    </Says>
  );
  return (
    <dl data-says="">
      {named && does}
      {named}
      <Says label={t("auto.f.when")}>
        <WhenField edit={edit} />
      </Says>
      {!named && does}
      <Says label={t("auto.f.start")}>
        <Segs
          label={t("auto.f.start")}
          now={f.start}
          options={[
            ["auto", t("auto.alone")],
            ["ask", t("auto.start.ask")],
          ]}
          pick={(start) => void edit.set({ start })}
        />
      </Says>
      <Says label={t("auto.f.ends")}>
        <Segs
          label={t("auto.f.ends")}
          now={f.report ? "report" : "pull"}
          options={[
            ["pull", t("auto.ends.pull")],
            ["report", t("auto.ends.report")],
          ]}
          pick={(ends) => void edit.set({ report: ends === "report" })}
        />
      </Says>
      <RepoField label={t("auto.f.repo")} now={f.repo} options={options} pick={(repo) => void edit.set({ repo })} />
      <MachineField now={f.machine} options={options} pick={(machine) => void edit.set({ machine })} />
    </dl>
  );
}

function Tracker({ edit, options }: { edit: Edit<GuardForm>; options: AutoOptions }) {
  const { source = "" } = edit.form;
  const label = t("auto.f.source");
  return (
    <Says label={label}>
      {options.trackers.length || source ? (
        <Pick choices={repoChoices([...new Set([...options.trackers, source])].filter(Boolean))} name={label} now={source} pick={(to) => void edit.set({ source: to })}>
          {source || "–"}
        </Pick>
      ) : (
        <a className={cn("underline underline-offset-3", focus)} data-no-trackers="" {...settingsLink("connections/errors")}>
          {t("guard.f.noTrackers")}
        </a>
      )}
    </Says>
  );
}

// GuardFields is all a guard says. Its kind is only chosen for a new one, whose first fields are in named.
export function GuardFields({ edit, options, named }: { edit: Edit<GuardForm>; options: AutoOptions; named?: ReactNode }) {
  const f = edit.form;
  const tells = f.start === "notify";
  return (
    <dl data-says="">
      {named}
      <Says label={t("auto.f.trigger")} text>
        {whenSays({ is: "watch", of: f })}
      </Says>
      <Says label={t("auto.f.does")} text>
        {doesSays(f)}
      </Says>
      {f.kind === "errors" && <Tracker edit={edit} options={options} />}
      {f.kind === "stale_pulls" && (
        <Says label={t("auto.f.days")}>
          <Row>
            <Small
              draft={edit.draft?.("days")}
              max={90}
              name={t("auto.f.days")}
              no={t("auto.no.idle", { n: 90 })}
              set={(said) => edit.set({ days: Number(said) })}
              type="number"
              value={String(f.days || 3)}
            />
            {tn("auto.daysUnit", f.days || 3)}
          </Row>
        </Says>
      )}
      <Says label={t("auto.f.start")}>
        {f.kind === "stale_pulls" ? (
          t("auto.tells")
        ) : (
          <Segs
            label={t("auto.f.start")}
            now={f.start}
            options={[
              ["auto", t("auto.alone")],
              ["ask", t("auto.start.ask")],
              ["notify", t("auto.tells")],
            ]}
            pick={(start) => void edit.set({ start })}
          />
        )}
      </Says>
      {!tells && (
        <Says label={t("auto.f.cap")}>
          <Row>
            <Small
              draft={edit.draft?.("cap")}
              max={20}
              name={t("auto.f.cap")}
              no={t("auto.no.cap", { n: 20 })}
              set={(said) => edit.set({ cap: Number(said) })}
              type="number"
              value={String(f.cap || 1)}
            />
            {tn("auto.capUnit", f.cap || 1)}
          </Row>
        </Says>
      )}
      {f.kind === "errors" ? (
        <RepoField label={t("auto.f.repo")} now={f.repos[0] || ""} options={options} pick={(repo) => void edit.set({ repos: [repo] })} />
      ) : (
        <Says label={t("auto.f.repos")}>
          <Repos edit={edit} options={options} />
        </Says>
      )}
      {!tells && <MachineField now={f.machine} options={options} pick={(machine) => void edit.set({ machine })} />}
    </dl>
  );
}

export function KindField({ now, pick }: { now: GuardForm["kind"]; pick: (kind: GuardForm["kind"]) => void }) {
  return (
    <Says label={t("auto.f.kind")}>
      <Segs label={t("auto.f.kind")} now={now} options={(["ci", "errors", "stale_pulls"] as const).map((k) => [k, t(`auto.kind.${k}`)])} pick={pick} />
    </Says>
  );
}
