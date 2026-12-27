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
  const clean = (list) => cut(line, list).replace(/\*\*/g, "").replace(/\s+/g, " ").trim();
  // Without its lead, so that giving a ticket one is not a new ticket.
  const text = (t.lead && clean([...marks, t.lead])) || clean(marks);
  return { number: t.number && `${slug}\n#${t.number}`, text: `${slug}\n${text}` };
}

const earliest = (map, key, date) => {
  if (!map.has(key) || date < map.get(key)) map.set(key, date);
};

const isTicked = (line) => /^[-+]\s*- \[[xX]\]/.test(line);

/**
 * The n-th `-` and the n-th `+` of one hunk with the same number, both ticked or
 * both open, are one ticket reworded: the old text is filed under the newest one from here back.
 */
function follow(slug, hunk, alias) {
  const lines = hunk.map((line) => ({ sign: line[0], ticked: isTicked(line), ...keys(slug, line.slice(1)) }));
  const nth = new Map();
  for (const old of lines) {
    if (old.sign !== "-" || !old.number) continue;
    const n = nth.get(old.number + old.ticked) ?? 0;
    nth.set(old.number + old.ticked, n + 1);
    const next = lines.filter((l) => l.sign === "+" && l.number === old.number && l.ticked === old.ticked)[n];
    if (next) alias.set(old.number + old.text, alias.get(next.number + next.text) ?? next.text);
  }
  return lines.map((l) => ({ ...l, text: alias.get(l.number + l.text) ?? l.text }));
}

/**
 * Read one patch into `git`. Newest patches go first, so the first tick seen wins,
 * and a rewording is known before the lines it replaced are read.
 * `added` is the first time a text was written open, `seen` the first time at all.
 */
function scan(patch, date, { done, added, seen, alias }) {
  const open = new Set();
  const closed = [];
  let slug = null;
  let hunk = [];
  const read = () => {
    for (const k of follow(slug, hunk, alias)) {
      if (k.sign === "+") {
        earliest(seen, k.text, date);
        if (k.ticked) closed.push(k);
        else earliest(added, k.text, date);
      } else if (!k.ticked) {
        if (k.number) open.add(k.number);
        open.add(k.text);
      }
    }
    hunk = [];
  };
  const flush = () => {
    read();
    for (const k of closed) {
      if (!open.has(k.number) && !open.has(k.text)) continue;
      for (const key of [k.number, k.text]) if (key && !done.has(key)) done.set(key, date);
    }
    closed.length = 0;
    open.clear();
  };
  for (const line of patch.split("\n")) {
    if (line.startsWith("diff --git ")) flush();
    else if (line.startsWith("@@")) read();
    else if (line.startsWith("+++ ")) slug = line.endsWith("/tasks.md") ? slugOf(line.slice(6)) : null;
    else if (slug && /^[-+]\s*- \[[ xX~]\]/.test(line)) hunk.push(line);
  }
  flush();
}

// Undefined when the file is gone, as it can be in the middle of a checkout.
const mtime = (root, file) => statSync(join(root, file), { throwIfNoEntry: false })?.mtime.toISOString();

// The git commands one read needs, so the sync and async readers can't differ.
const COMMANDS = [
  ["diff", ...DIFF, "HEAD", "--", TASKS], // not committed yet, so newest
  ["log", "-p", ...DIFF, "--format=%x00%cI", "--", TASKS],
];

function collect(root, [diff, log]) {
  const git = { done: new Map(), added: new Map(), seen: new Map(), alias: new Map() };
  // An uncommitted line is dated by its file's last write.
  for (const part of diff.split(/^(?=diff --git )/m)) {
    const file = /^\+\+\+ b\/(.*)$/m.exec(part)?.[1];
    const at = file && mtime(root, file);
    if (at) scan(part, at, git);
  }
  for (const part of log.split("\0").slice(1)) scan(part, new Date(part.slice(0, part.indexOf("\n"))).toISOString(), git);
  return git;
}

const argv = (root, cmd) => ["git", "-C", root, "-c", "core.quotepath=off", ...cmd];

// A command that fails (no repo) just gives no dates.
export function readGit(root) {
  return collect(root, COMMANDS.map((c) => {
    const run = Bun.spawnSync(argv(root, c), { stderr: "ignore" });
    return run.success ? run.stdout.toString() : "";
  }));
}

async function readGitAsync(root) {
  return collect(root, await Promise.all(COMMANDS.map(async (c) => {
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
    const now = [head, ...[...new Set(data.items.map((i) => i.file))].map((file) => `${file} ${mtime(root, file)}`)].join("\n");
    if (now !== key && !reading) {
      reading = readGitAsync(root)
        .then((read) => { git = read; key = now; })
        .catch((e) => { console.error(`tracker: could not read git: ${e.message}`); key = now; })
        .finally(() => { reading = null; });
    }
    return { git, pending: now !== key };
  };
}

/** Put `doneAt` and `addedAt` on a snapshot. */
export function decorate(data, git) {
  for (const i of data.items) {
    i.doneAt = i.addedAt = null;
    if (!git) continue;
    const k = keys(slugOf(i.file), i.body.split("\n")[0]);
    if (i.status !== "done") {
      i.addedAt = git.added.get(k.text) ?? null;
      continue;
    }
    // A number can be reused, so its tick counts only if this text already stood then.
    // One that repeats in its change is not in the id, and names no one ticket.
    let byNumber = i.id === `${i.change}:${i.number}` ? git.done.get(k.number) : undefined;
    if (byNumber < git.seen.get(k.text)) byNumber = undefined;
    i.doneAt = git.done.get(k.text) ?? byNumber ?? null;
  }
  return data;
}
