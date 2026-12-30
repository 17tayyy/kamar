import { ChevronRight, TriangleAlert } from "lucide-react";
import { useState, type ReactNode } from "react";
import { act } from "~/data/act";
import { api } from "~/data/api";
import type { FrameData } from "~/data/frame";
import type { Alert } from "~/data/work";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { alertSays, goesTo, tryAgain } from "~/work/notices";
import { focus, smallButton } from "./look";
import { settingsLink } from "./settingsNav";

// noticesIn is how many things kamar stopped, the queue when it is paused among them.
export const noticesIn = (frame: FrameData) => (frame.alerts?.length ?? 0) + (frame.paused ? 1 : 0);

const onFrame = (to: (frame: FrameData) => FrameData) => (path: string, data: unknown) => (path === "/frame" ? to(data as FrameData) : data);

const resume = () => act(() => api("/queue", { paused: false }), { change: onFrame((f) => ({ ...f, paused: undefined })), says: t("frame.queue.resumed") });

const retry = (a: Alert) =>
  tryAgain(
    a,
    onFrame((f) => ({ ...f, alerts: f.alerts?.filter((x) => x.key !== a.key) })),
  );

// KamarNotices is what kamar stopped on its own account: of each, what happened, what to do and where, and its button.
export function KamarNotices({ frame }: { frame: FrameData }) {
  return (
    <div className="flex flex-col gap-4 px-4 pb-1.5">
      {frame.paused && <Notice does={{ label: t("frame.queue.resume"), run: resume }} name="queue" title={t("frame.queue.title")} what={t("frame.queue.what")} />}
      {frame.alerts?.map((a) => {
        const { title, what, whole, steps } = alertSays(a);
        const goes = goesTo(a);
        return (
          <Notice
            does={a.kind === "no_room" ? undefined : { label: t(a.kind === "secret_leak" ? "frame.alert.seen" : "frame.alert.again"), run: () => retry(a) }}
            key={a.key}
            name={a.key}
            steps={steps}
            title={title}
            what={what}
            whole={whole}
          >
            {goes && (
              <a
                className={cn("underline decoration-app-line2 underline-offset-3 hover:decoration-app-fg phone:flex phone:min-h-app-touch phone:items-center", focus)}
                data-goes=""
                {...(goes.where ? settingsLink(goes.where.section, goes.where.row, goes.where.inside) : link(goes.to!))}
              >
                {goes.says}
              </a>
            )}
          </Notice>
        );
      })}
    </div>
  );
}

// Whole is all of what failed as it came, of which what is over it says only the start, or says it in plain words: it opens
// with a press.
export function Whole({ text, says = t("frame.alert.whole") }: { text: string; says?: string }) {
  return (
    <details className="group mt-1 text-app-sm phone:text-app" data-whole="">
      <summary
        className={cn(
          "flex w-fit cursor-pointer list-none items-center gap-1 rounded-app-badge text-app-mut hover:text-app-fg phone:min-h-app-touch [&::-webkit-details-marker]:hidden",
          focus,
        )}
      >
        <ChevronRight className="size-3 shrink-0 group-open:rotate-90" />
        {says}
      </summary>
      <p className="mt-1 max-h-60 overflow-y-auto overscroll-contain whitespace-pre-wrap wrap-anywhere rounded-app-row bg-app-soft px-2.5 py-2 text-app-fg2 text-app-xs">{text}</p>
    </details>
  );
}

interface NoticeProps {
  name: string;
  title: string;
  what: string;
  whole?: string;
  steps?: string[];
  // does is its button, none when it goes on its own.
  does?: { label: string; run: () => Promise<unknown> };
  children?: ReactNode;
}

function Notice({ name, title, what, whole, steps, does, children }: NoticeProps) {
  const [busy, setBusy] = useState(false);
  const press = async () => {
    setBusy(true);
    await does?.run();
    setBusy(false);
  };
  return (
    <section aria-label={title} className="not-first:border-app-line not-first:border-t not-first:pt-3.5" data-notice={name}>
      <h2 className="flex gap-1.75 wrap-anywhere font-semibold text-app phone:text-app-touch">
        <TriangleAlert className="mt-0.5 size-3.5 shrink-0 text-app-amber" />
        <span className="min-w-0">{title}</span>
      </h2>
      <p className="mt-1.25 wrap-anywhere text-app-fg2 text-app-sm phone:text-app">{what}</p>
      {whole && <Whole text={whole} />}
      {!!steps?.length && (
        <ol className="mt-1.5 list-decimal ps-4.5 text-app-fg2 text-app-sm phone:text-app">
          {steps.map((s) => (
            <li className="wrap-anywhere" key={s}>
              {s}
            </li>
          ))}
        </ol>
      )}
      <div className="mt-2.5 flex flex-wrap items-center gap-x-3 gap-y-1.5 text-app-sm phone:text-app">
        {does && (
          <button className={cn(smallButton, focus)} data-does="settle" disabled={busy} onClick={() => void press()} type="button">
            {does.label}
          </button>
        )}
        {children}
      </div>
    </section>
  );
}
