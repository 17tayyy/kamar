import { expect, test } from "vitest";
import { modelName } from "./ModelPicker";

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
