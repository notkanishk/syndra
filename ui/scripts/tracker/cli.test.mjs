import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { run } from "./cli.mjs";
import { makeRepo } from "./fixtures.mjs";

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
  expect(ids("--triage", "needs-info")).toEqual(["demo:1.1"]);
  expect(ids("--q", "BOLD NUMBER")).toEqual(["demo:7t-1"]);
  expect(ids("--change", "nope")).toEqual([]);
});

test("a write op goes through the writer", () => {
  const { root, cli } = setup();
  cli("priority", "demo:1.1", "P2");
  cli("comment", "demo:1.1", "from", "the", "shell");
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

test("show --json is one value even when the id repeats", () => {
  const root = makeRepo({ "openspec/changes/demo/tasks.md": "- [ ] same\n- [ ] same\n" });
  const out = [];
  const cli = (...argv) => (run(argv, { root, comments: join(root, "comments.json"), out: (s) => out.push(s) }), out.at(-1));
  const [a] = JSON.parse(cli("list", "--json")).items;
  expect(JSON.parse(cli("show", a.id, "--json")).map((i) => i.line)).toEqual([1, 2]);
  expect(JSON.parse(setup().cli("show", "demo:1.1", "--json")).id).toBe("demo:1.1");
});

test("an unknown command is refused", () => expect(() => setup().cli("delete", "demo:1.1")).toThrow("Usage"));
