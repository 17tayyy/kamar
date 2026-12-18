import { Monitor, Moon, Sun } from "lucide-react";
import { Button } from "~/components/ui/button";
import { t } from "~/i18n";
import { setTheme, themes, useTheme } from "~/theme";

const icons = { system: Monitor, light: Sun, dark: Moon };

// ThemeChoice is how kamar looks on this device.
export function ThemeChoice() {
  const theme = useTheme();
  return (
    <div aria-label={t("theme.title")} className="flex gap-0.5 rounded-lg border bg-muted p-0.5" role="group">
      {themes.map((name) => {
        const Icon = icons[name];
        return (
          <Button
            aria-pressed={theme === name}
            className="aria-pressed:border-border aria-pressed:bg-popover aria-pressed:text-foreground aria-pressed:shadow-xs dark:aria-pressed:bg-input"
            key={name}
            onClick={() => setTheme(name)}
            size="sm"
            variant="ghost-muted"
          >
            <Icon />
            {t(`theme.${name}`)}
          </Button>
        );
      })}
    </div>
  );
}
