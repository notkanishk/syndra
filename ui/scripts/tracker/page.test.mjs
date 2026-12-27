// The page's script, run in jsdom against a real snapshot.
import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { JSDOM } from "jsdom";
import { makeRepo } from "./fixtures.mjs";
import { snapshot } from "./store.mjs";

const HTML = readFileSync(join(import.meta.dir, "page.html"), "utf8");
const tick = () => new Promise((r) => setTimeout(r, 0));

async function open(files, hash = "", refusal, shape) {
  const root = makeRepo(files);
  const data = { ...snapshot(root, join(root, "comments.json")), branch: "some-branch" };
  shape?.(data);
  const posts = [];
  const { window } = new JSDOM(HTML, {
    url: `http://localhost:4319/${hash}`,
    runScripts: "dangerously",
    beforeParse(w) {
      w.fetch = async (path, init) => {
        if (init) posts.push(JSON.parse(init.body));
        if (init && refusal) return { ok: false, status: 400, json: async () => ({ error: refusal }) };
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

test("a comment carries the title, and a refusal is said", async () => {
  const { all, posts, window } = await open(undefined, "#id=demo:1.1", "That ticket moved.");
  all("#draft")[0].value = "note";
  all("#add")[0].click();
  await tick();
  expect(posts).toEqual([{ id: "demo:1.1", text: "note", title: expect.stringMatching(/^A wrapped item/) }]);
  expect(window.document.querySelector("#status").textContent).toBe("Not saved. That ticket moved.");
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
  const { all, window } = await open({ "openspec/changes/demo/tasks.md": "- [ ] same\n- [ ] same\n" }, "#tab=later");
  all(".row")[1].click();
  expect(all(".row").map((r) => r.ariaCurrent === "true")).toEqual([false, true]);
  expect(window.document.querySelector("#detail a").textContent).toEndWith(":2");
});

test("the header names the branch", async () => {
  const { all } = await open();
  expect(all("header")[0].textContent).toContain("some-branch");
});

test("a leading parenthetical leaves the title for the meta line, data untouched", async () => {
  const { window } = await open();
  const split = (t) => ({ ...window.splitAside(t) });
  expect(split("(the owner's, not an agent's) Rotate (all) keys.")).toEqual({ aside: "the owner's, not an agent's", title: "Rotate (all) keys." });
  expect(split("(found (twice)) . Fix it")).toEqual({ aside: "found (twice)", title: "Fix it" });
  expect(split("(only an aside)")).toEqual({ aside: "", title: "(only an aside)" });
  expect(split("(unclosed aside")).toEqual({ aside: "", title: "(unclosed aside" });
  expect(split("Plain (not leading)")).toEqual({ aside: "", title: "Plain (not leading)" });

  const page = await open({ "openspec/changes/demo/tasks.md": "- [ ] 1.1 (from review) Do `it` now\n" }, "#tab=later");
  const row = page.all(".row")[0];
  expect(row.querySelector(".t").textContent).toBe("Do it now");
  expect(row.querySelector(".t code").textContent).toBe("it");
  expect(row.querySelector(".meta").textContent).toContain("from review");
  row.click();
  expect(page.posts).toEqual([]);
  page.all("#detail button").find((b) => b.textContent === "Done").click();
  expect(page.posts[0].title).toBe("(from review) Do `it` now");
});

test("markdown is built as nodes, so ticket text never becomes markup", async () => {
  const { window } = await open();
  const box = window.document.createElement("div");
  box.append(...window.markdown("Para **bold** and *it* with `<img src=x onerror=alert(1)>`\n<script>alert(1)</script>\n\n- one [x](javascript:alert(1))\n  - nested\n- two\n\n```\n<b>code</b>\n```\nsnake_case_name stays x_id_ too"));
  expect([...box.querySelectorAll("*")].map((n) => n.localName)).toEqual(["p", "strong", "em", "code", "ul", "li", "ul", "li", "li", "pre", "p"]);
  expect([...box.querySelectorAll("*")].flatMap((n) => [...n.attributes])).toEqual([]);
  expect(box.textContent).toContain("<script>alert(1)</script>");
  expect(box.querySelector("pre").textContent).toBe("<b>code</b>");
  expect(box.lastChild.textContent).toBe("snake_case_name stays x_id_ too");

  const bad = await open({ "openspec/changes/demo/tasks.md": "- [ ] 1 <img src=x onerror=alert(1)> **<b>**\n\n  <iframe></iframe>\n" }, "#id=demo:1");
  expect(bad.all("img, iframe, b")).toHaveLength(0);
});

const GROUPED = {
  "openspec/changes/beta/tasks.md": "- [ ] 1 decide [needs-triage]\n- [ ] 2 unsorted\n- [ ] 10 ask [needs-info]\n- [ ] 3 no [wontfix]\n",
  "openspec/changes/alpha/tasks.md": "- [ ] 9 mine [ready-for-human]\n- [ ] 10 P0 urgent [ready-for-human]\n- [ ] 2 mine too [ready-for-human]\n- [ ] 4 bot [ready-for-agent]\n- [ ] 5 (claimed) busy [ready-for-agent]\n",
};

test("Later is grouped by who it waits on, P0 first, then change and number", async () => {
  const { all } = await open(GROUPED, "#tab=later");
  expect(all("#list h3").map((h) => h.textContent)).toEqual(["Needs you 4", "Agents can take 1", "Needs a decision 1", "Unsorted 1"]);
  expect(all("#list summary").map((s) => s.textContent)).toEqual(["Won't do 1"]);
  expect(all("#list .row").map((r) => r.dataset.id.split(":").slice(0, 2).join(":"))).toEqual(
    ["alpha:10", "alpha:2", "alpha:9", "beta:10", "alpha:4", "beta:1", "beta:2"]);
});

test("Home is first, counts what waits, and each number opens that list", async () => {
  const { all, window } = await open({ ...GROUPED,
    "openspec/changes/closed/tasks.md": "- [x] 1 all done\n",
    "openspec/changes/archive/old/tasks.md": "- [x] 1 gone\n" });
  const numbers = () => all(".stat").map((s) => s.textContent);
  expect(numbers()).toEqual(["4Needs you", "1Agent-ready", "1Needs a decision", "0Done this week"]);
  const cards = all(".card:not(.finished)");
  expect(cards.map((c) => c.querySelector("strong").textContent)).toEqual(["Alpha", "Beta"]);
  expect(cards[0].textContent).toContain("3 need you");
  // The bar's fill takes its colour from the card.
  expect(cards[0].style.getPropertyValue("--hue")).not.toBe("");
  expect(cards[0].querySelector(".bar i").style.width).toBe("0%");
  expect(cards[0].textContent).toContain("1 agent-ready");
  expect(all("summary").map((s) => s.textContent)).toContain("Finished changes (1)");
  expect(window.document.querySelector("#list > .cards").textContent).not.toContain("Old");

  all(".stat")[0].click();
  expect(window.location.hash).toContain("tab=later");
  expect(all("#list .row")).toHaveLength(4);
  window.dispatchEvent(new window.KeyboardEvent("keydown", { key: "0" }));
  all(".card:not(.finished)")[1].click();
  expect(all("#list .row")).toHaveLength(3); // beta, with Won't do still folded
});

test("Done lists this week first and draws 30 days", async () => {
  const ago = (days) => new Date(Date.now() - days * 864e5).toISOString();
  const { all } = await open({ "openspec/changes/demo/tasks.md": "- [x] 1 older\n- [x] 2 fresh\n- [x] 3 newest\n- [ ] 4 stuck\n" }, "#tab=done", undefined, (data) => {
    const [a, b, c, d] = data.items;
    Object.assign(a, { doneAt: ago(12) });
    Object.assign(b, { doneAt: ago(3) });
    Object.assign(c, { doneAt: ago(1) });
    Object.assign(d, { addedAt: ago(45) });
    data.activity = Array.from({ length: 30 }, (_, n) => ({ date: `d${n}`, done: n === 29 ? 2 : 0 }));
  });
  expect(all("#list h3").map((h) => h.textContent)).toEqual(["Done this week 2", "Earlier this month 1", "All done, by change 3"]);
  expect(all("#list .row .t").map((t) => t.textContent).slice(0, 3)).toEqual(["newest", "fresh", "older"]);
  expect(all("#list svg rect")).toHaveLength(30);
  const later = await open({ "openspec/changes/demo/tasks.md": "- [ ] 4 stuck\n" }, "#tab=later", undefined, (data) => Object.assign(data.items[0], { addedAt: ago(45) }));
  expect(later.all(".row .meta")[0].textContent).toContain("open 6 weeks");
  expect(later.all(".row .stale")).toHaveLength(1);
});
