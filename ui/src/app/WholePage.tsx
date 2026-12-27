import { PlugZap } from "lucide-react";
import { again } from "~/data/api";
import type { FrameData } from "~/data/frame";
import type { Kept } from "~/data/kept";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { Message } from "~/pages/Message";
import { Loading } from "./Loading";
import type { AppPage } from "./pages";
import { focus, mainButton } from "./look";

// WholePage is a page of the new app, drawn whole from the one answer it asks for: with what this device kept of it
// while kamar answers, and with nothing kept, the animation in the place of all of it. The frame says when it is old.
export function WholePage({ whole, path, frame, loaded: { data, error } }: { whole: NonNullable<AppPage["whole"]>; path: string; frame: FrameData; loaded: Kept<unknown> }) {
  if (data !== undefined) return whole.show(data as never, frame);
  if (!error) return <Loading />;
  return (
    <Message icon={PlugZap} text={error} title={t("frame.failed")}>
      <button className={cn(mainButton, focus)} onClick={() => again(path)} type="button">
        {t("gate.retry")}
      </button>
    </Message>
  );
}
