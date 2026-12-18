import { ChevronDown, Zap } from "lucide-react";
import { Button } from "~/components/ui/button";
import { Menu, MenuGroup, MenuGroupLabel, MenuPopup, MenuRadioGroup, MenuRadioItem, MenuTrigger } from "~/components/ui/menu";
import { t } from "~/i18n";

// The permission modes the user picks a conversation's among, by Claude Code's names.
export const modes = ["manual", "acceptEdits", "plan", "auto"] as const;
type Mode = (typeof modes)[number];

const names: Record<Mode, "mode.manual" | "mode.acceptEdits" | "mode.plan" | "mode.auto"> = {
  manual: "mode.manual",
  acceptEdits: "mode.acceptEdits",
  plan: "mode.plan",
  auto: "mode.auto",
};

const isMode = (m: string): m is Mode => (modes as readonly string[]).includes(m);

// ModePicker chooses the permission mode the conversation goes on in. One set outside the app shows by its own name.
export function ModePicker({ mode, onPick }: { mode: string; onPick: (mode: Mode) => void }) {
  return (
    <Menu>
      <MenuTrigger aria-label={t("mode.choose")} render={<Button className="gap-1.5" size="sm" variant="ghost-muted" />}>
        <span>{isMode(mode) ? t(names[mode]) : mode || t("mode.auto")}</span>
        <ChevronDown className="size-3.5" />
      </MenuTrigger>
      <MenuPopup>
        <MenuGroup>
          <MenuGroupLabel>{t("mode.title")}</MenuGroupLabel>
          <MenuRadioGroup onValueChange={(next: string) => isMode(next) && onPick(next)} value={mode}>
            {modes.map((m) => (
              <MenuRadioItem key={m} value={m}>
                {t(names[m])}
              </MenuRadioItem>
            ))}
          </MenuRadioGroup>
        </MenuGroup>
      </MenuPopup>
    </Menu>
  );
}

// FastToggle turns the fast mode of the conversation's Claude Code on or off: fast says how it stands, cooldown while
// Claude Code waits to use it again.
export function FastToggle({ fast, onChange }: { fast: string; onChange: (on: boolean) => void }) {
  const on = fast === "on" || fast === "cooldown";
  return (
    <Button
      aria-label={t("fast.toggle")}
      aria-pressed={on}
      className={on ? "text-foreground" : undefined}
      onClick={() => onChange(!on)}
      size="sm"
      title={fast === "cooldown" ? t("fast.cooldown") : t("fast.toggle")}
      variant="ghost-muted"
    >
      <Zap className={on ? "fill-current" : undefined} />
      {t("fast.name")}
    </Button>
  );
}
