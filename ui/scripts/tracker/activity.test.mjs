import { expect, test } from "bun:test";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { activityCache, decorate, readGit } from "./activity.mjs";
import { commit, git, makeRepo } from "./fixtures.mjs";
import { snapshot } from "./store.mjs";

const FILE = "openspec/changes/demo/tasks.md";
const DAY0 = "2026-10-20T12:00:00Z";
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
  decorate(data, readGit(root));
  return { data, by: (number) => data.items.find((i) => i.number === number) };
};
const iso = (s) => new Date(s).toISOString();

test("a done date is the commit that ticked the box", () => {
  const { data, by } = read(repo());
  expect(by("1.1").doneAt).toBe(iso(DAY2)); // reworded after its tick, in place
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

test("an added date is the first commit that wrote the ticket open, for open tickets only", () => {
  const root = repo();
  commit(root, "2026-12-21T12:00:00Z", { [FILE]: "- [x] 1.1 first\n- [ ] 1.2 P1 second [needs-info]\n" });
  const { by } = read(root);
  expect(by("1.2").addedAt).toBe(iso(DAY1)); // the tag change is not a new ticket
  expect(by("1.1").addedAt).toBe(null);
});

test("a reused number does not borrow the done date of the ticket before it", () => {
  const root = repo();
  commit(root, "2026-12-21T12:00:00Z", { [FILE]: "- [ ] 1.2 second\n" });
  commit(root, "2026-12-22T12:00:00Z", { [FILE]: "- [ ] 1.2 second\n- [x] 1.1 another ticket entirely\n" });
  expect(read(root).by("1.1").doneAt).toBe(null);
});

// One commit per version of the file, on DAY1, DAY2, DAY3 and so on.
function history(...versions) {
  const root = makeRepo({});
  git(root, ["init", "-q"]);
  versions.forEach((text, n) => commit(root, [DAY0, DAY1, DAY2, DAY3][n], { [FILE]: text }));
  return read(root).by("1.1");
}

test("a ticket reworded after its tick keeps the date of the tick", () => {
  expect(history("- [ ] 1.1 old\n", "- [x] 1.1 old\n", "- [x] 1.1 new\n").doneAt).toBe(iso(DAY1));
});

test("an open ticket keeps its added date through a rewording", () => {
  expect(history("- [ ] 1.1 old\n", "- [~] 1.1 new\n").addedAt).toBe(iso(DAY0));
});

test("a chain of rewordings is one ticket", () => {
  expect(history("- [ ] 1.1 a\n", "- [x] 1.1 a\n", "- [x] 1.1 b\n", "- [x] 1.1 c\n").doneAt).toBe(iso(DAY1));
  expect(history("- [ ] 1.1 a\n", "- [ ] 1.1 b\n", "- [ ] 1.1 c\n").addedAt).toBe(iso(DAY0));
});

test("a ticked line replaced by an open one is a new ticket, not a rewording", () => {
  expect(history("- [ ] 1.1 old\n", "- [x] 1.1 old\n", "- [ ] 1.1 new\n").addedAt).toBe(iso(DAY2));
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

test("outside git there are no dates and no failure", () => {
  const { by } = read(makeRepo());
  expect([by("1.2").doneAt, by("1.1").addedAt]).toEqual([null, null]);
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

test("a ticket file that is gone mid-checkout is read as missing", async () => {
  const root = repo();
  const cache = activityCache(root);
  const data = snapshot(root, join(root, "comments.json"));
  rmSync(join(root, FILE));
  expect(() => cache(data)).not.toThrow();
  for (let n = 0; n < 200 && cache(data).pending; n++) await Bun.sleep(10);
  expect(cache(data).pending).toBe(false);
});

test("a new or changed lead keeps a numberless ticket's dates", () => {
  const root = makeRepo({});
  git(root, ["init", "-q"]);
  commit(root, DAY0, { [FILE]: "- [ ] the words\n- [ ] other words\n" });
  commit(root, DAY1, { [FILE]: "- [ ] the words\n- [x] other words\n" });
  commit(root, DAY2, { [FILE]: "- [ ] **A lead.** the words\n- [x] **Another.** other words\n" });
  commit(root, DAY3, { [FILE]: "- [ ] **A better lead.** the words\n- [x] **Another.** other words\n" });
  const [open, shut] = read(root).data.items;
  expect([open.addedAt, shut.doneAt]).toEqual([iso(DAY0), iso(DAY1)]);
});

test("two tickets with one number, reworded in one hunk, each keep their own date", () => {
  const root = makeRepo({});
  git(root, ["init", "-q"]);
  commit(root, DAY0, { [FILE]: "- [ ] 1 alpha\n- [ ] 1 beta\n" });
  commit(root, DAY1, { [FILE]: "- [x] 1 alpha\n- [ ] 1 beta\n" });
  commit(root, DAY2, { [FILE]: "- [x] 1 alpha\n- [x] 1 beta\n" });
  commit(root, DAY3, { [FILE]: "- [x] 1 alpha two\n- [x] 1 beta two\n" });
  expect(read(root).data.items.map((i) => i.doneAt)).toEqual([iso(DAY1), iso(DAY2)]);
});
