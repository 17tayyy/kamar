import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test } from "vitest";
import { Verdict } from "./TaskSession";

test.each([
  ["no verdict, with why", { approved: false, summary: "", problem: "the reviewer did not finish" }, "The reviewer gave no verdictthe reviewer did not finish"],
  ["the changes it asks for", { approved: false, summary: "It panics." }, "The reviewer asks for changesIt panics."],
  ["its approval", { approved: true, summary: "Fine." }, "The reviewer approved itFine."],
])("the session's card of a review says %s", async (_, review, says) => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  document.body.innerHTML = '<div id="root"></div>';
  const root = createRoot(document.getElementById("root")!);
  await act(async () => root.render(<Verdict review={review} />));
  expect(document.body.textContent).toBe(says);
  await act(async () => root.unmount());
});
