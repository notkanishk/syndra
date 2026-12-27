import { expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { makeRepo, SAMPLE } from "./fixtures.mjs";
import { loadFiles, parse, repoRoot } from "./parse.mjs";
import { apply, write } from "./write.mjs";

const FILE = "openspec/changes/demo/tasks.md";
const idOf = (title) => parse(SAMPLE, "demo").items.find((i) => i.title.startsWith(title)).id;

/** Run one op against the fixture and return [line number, before, after] per changed line. */
function diff(title, op, arg) {
  const root = makeRepo();
  write(root, idOf(title), op, arg);
  const before = SAMPLE.split("\n");
  const after = readFileSync(join(root, FILE), "utf8").split("\n");
  expect(after.length).toBe(before.length);
  return before.flatMap((line, i) => (line === after[i] ? [] : [[i + 1, line, after[i]]]));
}

test("claim puts (claimed) right after the number", () => {
  expect(diff("A wrapped", "claim")).toEqual([[5, "- [ ] 1.1 A wrapped item whose first line", "- [ ] 1.1 (claimed) A wrapped item whose first line"]]);
});

test("claim on an item with no number puts it after the checkbox", () => {
  expect(diff("No number", "claim")[0][2]).toStartWith("- [ ] (claimed) No number here");
});

test("claim refuses a claimed or done item", () => {
  expect(() => diff("Being built", "claim")).toThrow("already claimed");
  expect(() => diff("Already done", "claim")).toThrow("already done");
});

test("unclaim removes the mark", () => {
  expect(diff("Being built", "unclaim")).toEqual([[9, "- [ ] 1.3 (claimed) P2 Being built [ready-for-agent]", "- [ ] 1.3 P2 Being built [ready-for-agent]"]]);
});

test("done ticks the box and drops (claimed)", () => {
  expect(diff("Being built", "done")[0][2]).toBe("- [x] 1.3 P2 Being built [ready-for-agent]");
  expect(diff("Half done", "done")[0][2]).toBe("- [x] 3.3 Half done");
});

test("reopen unticks the box", () => {
  expect(diff("Already done", "reopen")).toEqual([[8, "- [x] 1.2 P1 Already done", "- [ ] 1.2 P1 Already done"]]);
});

test("a new priority goes after the number, an old one is replaced or removed", () => {
  expect(diff("A wrapped", "priority", "P0")[0][2]).toBe("- [ ] 1.1 P0 A wrapped item whose first line");
  expect(diff("Being built", "priority", "P3")[0][2]).toBe("- [ ] 1.3 (claimed) P3 Being built [ready-for-agent]");
  expect(diff("Being built", "priority", "none")[0][2]).toBe("- [ ] 1.3 (claimed) Being built [ready-for-agent]");
});

test("a new triage tag ends the first line of a wrapped item", () => {
  expect(apply("- [ ] 1 a\n  wrapped", "triage", "wontfix")).toBe("- [ ] 1 a [wontfix]\n  wrapped");
});

test("an old triage tag is replaced where it stands, or removed", () => {
  expect(diff("Being built", "triage", "wontfix")[0][2]).toBe("- [ ] 1.3 (claimed) P2 Being built [wontfix]");
  expect(diff("Being built", "triage", "none")[0][2]).toBe("- [ ] 1.3 (claimed) P2 Being built");
  expect(diff("No number", "triage", "none")[0][2]).toBe("- [ ] No number here, `[wontfix]` is only a mention");
});

test("removing a tag that was a continuation line of its own drops the line", () => {
  expect(apply("- [ ] 1 a\n  #needs-triage", "triage", "none")).toBe("- [ ] 1 a");
});

test("an id that is not there is refused and nothing is written", () => {
  const root = makeRepo();
  expect(() => write(root, "demo:9.9", "done")).toThrow("No ticket");
  expect(readFileSync(join(root, FILE), "utf8")).toBe(SAMPLE);
});

test("a repeated number or title is refused as ambiguous", () => {
  expect(() => write(makeRepo(), "demo:1.5", "done")).toThrow(/ambiguous.*demo:[0-9a-f]{8}/);
  const root = makeRepo({ [FILE]: "- [ ] same\n- [ ] same\n" });
  expect(() => write(root, loadFiles(root)[0].doc.items[0].id, "done")).toThrow("ambiguous");
});

test("unknown ops and values are refused", () => {
  expect(() => apply("- [ ] a", "delete")).toThrow("Unknown");
  expect(() => apply("- [ ] a", "priority", "P9")).toThrow("Unknown");
  expect(() => apply("- [ ] a", "triage", "soon")).toThrow("Unknown");
});

test("prose that names a token survives every op byte for byte", () => {
  const prose = "an item is (claimed) when picked, not #wontfix, see [needs-info] in the notes";
  const text = `- [ ] 1 ${prose}\n  - sub: ${prose}`;
  for (const [op, arg] of [["claim"], ["unclaim"], ["done"], ["reopen"], ["priority", "P0"], ["priority", "none"], ["triage", "wontfix"], ["triage", "none"]]) {
    const after = apply(text, op, arg);
    expect([op, arg, after.split(prose).length]).toEqual([op, arg, 3]);
  }
  expect(apply(apply(text, "triage", "wontfix"), "triage", "none")).toBe(text);
  expect(apply(apply(text, "claim"), "done")).toBe(text.replace("[ ]", "[x]"));
});

test("a new tag keeps the line's trailing space and CR", () => {
  expect(apply("- [ ] 1 a  \r\n  wrapped\r", "triage", "wontfix")).toBe("- [ ] 1 a [wontfix]  \r\n  wrapped\r");
  expect(apply("- [ ] 1 a [wontfix]\r", "triage", "none")).toBe("- [ ] 1 a\r");
});

test("a sub-bullet is never edited by a triage op", () => {
  const text = "- [ ] 1 a\n  - [needs-info]";
  expect(apply(text, "triage", "none")).toBe(text);
  expect(apply(text, "triage", "wontfix")).toBe("- [ ] 1 a [wontfix]\n  - [needs-info]");
});

test("a write meant for another ticket under the same id is refused", () => {
  const root = makeRepo({ [FILE]: "- [ ] 1 a\n- [ ] 2 inserted\n" });
  expect(() => write(root, "demo:2", "done", undefined, "the old second")).toThrow("different ticket");
  expect(readFileSync(join(root, FILE), "utf8")).toBe("- [ ] 1 a\n- [ ] 2 inserted\n");
  write(root, "demo:2", "done", undefined, "inserted");
  expect(readFileSync(join(root, FILE), "utf8")).toContain("[x] 2 inserted");
});

test("priority and triage are refused on a done ticket", () => {
  expect(() => diff("Already done", "priority", "P3")).toThrow("done");
  expect(() => diff("Already done", "triage", "none")).toThrow("done");
});

test("an archived ticket is read-only", () => {
  const file = "openspec/changes/archive/old/tasks.md";
  const root = makeRepo({ [file]: "- [ ] 1 gone\n" });
  for (const op of ["claim", "done", "reopen", "unclaim"]) expect(() => write(root, "old:1", op)).toThrow("archived");
  expect(readFileSync(join(root, file), "utf8")).toBe("- [ ] 1 gone\n");
});

test("no temp file is left beside the tasks file", () => {
  const root = makeRepo();
  write(root, "demo:1.1", "done");
  expect(readdirSync(join(root, "openspec/changes/demo"))).toEqual(["tasks.md"]);
});

test("on every real open ticket, no edit changes its id", () => {
  for (const f of loadFiles(repoRoot())) {
    for (const block of f.doc.blocks) {
      if (!block.item || block.item.status !== "later") continue;
      const text = block.lines.join("\n");
      for (const [op, arg] of [["claim"], ["done"], ["priority", "P0"], ["priority", "none"], ["triage", "wontfix"], ["triage", "none"]]) {
        const [after] = parse(apply(text, op, arg), f.change).items;
        if (op === "triage") expect([block.item.id, after.triage]).toEqual([block.item.id, arg === "none" ? null : arg]);
        expect([block.item.id, op, arg, after.title]).toEqual([block.item.id, op, arg, block.item.title]);
      }
    }
  }
});

test("triage refuses to put a tag inside a code span that wraps", () => {
  const text = "- [ ] 1 Run `foo\n  bar` now";
  expect(() => apply(text, "triage", "wontfix")).toThrow(/could not be placed/);
});

test("lead inserts a bold phrase after the head tokens, and replaces the one there", () => {
  expect(apply("- [ ] 1.1 (claimed) P2 [needs-info] the words", "lead", "Short")).toBe("- [ ] 1.1 (claimed) P2 [needs-info] **Short.** the words");
  expect(apply("- [ ] 1 **Old.** the words", "lead", "New.")).toBe("- [ ] 1 **New.** the words");
  expect(apply("- [ ] **Old one\n  wrapped** tail", "lead", "Really?")).toBe("- [ ] **Really?** tail");
  expect(apply("- [ ] the words", "lead", "a".repeat(80))).toBe(`- [ ] **${"a".repeat(80)}.** the words`);
});

test("lead none keeps the words and drops the asterisks", () => {
  expect(apply("- [ ] 1 **Half done.** and why", "lead", "none")).toBe("- [ ] 1 Half done. and why");
  expect(apply("- [ ] 1 A **later** bold", "lead", "none")).toBe("- [ ] 1 A **later** bold");
});

test("a lead that would not read back is refused", () => {
  for (const bad of ["", "  ", ".", "a*b", "a\nb", "a [x]", "a `b", "a".repeat(81), undefined]) {
    expect(() => apply("- [ ] 1 words", "lead", bad)).toThrow("1 to 80");
  }
  expect(() => apply("- [ ] **7t-1 Bold number.** Rest", "lead", "New")).toThrow(/by hand/);
});

test("lead is refused on done and archived tickets, and on a moved id", () => {
  expect(() => diff("Already done", "lead", "No")).toThrow("done");
  const file = "openspec/changes/archive/old/tasks.md";
  const root = makeRepo({ [file]: "- [ ] 1 gone\n" });
  expect(() => write(root, "old:1", "lead", "No", "gone")).toThrow("archived");
  expect(() => write(makeRepo(), "demo:1.1", "lead", "No", "another")).toThrow("different ticket");
});

test("on every real open ticket, a new lead keeps the id and the words", () => {
  for (const f of loadFiles(repoRoot())) {
    for (const { item, lines } of f.doc.blocks) {
      if (!item || item.status === "done" || item.lead) continue;
      const [after] = parse(apply(lines.join("\n"), "lead", "Probe"), f.change).items;
      // A repeated number hashes too, so the id is compared by the words.
      expect([item.id, after.lead, after.rest]).toEqual([item.id, "Probe", item.rest]);
    }
  }
});

test("lead refuses text that would read as a ticket number", () => {
  for (const lead of ["5", "C9b", "4 things to fix"]) {
    expect(() => apply("- [ ] text here", "lead", lead)).toThrow(/ticket number/);
  }
  expect(apply("- [ ] text here", "lead", "Ship the thing")).toBe("- [ ] **Ship the thing.** text here");
});
