import { afterAll, expect, test } from "bun:test";
import { readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { makeRepo } from "./fixtures.mjs";
import { addComment, commentsPath, snapshot } from "./store.mjs";

const made = [];
afterAll(() => made.forEach((path) => rmSync(path, { recursive: true, force: true })));
const repo = (files) => {
  const root = makeRepo(files);
  made.push(root, `${root}-wt`);
  return root;
};
const gitRepo = () => {
  const root = repo();
  Bun.spawnSync(["git", "init", "-q", root]);
  return root;
};

test("comments live in the git common dir, shared by every worktree", () => {
  const root = gitRepo();
  const git = (...args) => Bun.spawnSync(["git", "-C", root, "-c", "user.name=t", "-c", "user.email=t@example.com", ...args]);
  git("commit", "-q", "--allow-empty", "-m", "x");
  git("worktree", "add", "-q", `${root}-wt`);
  expect(commentsPath(root)).toEndWith("/.git/tracker-comments.json");
  expect(commentsPath(`${root}-wt`)).toBe(commentsPath(root));
});

test("a comment is stored with its time and shown on its ticket", () => {
  const root = gitRepo();
  addComment(root, commentsPath(root), "demo:1.1", " hello ");
  addComment(root, commentsPath(root), "demo:1.1", "again");
  const item = snapshot(root, commentsPath(root)).items.find((i) => i.id === "demo:1.1");
  expect(item.comments.map((c) => c.text)).toEqual(["hello", "again"]);
  expect(item.comments[0].at).toMatch(/^\d{4}-\d\d-\d\dT[\d:.]+Z$/);
});

test("an empty comment or an unknown ticket is refused", () => {
  const root = gitRepo();
  expect(() => addComment(root, commentsPath(root), "demo:1.1", "  ")).toThrow("empty");
  expect(() => addComment(root, commentsPath(root), "demo:9.9", "x")).toThrow("No ticket");
});

test("a comment whose ticket is gone is listed as orphaned, and kept", () => {
  const root = gitRepo();
  const path = commentsPath(root);
  writeFileSync(path, JSON.stringify({ "demo:8.8": [{ at: "2026-01-01T00:00:00.000Z", text: "lost" }] }));
  addComment(root, path, "demo:1.1", "new");
  expect(snapshot(root, path).orphans).toEqual([{ id: "demo:8.8", comments: [{ at: "2026-01-01T00:00:00.000Z", text: "lost" }] }]);
});

test("a damaged comments file is an error, never overwritten", () => {
  const root = gitRepo();
  const path = commentsPath(root);
  writeFileSync(path, "{half");
  expect(() => addComment(root, path, "demo:1.1", "x")).toThrow();
  expect(readFileSync(path, "utf8")).toBe("{half");
});

test("the snapshot has the documented shape and counts per change", () => {
  const root = repo({
    "openspec/changes/demo/tasks.md": "- [ ] 1 a\n- [ ] 2 (claimed) b\n- [x] 3 c\n",
    "openspec/changes/archive/old/tasks.md": "- [x] 1 d\n",
  });
  const data = snapshot(root, join(root, "comments.json"));
  expect(Object.keys(data)).toEqual(["generatedAt", "items", "changes", "orphans", "features", "featureErrors"]);
  expect(Object.keys(data.items[0]).sort()).toEqual(
    ["archived", "blockedBy", "body", "change", "comments", "file", "id", "lead", "line", "number", "priority", "rest", "section", "status", "title", "triage"],
  );
  expect(data.changes).toEqual([
    { slug: "demo", name: "demo", proposal: null, design: null, archived: false, later: 1, doing: 1, done: 1 },
    { slug: "old", name: "old", proposal: null, design: null, archived: true, later: 0, doing: 0, done: 1 },
  ]);
});

test("a change is named by its proposal's first heading, or its slug", () => {
  const root = makeRepo({
    "openspec/changes/named/tasks.md": "- [ ] 1 x\n",
    "openspec/changes/named/proposal.md": "intro\n## not this\n# The `real` name\n# Not the second\n",
    "openspec/changes/named/design.md": "# d\n",
    "openspec/changes/no-proposal-here/tasks.md": "- [ ] 1 x\n",
    "openspec/changes/archive/2026-07-29-old-work/tasks.md": "- [x] 1 x\n",
  });
  const by = Object.fromEntries(snapshot(root, join(root, "c.json")).changes.map((c) => [c.slug, c]));
  expect(by.named).toMatchObject({ name: "The `real` name", proposal: "openspec/changes/named/proposal.md", design: "openspec/changes/named/design.md" });
  expect(by["no-proposal-here"]).toMatchObject({ name: "no-proposal-here", proposal: null, design: null });
  expect(by["2026-07-29-old-work"].name).toBe("2026-07-29-old-work");
});

test("a # line inside a code fence is not the change's name", () => {
  const root = makeRepo({
    "openspec/changes/demo/tasks.md": "- [ ] 1 x\n",
    "openspec/changes/demo/proposal.md": "```bash\n# a shell comment\n```\n# The name\n",
    "openspec/changes/open-fence/tasks.md": "- [ ] 1 x\n",
    "openspec/changes/open-fence/proposal.md": "  ```\n# never closed\n",
  });
  expect(snapshot(root, join(root, "c.json")).changes.map((c) => c.name)).toEqual(["The name", "open-fence"]);
});
