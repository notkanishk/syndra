// When tickets were ticked and added, read from git. No state of its own.
import { statSync } from "node:fs";
import { join } from "node:path";
import { cut, tokens } from "./parse.mjs";

const DIFF = ["-U0", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--src-prefix=a/", "--dst-prefix=b/"];
const TASKS = ":(glob)openspec/changes/**/tasks.md";

// Archiving moves a change to archive/<date>-<slug>; its tickets keep their dates.
const slugOf = (file) => file.split("/").at(-2).replace(/^\d{4}-\d\d-\d\d-/, "");

/** How one checkbox line is recognised again: its number, and its text. */
function keys(slug, line) {
  const t = tokens(line);
  const marks = [{ start: 0, end: t.insertAt }, ...t.claimed, ...t.triage, ...(t.priority ? [t.priority] : [])];
  const text = cut(line, marks).replace(/\*\*/g, "").replace(/\s+/g, " ").trim();
  return { number: t.number && `${slug}\n#${t.number}`, text: `${slug}\n${text}` };
}

/** Add each tick in a patch to `done`. Newest patches go first, so the first date wins. */
function ticks(patch, date, done) {
  const open = new Set();
  const closed = [];
  let slug = null;
  const flush = () => {
    for (const k of closed) {
      if (!open.has(k.number) && !open.has(k.text)) continue;
      for (const key of [k.number, k.text]) if (key && !done.has(key)) done.set(key, date);
    }
    closed.length = 0;
    open.clear();
  };
  for (const line of patch.split("\n")) {
    if (line.startsWith("diff --git ")) flush();
    else if (line.startsWith("+++ ")) slug = line.endsWith("/tasks.md") ? slugOf(line.slice(6)) : null;
    else if (!slug) continue;
    else if (/^-\s*- \[[ ~]\]/.test(line)) {
      const k = keys(slug, line.slice(1));
      if (k.number) open.add(k.number);
      open.add(k.text);
    } else if (/^\+\s*- \[[xX]\]/.test(line)) closed.push(keys(slug, line.slice(1)));
  }
  flush();
}

/** `git blame --line-porcelain` to the commit time of each line, from line 1. */
function blameTimes(out) {
  const times = [];
  let line = 0;
  for (const row of out.split("\n")) {
    const head = /^[0-9a-f]{40,64} \d+ (\d+)/.exec(row);
    if (head) line = Number(head[1]);
    else if (row.startsWith("committer-time ")) times[line] = new Date(Number(row.slice(15)) * 1000).toISOString();
  }
  return times;
}

const mtime = (root, file) => statSync(join(root, file)).mtime.toISOString();

// The git commands one read needs, so the sync and async readers can't differ.
const commands = (data) => [
  ["diff", ...DIFF, "HEAD", "--", TASKS], // not committed yet, so newest
  ["log", "-p", ...DIFF, "--format=%x00%cI", "--", TASKS],
  ...[...new Set(data.items.filter((i) => !i.archived && i.status !== "done").map((i) => i.file))].map((file) => ["blame", "--line-porcelain", "--", file]),
];

function collect(root, cmds, outputs) {
  const done = new Map();
  const [diff, log, ...blames] = outputs;
  // An uncommitted tick is dated by its file's last write.
  for (const part of diff.split(/^(?=diff --git )/m)) {
    const file = /^\+\+\+ b\/(.*)$/m.exec(part)?.[1];
    if (file) ticks(part, mtime(root, file), done);
  }
  for (const part of log.split("\0").slice(1)) ticks(part, new Date(part.slice(0, part.indexOf("\n"))).toISOString(), done);
  return { done, added: new Map(blames.map((out, n) => [cmds[n + 2].at(-1), blameTimes(out)])) };
}

const argv = (root, cmd) => ["git", "-C", root, "-c", "core.quotepath=off", ...cmd];

// A command that fails (no repo, an untracked file) just gives no dates.
export function readGit(root, data) {
  const cmds = commands(data);
  return collect(root, cmds, cmds.map((c) => {
    const run = Bun.spawnSync(argv(root, c), { stderr: "ignore" });
    return run.success ? run.stdout.toString() : "";
  }));
}

async function readGitAsync(root, data) {
  const cmds = commands(data);
  return collect(root, cmds, await Promise.all(cmds.map(async (c) => {
    const run = Bun.spawn(argv(root, c), { stdout: "pipe", stderr: "ignore" });
    const [out, code] = await Promise.all([new Response(run.stdout).text(), run.exited]);
    return code === 0 ? out : "";
  })));
}

/**
 * The server's copy, keyed by HEAD and the files' mtimes. It answers at once
 * with what it has and reads again in the background, so a page never waits.
 */
export function activityCache(root) {
  let key = null;
  let git = null;
  let reading = null;
  return (data) => {
    const head = Bun.spawnSync(["git", "-C", root, "rev-parse", "HEAD"], { stderr: "ignore" }).stdout.toString().trim();
    const now = [head, ...new Set(data.items.map((i) => `${i.file} ${mtime(root, i.file)}`))].join("\n");
    if (now !== key && !reading) {
      reading = readGitAsync(root, data)
        .then((read) => { git = read; key = now; })
        .catch((e) => { console.error(`tracker: could not read git: ${e.message}`); key = now; })
        .finally(() => { reading = null; });
    }
    return { git, pending: now !== key };
  };
}

const localDay = (date) => `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;

/** Put `doneAt`, `addedAt` and the 30-day `activity` on a snapshot. */
export function decorate(data, git, now = new Date()) {
  const perDay = new Map();
  for (const i of data.items) {
    i.doneAt = i.addedAt = null;
    if (!git) continue;
    if (i.status === "done") {
      const k = keys(slugOf(i.file), i.body.split("\n")[0]);
      // A number that repeats in its change is not in the id, and names no one ticket.
      i.doneAt = git.done.get(k.text) ?? (i.id === `${i.change}:${i.number}` ? git.done.get(k.number) : null) ?? null;
      if (i.doneAt) {
        const day = localDay(new Date(i.doneAt));
        perDay.set(day, (perDay.get(day) ?? 0) + 1);
      }
    } else i.addedAt = git.added.get(i.file)?.[i.line] ?? null;
  }
  data.activity = Array.from({ length: 30 }, (_, n) => {
    const date = localDay(new Date(now.getFullYear(), now.getMonth(), now.getDate() - 29 + n));
    return { date, done: perDay.get(date) ?? 0 };
  });
  return data;
}
