import { expect, test } from "bun:test";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { activityCache, decorate, readGit } from "./activity.mjs";
import { commit, git, makeRepo } from "./fixtures.mjs";
import { snapshot } from "./store.mjs";

const FILE = "openspec/changes/demo/tasks.md";
const DAY1 = "2026-11-01T12:00:00Z";
const DAY2 = "2026-11-10T12:00:00Z";
const DAY3 = "2026-12-20T12:00:00Z";

function repo() {
  const root = makeRepo({});
  git(root, ["init", "-q"]);
  commit(root, DAY1, { [FILE]: "- [ ] 1.1 first\n- [ ] 1.2 second\n- [ ] no number\n- [~] 1.4 half\n" });
  commit(root, DAY2, { [FILE]: "- [x] 1.1 first\n- [ ] 1.2 second\n- [x] no number\n- [~] 1.4 half\n- [x] 1.3 born ticked\n" });
  // 1.1 is reworded later, and 1.4 goes from half done to done.
  commit(root, DAY3, { [FILE]: "- [x] 1.1 first, reworded\n- [ ] 1.2 second\n- [x] no number\n- [x] 1.4 half\n- [x] 1.3 born ticked\n" });
  return root;
}
const read = (root) => {
  const data = snapshot(root, join(root, "comments.json"));
  decorate(data, readGit(root, data), new Date("2026-12-27T12:00:00Z"));
  return { data, by: (number) => data.items.find((i) => i.number === number) };
};
const iso = (s) => new Date(s).toISOString();

test("a done date is the commit that ticked the box", () => {
  const { data, by } = read(repo());
  expect(by("1.1").doneAt).toBe(iso(DAY2)); // matched by number after the rewording
  expect(data.items.find((i) => i.title === "no number").doneAt).toBe(iso(DAY2)); // matched by title
  expect(by("1.4").doneAt).toBe(iso(DAY3));
  expect(by("1.3").doneAt).toBe(null); // never seen open
  expect(by("1.2").doneAt).toBe(null);
});

test("a ticket ticked again after a reopen keeps the newest date", () => {
  const root = repo();
  commit(root, "2026-12-21T12:00:00Z", { [FILE]: "- [ ] 1.1 first\n" });
  commit(root, "2026-12-22T12:00:00Z", { [FILE]: "- [x] 1.1 first\n" });
  expect(read(root).by("1.1").doneAt).toBe(iso("2026-12-22T12:00:00Z"));
});

test("an added date is the blame of the first line, for open tickets only", () => {
  const { by } = read(repo());
  expect(by("1.2").addedAt).toBe(iso(DAY1));
  expect(by("1.1").addedAt).toBe(null);
});

test("an uncommitted tick counts, and an archive move keeps the dates", () => {
  const root = repo();
  mkdirSync(join(root, "openspec/changes/archive"));
  git(root, ["mv", "openspec/changes/demo", "openspec/changes/archive/2026-12-20-demo"]);
  git(root, ["commit", "-qm", "move"], DAY3);
  const { by } = read(root);
  expect(by("1.4").doneAt).toBe(iso(DAY3));
  writeFileSync(join(root, "openspec/changes/archive/2026-12-20-demo/tasks.md"), "- [x] 1.2 second\n");
  expect(Date.now() - Date.parse(read(root).by("1.2").doneAt)).toBeLessThan(60_000);
});

test("activity counts ticks per day over the last 30 days", () => {
  const { data } = read(repo());
  expect(data.activity).toHaveLength(30);
  expect([data.activity[0].date, data.activity[29].date]).toEqual(["2026-11-28", "2026-12-27"]);
  expect(data.activity.reduce((n, d) => n + d.done, 0)).toBe(1); // only DAY3 is inside the window
  expect(data.activity.find((d) => d.done).date).toBe("2026-12-20");
});

test("outside git there are no dates and no failure", () => {
  const root = makeRepo();
  const { data, by } = read(root);
  expect([by("1.2").doneAt, by("1.1").addedAt]).toEqual([null, null]);
  expect(data.activity).toHaveLength(30);
});

test("the server's cache answers at once, fills in the background, and follows edits", async () => {
  const root = repo();
  const cache = activityCache(root);
  const data = snapshot(root, join(root, "comments.json"));
  expect(cache(data).pending).toBe(true);
  const settled = async () => {
    for (let n = 0; n < 200 && cache(data).pending; n++) await Bun.sleep(10);
    return cache(data);
  };
  const first = await settled();
  expect(first.pending).toBe(false);
  writeFileSync(join(root, FILE), "- [x] 1.2 second\n");
  expect(cache(data).pending).toBe(true);
  expect((await settled()).git).not.toBe(first.git);
});
