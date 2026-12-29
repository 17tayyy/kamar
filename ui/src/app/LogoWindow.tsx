import { Image, Sparkles, Upload, X } from "lucide-react";
import { useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { often, useData } from "~/data/api";
import type { FrameData } from "~/data/frame";
import { logoPath, type LogoNow } from "~/data/logos";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { askLogo, logoAsked, watchLogo } from "./askLogo";
import { Layer } from "./Layer";
import { Loading } from "./Loading";
import { focus, iconButton, mainButton } from "./look";
import { LogoMark } from "./ProjectMark";
import { drawLogos, pickLogo, uploadLogo } from "./projectSave";
import { field } from "./WorkParts";

// LogoWindow changes the logo of the project askLogo names. What is pressed in it is the logo at once.
export function LogoWindow({ phone, projects }: { phone: boolean; projects: FrameData["projects"] }) {
  const project = useSyncExternalStore(watchLogo, logoAsked);
  const at = projects.findIndex((p) => p.name === project);
  return (
    <Layer label={t("logo.title", { project })} onClose={() => askLogo()} open={!!project} phone={phone}>
      {project && <Logo at={at} key={project} project={project} />}
    </Layer>
  );
}

// A tile has a logo over what it is, and a thicker edge when it is the one of the project.
const tile =
  "flex min-w-0 cursor-pointer flex-col items-center gap-2 rounded-app-card border border-app-line px-1 pt-3.5 pb-2.5 text-center text-app-sm hover:bg-app-hov aria-pressed:border-app-primary aria-pressed:font-medium aria-pressed:ring-1 aria-pressed:ring-app-primary disabled:cursor-default disabled:opacity-50 disabled:hover:bg-transparent phone:text-app";

interface TileProps {
  on: boolean;
  off?: boolean;
  name: string;
  label: string;
  says?: string;
  hint?: string;
  run: () => void;
  children: ReactNode;
}

function Tile({ on, off, name, label, says, hint, run, children }: TileProps) {
  return (
    <button aria-pressed={on} className={cn(tile, focus)} data-logo-from={name} disabled={off} onClick={run} title={hint} type="button">
      {children}
      <span className="max-w-full">
        <span className="block">{label}</span>
        {says && <span className="block text-app-mut text-app-xs phone:text-app-sm">{says}</span>}
      </span>
    </button>
  );
}

const empty = "grid size-11 place-items-center rounded-app-card bg-app-gray-soft text-app-mut [&>svg]:size-5";

function Logo({ project, at }: { project: string; at: number }) {
  const { data, error } = useData<LogoNow>(logoPath(project), often);
  const file = useRef<HTMLInputElement>(null);
  const [sending, setSending] = useState(false);
  const upload = async (picked?: File) => {
    if (!picked) return;
    setSending(true);
    await uploadLogo(project, picked);
    setSending(false);
  };
  return (
    <>
      <div className="flex shrink-0 items-center gap-2.5 px-4.5 pt-4 pb-3">
        <h2 className="min-w-0 flex-1 truncate font-semibold phone:text-app-touch">{t("logo.title", { project })}</h2>
        <button aria-label={t("common.close")} className={cn(iconButton, "phone:size-app-touch", focus)} onClick={() => askLogo()} type="button">
          <X />
        </button>
      </div>
      {data ? (
        <div className="min-h-0 overflow-y-auto px-4.5 pb-4.5" data-logo-window={project}>
          <div aria-label={t("logo.from")} className="grid grid-cols-4 gap-2 phone:grid-cols-3" role="group">
            <Tile
              label={t("logo.repo")}
              name="repo"
              off={!data.repo}
              on={data.from === "repo"}
              run={() => void pickLogo(project, "repo", data.repo)}
              says={data.repo ? undefined : t("logo.none")}
            >
              {data.repo ? (
                <LogoMark at={at} logo={data.repo} name={project} size="huge" />
              ) : (
                <span aria-hidden="true" className={empty}>
                  <Image />
                </span>
              )}
            </Tile>
            <Tile label={t("logo.upload")} name="mine" off={sending} on={data.from === "mine"} run={() => file.current?.click()} hint={t("logo.types")}>
              {data.from === "mine" ? (
                <LogoMark at={at} logo={data.logo} name={project} size="huge" />
              ) : (
                <span aria-hidden="true" className={empty}>
                  <Upload />
                </span>
              )}
            </Tile>
            <Tile label={t("logo.letter")} name="letter" on={data.from === "letter"} run={() => void pickLogo(project, "letter")}>
              <LogoMark at={at} name={project} size="huge" />
            </Tile>
            <input
              accept=".png,.jpg,.jpeg,.webp,.svg,.ico"
              aria-label={t("logo.upload")}
              className="hidden"
              onChange={(e) => {
                void upload(e.target.files?.[0]);
                // The same file can be picked again.
                e.target.value = "";
              }}
              ref={file}
              type="file"
            />
          </div>
          <Drawn at={at} data={data} project={project} />
        </div>
      ) : error ? (
        <p className="px-4.5 pb-4.5 text-app-mut">{error}</p>
      ) : (
        <Loading />
      )}
    </>
  );
}

function Drawn({ project, at, data: { drawn, held, draws, logo } }: { project: string; at: number; data: LogoNow }) {
  const [wish, setWish] = useState(drawn.wish ?? "");
  const drawing = drawn.state === "drawing";
  const logos = drawn.logos ?? [];
  const off = !draws || !!held;
  const says = !draws
    ? t("set.p.no.logo_no_agents")
    : held
      ? t("logo.held")
      : drawing
        ? t("logo.drawing")
        : drawn.state === "failed"
          ? t(drawn.why ? `logo.failed.${drawn.why}` : "logo.failed")
          : "";
  const warns = held || drawn.state === "failed";
  return (
    <section aria-label={t("logo.draw")} className="mt-5">
      <h3 className="mb-2 font-semibold phone:text-app-touch">{t("logo.draw")}</h3>
      <form
        className="flex gap-2 phone:flex-col"
        onSubmit={(e) => {
          e.preventDefault();
          if (!off && !drawing) void drawLogos(project, wish.trim());
        }}
      >
        <input
          aria-label={t("logo.wish")}
          className={cn(field, "h-8 min-w-0 flex-1 px-2.25 py-0 phone:h-app-touch phone:flex-none")}
          data-passing=""
          maxLength={500}
          onChange={(e) => setWish(e.target.value)}
          placeholder={t("logo.wishHint")}
          value={wish}
        />
        <button className={cn(mainButton, focus)} data-deed="draw" disabled={off || drawing} title={t("logo.spends")} type="submit">
          <Sparkles />
          {t(logos.length ? "logo.again" : "logo.go")}
        </button>
      </form>
      <p className={cn("mt-2 text-app-sm empty:hidden phone:text-app", warns && !drawing ? "text-app-amber" : "text-app-mut")} data-draw-says="" role="status" title={drawn.error}>
        {says}
      </p>
      {(drawing || logos.length > 0) && (
        // The one picked of before the last four goes after them, in the same row.
        <div className={cn("mt-3 grid gap-2", !drawing && logos.length > 4 ? "grid-cols-5" : "grid-cols-4")} data-drawings={drawing ? "drawing" : logos.length}>
          {drawing
            ? [0, 1, 2, 3].map((n) => (
                <span aria-hidden="true" className={cn(tile, "pointer-events-none text-app-mut")} key={n}>
                  <span className="size-11 animate-pulse rounded-app-card bg-app-gray-soft motion-reduce:animate-none" />
                  {t("logo.option", { n: n + 1 })}
                </span>
              ))
            : logos.map((id, n) => (
                <button aria-pressed={id === logo} className={cn(tile, focus)} data-drawing={id} key={id} onClick={() => void pickLogo(project, "drawn", id)} type="button">
                  <LogoMark at={at} logo={id} name={project} size="huge" />
                  <span className="max-w-full truncate">{t("logo.option", { n: n + 1 })}</span>
                </button>
              ))}
        </div>
      )}
    </section>
  );
}
