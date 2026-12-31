import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { run } from "./cli.mjs";
import { makeRepo, SAMPLE } from "./fixtures.mjs";

const setup = () => {
  const root = makeRepo();
  const out = [];
  const cli = (...argv) => (run(argv, { root, comments: join(root, "comments.json"), out: (s) => out.push(s) }), out.at(-1));
  return { root, cli };
};

test("list filters by every flag", () => {
  const { cli } = setup();
  const ids = (...flags) => JSON.parse(cli("list", "--json", ...flags)).items.map((i) => i.id);
  expect(ids("--status", "doing")).toEqual(["demo:1.3"]);
  expect(ids("--priority", "P1")).toEqual(["demo:1.2"]);
  expect(ids("--triage", "ready-for-agent")).toEqual(["demo:1.3"]);
  expect(ids("--q", "BOLD NUMBER")).toEqual(["demo:7t-1"]);
  expect(ids("--change", "nope")).toEqual([]);
});

test("a write op goes through the writer", () => {
  const { root, cli } = setup();
  const title = JSON.parse(cli("show", "demo:1.1", "--json"))[0].title;
  cli("priority", "demo:1.1", "P2", "--title", title);
  cli("comment", "demo:1.1", "from", "the", "shell", "--title", title);
  expect(readFileSync(join(root, "openspec/changes/demo/tasks.md"), "utf8")).toContain("1.1 P2 A wrapped");
  expect(cli("show", "demo:1.1")).toContain("from the shell");
});

test("--title guards a write and a comment", () => {
  const { root, cli } = setup();
  expect(() => cli("done", "demo:1.2", "--title", "other")).toThrow("different ticket");
  expect(() => cli("comment", "demo:1.2", "n", "--title", "other")).toThrow("different ticket");
  cli("reopen", "demo:1.2", "--title", "Already done");
  expect(readFileSync(join(root, "openspec/changes/demo/tasks.md"), "utf8")).toContain("- [ ] 1.2");
});

test("a write and a comment need --title", () => {
  const { root, cli } = setup();
  for (const [command, ...rest] of [["claim"], ["unclaim"], ["done"], ["reopen"], ["priority", "P0"], ["triage", "wontfix"], ["comment", "n"]]) {
    expect(() => cli(command, "demo:1.1", ...rest)).toThrow("--title");
  }
  expect(readFileSync(join(root, "openspec/changes/demo/tasks.md"), "utf8")).toBe(SAMPLE);
});

test("show --json is always an array", () => {
  const root = makeRepo({ "openspec/changes/demo/tasks.md": "- [ ] same\n- [ ] same\n" });
  const out = [];
  const cli = (...argv) => (run(argv, { root, comments: join(root, "comments.json"), out: (s) => out.push(s) }), out.at(-1));
  const [a] = JSON.parse(cli("list", "--json")).items;
  expect(JSON.parse(cli("show", a.id, "--json")).map((i) => i.line)).toEqual([1, 2]);
  expect(JSON.parse(setup().cli("show", "demo:1.1", "--json")).map((i) => i.id)).toEqual(["demo:1.1"]);
});

test("an unknown command is refused", () => expect(() => setup().cli("delete", "demo:1.1")).toThrow("Usage"));

test("lead writes through the writer and shows in --json", () => {
  const { cli } = setup();
  const [was] = JSON.parse(cli("show", "demo:1.1", "--json"));
  expect(() => cli("lead", "demo:1.1", "Short", "one")).toThrow("--title");
  cli("lead", "demo:1.1", "Short", "one", "--title", was.title);
  const [now] = JSON.parse(cli("show", "demo:1.1", "--json"));
  expect([now.lead, now.rest]).toEqual(["Short one", was.title]);
});

test("map prints the tree: function, change, section, open tickets", () => {
  const root = makeRepo({
    "openspec/FEATURES.md": "## Access\n\nWho holds what.\n\n- calm\n- busy\n\n## Empty\n\n- shut\n",
    "openspec/changes/busy/tasks.md": "## 1. First\n\n- [ ] 1.1 open one\n- [x] 1.2 closed\n\n## 2. Second\n\n- [x] 2.1 closed too\n",
    "openspec/changes/busy/proposal.md": "# Busy work\n",
    "openspec/changes/calm/tasks.md": "- [ ] 1 a\n- [ ] 2 (claimed) b\n",
    "openspec/changes/shut/tasks.md": "- [x] 1 gone\n",
    "openspec/changes/stray/tasks.md": "- [ ] 1 lost\n",
  });
  const out = [];
  run(["map"], { root, comments: join(root, "comments.json"), out: (s) => out.push(s) });
  expect(out.at(-1)).toBe(`Access  3 open, 2 done
  calm  2 open, 0 done
      calm:1  a
      calm:2  b
  Busy work  1 open, 2 done
    1. First  1 open
      busy:1.1  open one
    2. Second  all done
Empty  all done, 1 done
Not yet filed  1 open, 0 done
  stray  1 open, 0 done
      stray:1  lost`);
});
