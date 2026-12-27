// The local page: loopback only, its own Host names only, same-origin writes.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { activityCache, decorate } from "./activity.mjs";
import { addComment, snapshot } from "./store.mjs";
import { write } from "./write.mjs";

const PAGE = join(import.meta.dir, "page.html");
const CSP = "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'";
const escape = (s) => s.replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`);

/** A mutation body is exactly these keys, each a string. */
async function body(request, required, optional) {
  const parsed = await request.json().catch(() => null);
  const ok =
    parsed !== null &&
    typeof parsed === "object" &&
    !Array.isArray(parsed) &&
    required.every((key) => Object.hasOwn(parsed, key)) &&
    Object.entries(parsed).every(([key, v]) => [...required, ...optional].includes(key) && typeof v === "string");
  if (!ok) {
    throw new Error(`The request body must be an object of strings: ${required.join(", ")}, and optionally ${optional.join(", ") || "nothing else"}.`);
  }
  return parsed;
}

const branch = (root) => Bun.spawnSync(["git", "-C", root, "branch", "--show-current"]).stdout.toString().trim();

export function serve({ root, comments, port = 4319 }) {
  const activity = activityCache(root);
  const routes = {
    "/api/op": async (request) => {
      const { id, op, arg, title } = await body(request, ["id", "op", "title"], ["arg"]);
      write(root, id, op, arg, title);
    },
    "/api/comment": async (request) => {
      const { id, text, title } = await body(request, ["id", "text", "title"], []);
      addComment(root, comments, id, text, title);
    },
  };
  const server = Bun.serve({
    hostname: "127.0.0.1",
    port,
    async fetch(request) {
      const host = request.headers.get("host");
      if (host !== `localhost:${server.port}` && host !== `127.0.0.1:${server.port}`) return new Response("Forbidden", { status: 403 });
      const { pathname } = new URL(request.url);
      try {
        if (request.method === "POST") {
          if (request.headers.get("origin") !== `http://${host}`) return new Response("Forbidden", { status: 403 });
          if (!Object.hasOwn(routes, pathname)) return new Response("Not found", { status: 404 });
          await routes[pathname](request);
          return Response.json({ ok: true });
        }
        if (pathname === "/api/data") {
          const data = snapshot(root, comments);
          const { git, pending } = activity(data);
          return Response.json({ ...decorate(data, git), gitPending: pending, branch: branch(root) });
        }
        if (pathname === "/") {
          const page = readFileSync(PAGE, "utf8").replace("__ROOT__", () => escape(root));
          return new Response(page, { headers: { "content-type": "text/html; charset=utf-8", "content-security-policy": CSP } });
        }
        return new Response("Not found", { status: 404 });
      } catch (e) {
        return Response.json({ error: e.message }, { status: 400 });
      }
    },
  });
  return server;
}
