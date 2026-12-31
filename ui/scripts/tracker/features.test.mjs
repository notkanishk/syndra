import { expect, test } from "bun:test";
import { join } from "node:path";
import { readFeatures } from "./features.mjs";
import { makeRepo } from "./fixtures.mjs";
import { snapshot } from "./store.mjs";

const MAP = `# What Syndra does

Preamble, with a \`- slug\` mention that is not a line.

## People and access

Who holds which role,
and how they get it.

- alpha
- ghost

## Tokens

- beta
- alpha
`;

test("functions, their about and their changes, in the file's order", () => {
  const root = makeRepo({ "openspec/FEATURES.md": MAP });
  const { features } = readFeatures(root, ["alpha", "beta"]);
  expect(features.map((f) => [f.name, f.about, f.changes])).toEqual([
    ["People and access", "Who holds which role, and how they get it.", ["alpha"]],
    ["Tokens", "", ["beta"]],
  ]);
});

test("a line naming no change and a change filed twice are errors", () => {
  const root = makeRepo({ "openspec/FEATURES.md": MAP });
  expect(readFeatures(root, ["alpha", "beta"]).errors).toEqual([
    'openspec/FEATURES.md:11: "ghost" names no change.',
    'openspec/FEATURES.md:16: "alpha" is filed twice.',
  ]);
});

test("a list line that is not exactly one slug is an error, never dropped or read as about", () => {
  const root = makeRepo({ "openspec/FEATURES.md": "## People\n\n- note before the list\n- alpha\n* beta (wip)\n  - gamma\n" });
  const { features, errors } = readFeatures(root, ["alpha", "beta", "gamma"]);
  expect(features[0].about).toBe("");
  expect(errors).toEqual([
    'openspec/FEATURES.md:3: "note before the list" names no change.',
    'openspec/FEATURES.md:5: "beta (wip)" names no change.',
  ]);
  expect(features[0].changes).toEqual(["alpha", "gamma"]);
});

test("a change listed nowhere goes to Not yet filed, last", () => {
  const root = makeRepo({ "openspec/FEATURES.md": MAP });
  const last = readFeatures(root, ["alpha", "beta", "gamma", "gamma"]).features.at(-1);
  expect([last.name, last.changes]).toEqual(["Not yet filed", ["gamma"]]);
  expect(readFeatures(root, ["alpha", "beta"]).features.map((f) => f.name)).not.toContain("Not yet filed");
});

test("no map file is an empty map", () => {
  expect(readFeatures(makeRepo({}), ["alpha"])).toEqual({ features: [], errors: [] });
});

test("the snapshot carries the map, checked against its changes", () => {
  const root = makeRepo({ "openspec/FEATURES.md": "## Tokens\n\n- demo\n- nope\n", "openspec/changes/demo/tasks.md": "- [ ] 1 x\n" });
  const data = snapshot(root, join(root, "comments.json"));
  expect(data.features).toEqual([{ name: "Tokens", about: "", changes: ["demo"] }]);
  expect(data.featureErrors).toEqual(['openspec/FEATURES.md:4: "nope" names no change.']);
});
