import { readFileSync } from "node:fs";
import { expect, test, vi } from "vitest";

// The page where the desktop app asks for the address of kamar serve, which is the app's and runs in its browser.
const html = readFileSync("../app/connect.html", "utf8");
const [body, script] = [/<body>([\s\S]*)<script>/.exec(html)![1], /<script>([\s\S]*)<\/script>/.exec(html)![1]];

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
  const wrong = { ok: false, json: async () => ({ error: "write the address as http://host:port" }) };
  for (const written of ["", "my pc", "ftp://my-pc", "kamar://my-pc"]) {
    expect(await connect(written, wrong)).toBe(written);
    expect(document.querySelector("#error")!.textContent).toBe("write the address as http://host:port");
    expect(document.querySelector<HTMLButtonElement>("#go")!.disabled).toBe(false);
  }
});
