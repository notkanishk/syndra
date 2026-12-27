// Test fixtures: a throwaway repo root with openspec task files in it.
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

export const SAMPLE = `# Tasks

## 1. First section

- [ ] 1.1 A wrapped item whose first line
  runs on to a second line. Blocked by 1.2, 1.3 and 7t-1.
  - A sub-bullet with detail. [needs-info]
- [x] 1.2 P1 Already done
- [ ] 1.3 (claimed) P2 Being built [ready-for-agent]
- [ ] No number here, \`[wontfix]\` is only a mention #needs-triage
  - [ ] 1.3a A nested item

## 2. Second section

- [~] 3.3 Half done
- [ ] 1.5 Twice
- [ ] 1.5 Twice over
\`\`\`
- [ ] not an item, it is inside a fence
\`\`\`
- [ ] **7t-1 Bold number.** Rest of it
`;

export function makeRepo(files = { "openspec/changes/demo/tasks.md": SAMPLE }) {
  const root = mkdtempSync(join(tmpdir(), "tracker-"));
  for (const [path, text] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), text);
  }
  return root;
}

/** `git` in a fixture repo, with a fixed author and, if given, a fixed date. */
export function git(root, args, date) {
  const env = { ...process.env, GIT_AUTHOR_NAME: "Rey", GIT_AUTHOR_EMAIL: "rey@example.test", GIT_COMMITTER_NAME: "Rey", GIT_COMMITTER_EMAIL: "rey@example.test" };
  if (date) env.GIT_AUTHOR_DATE = env.GIT_COMMITTER_DATE = date;
  const run = Bun.spawnSync(["git", "-C", root, "-c", "commit.gpgsign=false", ...args], { env });
  if (!run.success) throw new Error(run.stderr.toString());
}

/** Write the files and commit them at `date`. */
export function commit(root, date, files) {
  for (const [path, text] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), text);
  }
  git(root, ["add", "-A"]);
  git(root, ["commit", "-qm", date], date);
}
