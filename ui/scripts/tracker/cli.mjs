// The tracker's command line. See README.md.
import { parseArgs } from "node:util";
import { decorate, readGit } from "./activity.mjs";
import { repoRoot } from "./parse.mjs";
import { serve } from "./server.mjs";
import { addComment, commentsPath, snapshot } from "./store.mjs";
import { write } from "./write.mjs";

const USAGE = `Usage:
  list [--json] [--status done|doing|later] [--change slug] [--triage tag] [--priority P0-P3] [--q text]
  show <id> [--json]
  claim|unclaim|done|reopen <id>
  priority <id> <P0-P3|none>
  triage <id> <tag|none>
  lead <id> <text|none>
  comment <id> <text>
  (those need --title <t>, and refuse unless the id still has that title)
  serve [--port 4319]`;

export function run(argv, { root, comments, out = console.log }) {
  const { values: flags, positionals } = parseArgs({
    args: argv,
    allowPositionals: true,
    options: Object.fromEntries(
      ["json", "status", "change", "triage", "priority", "q", "port", "title"].map((n) => [n, { type: n === "json" ? "boolean" : "string" }]),
    ),
  });
  const [command, id, ...rest] = positionals;
  const title = () => {
    if (flags.title === undefined) throw new Error(`${command} needs --title <t>: the title from "show ${id} --json".`);
    return flags.title;
  };

  switch (command) {
    case "list": {
      const data = snapshot(root, comments);
      // The dates cost a git read, so only the shape that carries them pays for it.
      if (flags.json) decorate(data, readGit(root, data));
      const q = flags.q?.toLowerCase();
      data.items = data.items.filter(
        (i) =>
          ["status", "change", "triage", "priority"].every((k) => flags[k] === undefined || i[k] === flags[k]) &&
          (!q || `${i.id}\n${i.body}`.toLowerCase().includes(q)),
      );
      if (flags.json) return out(JSON.stringify(data));
      return out(data.items.map((i) => `${i.id}\t${i.status}\t${i.priority ?? "-"}\t${i.title.slice(0, 100)}`).join("\n"));
    }
    case "show": {
      const hits = snapshot(root, comments).items.filter((i) => i.id === id);
      if (!hits.length) throw new Error(`No ticket "${id}".`);
      if (flags.json) return out(JSON.stringify(hits));
      return out(
        hits
          .map((i) => {
            const notes = i.comments.map((c) => `\n${c.at}  ${c.text}`).join("");
            return `${i.id}  ${i.status}  ${i.priority ?? ""}  ${i.triage ?? ""}\n${i.file}:${i.line}  ${i.section}\n\n${i.body}\n${notes}`;
          })
          .join("\n\n"),
      );
    }
    case "claim":
    case "unclaim":
    case "done":
    case "reopen":
    case "priority":
    case "triage":
      write(root, id, command, rest[0], title());
      return out(`${command}: ${id}`);
    case "lead":
      write(root, id, command, rest.join(" "), title());
      return out(`lead: ${id}`);
    case "comment":
      addComment(root, comments, id, rest.join(" "), title());
      return out(`comment: ${id}`);
    case "serve": {
      const server = serve({ root, comments, port: Number(flags.port ?? 4319) });
      return out(`Tracker on http://localhost:${server.port}`);
    }
    default:
      throw new Error(USAGE);
  }
}

if (import.meta.main) {
  try {
    const root = repoRoot();
    run(process.argv.slice(2), { root, comments: commentsPath(root) });
  } catch (e) {
    console.error(e.message);
    process.exit(1);
  }
}
