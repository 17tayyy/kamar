import { ChevronDown } from "lucide-react";
import { Button } from "~/components/ui/button";
import { Menu, MenuGroup, MenuGroupLabel, MenuPopup, MenuRadioGroup, MenuRadioItem, MenuTrigger } from "~/components/ui/menu";
import { t } from "~/i18n";

// The models by the names Claude Code gives the latest of each, so that none gets old here.
const models = ["fable", "opus", "sonnet", "haiku"];
export const efforts = ["low", "medium", "high", "xhigh", "max"] as const;
type Effort = (typeof efforts)[number];

// modelName is a model as people say it: claude-opus-5-5 is Opus 5.5.
export function modelName(model: string): string {
  const id = /^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?!\d)/.exec(model);
  if (id) return id[1][0].toUpperCase() + id[1].slice(1) + " " + id[2] + (id[3] ? "." + id[3] : "");
  return models.includes(model) ? model[0].toUpperCase() + model.slice(1) : model;
}

const effortName = (effort: string) => (efforts.includes(effort as Effort) ? t(`effort.${effort as Effort}`) : effort);

// ModelPicker chooses the model and the effort Claude goes on with, and says the one that changes. Empty ones are Claude
// Code's own.
export function ModelPicker({ model, effort, onPick }: { model: string; effort: string; onPick: (picked: { model: string } | { effort: string }) => void }) {
  const family = models.find((m) => m === model || model.startsWith(`claude-${m}-`)) || model;
  return (
    <Menu>
      <MenuTrigger aria-label={t("model.choose")} render={<Button className="gap-1.5" size="sm" variant="ghost-muted" />}>
        <span>{model ? modelName(model) : t("model.default")}</span>
        {effort && <span className="opacity-70">{effortName(effort)}</span>}
        <ChevronDown className="size-3.5" />
      </MenuTrigger>
      <MenuPopup>
        <MenuGroup>
          <MenuGroupLabel>{t("model.title")}</MenuGroupLabel>
          <MenuRadioGroup onValueChange={(next: string) => onPick({ model: next })} value={family}>
            <MenuRadioItem value="">{t("model.default")}</MenuRadioItem>
            {models.map((m) => (
              <MenuRadioItem key={m} value={m}>
                {modelName(m === family && model ? model : m)}
              </MenuRadioItem>
            ))}
          </MenuRadioGroup>
        </MenuGroup>
        <MenuGroup>
          <MenuGroupLabel>{t("effort.title")}</MenuGroupLabel>
          <MenuRadioGroup onValueChange={(next: string) => onPick({ effort: next })} value={effort}>
            <MenuRadioItem value="">{t("effort.default")}</MenuRadioItem>
            {efforts.map((e) => (
              <MenuRadioItem key={e} value={e}>
                {effortName(e)}
              </MenuRadioItem>
            ))}
          </MenuRadioGroup>
        </MenuGroup>
      </MenuPopup>
    </Menu>
  );
}
