// The functions map: openspec/FEATURES.md files every change under what Syndra does.
// `## ` is a function, the paragraph under it what it is about, `- slug` a change filed there.
import { readFileSync } from "node:fs";
import { join } from "node:path";

const FILE = "openspec/FEATURES.md";

/** Checked against `slugs`, the changes the snapshot already read. A change listed nowhere goes last, under Not yet filed. */
export function readFeatures(root, slugs) {
  let text;
  try {
    text = readFileSync(join(root, FILE), "utf8");
  } catch (e) {
    if (e.code === "ENOENT") return { features: [], errors: [] };
    throw e;
  }
  const known = new Set(slugs);
  const filed = new Set();
  const features = [];
  const errors = [];
  text.split("\n").forEach((line, n) => {
    const heading = /^## +(.+?)\s*$/.exec(line);
    if (heading) return void features.push({ name: heading[1], about: "", changes: [] });
    const f = features.at(-1);
    if (!f) return;
    // Every list item is a change line, so one that names no change is said, never dropped.
    const slug = /^\s*[-*+]\s+(.+?)\s*$/.exec(line)?.[1];
    if (slug) {
      if (!known.has(slug)) errors.push(`${FILE}:${n + 1}: "${slug}" names no change.`);
      else if (filed.has(slug)) errors.push(`${FILE}:${n + 1}: "${slug}" is filed twice.`);
      else filed.add(slug) && f.changes.push(slug);
    } else if (line.trim() && !f.changes.length) f.about = `${f.about} ${line.trim()}`.trim();
  });
  const unfiled = [...known].filter((s) => !filed.has(s));
  if (unfiled.length) features.push({ name: "Not yet filed", about: `Changes no function lists yet: add a line for each to ${FILE}.`, changes: unfiled });
  return { features, errors };
}
