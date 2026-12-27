// The local page: loopback only, its own Host names only, same-origin writes.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { addComment, snapshot } from "./store.mjs";
import { write } from "./write.mjs";

const PAGE = join(import.meta.dir, "page.html");
const CSP = "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'";
const escape = (s) => s.replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`);

export function serve({ root, comments, port = 4319 }) {
  const routes = {
    "/api/op": ({ id, op, arg }) => write(root, id, op, arg),
    "/api/comment": ({ id, text }) => addComment(root, comments, id, text),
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
          routes[pathname](await request.json());
          return Response.json({ ok: true });
        }
        if (pathname === "/api/data") return Response.json(snapshot(root, comments));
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
