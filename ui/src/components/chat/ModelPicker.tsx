import { ChevronDown } from "lucide-react";
import { Button } from "~/components/ui/button";
import { Menu, MenuGroup, MenuGroupLabel, MenuPopup, MenuRadioGroup, MenuRadioItem, MenuTrigger } from "~/components/ui/menu";
import { seldom, useLive } from "~/data/api";
import { t } from "~/i18n";

// The models by the names Claude Code gives the latest of each, so that none gets old here.
export const models = ["fable", "opus", "sonnet", "haiku"];
export const efforts = ["low", "medium", "high", "xhigh", "max"] as const;
type Effort = (typeof efforts)[number];

// modelName is a model as people say it: claude-opus-5-5 is Opus 5.5.
export function modelName(model: string): string {
  const id = /^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?!\d)/.exec(model);
  if (id) return id[1][0].toUpperCase() + id[1].slice(1) + " " + id[2] + (id[3] ? "." + id[3] : "");
  return models.includes(model) ? model[0].toUpperCase() + model.slice(1) : model;
}

// The agents kamar talks with besides Claude, by provider: they pick their own model.
export const providers: Record<string, string> = { codex: "Codex", opencode: "OpenCode", gemini: "Gemini" };

// ProviderPicker chooses the agent a new conversation talks with: Claude, or one of providers.
export function ProviderPicker({ provider, onPick }: { provider: string; onPick: (provider: string) => void }) {
  return (
    <Menu>
      <MenuTrigger aria-label={t("provider.choose")} render={<Button className="gap-1.5" size="sm" variant="ghost-muted" />}>
        <span>{providers[provider] || "Claude"}</span>
        <ChevronDown className="size-3.5" />
      </MenuTrigger>
      <MenuPopup>
        <MenuRadioGroup onValueChange={(next: string) => onPick(next)} value={provider in providers ? provider : ""}>
          <MenuRadioItem value="">Claude</MenuRadioItem>
          {Object.entries(providers).map(([id, name]) => (
            <MenuRadioItem key={id} value={id}>
              {name}
            </MenuRadioItem>
          ))}
        </MenuRadioGroup>
      </MenuPopup>
    </Menu>
  );
}

// AgentModel is a model an agent of the providers offers, as it last said.
export interface AgentModel {
  id: string;
  name?: string;
}

// AgentModelPicker chooses the model a conversation with one of providers starts with, among those its agent offers. Empty
// is its own, the only one before the agent has said which it offers.
export function AgentModelPicker({ provider, model, onPick }: { provider: string; model: string; onPick: (model: string) => void }) {
  const { data } = useLive<AgentModel[]>("/chats/models?provider=" + encodeURIComponent(provider), seldom);
  const offered = data || [];
  const chosen = offered.find((m) => m.id === model);
  return (
    <Menu>
      <MenuTrigger aria-label={t("model.choose")} render={<Button className="gap-1.5" size="sm" variant="ghost-muted" />}>
        <span>{chosen ? chosen.name || chosen.id : model || t("model.default")}</span>
        <ChevronDown className="size-3.5" />
      </MenuTrigger>
      <MenuPopup>
        <MenuGroup>
          <MenuGroupLabel>{t("model.title")}</MenuGroupLabel>
          <MenuRadioGroup onValueChange={(next: string) => onPick(next)} value={model}>
            <MenuRadioItem value="">{t("model.default")}</MenuRadioItem>
            {offered.map((m) => (
              <MenuRadioItem key={m.id} value={m.id}>
                {m.name || m.id}
              </MenuRadioItem>
            ))}
          </MenuRadioGroup>
        </MenuGroup>
      </MenuPopup>
    </Menu>
  );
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
