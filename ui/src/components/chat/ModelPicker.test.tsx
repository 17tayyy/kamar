import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test } from "vitest";
import { t } from "~/i18n";
import { ModelPicker, modelName } from "./ModelPicker";

test("a model is said as people do", () => {
  expect(["claude-opus-5-5", "claude-haiku-5-5-20261001", "claude-sonnet-5", "opus", "my-model", ""].map(modelName)).toEqual([
    "Opus 5.5",
    "Haiku 5.5",
    "Sonnet 5",
    "Opus",
    "my-model",
    "",
  ]);
});

test("the model and the effort change one at a time, also back to Claude Code's own", async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const box = document.body.appendChild(document.createElement("div"));
  const root = createRoot(box);
  const picked: object[] = [];
  await act(async () => root.render(<ModelPicker effort="high" model="claude-opus-5-5" onPick={(p) => picked.push(p)} />));
  const pick = async (name: string) => {
    if (!document.querySelector('[role="menuitemradio"]')) await act(async () => box.querySelector("button")!.click());
    await act(async () => [...document.querySelectorAll<HTMLElement>('[role="menuitemradio"]')].find((i) => i.textContent === name)!.click());
  };
  await pick(t("model.default"));
  await pick(t("effort.default"));
  await pick("Haiku");
  expect(picked).toEqual([{ model: "" }, { effort: "" }, { model: "haiku" }]);
  act(() => root.unmount());
  box.remove();
});
