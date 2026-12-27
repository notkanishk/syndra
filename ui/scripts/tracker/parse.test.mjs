import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { makeRepo, SAMPLE } from "./fixtures.mjs";
import { loadFiles, parse, repoRoot, serialise, tokens } from "./parse.mjs";

const items = () => parse(SAMPLE, "demo").items;
const by = (title) => items().find((i) => i.title.startsWith(title));

describe("every real tasks.md", () => {
  const root = repoRoot();
  const files = loadFiles(root);

  test("round trips byte for byte", () => {
    expect(files.length).toBeGreaterThan(50);
    for (const f of files) expect(serialise(f.doc)).toBe(readFileSync(join(root, f.file), "utf8"));
  });

  test("reads at most one triage tag on an open ticket, and none outside the lead", () => {
    for (const f of files) {
      for (const { lines, item } of f.doc.blocks) {
        if (!item) continue;
        const end = lines.findIndex((s, i) => i > 0 && (!s.trim() || /^\s*(```|([-*+]|\d+\.)\s)/.test(s)));
        const lead = (end < 0 ? lines : lines.slice(0, end)).join("\n").length;
        const { triage } = tokens(lines.join("\n"));
        expect([item.id, triage.filter((s) => s.end > lead)]).toEqual([item.id, []]);
        if (item.status !== "done") expect([item.id, triage.length <= 1]).toEqual([item.id, true]);
      }
    }
  });

  test("turns every checkbox line outside a fence into an item", () => {
    for (const f of files) {
      let fenced = false;
      let boxes = 0;
      for (const line of readFileSync(join(root, f.file), "utf8").split("\n")) {
        if (/^\s*```/.test(line)) fenced = !fenced;
        else if (!fenced && /^\s*- \[[ xX~]\]/.test(line)) boxes++;
      }
      expect([f.file, f.doc.items.length]).toEqual([f.file, boxes]);
    }
  });
});

test("a wrapped item keeps its continuation lines and sub-bullets", () => {
  const item = by("A wrapped item");
  expect(item.title).toBe("A wrapped item whose first line runs on to a second line. Blocked by 1.2, 1.3 and 7t-1.");
  expect(item.body).toContain("A sub-bullet with detail.");
  expect(item.line).toBe(5);
});

test("a blank line inside an indented item does not end it", () => {
  const [item] = parse("- [ ] 1 a\n\n  second paragraph\n\nloose prose", "d").items;
  expect(item.body).toBe("- [ ] 1 a\n\n  second paragraph");
});

test("a checkbox inside a code fence is not a ticket", () => {
  expect(by("not an item")).toBeUndefined();
});

test("the nearest heading is the section", () => {
  expect(by("A wrapped").section).toBe("1. First section");
  expect(by("Half done").section).toBe("2. Second section");
});

test("status: done, doing when claimed, otherwise later", () => {
  expect(by("Already done").status).toBe("done");
  expect(by("Being built").status).toBe("doing");
  expect(by("A wrapped").status).toBe("later");
  expect(by("Half done").status).toBe("later");
});

test("numbers, including none, nested and bold ones", () => {
  expect(by("A wrapped").number).toBe("1.1");
  expect(by("No number").number).toBeNull();
  expect(by("A nested").number).toBe("1.3a");
  expect(by("Bold number").number).toBe("7t-1");
});

test("an id is change:number, or a title hash when there is no usable number", () => {
  expect(by("A wrapped").id).toBe("demo:1.1");
  expect(by("No number").id).toMatch(/^demo:[0-9a-f]{8}$/);
  const [a, b] = items().filter((i) => i.number === "1.5");
  expect(a.id).toMatch(/^demo:[0-9a-f]{8}$/);
  expect(b.id).not.toBe(a.id);
});

test("priority is the bare token at the head of the item", () => {
  expect(by("Already done").priority).toBe("P1");
  expect(by("Being built").priority).toBe("P2");
  expect(parse("- [ ] P0 urgent", "d").items[0].priority).toBe("P0");
  expect(parse("- [ ] 4 Owner said P2, later", "d").items[0].priority).toBeNull();
});

test("a triage tag in any of its three written forms, but not quoted as code", () => {
  expect(by("A wrapped").triage).toBeNull();
  expect(parse("- [ ] 1 a [needs-info]", "d").items[0].triage).toBe("needs-info");
  expect(by("Being built").triage).toBe("ready-for-agent");
  expect(by("No number").triage).toBe("needs-triage");
  expect(parse("- [ ] a `ready-for-human`", "d").items[0].triage).toBe("ready-for-human");
  expect(parse("- [ ] a `[wontfix]`", "d").items[0].triage).toBeNull();
});

test("a tag is read at the head or at the end of a line, never inside prose", () => {
  const read = (text) => parse(text, "d").items[0].triage;
  expect(read("- [ ] 6.4 [needs-triage] More than one replica")).toBe("needs-triage");
  expect(read("- [ ] 6.4 (claimed) P1 #needs-info text")).toBe("needs-info");
  expect(read("- [ ] 1 a #wontfix.\n  more")).toBe("wontfix");
  expect(read("- [ ] 1 a\n  wrapped [needs-info] \n  - sub")).toBe("needs-info");
  expect(read("- [ ] 1 not #wontfix, see [needs-info] in the notes")).toBeNull();
});

test("a tag counts only in the lead paragraph: not in a sub-bullet, a fence or a later paragraph", () => {
  const read = (rest) => parse(`- [ ] 1 a\n${rest}`, "d").items[0].triage;
  for (const rest of ["  - sub [needs-info]", "  1. sub `wontfix`", "  ```\n  echo #wontfix\n  ```", "\n  later [needs-info]"]) {
    expect([rest, read(rest)]).toEqual([rest, null]);
  }
});

test("(claimed) counts only at the head of the item", () => {
  const [item] = parse("- [ ] 1 an item is (claimed) when picked", "d").items;
  expect([item.status, item.title]).toEqual(["later", "an item is (claimed) when picked"]);
});

test("a CRLF file reads the same", () => {
  const [item] = parse("## Section\r\n\r\n- [ ] 1 a [wontfix]\r\n", "d").items;
  expect([item.section, item.title, item.triage]).toEqual(["Section", "a", "wontfix"]);
});

test("blockers are the numbers after Blocked by", () => {
  expect(by("A wrapped").blockedBy).toEqual(["1.2", "1.3", "7t-1"]);
  expect(parse("- [ ] blocked by a conflict", "d").items[0].blockedBy).toEqual([]);
});

test("archived changes are marked", () => {
  const root = makeRepo({ "openspec/changes/archive/old/tasks.md": "- [x] 1 gone\n" });
  const [f] = loadFiles(root);
  expect(f.doc.items[0]).toMatchObject({ change: "old", archived: true, file: "openspec/changes/archive/old/tasks.md" });
});

test("a lead is the bold phrase right after the head tokens, and rest is the title without it", () => {
  const read = (text) => {
    const [i] = parse(text, "d").items;
    return [i.lead, i.rest, i.title];
  };
  expect(read("- [ ] 1.1 (claimed) P2 [needs-info] **Short lead.** The rest of it")).toEqual(["Short lead", "The rest of it", "Short lead. The rest of it"]);
  expect(read("- [ ] **Wraps over\n  two lines** tail")).toEqual(["Wraps over two lines", "tail", "Wraps over two lines tail"]);
  expect(read("- [ ] 1 A **later** bold")).toEqual([null, "A later bold", "A later bold"]);
  expect(read("- [ ] — **C5** and more")).toEqual([null, "— C5 and more", "— C5 and more"]);
  expect(read("- [ ] **7t-1 Bold number.** Rest")).toEqual([null, "Bold number. Rest", "Bold number. Rest"]);
});

test("a numberless id comes from the title without its lead", () => {
  const id = (text) => parse(text, "d").items[0].id;
  expect(id("- [ ] **One.** the words")).toBe(id("- [ ] the words"));
  expect(id("- [ ] **Two.** the words")).toBe(id("- [ ] the words"));
  expect(id("- [ ] **Only a lead**")).not.toBe(id("- [ ] **Another lead**"));
});
