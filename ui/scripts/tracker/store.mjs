// Private comments, and the one snapshot the CLI and the page both read.
// Comments are never committed: the repo is public.
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { readFeatures } from "./features.mjs";
import { loadFiles } from "./parse.mjs";
import { expect, find, writeAtomic } from "./write.mjs";

export function commentsPath(root) {
  const git = Bun.spawnSync(["git", "-C", root, "rev-parse", "--path-format=absolute", "--git-common-dir"]);
  if (!git.success) throw new Error(`${root} is not a git checkout.`);
  return `${git.stdout.toString().trim()}/tracker-comments.json`;
}

function readComments(path) {
  try {
    return JSON.parse(readFileSync(path, "utf8"));
  } catch (e) {
    if (e.code === "ENOENT") return {};
    throw e;
  }
}

export function addComment(root, path, id, text, expectTitle) {
  if (!String(text ?? "").trim()) throw new Error("A comment can't be empty.");
  expect(find(loadFiles(root), id).block.item, expectTitle);
  const all = readComments(path);
  (all[id] ??= []).push({ at: new Date().toISOString(), text: String(text).trim() });
  writeAtomic(path, `${JSON.stringify(all, null, 2)}\n`, 0o600);
}

const FENCED = /^\s*```[\s\S]*?(^\s*```|(?![\s\S]))/gm;

// A change is called what its proposal calls it, or else by its slug.
function describe(root, { change, file }) {
  const doc = (name) => (existsSync(join(root, dirname(file), name)) ? `${dirname(file)}/${name}` : null);
  const proposal = doc("proposal.md");
  const heading = proposal && /^# +(.+?)\s*$/m.exec(readFileSync(join(root, proposal), "utf8").replace(FENCED, ""))?.[1];
  return { name: heading ?? change, proposal, design: doc("design.md") };
}

export function snapshot(root, path) {
  const files = loadFiles(root);
  const comments = readComments(path);
  const items = files.flatMap((f) => f.doc.items.map((i) => ({ ...i, comments: comments[i.id] ?? [] })));
  const known = new Set(items.map((i) => i.id));
  const changes = files.map((f) => {
    const count = (status) => f.doc.items.filter((i) => i.status === status).length;
    return { slug: f.change, ...describe(root, f), archived: f.archived, later: count("later"), doing: count("doing"), done: count("done") };
  });
  const { features, errors } = readFeatures(root, changes.map((c) => c.slug));
  return {
    generatedAt: new Date().toISOString(),
    items,
    changes,
    orphans: Object.entries(comments)
      .filter(([id]) => !known.has(id))
      .map(([id, list]) => ({ id, comments: list })),
    features,
    featureErrors: errors,
  };
}
