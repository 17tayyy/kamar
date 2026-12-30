import { PlugZap } from "lucide-react";
import { useEffect } from "react";
import { again, useData } from "~/data/api";
import { historyAddress } from "~/data/history";
import { workAddress, workPath, type Work } from "~/data/whole";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { Message } from "~/pages/Message";
import { navigate, query } from "~/router";
import { tabOf } from "~/work/tasktab";
import { Loading } from "./Loading";
import { taskStanding } from "./StateIcon";
import { tabNamed } from "./WorkParts";
import { focus, mainButton } from "./look";

// OpenTask is where the address of a task leads, which had a page of its own: beside the history once it ended, in the inbox
// while it waits for the user, and beside the board until then. One kamar no longer has opens in the history, which says so.
export function OpenTask({ id }: { id: string }) {
  const { data, error, status } = useData<Work>(workPath(id));
  const place = data?.task && taskStanding(data.task).place;
  const ended = status === 404 || place === "done";
  const known = !!data || status === 404;
  useEffect(() => {
    if (!known) return;
    // tabOf knows the tabs that page had, and the parts it had before them; the conversation it had not.
    const named = query("tab");
    const tab = named === "talk" ? named : tabNamed(tabOf(named, query("part")));
    navigate((ended ? historyAddress({}, { work: id }) : workAddress(id, place === "waiting" ? place : undefined)) + (tab && tab !== "summary" ? "&tab=" + tab : ""), true);
  }, [known, place, id]);
  if (!error || known) return <Loading />;
  return (
    <Message icon={PlugZap} text={error} title={t("frame.failed")}>
      <button className={cn(mainButton, focus)} onClick={() => again(workPath(id)!)} type="button">
        {t("gate.retry")}
      </button>
    </Message>
  );
}
