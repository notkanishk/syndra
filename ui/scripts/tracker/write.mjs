// The one writer of openspec tasks.md files, used by the CLI and the server.
import { renameSync, rmSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { cut, loadFiles, PRIORITIES, serialise, tokens, TRIAGE } from "./parse.mjs";

const insert = (text, at, token) => `${text.slice(0, at)} ${token}${text.slice(at)}`;
const replace = (text, { start, end }, token) => text.slice(0, start) + token + text.slice(end);
const tick = (text, mark) => text.replace(/\[[ xX~]\]/, `[${mark}]`);
const isDone = (text) => /^\s*- \[[xX]\]/.test(text);

/** Remove tokens; a later line left blank goes with them, or it would end the lead. */
function remove(text, spans) {
  const before = text.split("\n");
  const after = cut(text, spans).split("\n");
  return after.filter((line, i) => i === 0 || line === before[i] || line.trim()).join("\n");
}

const OPS = {
  claim(text, t) {
    if (isDone(text)) throw new Error("This ticket is already done.");
    if (t.claimed.length) throw new Error("This ticket is already claimed.");
    return insert(text, t.insertAt, "(claimed)");
  },
  unclaim: (text, t) => remove(text, t.claimed),
  done: (text, t) => (isDone(text) ? text : tick(remove(text, t.claimed), "x")),
  reopen: (text) => (isDone(text) ? tick(text, " ") : text),
  priority(text, t, value) {
    if (value === "none") return t.priority ? remove(text, [t.priority]) : text;
    if (!PRIORITIES.includes(value)) throw new Error(`Unknown priority "${value}". Use ${PRIORITIES.join(", ")} or none.`);
    return t.priority ? replace(text, t.priority, value) : insert(text, t.insertAt, value);
  },
  lead(text, t, value) {
    if (value === "none") return t.lead ? replace(text, t.lead, t.lead.inner) : text;
    const words = String(value ?? "").trim().replace(/\.+$/, "");
    if (!words || words.length > 80 || /[*[\r\n]/.test(value) || words.split("`").length % 2 === 0) {
      throw new Error("A lead is 1 to 80 characters, with no *, [ or newline, and any backtick paired.");
    }
    // Bold that opens before the number would swallow a lead put inside it.
    if (text.slice(0, t.headEnd).split("**").length % 2 === 0) throw new Error("The number is inside bold text. Edit the file by hand.");
    const token = `**${words}${/[?!]$/.test(words) ? "" : "."}**`;
    return t.lead ? replace(text, t.lead, token) : insert(text, t.headEnd, token);
  },
  triage(text, t, value) {
    if (value === "none") return remove(text, t.triage);
    if (!TRIAGE.includes(value)) throw new Error(`Unknown triage tag "${value}". Use ${TRIAGE.join(", ")} or none.`);
    const [first, ...rest] = t.triage;
    if (first) return replace(remove(text, rest), first, `[${value}]`);
    const [head, ...tail] = text.split("\n");
    return [head.replace(/\s*$/, ` [${value}]$&`), ...tail].join("\n");
  },
};

/** One item's text after an op. */
export function apply(text, op, arg) {
  if (!Object.hasOwn(OPS, op)) throw new Error(`Unknown operation "${op}".`);
  const out = OPS[op](text, tokens(text), arg);
  // A tag appended inside a wrapped code span is never read back; refuse rather than leave it as prose.
  if (op === "triage" && arg !== "none" && tokens(out).triage.length !== 1) {
    throw new Error("The tag could not be placed where it would be read. Edit the file by hand.");
  }
  // A lead that reads as a number ("5", "C9b") would become the ticket's number and change its id.
  if (op === "lead" && arg !== "none") {
    const after = tokens(out);
    if (after.number !== tokens(text).number || !after.lead) {
      throw new Error("That lead would read as a ticket number. Reword it.");
    }
  }
  return out;
}

export function writeAtomic(path, text, mode = 0o644) {
  const tmp = `${path}.${process.pid}.tmp`;
  try {
    writeFileSync(tmp, text, { mode });
    renameSync(tmp, path);
  } finally {
    rmSync(tmp, { force: true });
  }
}

/** The one item with this id, with its file and block. Throws if not exactly one. */
export function find(files, id) {
  const hits = files.flatMap((f) => f.doc.blocks.filter((b) => b.item?.id === id).map((block) => ({ f, block })));
  if (hits.length === 1) return hits[0];
  if (hits.length > 1) throw new Error(`"${id}" is ambiguous: ${hits.length} tickets have the same text. Edit the file by hand.`);
  const same = files.flatMap((f) => f.doc.items.filter((i) => `${i.change}:${i.number}` === id));
  if (same.length) throw new Error(`"${id}" is ambiguous: that number repeats. Use one of ${same.map((i) => i.id).join(", ")}.`);
  throw new Error(`No ticket "${id}".`);
}

/** A number moves to another ticket when one is inserted; the title tells. */
export function expect({ id, title }, expected) {
  if (expected !== undefined && title !== expected) {
    throw new Error(`"${id}" is now a different ticket: "${title.slice(0, 80)}". Read it again, then retry.`);
  }
}

// ponytail: read, edit, rename with no lock; two writers in the same
// millisecond could lose one edit. Add a lock file if agents ever race here.
export function write(root, id, op, arg, expectTitle) {
  const { f, block } = find(loadFiles(root), id);
  expect(block.item, expectTitle);
  if (block.item.archived) throw new Error(`"${id}" is archived, so it is read-only. You can still comment.`);
  if (block.item.status === "done" && ["priority", "triage", "lead"].includes(op)) {
    throw new Error(`"${id}" is done. Reopen it to change its ${op}.`);
  }
  block.lines = apply(block.lines.join("\n"), op, arg).split("\n");
  const path = join(root, f.file);
  writeAtomic(path, serialise(f.doc), statSync(path).mode);
}
