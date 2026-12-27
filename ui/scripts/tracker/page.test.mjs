// The page's script, run in jsdom against a real snapshot.
import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { JSDOM } from "jsdom";
import { makeRepo } from "./fixtures.mjs";
import { snapshot } from "./store.mjs";

const HTML = readFileSync(join(import.meta.dir, "page.html"), "utf8");
const tick = () => new Promise((r) => setTimeout(r, 0));

async function open(files, hash = "") {
  const root = makeRepo(files);
  const data = { ...snapshot(root, join(root, "comments.json")), branch: "some-branch" };
  const posts = [];
  const { window } = new JSDOM(HTML, {
    url: `http://localhost:4319/${hash}`,
    runScripts: "dangerously",
    beforeParse(w) {
      w.fetch = async (path, init) => {
        if (init) posts.push(JSON.parse(init.body));
        return { ok: true, json: async () => data };
      };
      w.matchMedia = () => ({ matches: false });
    },
  });
  await tick();
  const all = (selector) => [...window.document.querySelectorAll(selector)];
  const buttons = () => all("#detail button").map((b) => b.textContent);
  return { window, all, buttons, posts };
}

test("a write carries the title of the ticket shown", async () => {
  const { all, posts } = await open(undefined, "#id=demo:1.1");
  all("#detail button").find((b) => b.textContent === "Done").click();
  expect(posts).toEqual([{ id: "demo:1.1", op: "done", title: expect.stringMatching(/^A wrapped item/) }]);
});

test("a done ticket offers no priority or triage", async () => {
  const { all, buttons } = await open(undefined, "#id=demo:1.2");
  expect(buttons()).toContain("Reopen");
  expect(all("#detail select")).toHaveLength(0);
});

test("an archived ticket offers only a comment", async () => {
  const { all, buttons } = await open({ "openspec/changes/archive/old/tasks.md": "- [ ] 1 gone\n" }, "#id=old:1");
  expect(buttons()).toEqual(["Add comment"]);
  expect(all("#detail select")).toHaveLength(0);
});

test("two tickets with one id select only the row clicked", async () => {
  const { all, window } = await open({ "openspec/changes/demo/tasks.md": "- [ ] same\n- [ ] same\n" });
  all(".row")[1].click();
  expect(all(".row").map((r) => r.ariaCurrent === "true")).toEqual([false, true]);
  expect(window.document.querySelector("#detail a").textContent).toEndWith(":2");
});

test("the header names the branch", async () => {
  const { all } = await open();
  expect(all("header")[0].textContent).toContain("some-branch");
});
