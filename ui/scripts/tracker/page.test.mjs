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
  expect(numbers()).toEqual(["4 Needs you", "1 Agent-ready", "1 Needs a decision", "0 Done this week"]);
  const cards = all(".card:not(.finished)");
  expect(cards.map((c) => c.querySelector("strong").textContent)).toEqual(["alpha", "beta"]);
  expect(cards[0].textContent).toContain("3 need you");
  // The bar's fill takes its colour from the card.
  expect(cards[0].style.getPropertyValue("--hue")).not.toBe("");
  expect(cards[0].querySelector(".bar i").style.width).toBe("0%");
  expect(cards[0].textContent).toContain("1 agent-ready");
  expect(all("summary").map((s) => s.textContent)).toContain("Finished changes (1)");
  expect(window.document.querySelector("#list > .cards").textContent).not.toContain("old");

  all(".stat")[0].click();
  expect(window.location.hash).toContain("tab=later");
  expect(all("#list .row")).toHaveLength(4);
  window.dispatchEvent(new window.KeyboardEvent("keydown", { key: "0" }));
  all(".card:not(.finished)")[1].click();
  expect(all("#list .row")).toHaveLength(4); // beta, its Won't do opened by the filter
});

test("Done lists this week first and draws 30 days", async () => {
  const ago = (days) => new Date(Date.now() - days * 864e5).toISOString();
  const { all } = await open({ "openspec/changes/demo/tasks.md": "- [x] 1 older\n- [x] 2 fresh\n- [x] 3 newest\n- [ ] 4 stuck\n" }, "#tab=done", undefined, (data) => {
    const [a, b, c, d] = data.items;
    Object.assign(a, { doneAt: ago(12) });
    Object.assign(b, { doneAt: ago(3) });
    Object.assign(c, { doneAt: ago(1) });
    Object.assign(d, { addedAt: ago(45) });
  });
  expect(all("#list h3").map((h) => h.textContent)).toEqual(["Done this week 2", "Earlier, last 30 days 1", "All done, by change 3"]);
  expect(all("#list .row .t").map((t) => t.textContent).slice(0, 3)).toEqual(["newest", "fresh", "older"]);
  expect(all("#list svg rect")).toHaveLength(30);
  const later = await open({ "openspec/changes/demo/tasks.md": "- [ ] 4 stuck\n" }, "#tab=later", undefined, (data) => Object.assign(data.items[0], { addedAt: ago(45) }));
  expect(later.all(".row .meta")[0].textContent).toContain("open 6 weeks");
  expect(later.all(".row .stale")).toHaveLength(1);
});

const daysAgo = (days) => new Date(Date.now() - days * 864e5).toISOString();
const dated = (dates) => (data) => data.items.forEach((i, n) => Object.assign(i, i.status === "done" ? { doneAt: dates[n] ?? daysAgo(1) } : { addedAt: dates[n] }));
const press = (window, value) => {
  const q = window.document.querySelector("#q");
  q.value = value;
  q.dispatchEvent(new window.Event("input"));
};

test("a search or a filter opens the folds, and clearing it shuts them again", async () => {
  const files = { "openspec/changes/demo/tasks.md": "- [x] 1 apple\n- [x] 2 pear\n" };
  const { all, window } = await open(files, "#tab=done", undefined, dated([daysAgo(60), daysAgo(60)]));
  expect(all("#list .row")).toHaveLength(0);
  press(window, "apple");
  expect(all("#list details[open] .row")).toHaveLength(1);
  await tick(); // the toggle event of the forced fold must not be remembered
  press(window, "");
  expect(all("#list details[open]")).toHaveLength(0);
  for (const filter of ["change=demo", "priority=P1"]) {
    const page = await open({ "openspec/changes/demo/tasks.md": "- [x] 1 P1 apple\n" }, `#tab=done&${filter}`);
    expect(page.all("#list details[open] .row")).toHaveLength(1);
  }
  const wont = await open({ "openspec/changes/demo/tasks.md": "- [ ] 1 no [wontfix]\n" }, "#tab=later&triage=wontfix");
  expect(wont.all("#list details[open] .row")).toHaveLength(1);
});

test("the chart counts the filtered tickets, and its ends are dates", async () => {
  const { all, window } = await open({ "openspec/changes/demo/tasks.md": "- [x] 1 apple\n- [x] 2 pear\n- [x] 3 long ago\n" }, "#tab=done",
    undefined, dated([daysAgo(0), daysAgo(3), daysAgo(40)]));
  const bars = () => all("#list svg rect:not(.zero)");
  expect(bars()).toHaveLength(2);
  press(window, "apple");
  expect(bars()).toHaveLength(1);
  expect(all("#list svg")[0].getAttribute("aria-label")).toStartWith("1 ticket");
  const ends = all(".chart span").map((s) => s.textContent);
  press(window, "long ago");
  expect(all(".chart span")[1].textContent).toBe("0 done in 30 days");
  const short = (at) => new Date(at).toLocaleDateString(undefined, { day: "numeric", month: "short" });
  expect([ends[0], ends[2]]).toEqual([short(daysAgo(29)), short(daysAgo(0))]);
});

test("stale is amber from 30 days and red from 90", async () => {
  const { all } = await open({ "openspec/changes/demo/tasks.md": "- [ ] 1 young\n- [ ] 2 amber\n- [ ] 3 red\n" }, "#tab=later",
    undefined, dated([daysAgo(29), daysAgo(30), daysAgo(90)]));
  const tones = all(".row .meta").map((m) => m.querySelector(".stale")?.className ?? "");
  expect(tones).toEqual(["", "tone stale", "tone stale old"]);
});

test("a list with no priority drops the gutter", async () => {
  const flat = async (tasks) => (await open({ "openspec/changes/demo/tasks.md": tasks }, "#tab=later")).all("#list.flat").length;
  expect(await flat("- [ ] 1 a\n")).toBe(1);
  expect(await flat("- [ ] 1 P2 a\n- [ ] 2 b\n")).toBe(0);
});

test("done groups are sorted by the name shown", async () => {
  const { all } = await open({ "openspec/changes/a/tasks.md": "- [x] 1 x\n", "openspec/changes/a/proposal.md": "# Zed\n",
    "openspec/changes/b/tasks.md": "- [x] 1 x\n", "openspec/changes/b/proposal.md": "# Ant\n" }, "#tab=done");
  expect(all("#list summary").map((s) => s.textContent)).toEqual(["Ant (1)", "Zed (1)"]);
});

test("a change with no title is its slug, in code and not translated", async () => {
  const { all } = await open({ "openspec/changes/no-title/tasks.md": "- [ ] 1 x\n" }, "#tab=later");
  const tag = all(".row .meta code")[0];
  expect([tag.textContent, tag.getAttribute("translate")]).toEqual(["no-title", "no"]);
  expect(all("#change option")[1].textContent).toBe("no-title");
});

test("the vscode link survives # and ? in a path, and tabs name their keys", async () => {
  const { all } = await open({ "openspec/changes/a#b?c/tasks.md": "- [ ] 1 x\n" }, "#tab=later", undefined, (data) => { data.items[0].id = "x:1"; });
  all(".row")[0].click();
  expect(all("#detail a")[0].getAttribute("href")).toContain("/a%23b%3Fc/tasks.md:1");
  expect(all("#tabs button").map((b) => b.getAttribute("aria-keyshortcuts"))).toEqual(["0", "1", "2", "3", "4"]);
});

test("the lead is the headline, and the rest stands muted under it", async () => {
  const { all, window } = await open({ "openspec/changes/demo/tasks.md": "- [ ] 1 **Do `it`.** (from review) Because of that\n- [ ] 2 plain words\n" }, "#tab=later");
  const [lead, plain] = all(".row");
  expect([lead.querySelector(".t").textContent, lead.querySelector(".r").textContent]).toEqual(["Do it", "Because of that"]);
  expect(lead.querySelector(".meta").textContent).toContain("from review");
  expect([plain.querySelector(".t").textContent, plain.querySelector(".r")]).toEqual(["plain words", null]);
  lead.click();
  const h2 = window.document.querySelector("#detail h2");
  expect([h2.textContent, h2.nextElementSibling.textContent]).toEqual(["Do it", "Because of that"]);
  expect(h2.nextElementSibling.className).toBe("m");
});

test("a done ticket that opened with bold keeps its full title", async () => {
  const { all } = await open({ "openspec/changes/demo/tasks.md": "- [x] 1 **Closed.** Superseded by the planner\n" }, "#tab=done&q=Closed");
  const row = all(".row")[0];
  expect([row.querySelector(".t").textContent, row.querySelector(".r")]).toEqual(["Closed. Superseded by the planner", null]);
});

const MAPPED = {
  "openspec/FEATURES.md": "## Access\n\nWho holds what.\n\n- busy\n- calm\n\n## Empty\n\n- shut\n- ghost\n",
  "openspec/changes/busy/tasks.md": "## 1. First\n\n- [ ] 1.1 open apple\n- [ ] 1.3 (claimed) open pear\n- [x] 1.2 closed\n\n## 2. Second\n\n- [x] 2.1 closed too\n",
  "openspec/changes/busy/proposal.md": "# Busy work\n",
  "openspec/changes/calm/tasks.md": "## Only\n\n- [ ] 1 a\n- [ ] 2 b\n- [ ] 3 c\n",
  "openspec/changes/shut/tasks.md": "- [x] 1 gone\n",
  "openspec/changes/stray/tasks.md": "- [ ] 1 lost\n",
};

test("Map is a tree: function, change, section, tickets, with open counts", async () => {
  const { all, window } = await open(MAPPED);
  window.dispatchEvent(new window.KeyboardEvent("keydown", { key: "4" }));
  expect(window.location.hash).toContain("tab=map");
  const text = (n) => n.textContent.replace(/\s+/g, " ").trim();
  expect(all("#list .notice li").map(text)).toEqual(['openspec/FEATURES.md:11: "ghost" names no change.']);
  expect(all("#list > details > summary").map(text)).toEqual(["Access 5 open 2 done", "Not yet filed 1 open 0 done"]);
  expect(all("#list > .leaf").map(text)).toEqual(["Empty all done 1 done"]);
  const access = all("#list > details")[0];
  access.open = true;
  access.dispatchEvent(new window.Event("toggle"));
  expect(access.querySelector(".about").textContent).toBe("Who holds what.");
  expect([...access.querySelectorAll(":scope > details > summary")].map(text)).toEqual(["calm 3 open 0 done", "Busy work 2 open 2 done"]);
  const busy = access.querySelectorAll(":scope > details")[1];
  busy.open = true;
  busy.dispatchEvent(new window.Event("toggle"));
  expect([...busy.querySelectorAll(":scope > details > summary")].map(text)).toEqual(["1. First 2 open"]);
  expect([...busy.querySelectorAll(":scope > .leaf")].map(text)).toEqual(["2. Second all done"]);
  const first = busy.querySelector(":scope > details");
  first.open = true;
  first.dispatchEvent(new window.Event("toggle"));
  expect([...first.querySelectorAll(".row .t")].map((t) => t.textContent)).toEqual(["open apple", "open pear"]);
  first.querySelector(".row").click();
  expect(window.location.hash).toContain("id=busy%3A1.1");
  expect(window.location.hash).toContain("tab=map");
});

test("a filter narrows the Map's counts and opens its groups", async () => {
  const { all, window } = await open(MAPPED, "#tab=map");
  press(window, "apple");
  const text = (n) => n.textContent.replace(/\s+/g, " ").trim();
  expect(all("#list details > summary").map(text)).toEqual(["Access 1 open 0 done", "Busy work 1 open 0 done", "1. First 1 open"]);
  expect(all("#list details[open] .row")).toHaveLength(1);
});
