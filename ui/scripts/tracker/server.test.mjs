import { afterAll, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { makeRepo } from "./fixtures.mjs";
import { serve } from "./server.mjs";

const root = makeRepo();
const server = serve({ root, comments: join(root, "comments.json"), port: 0 });
afterAll(() => server.stop(true));

const TITLE = "A wrapped item whose first line runs on to a second line. Blocked by 1.2, 1.3 and 7t-1.";
const own = `http://127.0.0.1:${server.port}`;
const tasks = () => readFileSync(join(root, "openspec/changes/demo/tasks.md"), "utf8");
const get = (path, headers) => fetch(own + path, { headers });
const post = (path, body, headers = { origin: own }) => fetch(own + path, { method: "POST", headers, body: JSON.stringify(body) });

test("binds to the loopback address only", () => expect(server.hostname).toBe("127.0.0.1"));

test("serves the page and the data to its own two host names", async () => {
  for (const host of [`127.0.0.1:${server.port}`, `localhost:${server.port}`]) expect((await get("/", { host })).status).toBe(200);
  expect((await (await get("/api/data")).json()).items.length).toBeGreaterThan(0);
});

test("any other Host gets 403 (DNS rebinding)", async () => {
  for (const host of ["evil.example", `evil.example:${server.port}`, "127.0.0.1:1"]) {
    expect((await get("/api/data", { host })).status).toBe(403);
  }
});

test("a POST without a same-origin Origin gets 403 and writes nothing", async () => {
  const before = tasks();
  for (const headers of [{}, { origin: "http://evil.example" }, { origin: `http://localhost:${server.port}` }, { origin: "null" }]) {
    expect((await post("/api/op", { id: "demo:1.1", op: "done" }, headers)).status).toBe(403);
  }
  expect(tasks()).toBe(before);
});

test("a same-origin POST writes through the writer", async () => {
  expect((await post("/api/op", { id: "demo:1.1", op: "priority", arg: "P0", title: TITLE })).status).toBe(200);
  expect(tasks()).toContain("1.1 P0 A wrapped");
  expect((await post("/api/comment", { id: "demo:1.1", text: "note", title: TITLE })).status).toBe(200);
});

test("a refusal comes back as its own words", async () => {
  const res = await post("/api/op", { id: "demo:9.9", op: "done", title: "x" });
  expect([res.status, (await res.json()).error]).toEqual([400, 'No ticket "demo:9.9".']);
});

test("a mutation body is exact: an object, known keys, strings", async () => {
  const before = tasks();
  const op = { id: "demo:1.1", op: "done", title: TITLE };
  const bad = [null, 4, "x", [], {}, { ...op, id: 1 }, { ...op, extra: "x" }, { ...op, arg: null }, { id: "demo:1.1", op: "done" }];
  for (const body of bad) {
    const res = await post("/api/op", body);
    expect([body, res.status, (await res.json()).error]).toEqual([body, 400, expect.stringContaining("request")]);
  }
  for (const body of [{ id: "demo:1.1", title: TITLE }, { id: "demo:1.1", text: 4, title: TITLE }, { id: "demo:1.1", text: "n", title: TITLE, at: "x" }, { id: "demo:1.1", text: "n" }]) {
    expect((await post("/api/comment", body)).status).toBe(400);
  }
  const garbled = await fetch(`${own}/api/op`, { method: "POST", headers: { origin: own }, body: "{half" });
  expect([garbled.status, (await garbled.json()).error]).toEqual([400, expect.stringContaining("request")]);
  expect(tasks()).toBe(before);
});

test("a stale title is refused on an op and a comment", async () => {
  const before = tasks();
  expect((await post("/api/op", { id: "demo:1.1", op: "done", title: "old" })).status).toBe(400);
  expect((await post("/api/comment", { id: "demo:1.1", text: "n", title: "old" })).status).toBe(400);
  expect(tasks()).toBe(before);
});

test("the data names the checkout's branch", async () => {
  Bun.spawnSync(["git", "init", "-q", "-b", "some-branch", root]);
  expect((await (await get("/api/data")).json()).branch).toBe("some-branch");
});

test("the page loads nothing from anywhere else", async () => {
  const res = await get("/");
  expect(res.headers.get("content-security-policy")).toContain("default-src 'none'");
  expect(await res.text()).not.toMatch(/(src|href)=["']https?:|@import|url\(/);
});
