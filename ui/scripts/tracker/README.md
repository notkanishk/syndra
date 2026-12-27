# Tracker

A local view over the tickets in `openspec/changes/*/tasks.md` (archive
included). Its edits write back to those files. It is tooling: nothing here is
built or deployed. What a ticket is: `docs/agents/issue-tracker.md`.

```bash
cd ui && bun run tracker            # page on http://localhost:4319
cd ui && bun scripts/tracker/cli.mjs <command>
```

The page and the CLI work on the checkout the scripts are in, whatever the cwd.

## Commands

```
list [--json] [--status done|doing|later] [--change slug] [--triage tag] [--priority P0-P3] [--q text]
show <id> [--json]
claim|unclaim|done|reopen <id>
priority <id> <P0-P3|none>
triage <id> <tag|none>
comment <id> <text>
serve [--port 4319]
```

In the page: `/` searches, `1` `2` `3` switch tabs, and the view is kept in the
address, so it can be bookmarked.

## Reading a ticket

- **id** is `change:number`. With no number, or a number that repeats in its
  change, it is `change:` and 8 hex characters of the title's sha1. Rewording
  such a ticket changes its id.
- **status**: `done` is `[x]`; `doing` is open and `(claimed)`; `later` is every
  other open item, `[~]` included.
- **triage** is read from `[tag]`, `#tag` or `` `tag` ``, and written as `[tag]`.
- **priority** counts only at the head of the item (`3.2 P1 text`).
- A write is refused when the id matches no ticket, or more than one.

## `--json`

A pane reads this shape; keep it stable. The page reads it from `/api/data`.

```jsonc
{
  "generatedAt": "ISO-8601 UTC",
  "items": [{
    "id": "change:3.2", "change": "slug", "archived": false,
    "file": "openspec/changes/slug/tasks.md",   // from the repo root
    "line": 12, "number": "3.2",                 // number may be null
    "section": "nearest heading", "title": "lead paragraph, tokens removed",
    "body": "the item's lines as written",
    "status": "done | doing | later",
    "triage": null, "priority": null,
    "blockedBy": ["2.1"],                        // numbers in the same change
    "comments": [{ "at": "ISO-8601 UTC", "text": "..." }]
  }],
  "changes": [{ "slug": "slug", "archived": false, "later": 0, "doing": 0, "done": 0 }],
  "orphans": [{ "id": "change:9.9", "comments": [] }]   // their ticket is gone
}
```

`list` filters narrow `items` only; `changes` and `orphans` are always whole.

## Comments

Private, and never committed because the repo is public:
`$(git rev-parse --git-common-dir)/tracker-comments.json`, shared by every
worktree.

## Tests

`cd ui && bun test ./scripts/tracker` (also part of `bun run test`).
