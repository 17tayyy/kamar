import { readFileSync } from "node:fs";
import { expect, test, vi } from "vitest";

// The page where the desktop app asks for the address of kamar serve, which is the app's and runs in its browser.
// app/connect fills in its texts, and the words of the script are these here.
const words = {
  connecting: "Connecting…",
  app: "The app did not answer",
  address: "That is not an address",
  silent: "Nothing answers at {server}",
  other: "What answers at {server} is not kamar ({status})",
};
const html = readFileSync("../app/connect/connect.html", "utf8").replace("{{.Words}}", JSON.stringify(words));
const [body, script] = [/<body>([\s\S]*)<script>/.exec(html)![1], /<script>([\s\S]*)<\/script>/.exec(html)![1]];

const button = () => document.querySelector<HTMLButtonElement>("#go")!;
const error = () => document.querySelector<HTMLElement>("#error")!;

async function connect(written: string, answer = { ok: true, json: async () => ({}) as object }) {
  const post = vi.fn(async (_url: string, _init: { body: string }) => answer);
  vi.stubGlobal("fetch", post);
  document.body.innerHTML = body;
  new Function(script)();
  document.querySelector<HTMLInputElement>("#server")!.value = written;
  document.querySelector("#form")!.dispatchEvent(new Event("submit", { cancelable: true }));
  await vi.waitFor(() => expect(post).toHaveBeenCalled());
  await new Promise((r) => setTimeout(r));
  return JSON.parse(post.mock.calls[0][1].body).server;
}

test.each([
  ["http://peña:7473", "http://xn--pea-8ma:7473"],
  ["Camión.example.org", "http://xn--camin-3ta.example.org"],
  ["https://Kamar.Example.org:443/tasks", "https://kamar.example.org"],
  [" my-pc:7473 ", "http://my-pc:7473"],
  ["http://[::1]:80", "http://[::1]"],
])("the app gets %s as the browser says the origin of its pages", async (written, origin) => {
  expect(await connect(written)).toBe(origin);
});

test("what is no address reaches the app as it is written, which says what is wrong", async () => {
  const wrong = { ok: false, json: async () => ({ error: "address" }) };
  for (const written of ["", "my pc", "ftp://my-pc", "kamar://my-pc"]) {
    expect(await connect(written, wrong)).toBe(written);
    expect(error().textContent).toBe("That is not an address");
    expect(error().hidden).toBe(false);
    expect(button().disabled).toBe(false);
  }
});

test.each([
  [{ error: "silent", server: "http://my-pc:7473" }, "Nothing answers at http://my-pc:7473"],
  [{ error: "other", server: "https://kamar.example.org", status: 502 }, "What answers at https://kamar.example.org is not kamar (502)"],
  [{ error: "one of a later app" }, "The app did not answer"],
])("the page has the words for %o", async (problem, says) => {
  await connect("my-pc:7473", { ok: false, json: async () => problem });
  expect(error().textContent).toBe(says);
  expect(button().disabled).toBe(false);
});

test("an app that does not answer is told too", async () => {
  await connect("my-pc:7473", { ok: true, json: () => Promise.reject(new Error("Unexpected end of JSON input")) });
  expect(error().textContent).toBe("The app did not answer");
});

test("once connected it stays busy, until the app takes the window to kamar", async () => {
  await connect("my-pc:7473");
  expect(button().textContent).toBe("Connecting…");
  expect(button().disabled).toBe(true);
  expect(error().hidden).toBe(true);
});
