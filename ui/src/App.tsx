import { PlugZap } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { Loading } from "./app/Loading";
import { NewShell } from "./app/NewShell";
import { Button } from "./components/ui/button";
import { TooltipProvider } from "./components/ui/tooltip";
import { api, ApiError, changed, startLive, useSignedOut } from "./data/api";
import { forgetKept, kept } from "./data/kept";
import { t } from "./i18n";
import { settle } from "./lib/stored";
import { Message } from "./pages/Message";
import { PairPage } from "./pages/PairPage";
import { page } from "./version";

export function App() {
  const [state, setState] = useState<"checking" | "paired" | "unpaired" | "unreachable">("checking");
  const asking = useRef(false);
  const lost = useRef(false);
  const ended = useSignedOut();
  const check = useCallback(() => {
    // One that kamar has not answered yet is not asked for again: they would all answer together.
    if (asking.current) return;
    asking.current = true;
    api("/me")
      .then(() => {
        startLive();
        setState("paired");
        // What the page asked for while kamar did not answer waits for its pace.
        if (lost.current) changed();
        lost.current = false;
      })
      .catch((e) => {
        const unpaired = e instanceof ApiError && e.status === 401;
        if (unpaired) forgetKept();
        lost.current = !unpaired;
        setState(unpaired ? "unpaired" : "unreachable");
      })
      .finally(() => {
        asking.current = false;
      });
  }, []);
  useEffect(settle, []);
  useEffect(check, [check]);

  // With what this device kept, the app opens at once, and kamar says meanwhile whether the device is paired.
  const [opens] = useState(() => kept("/frame") !== undefined);
  const unreachable = state === "unreachable";
  const away = unreachable && opens;
  useEffect(() => {
    if (!unreachable) return;
    const again = window.setInterval(check, 5_000);
    return () => window.clearInterval(again);
  }, [unreachable, check]);
  if (state === "checking" && !opens) return <Loading />;
  if (state === "unpaired") return <PairPage onPaired={check} />;
  if (unreachable && !away)
    return (
      <Message icon={PlugZap} text={t(ended ? "gate.signedOut" : "gate.unreachable")} title={t(ended ? "gate.signedOutTitle" : "gate.unreachableTitle")}>
        <Button onClick={ended ? page.reload : check}>{t(ended ? "gate.signIn" : "gate.retry")}</Button>
      </Message>
    );
  return (
    <TooltipProvider delay={500}>
      <NewShell away={away} />
    </TooltipProvider>
  );
}
