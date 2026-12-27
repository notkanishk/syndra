// The one reader of openspec tasks.md files. A ticket is a checkbox item; see
// docs/agents/issue-tracker.md.
import { createHash } from "node:crypto";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

export const TRIAGE = ["needs-triage", "needs-info", "ready-for-agent", "ready-for-human", "wontfix"];
export const PRIORITIES = ["P0", "P1", "P2", "P3"];

const BOX = /^(\s*)- \[([ xX~])\]/;
const HEADING = /^#{1,6}\s+(.*?)\r?$/;
const FENCE = /^\s*```/;
const SUB_BULLET = /^\s*([-*+]|\d+\.)\s/;
// 3.2, 1.7b, 4, 9j, BIA-35, OCR-S1-01, 7t-1, 6b.f1, S6-canary. A lone P0-P3 is
// not a number: at the head of an item it reads as a priority, even where the
// author meant a phase ("P2 tests:").
const NUMBER = String.raw`(?!P[0-3](?![\w.:\-]))(?:[A-Z]{1,5}-)?[A-Z]{0,5}\d+[a-z]{0,2}(?:[.\-–](?:[A-Za-z]{0,3}\d+[a-z]?|[a-z]{1,8}))*`;
// The checkbox, and the number if there is one (perhaps bold, perhaps with ":").
const HEAD = new RegExp(String.raw`^\s*- \[[ xX~]\](?:[ \t]+(?:\*\*)?(${NUMBER})(?=[:.]?(?:\*\*)?(?:\s|$))[:.]?(?:\*\*)?)?`);
const TAG = TRIAGE.join("|");
const TAG_FORM = String.raw`\[(${TAG})\]|#(${TAG})(?![\w-])|\`(${TAG})\``;
// What may stand between the number and the text. Past this it is prose.
const HEAD_TOKENS = new RegExp(String.raw`^(?:[ \t]+(?:\(claimed\)|P[0-3](?![\w.:\-])|${TAG_FORM}))*`);
// The other place for a triage tag: the end of a line.
const LINE_END = /^\.?[ \t\r]*(?=\n|$)/;
const TAG_SPAN = new RegExp(`^\`(?:${TAG})\`$`);

/** Blank out code spans (same length), so a quoted token is not read as one. */
const unquoted = (text) => text.replace(/`[^`]*`/g, (span) => (TAG_SPAN.test(span) ? span : "_".repeat(span.length)));

const spans = (text, re) => [...unquoted(text).matchAll(re)].map((m) => ({ start: m.index, end: m.index + m[0].length, match: m }));

/** The item's lead paragraph: its title, and the only lines a triage tag ends. */
function leadParagraph(text) {
  const lines = text.split("\n");
  let n = 1;
  while (n < lines.length && lines[n].trim() && !SUB_BULLET.test(lines[n]) && !FENCE.test(lines[n])) n++;
  return lines.slice(0, n).join("\n");
}

/** Where each token sits in an item's text. The writer edits exactly these spans. */
export function tokens(text) {
  const head = HEAD.exec(text);
  const numberEnd = head[1] ? head[0].length : text.indexOf("]") + 1;
  const run = HEAD_TOKENS.exec(text.slice(numberEnd))[0];
  const priority = /P[0-3]/.exec(run);
  const inHead = (s) => s.start >= numberEnd && s.end <= numberEnd + run.length;
  const leadEnd = leadParagraph(text).length;
  const headEnd = numberEnd + run.length;
  // The lead: a bold phrase starting the text right after the head tokens.
  const bold = /^(\s*)\*\*(?!\s)([\s\S]+?)\*\*/.exec(text.slice(headEnd, leadEnd));
  return {
    number: head[1] ?? null,
    insertAt: numberEnd,
    headEnd,
    lead: bold && { start: headEnd + bold[1].length, end: headEnd + bold[0].length, inner: bold[2] },
    priority: priority && { value: priority[0], start: numberEnd + priority.index, end: numberEnd + priority.index + 2 },
    claimed: spans(text, /\(claimed\)/g).filter(inHead),
    triage: spans(text, new RegExp(TAG_FORM, "g"))
      .filter((s) => inHead(s) || (s.end <= leadEnd && LINE_END.test(text.slice(s.end))))
      .map((s) => ({ ...s, value: s.match[1] ?? s.match[2] ?? s.match[3] })),
  };
}

export function cut(text, list) {
  let out = text;
  for (const { start, end } of [...list].sort((a, b) => b.start - a.start)) {
    const from = out[start - 1] === " " ? start - 1 : start;
    const to = from === start && out[end] === " " ? end + 1 : end;
    out = out.slice(0, from) + out.slice(to);
  }
  return out;
}

function blockers(flat) {
  const found = [];
  for (const m of flat.matchAll(/blocked by\s+/gi)) {
    let rest = flat.slice(m.index + m[0].length);
    for (let n; (n = new RegExp(`^(${NUMBER})(?:\\s*(?:,|and|&)\\s*)*`).exec(rest)); rest = rest.slice(n[0].length)) found.push(n[1]);
  }
  return found;
}

function item(lines, line, section) {
  const text = lines.join("\n");
  const t = tokens(text);
  const box = BOX.exec(text);

  // The title is the lead paragraph, without the tokens an edit can change,
  // so a title hash survives every write.
  const leadText = leadParagraph(text);
  const l = tokens(leadText);
  const marks = [{ start: 0, end: l.insertAt }, ...l.claimed, ...l.triage, ...(l.priority ? [l.priority] : [])];
  const clean = (s) => s.replace(/\*\*/g, "").replace(/\(\s*\)/g, "").replace(/\s+/g, " ").trim();
  const title = clean(cut(leadText, marks));

  const done = box[2] === "x" || box[2] === "X";
  return {
    number: t.number,
    line,
    section,
    title,
    lead: l.lead ? clean(l.lead.inner).replace(/\.+$/, "") : null,
    rest: l.lead ? clean(cut(leadText, [...marks, l.lead])) : title,
    body: lines.map((s) => s.slice(box[1].length)).join("\n"),
    status: done ? "done" : t.claimed.length ? "doing" : "later",
    triage: t.triage[0]?.value ?? null,
    priority: t.priority?.value ?? null,
    blockedBy: blockers(text.replace(/\s+/g, " ")),
  };
}

const hash = (title) => createHash("sha1").update(title).digest("hex").slice(0, 8);

/**
 * `blocks` is the whole file in order, each either loose lines or one item's
 * lines, so that writing them back loses nothing.
 */
export function parse(text, change, { archived = false, file = "" } = {}) {
  const lines = text.split("\n");
  const blocks = [];
  const items = [];
  let section = "";
  let fenced = false;
  let loose = null;

  for (let i = 0; i < lines.length; ) {
    const line = lines[i];
    if (!fenced && BOX.test(line)) {
      const indent = BOX.exec(line)[1].length;
      let end = i + 1;
      let inner = false;
      for (let j = i + 1; j < lines.length; j++) {
        const next = lines[j];
        if (!next.trim()) continue;
        if (next.search(/\S/) <= indent || (!inner && BOX.test(next))) break;
        if (FENCE.test(next)) inner = !inner;
        end = j + 1;
      }
      const own = lines.slice(i, end);
      const found = { change, archived, file, ...item(own, i + 1, section) };
      blocks.push({ lines: own, item: found });
      items.push(found);
      loose = null;
      i = end;
      continue;
    }
    if (FENCE.test(line)) fenced = !fenced;
    else if (!fenced && HEADING.test(line)) section = HEADING.exec(line)[1].trim();
    if (!loose) blocks.push((loose = { lines: [] }));
    loose.lines.push(line);
    i++;
  }

  const seen = new Map();
  for (const it of items) if (it.number) seen.set(it.number, (seen.get(it.number) ?? 0) + 1);
  for (const it of items) it.id = `${change}:${it.number && seen.get(it.number) === 1 ? it.number : hash(it.rest || it.title)}`;
  return { blocks, items };
}

export const serialise = (doc) => doc.blocks.flatMap((b) => b.lines).join("\n");

export function loadFiles(root) {
  const out = [];
  for (const [dir, archived] of [["openspec/changes", false], ["openspec/changes/archive", true]]) {
    if (!existsSync(join(root, dir))) continue;
    for (const change of readdirSync(join(root, dir)).sort()) {
      const file = `${dir}/${change}/tasks.md`;
      if ((!archived && change === "archive") || !existsSync(join(root, file))) continue;
      out.push({ change, archived, file, doc: parse(readFileSync(join(root, file), "utf8"), change, { archived, file }) });
    }
  }
  return out;
}

/** The checkout these scripts live in, whatever the cwd. */
export function repoRoot() {
  return Bun.spawnSync(["git", "-C", import.meta.dir, "rev-parse", "--show-toplevel"]).stdout.toString().trim();
}
