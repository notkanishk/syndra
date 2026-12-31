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
map
claim|unclaim|done|reopen <id> --title <t>
priority <id> <P0-P3|none> --title <t>
triage <id> <tag|none> --title <t>
lead <id> <text|none> --title <t>
comment <id> <text> --title <t>
serve [--port 4319]
```

An id with a number can move to another ticket when one is inserted. So every
write and comment needs `--title <t>`, the exact `title` from `show <id> --json`,
and is refused when the id no longer has it. The page sends it too. `show --json`
always prints an array, since an id can repeat.

`map` prints the Map tab's tree as indented text, with counts.

In the page: `/` searches, `0` to `4` switch tabs (Home, Later, Doing, Done, Map), and the view is kept in the
address, so it can be bookmarked.

- **Home**: what waits on you, on agents and on a decision, what was done this week, and a card per change with open tickets.
- **Later**: grouped by who it waits on; inside a group, P0 first, then change and number.
- **Map**: `openspec/FEATURES.md` as a tree. A function (its open and done counts, and a bar of
  done over all; open, it says what it is about), then its changes, most open first, then their
  sections, then the open tickets. A node with nothing open is one line and does not fold. Changes
  filed nowhere sit last, under **Not yet filed**; a line naming no change, or a change filed twice,
  is listed at the top. The filters narrow the tickets and the counts.
- **Done**: 30 days of ticks, this week, earlier in the last 30 days, then everything by change. The chart and the lists follow the filters.

A change is named by the first `# ` heading of its `proposal.md` (code fences skipped), or else by its raw slug.

## Reading a ticket

- **id** is `change:number`. With no number, or a number that repeats in its
  change, it is `change:` and 8 hex characters of the sha1 of the title without its
  lead. Rewording
  such a ticket changes its id.
- **status**: `done` is `[x]`; `doing` is open and `(claimed)`; `later` is every
  other open item, `[~]` included.
- The **head** is what stands between the number and the text. `(claimed)` and
  priority count only there (`3.2 (claimed) P1 text`).
- The **lead** is a bold phrase that starts the text right after the head, and is
  the page's headline. `lead` writes `**Text.**` there, replacing the one there
  (its words go with it); `lead <id> none` keeps the words and drops the
  asterisks. So to keep an existing bold sentence, run `none` first, then the new
  lead. A lead is 1 to 80 characters, with no `*`, `[` or newline, and is refused
  if it would read as a ticket number. Setting one never changes an id, except on
  a ticket with no number whose whole text is its lead; `none` can too, on a
  ticket with no number. Done tickets show their full title, not their lead.
- The **lead paragraph** is the item's first line and what wraps under it, up to a
  blank line, a sub-bullet or a code fence. It is also the title.
- **triage** is `[tag]`, `#tag` or `` `tag` ``, at the head or at the end of a line
  of the lead paragraph (a `.` may follow). Elsewhere it is prose, never read or
  edited. Written as `[tag]`.
- A write is refused when the id matches no ticket, or more than one; on an
  archived ticket (comments still work); and, for priority, triage and lead, on a done one.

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
    "lead": null,                                // the bold headline, no period
    "rest": "title without the lead",            // the title, when there is no lead
    "body": "the item's lines, its own indent stripped",
    "status": "done | doing | later",
    "triage": null, "priority": null,
    "blockedBy": ["2.1"],                        // numbers in the same change
    "doneAt": null, "addedAt": null,             // ISO-8601 UTC, from git
    "comments": [{ "at": "ISO-8601 UTC", "text": "..." }]
  }],
  "changes": [{ "slug": "slug", "name": "from proposal.md", "proposal": "path or null", "design": "path or null",
    "archived": false, "later": 0, "doing": 0, "done": 0 }],
  "orphans": [{ "id": "change:9.9", "comments": [] }],  // their ticket is gone
  "features": [{ "name": "from openspec/FEATURES.md", "about": "its paragraph",
    "changes": ["slug"] }],                      // file order; "Not yet filed" last, if any
  "featureErrors": ["openspec/FEATURES.md:12: \"x\" names no change."]
}
```

`/api/data` adds `"branch"`, the checkout's current branch, and `"gitPending"`, true while the
server is still reading git.

`doneAt` is the commit that turned the box from `[ ]` or `[~]` to `[x]`, matched by title, then by
number; a number counts only if the title already stood at that tick, so a reused number borrows
nothing. The n-th `-` and the n-th `+` line of one diff hunk with the same number, both ticked or
both open, are one ticket reworded, and it keeps its dates. So a ticket replaced in place reads as
a rewording of the one before it. A lead is left out of the match. An uncommitted tick takes the file's mtime; a box
written already ticked has none. `addedAt` is the first commit that wrote the ticket as an open box,
so a tag, a priority change or a rewording keeps it. The page reads git in the background, cached
by HEAD and the files' mtimes.

`list` filters narrow `items` only; `changes`, `orphans` and the map are always whole.

## Comments

Private, and never committed because the repo is public:
`$(git rev-parse --git-common-dir)/tracker-comments.json`, shared by every
worktree.

## Tests

`cd ui && bun test ./scripts/tracker` (also part of `bun run test`).
