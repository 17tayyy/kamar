import { PlugZap } from "lucide-react";
import { Button } from "~/components/ui/button";
import { again, often } from "~/data/api";
import { useKept } from "~/data/kept";
import { t } from "~/i18n";
import { Message } from "~/pages/Message";
import { Loading } from "./Loading";
import type { AppPage } from "./pages";

// WholePage is a page of the new app, drawn whole from the one answer it asks for: with what this device kept of it
// while kamar answers, and with nothing kept, the animation in the place of all of it.
export function WholePage({ whole }: { whole: NonNullable<AppPage["whole"]> }) {
  const { data, error } = useKept(whole.path, often);
  if (data !== undefined) return whole.show(data as never);
  if (!error) return <Loading />;
  return (
    <Message icon={PlugZap} text={error} title={t("frame.failed")}>
      <Button onClick={() => again(whole.path)}>{t("gate.retry")}</Button>
    </Message>
  );
}
