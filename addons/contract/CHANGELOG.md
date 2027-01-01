# Contract changelog

One entry per major or feature: what it is, the schema files it touches, and the
fixture that changed. This file lives above both majors because it spans them.

## No storage words in the core (addon-contract 11.4, 2 Jan 2027)

Two leaks of kind `storage` into the core, fixed before major 2 ships.
`health`'s `unaudited_shares` and `shares_readable` are now
`unaudited_resources` and `audit_readable`. The first names the resources
whose auditing is off, as `activity.get`'s `events[].resource` names them;
the second says whether their auditing could be read at all (false is "could
not look", never "none unaudited"). Named apart from activity's `uncovered`, which asks whether one person is
recorded. And `needs_password`, `needs_new_password` and `administers` move
from the storage profile into `common/status.json`, optional there, because
any kind can have a member password; the storage profile still requires all
three. Their wire names are unchanged. No back-compat inside contract 2.
Schemas: `health.json`, `common/status.json`, `profiles/storage/status.json`.
Fixtures: `health.json`, `health_held.json`, `status.json` (now says
`needs_password`).

## A home location, never a home place (slice 6.10d, 29 Dec 2026)

The owner's ruling, 29 Dec 2026: where home folders go is a "location" in
every sentence. `NOT_A_HOME_PLACE` keeps its code; its title is now "Not a
home location". An add-on that still sends "Not a home place" fails the kit's
title check. Registry: `v2/registry/errors.json`. No fixture changed.

## The storage card says when an account administers the target (29 Dec 2026)

The owner's decision, 29 Dec 2026 (addon-contract 11.1, fix round 1). A TrueNAS
administrator's account is handled like any other: adopted, its password set
and rotated, never refused. `storage.status`'s `administers`, a required
boolean: true when the account can administer the target itself (TrueNAS: a
role from any privilege, or sudo of its own). Syndra's backend decodes it
strictly and the storage card says so. No back-compat inside contract 2.
Schema: `profiles/storage/status.json`. Fixture: `operation_response_result.json`.

## A refusal says when it is a stop (slice 9j, 29 Dec 2026)

The owner's decision, 29 Dec 2026. `details.stopped`, optional, a boolean:
true when the add-on refused because it stopped a function it needs after
that function misbehaved in use (its own record), stop only or with a
schema hold. Absent or false for a schema hold alone and for a reply that
failed its decode. Syndra's backend reads it as a boolean. No back-compat
inside contract 2. Schema: `error.json`. Fixture, new:
`error_held_stopped.json`.

## One field, one fact: a stopped function keeps its verdict (slice 9j, 28 Dec 2026)

`design-version-check.md` §12.2, §12.5 (the owner's decision, 28 Dec
2026). `version_check.functions[].verdict` is the schema's own verdict
only, and `version_check.state` is `changed` if and only if some verdict
is `changed` or `missing`. `observed` alone says stopped: a record not
narrowed stops the function, a narrowed record that account only. The
rule "a function with its own record is never `unchanged`" is dropped
(`VersionFunction`'s `allOf`). Syndra's halt is `state` `changed` or any
record not narrowed. No back-compat inside contract 2. Schema:
`health.json`. Fixture: `health_held.json` (its stopped function is now
`unchanged`, and so is its state).

## A function stopped after it misbehaved (slice 9j, 28 Dec 2026)

`design-version-check.md` §12.5 (the owner's yes to the 9j board, 28 Dec
2026). `version_check.functions[].observed`, optional: one
`{subject, detail, narrowed, seen_at}` per record the add-on stores of a
function seen misbehaving in use. `seen_at` is RFC 3339 in UTC. The schema
held four rules: never empty, at most one record that is the function's
own, never on an `unchanged` function (dropped the same day, above), and
only on a `write` function.
`function.retry {function, trial_call_id}` is an operation like any other. Its
registry entry is in the design word for word and lands with the backend's
policy entry. Schema: `health.json`. Fixtures, new: `health_held.json`,
`operation_request_function_retry.json`,
`operation_response_function_retry.json`, `error_function_retry_refused.json`.
No back-compat inside contract 2; no new error code.

## An unchecked read names its functions (28 Dec 2026)

`design-version-check.md` §6.1, §14 (the owner's yes, 28 Dec 2026).
`stale.functions`: the functions an `unchecked` read went through whose
shape changed, sorted, each once. Required with `unchecked`, refused with
any other reason. Syndra holds a change whose re-plan comes back unchecked
on these, as it holds an apply on `TARGET_VERSION_UNSUPPORTED`'s
`details.functions`. No back-compat inside contract 2. Schema:
`common/stale.json`. Fixtures: none changed (`subjects_stale.json` is
`cached`).

## The add-on enforces the version check (slice 9d, 28 Dec 2026)

`design-version-check.md` §3, §6, §8. `details` is now required on every
`TARGET_VERSION_UNSUPPORTED` (`AUTHORING.md` already said MUST): it names at
least one function and its verdict. Its `Retry-After` is the TrueNAS add-on's
longest wait between checks (600 s): a hold ends on a new connection or a new
add-on, not sooner. Schema: `error.json` (one `allOf` rule). Fixture:
`error_target_version_unsupported.json` already carries it.

## The version check holds each change, not the whole send (slice 9h-a, 28 Dec 2026)

`design-version-check.md` §14 (the owner's yes, 28 Dec 2026). An apply is
judged on the functions that apply will call, decided by the add-on at each
attempt: one that needs a `changed` or `missing` function answers
`TARGET_VERSION_UNSUPPORTED` with `details.functions` naming them, and every
other apply is sent. `version_check.functions[].holds` never names `apply`
(the schema refuses it); it names operations only. `version_check` gains
`checked_at`, optional, when the add-on finished the comparison, once for
the whole report and absent while `unread`. Syndra records the named
functions on the outbox row and no longer halts a system's whole send on a
hold. Schema: `health.json`. Fixture: `health.json` (`apply` out of
`holds`, `checked_at` in).

## The add-on checks what it depends on: the contract (slice 9c, 23 Nov 2026)

`design-version-check.md` §7. `/health`'s `version_tested` and
`version_note` are removed; `version_check` is added and required:
`state` (`unchanged`, `changed`, or `unread` until the check has answered),
`version`, `note`, and per function its `name`, `effect`, `verdict`
(`unchanged`, `changed`, `missing`), `detail` and the writes it `holds`
(operation ids and `apply`). No back-compat inside contract 2: both
containers deploy together. `TARGET_VERSION_UNSUPPORTED` is reworded to "the
add-on is behind its app", moves from 422 `never` to 503 `retry_after` with
`Retry-After`, and may carry `details: {functions, field?, verdict}`.
Syndra reads it as unreached and `addon_outdated`: it spends no attempt,
opens no breaker and reads no manifest again, so a held revocation waits
and lands by itself after the add-on update. `stale.reason` gains
`unchecked`: a read through a function whose shape changed. The kit fails
an add-on whose manifest offers a write that `version_check` names in a
`holds`. Until slice 9d the TrueNAS add-on says its release gate as the
check (a tested major `unchanged`, an untested one `changed`, no version
`unread`, no functions named). Schema: `health.json`, `error.json`
(`details`), `common/stale.json` (`reason`). Registry: `errors.json`
(`TARGET_VERSION_UNSUPPORTED`). Fixtures: `health.json` changed,
`error_target_version_unsupported.json` added.

## A busy add-on queue or app is not an outage (slice 8g, 22 Nov 2026)

Added from the 8g staging run. `TARGET_BUSY` (503, `retry_after`,
`Retry-After` present) is a request that gave up waiting for its turn on the
add-on's connection to the app, had too little of its time left to connect
or ask in full (so did not try), or ran out on an app that still answers its
ping: a read with nothing current and no copy, or a write that sent nothing.
Syndra reads it as `busy`, never an outage: no breaker opens and the
change stays queued with no try spent. It is a read or operation answer
only: `/health` never answers it (the kit checks), and the monitor counts
every non-OK `/health` answer as a miss. A write that went out and ran out
its time may have acted and stays a 5xx. `stale.reason` gains `busy`: a kept
copy served because the app was busy. The kit's `outage.hang` and `no-false-zero`
take `TARGET_BUSY` as a no-copy code; `outage.none` refuses it, a stopped
app being down, not busy. The guide asks
an add-on to keep every call to its app short, background work included,
so a `/health` queued behind one waits one short call. Schema:
`common/stale.json` (`reason`). Registry: `errors.json` (`TARGET_BUSY`). No
fixture changed.

## /health answers in time when the app hangs (slice 8g, 22 Nov 2026)

`/health` MUST answer within 3 s while the app hangs (answers nothing,
rather than refusing): its call to the app gets its own shorter deadline
and answers `reachable: false` when that expires, and no lock it leaves
held may delay the next `/health`. `reachable` is true when a call to the
app succeeded now or, when that call gets no answer within the deadline,
within the last 10 s, so a call queued behind a long one is not an outage;
an app that refuses is false at once. The kit checks it as `outage.hang`,
run with the new `-hang-app <command>` hook: it hangs the app, waits 12 s
(past the 10 s), then asks `/health` twice, each within 3 s. And
`-require-outage` now requires `-hang-app` too: a third-party CI
that passes `-require-outage` must add the hook, or `outage.hang` fails.
No schema, registry entry or fixture changed.

## When Syndra cannot reach you (slice 8a, 21 Nov 2026)

Still major 2 before its release, so nothing is kept for old callers.
`stale.reason` is `cached`, `cooldown` or `unreachable`: `draining` and
`never_read` are gone (no add-on sent them; a lifecycle is said by
`/health`, and nothing read is no copy, so an error). `REACH_NEVER_READ` is
gone, folded into `NO_CURRENT_READ`, which now means "the add-on holds
nothing to serve"; with `TARGET_UNREACHABLE` (no request reached the app)
these are the answers of a read with no copy (a cooldown with nothing to
serve stays `FRESH_READ_COOLDOWN`, and `/subjects` keeps `STORE_UNREADABLE`),
the problem and nothing else. `TARGET_UNREACHABLE` is the add-on's wire code
only; the rule is that Syndra never answers it on its own API, landing in
8c/8d (the backend still sends it today). The guide gains "When Syndra cannot reach you"
(what Syndra does while the add-on is down; nothing is asked of the add-on
but to come back with its mirror and its call records), `health.reachable`
as the kit will check it, and the kit's outage hooks (`-stop-app`,
`-start-app`, `-stop-addon`, `-start-addon`) with the checks they will run
(both built in 8f). The TrueNAS
add-on's `/reach` answers `NO_CURRENT_READ` before its first read.
Schema: `common/stale.json` (`reason`). Registry: `errors.json`
(`REACH_NEVER_READ` removed; `NO_CURRENT_READ`, `TARGET_UNREACHABLE`
meanings). No fixture changed.

## A gap over the totals only, or over one person (PR 246, 21 Nov 2026)

Still major 2 before its release. A `/stats` gap MAY carry `scope: "total"`:
it covers the metric's totals at its dimensions and no person's own points
(one part of the app not read leaves the whole partial while everyone else's
own figures stand; owner, 21 Nov 2026, "Only that home affected"). It MAY
instead carry `subject`: it covers that person's own points only (a
per-subject metric; Syndra drops one for a subject it does not bind) and is
shown only where that person's figures are. Never both. Absent, a gap covers
every series at its dimensions, as before. A gap whose reason anyone but its
subject can read names no account: "a folder in main (locked)", never the
folder. Schema: `stats.json` (gap `scope`, `subject`). No fixture changed.

## Why a place is not counted (PR 246, 21 Nov 2026)

Still major 2 before its release. A storage `Place` the person can change
MAY carry `not_counted` in place of `usage` when the target itself is why
it has no figure, never for a read that failed: `folder` (a plain folder in
a dataset it shares with what lies beside it, which the target does not
count on its own) or `locked` (the place's own dataset is encrypted and its
key is not loaded). A plain folder no longer makes `quota_read` false: it has
no table that could have been read, and neither does a locked dataset inside
a share: it affects only itself (owner, 21 Nov 2026), so the rest of the
share is counted. A `/homes` row MAY carry `not_counted: "locked"` the same
way: that home's `used_bytes` is not a reading, and `quota_read` stays true
for the others. Schema: `profiles/storage/reach.json` (`Place`),
`profiles/storage/homes.json` (a home's `not_counted`). No fixture changed.

## Every statistics gap says its kind (slice 7s, 18 Nov 2026)

Still major 2 before its release (owner, 18 Nov 2026: "label each gap"). A
`/stats` gap carries a required `kind`, the machine's half of what its
`reason` tells the member: `began` (before the add-on started counting the
metric; it ends at or before the first counted day), `unread` (the app could
not be read), `dropped` (purged, or older than the buffer holds) or
`unobserved` (the app does not record the window). Syndra never parses a
reason; it reads the kind, and draws a `began` window as before the record
rather than as a gap. Schema: `stats.json` (gap `kind`, required).
Fixtures: `stats.json` (`unread`), `stats_storage.json` (`unobserved`).
The kit checks every gap's kind against the schema and that no point of the
metric starts before a `began` gap's end (`stats.gaps`); the reference's
`stats-gaps-all-began` defect fails it.

## Adopting the holder of a binding's conflict (slice 7t-7, 17 Nov 2026)

Still major 2 before its release. A binding's own `name_held` or
`number_held` conflict MAY now be `adoptable: true` (the holder bound to
nobody and not the add-on's own; `common/binding_conflict.json`), and
`account.adopt` for that subject with the holder's `username` moves the
binding to it, judged again when it runs. `account.adopt` gains an optional
`account_id` parameter (`registry/operations.json`): the account the
operator was shown, refused with 409 when the account named is no longer
it (an `If-Match`-style precondition, RFC 9110 §13.1.1). A move (a subject
already bound) MUST carry it, or is 409. A holder two subjects' conflicts
name is `adoptable` for neither. `account.release` gains the same optional
`account_id` (`registry/operations.json`): 409, nothing released, when the
binding no longer names that account. `account_id` was already required on
every conflict but `ambiguous` (`binding_conflict.json`). The reference
add-on now serves `account.adopt` and `account.release`; kit checks
`adopt.shown`, `adopt.not-shown` and `release.not-shown` (with `-mutate`),
each failed by a reference defect. No fixture changed.

## Attribution everywhere a row is an account (slice 7t-3, 15 Nov 2026)

Still major 2 before its release. `/subjects` `conflicts` is now required
(`[]` when none, a served copy included): it is how a reply says it carries
attribution, and Syndra concludes nothing from one without it, since every
binding would read as deleted. `GET /homes` rows carry `subject` from the
same attribution as `/subjects` (`profiles/storage/homes.json`), and its
500 `STORE_UNREADABLE` is declared in `openapi.yaml`. Fixtures:
`subjects_stale.json` and `subjects_cooldown.json` gain `conflicts: []`,
`homes.json` a bound row's `subject`.

## The add-on says whose account is whose (slice 7t-2, 15 Nov 2026)

A change to major 2 before its release, not a new major or a feature (no
contract-2 add-on has shipped; confirmed by the owner 17 Nov 2026). Each `/subjects` row
carries `subject`, the subject the add-on's binding names that account for,
absent when none does; the reply carries `conflicts`, every binding that
names no account because another account holds its name or number, with the
holder and the add-on's own `detail` and `next`. `account_id` keeps its
value (the uid on TrueNAS; confirmed by the owner 17 Nov 2026) and loses a claim it could not
keep: it is unique within one read and survives a rename, but it is not an
identity across reads, since an app can hand a deleted account's id to a new
one (SCIM, RFC 7643 §3.1: `subject` plays `externalId`).

- Every conflict carries a required `reason`: `name_held`, `number_held`,
  `ambiguous` (two or more accounts on the key; `holders` lists them, and
  no single `username`/`account_id` is given) or `claimed_twice` (two
  bindings name one account; neither gets the row). Every binding is
  attributed, a conflict, or gone: never left in neither for another cause.
- `/subjects` declares 500 (`STORE_UNREADABLE`) in `openapi.yaml`.
- Registry: new code `TARGET_CHANGED` (503, `retry_after`): the target
  changed while the add-on was reading it (one account read twice under a
  different name or number), so nothing was judged and nothing sent.
  Syndra classifies it unreached, as it does `TARGET_UNREACHABLE`, and keeps
  the change queued; an operation is told to try again, never "may have
  acted". `openapi.yaml` lists its `Retry-After`; the guide's error table
  and its writes rules say it.
- Schema files: `common/binding_conflict.json` (new; the conflict's one
  shape, with `reason`, `detail` and `next` required, and the holder or
  `holders` by `reason` through `if`/`then`/`else`), `subjects.json` (`subject`,
  `conflicts`, `$defs/Conflict`), `apply_response.json` and `error.json`
  (`conflict` refers to the common shape; `apply_response.json#/$defs/BindingConflict`
  is gone), `common/field.json` (`AccountId`'s description).
- Registry: `BINDING_CONFLICT` covers a recorded name or number now held by
  another account, besides the derived name.
- Fixtures: `subjects.json` (a bound row, one conflict),
  `plan_response.json` and `error_binding_conflict.json` (the conflict's
  words).
- Guide: chapter 2 step 3 (the `account_id` rule), `GET /subjects`
  (`subject`, `conflicts`), the glossary.
- Kit: `subjects.subject`, `subjects.conflicts`, and `identity.not-reused`
  (advisory; with `-mutate` and `-elevated-key-file`, it purges the kit's
  own account and creates it again).
- Go: the backend decodes both (`TargetAccount.Subject`,
  `SubjectsResult.Conflicts`); nothing reads them yet (slice 7t-3).
- Deploy and rollback: additive on the wire; a backend before this ignores
  both keys.

## Syndra reads reply member names exactly, and once (slice 7p, 14 Nov 2026)

The same rule from Syndra's side (owner ruling, 14 Nov 2026: "use the same
decoder in the backend too"). Syndra reads a reply's member names exactly
(RFC 8259 §4): a case or fold variant of a name the schema gives (`Effect`
for `effect`) is a key the schema does not list, ignored as any other, never
read as that name. A name twice in one object (RFC 7493 §2.3) makes the
reply one Syndra cannot read: a 2xx write or plan is possibly acted, a read
is no reading. Keys a schema does not list are still allowed (guide,
chapter 14, rule 1).

- Schema files, registries, fixtures, kit: unchanged.
- Guide: "Replies MAY carry more" says how Syndra reads names.
- Go: the backend decodes replies with `addons/strictjson`
  (`DecodeOptions{AllowUnknown: true}`) and its own API with `Decode`.
- Deploy and rollback: an add-on that sends exact names once, as both here
  do, sees no change.

## Request member names exactly, and once (slice 7o, 14 Nov 2026)

A change to major 2 before its release, not a new major (owner ruling, 14 Nov
2026). An add-on MUST refuse a request member name that is not exactly,
code point for code point, one its schema gives (RFC 8259 §4): a case or
fold variant (`Subject`, `ſubject`) is an unknown field, 400
`UNKNOWN_REQUEST_FIELD`. It MUST refuse a name given twice in one object
(RFC 7493 §2.3) with 400 and the route's malformed-body code
(`BAD_REQUEST`; `INVALID_BODY` on `PUT /settings/{name}`, which the
reference now answers too). The schemas already said so
(2020-12 property names are exact; `additionalProperties: false`); Go's
`encoding/json` did not, so a signed caller could send
`{"subject":"conformance-x","ſubject":"wwe-the-rock"}` and have the second
obeyed (found in the 7n review).

- Schema files, registries, fixtures: unchanged; no new code.
- Guide: "Names exactly, and once" under "Every request and every reply".
- Kit: new core check `requests.exact-names` (`/plan`; with `-mutate`,
  `/apply` under a wrong fingerprint; with `-mutate-settings`,
  `PUT /settings/{name}` carrying the current value).
- Go: both add-ons decode with `addons/strictjson`, a module of its own
  (no dependency; the contract module stays files only). The TrueNAS image
  now builds from `addons/` (Compose and CI), for its `replace`.
- Deploy and rollback: unchanged; Syndra already sends exact names, once.

## `result` is core; the per-read keys and feature `results` go (slice 7h, 14 Nov 2026)

A change to major 2 before its release, not a new major: production runs
contract 1, and no contract-2 add-on has shipped. Owner ruling (14 Nov
2026): TrueNAS is the only add-on in production and it ships with the
backend, so nothing needs a contract-2 add-on without `results`. Every
`effect: read` operation now answers one `result`, valid against the schema
`registry/operations.json` names for it, the one key Syndra reads; Syndra
reads `result` alone (`answer` in `backend/internal/addons/results.go`), and
a reply without it is no reading (indeterminate), as a result missing a
required key already was. A physical operation needs `calls` alone.

- Schema files: `operation_response.json` loses `activity`, `storage` and
  `health` and their `$defs` (`ActivityReport`, `StorageStatus`,
  `TargetHealth`); `result` loses `x-feature: results`.
  `profiles/storage/status.json`'s description drops "feature results".
- Registries: `operations.json` loses `pocket` (from `activity.get`,
  `health.get`, `storage.status`) and its `$comment` the rules about it,
  and gains `subject`, required on every id: `true` when the operation is
  about the member the request's subject names, `false` when it is about
  the target itself (`health.get`);
  `features.json` loses `results`. A manifest still listing `results` is
  an unknown feature: skipped, never refused.
- Fixtures: `operation_response_activity.json`,
  `operation_response_storage.json` and `operation_response_health.json`
  are deleted; `manifest.json`, `manifest_truenas.json` and
  `manifest_inventory.json` no longer list `results`.
- The kit's `results` check is the core check `operations.result`: every
  read answers a `result`, whatever the manifest declares. The guide's
  section is "Read operations and `result`".
- Deploy and rollback: unchanged. The backend and the TrueNAS add-on ship
  and roll back together; the rollback target is production's contract-1
  pair, which never read or wrote a contract-2 read reply.

## Feature `stats` served by the add-ons, in makerspace days (slice 6d-1, 12 Nov 2026)

Additive within major 2, but for two tightenings of the schema: `against`
is allowed only on a `per_subject` gauge with no dimensions, and
`stats_zone` is required with the feature. Both are harmless, because no
add-on served `stats` before. The TrueNAS add-on and the reference declare
`stats` and answer `GET /stats`; Syndra does not collect it yet (6d-2): a
backend before then ignores `metrics` and `stats_zone` and never calls
`/stats`, so the add-on may deploy first. Every bucket is a calendar day in
the manifest's `stats_zone` (owner ruling O1), not a UTC day.

- Schema files: `manifest.json` gains `stats_zone` (an IANA zone,
  `x-feature: stats`, required with the feature) and allows `against` only
  on a `per_subject` gauge with no dimensions (ruling O3); `stats.json`'s
  descriptions say a bucket starts at a midnight in `stats_zone` and ends at
  the next, a day's midnight being its first instant (where a DST change
  skips 00:00, the instant the clocks resume).
- Registries: `features.json` lists `stats_zone` under `stats`.
- Fixtures: `stats.json` in `+05:30` midnights, points in keyset order,
  `next_cursor` the last key; new `stats_storage.json` (TrueNAS
  `storage.sessions`); `manifest.json` splits the storage gauge into
  `storage.home_bytes` (against `home_quota`) and `storage.used_bytes` (per
  share) and carries `stats_zone`; `manifest_truenas.json` declares `stats`,
  three metrics, `stats_zone` and `limits.stats_buffer: P90D`.
- The guide's statistics section moved from the appendix into chapter 4 as
  "Statistics: `GET /stats` (feature `stats`)"; the mapping sketches are
  A.2. Its totals rule is per instrument (ruling O2): a counter's people sum
  to no more than the total, each of a gauge's is no more than it.
- Deploy and rollback: the TrueNAS add-on's buffer is a new bbolt bucket a
  previous binary never opens; rolling the add-on back loses nothing but
  the collection it would have made. Set `STATS_COLLECT_EVERY=0` for a kit
  run.

## Feature `calls` served, `effect: physical`, outcome `no_change` (slice 6c, 12 Nov 2026)

Additive within major 2. Syndra now offers a `physical` operation only from
an add-on declaring `calls` (and `results`, for its record), previews it
(`preview: true`, no `call_id`, nothing recorded), dispatches the confirm
once with a fresh `call_id`, never resends it, refuses the next while one is
unsettled (`CALL_UNSETTLED`), and settles a lost answer, any write's, through
`GET /calls/{call_id}`; a physical call in doubt past
`constants.in_doubt_bound` becomes Waiting on you. Syndra reads a 2xx
operation reply's own `outcome`: `succeeded`, `no_change` (from a `calls`
add-on only, recorded as `no_change`), and anything else or nothing as
possibly acted. The TrueNAS add-on declares `calls` (it has no physical
operation; it answers `GET /calls` and refuses a preview).

- Schema files: `common/outcome.json` (`oneOf`, `no_change` under
  `x-feature: calls`, listed in `features.json` as `outcome.no_change`),
  `error.json` (extension members `param`, `unit`, `count`; which codes
  require them), `operation_response.json` (what a preview answers).
- Registries: `operations.json` gives every id `secret_result` (all false)
  and registers `item.checkout` (member, confirmed, `item_id` with
  `format: target_id`, `effect: physical`, result `common/records.json`);
  `errors.json` registers `UNKNOWN_RESOURCE` (404), `NOT_ENTITLED` (403),
  `LIMIT_REACHED` (409) and `RESOURCE_TAKEN` (409), each `retry: never`.
- Fixtures: new `operation_request_preview.json`,
  `operation_response_no_change.json`, `call_in_doubt.json`,
  `call_unknown.json`, `error_call_unsettled.json`,
  `error_unknown_resource.json`, `error_not_entitled.json`,
  `error_limit_reached.json`, `error_resource_taken.json`;
  `manifest_inventory.json` declares `calls` and `item.checkout`;
  `manifest_truenas.json` declares `calls`.
- Decided while building: "held by someone else" is `RESOURCE_TAKEN` (409,
  `param`; RFC 9110 §15.5.10), a refusal, never an outcome (O1);
  `item.return` waits for the inventory add-on (O2); `GET /calls` keeps the
  shipped `{call_id, state, reply}` (B1); a preview answers the outcome the
  confirm would (B2).
- The guide's appendix A.1 moved into chapter 7 as "Physical operations and
  `GET /calls/{call_id}`"; A.2-A.4 are A.1-A.3.
- Deploy and rollback: the backend and both add-ons ship together. An add-on
  declaring `calls` beside a backend before 6c has its `no_change` read as
  succeeded (that backend reads status alone), and its `GET /calls` unused;
  migration 000092 only widens the record's status CHECK, and its down folds
  `no_change` into `succeeded`, which is what that backend called it.

## Feature `freshness` served (slice 6b, 11 Nov 2026)

Additive within major 2; no schema shape changed. Syndra now sends `fresh`
(`?fresh=true` on `GET /subjects`, `/values/{field}`, `/reach`, `/homes`;
`"fresh": true` in an `effect: read` operation's body) to an add-on
declaring `freshness`, and only there: the drift sweep's `/subjects` read
always, the dormant accounts list and its removal always, and a person's
"Read again". Never on `/plan`, `/apply` or `/stats` (the backend refuses
it before anything leaves). A `FRESH_READ_COOLDOWN` is never a breaker
failure. The TrueNAS add-on declares `freshness`.

- Decided while building: a fresh read joining one already under way is
  answered `cooldown` (B1); `health.target_reads` never decreases while the
  add-on runs and may start again at 0 (B2, `v2/schema/health.json`'s
  description); with nothing to serve, `TARGET_UNREACHABLE` when no request
  reached the app and `NO_CURRENT_READ` when it was asked and failed (B3, the
  guide's "Nothing to serve" rule).
- The guide's appendix A.1 moved into chapter 4 as "Fresh reads"; A.2-A.5
  are A.1-A.4.
- Fixtures: new `subjects_cooldown.json` (a cooldown answer),
  `error_fresh_read_cooldown.json` (429), `error_target_unreachable.json`
  (503), `operation_request_fresh.json` (a read asking for a fresh one, as
  the backend sends it); `manifest_truenas.json` declares `freshness` with
  `limits.fresh_read_cooldown: PT30S`.
- Deploy and rollback: the backend and the TrueNAS add-on ship and roll back
  together. A TrueNAS add-on declaring `freshness` beside a backend that
  never sends `fresh` answers every `/subjects` from its copy, and the drift
  sweep then skips every pass (safe, and silent).

## Feature `results` served (slice 6a, 11 Nov 2026)

Additive within major 2. Syndra now reads `result` from an add-on declaring
`results`, through one read path for every `effect: read` operation (never
dispatched, logged or confirmed), and still reads the typed pockets from one
that does not, until major 3. The TrueNAS add-on declares `results`.
(Superseded before release by slice 7h, above: `result` is core and the
pockets are gone.)

- `holdings.list` added (`v2/registry/operations.json`): scope `member`,
  `effect: read`, no parameters, result `common/records.json`.
- `storage.status`'s result is the storage profile,
  `v2/schema/profiles/storage/status.json` (new): `common/status.json` plus
  `places`, `places_readable`, `needs_password`, `needs_new_password` and
  `quota_read` (the pocket's `usage_readable`, named as in `homes.json`;
  false on a partial read too).
  Every valid reply is a valid common status. `username` and `smb_enabled`
  are not in it: Syndra has the username from its binding. An amendment
  before release: no add-on declared `results` until this entry.
- Activity events gain an optional `resource` (`v2/schema/common/activity.json`),
  the place on the target an event happened, in the vocabulary of
  `uncovered`: the pocket's `share`, without the product word.
- Registry `pocket` (`storage`, `activity`, `health`): the key each read was
  answered under before `results`, read only from an add-on without it and
  removed at major 3. A read with no pocket needs `results`; the
  `results` feature's meaning says so (`v2/registry/features.json`).
- `operation_response.json`'s `result` description names kind profiles.
- Fixtures: new `operation_response_records.json`,
  `operation_response_activity_result.json`,
  `operation_response_health_result.json` (the TrueNAS add-on's three read
  replies and the inventory's) and `manifest_inventory.json` (kind
  `inventory`, `holdings.list`); `operation_response_result.json` is the
  storage profile as the TrueNAS add-on sends it; `activity.json`'s event
  carries `resource` instead of `x-truenas-share`; `manifest_truenas.json`
  declares `results`.

## Major 2, rules the author's guide review found (slice 5, 11 Nov 2026)

Backward compatible within major 2 (owner decision, as above): each rule was
already what Syndra did, and is now written down and checked.

- `TARGET_UNREACHABLE` covers writes (`registry/errors.json`): a write that
  sent the app nothing answers 503 `TARGET_UNREACHABLE` with `Retry-After`, and
  Syndra keeps the change queued; a write that may have reached the app stays
  `APPLY_FAILED`/`OPERATION_FAILED` with a 5xx. The TrueNAS add-on answered
  every outage `APPLY_FAILED` 503, which sent each queued change to a person.
- A `limit` sent as `[]` sets nothing; `state` and `observed` hold exactly one
  value for a limit (`common/field.json`). The reference add-on cleared it.
- An `effect: read` operation ignores `call_id` (`openapi.yaml`,
  `identity/operation.json`): Syndra sends one `call_id` for every read.
- `health.log_head` is never empty (`health.json`, `minLength: 1`): the digest
  of the empty log until the first record. Syndra refuses an empty head at
  first sight; both add-ons reported `""` on a fresh log.
- Fixtures: `subjects.json` holds one `home_quota` value; `subjects_stale.json`
  drops it (absent is unknown); the plan and apply pair name one account;
  `group` values are sorted as Syndra sends them; `operation_request.json` is
  the `account.adopt` call `operation_response.json` answers, with nothing
  Syndra does not send.

## Major 2: `product` is a display name (slice 3, 11 Nov 2026)

Backward compatible within major 2: the shape is unchanged, and no end keys
anything on the value. The manifest's `product` is what people call the
product, and Syndra shows it as a system's name until an operator names the
system (addon-contract design §6.1). `v2/schema/manifest.json` (and `health.json`) now say so;
the TrueNAS add-on reports `"TrueNAS"` (it reported `"truenas_scale"`), in its
manifest and its health. Fixtures `manifest.json`, `manifest_truenas.json`,
`health.json`.

## Major 2, amended before release (slice 2, 11 Nov 2026)

v2 has not been released to anything but the TrueNAS add-on, which moves with
it, so these amend major 2 rather than add a feature (owner decision):

- `storage.status`'s `storage` pocket requires `standing` (`common/standing.json`):
  the subject's own account standing, so a member's page says it without a full
  `/subjects` read. `v2/schema/operation_response.json` (`StorageStatus`);
  fixture `operation_response_storage.json`.
- An apply's `observed` carries a managed `limit` field as the effective limit
  the target holds after the write, as `/subjects` `state` reports it, and
  leaves it out when it could not be read. Shape unchanged (`FieldValues`);
  `v2/schema/apply_response.json` says so.

## Major 2 on the wire (slice 1)

The TrueNAS add-on and the backend speak contract 2, deployed together in one
deploy whose order is in `.github/workflows/deploy.yml` and `_staging.yml`
(stop the backend, stop the add-on, copy its `state.db`, start both). `v1/` is
deleted: the backend supports one major (decision 2). The add-on's store is
written additively (bindings carry `account_id` beside `uid`; a recorded call
carries its identity digest beside what contract 1 wrote), so rolling back both
containers restores nothing. The backend still reads a contract-1 refusal's
`error` key, for classification only, until the next major (design §11).

No schema, fixture or registry file changed in slice 1.

## Major 2 (files in `v2/`, slice 1a, schemas only)

Written before anything sent it; slice 1 put it on the wire (above). Migration:
the add-on and the backend move together in one deploy (design §2, decision 1).

What changes the meaning of something that exists (the reason this is a major):
every write carries `contract_version` and `call_id` in the body and is
identified by an RFC 8785 digest; the manifest's `type`/`lifecycle`/`single`
give way to `role`; `uid` becomes `account_id` (subjects, apply, conflict, homes, the adopt reply); `read_at` becomes `taken_at`;
`usage_read` becomes `quota_read`; `password_set` leaves the wire; every
non-2xx is RFC 9457 `application/problem+json`; `CALL_ID_REUSED` answers 422; a blocked or conflicting apply is a problem+json (`APPLY_BLOCKED` 422, `BINDING_CONFLICT` 409) with the outcome as extension members; a preview carries no `call_id`;
`acknowledge_scope` and `SCOPE_ACKNOWLEDGEMENT_REQUIRED` leave the add-on; the
query string joins the MAC.

| File | What it is | Fixture |
|---|---|---|
| `v2/schema/manifest.json` | `kind`, `features[]`, `role` per field (`if`/`then` on `limit`), `metrics[]`, `limits`, `x-` rules | `manifest.json`, `manifest_truenas.json` |
| `v2/schema/health.json` | `credential_scopes`, `credential_expiry`/`credential_expires_at`, `target_reads` (freshness) | `health.json` |
| `v2/schema/subjects.json` | `taken_at`, `current`, `truncated`, `stale`; `account_id`; `standing` | `subjects.json`, `subjects_stale.json` |
| `v2/schema/values.json` | unchanged shape; exempt from `taken_at`/`current` | `values.json` |
| `v2/schema/plan_request.json`, `plan_response.json` | no `acknowledge_scope`; reply gains `stale` | `plan_request.json`, `plan_response.json` |
| `v2/schema/apply_request.json`, `apply_ok.json` (the /apply 200 body), `apply_response.json` (also plan outcomes) | `account_id` + `standing` together or neither; conflict carries `account_id` | `apply_request.json`, `apply_response.json` |
| `v2/schema/operation_request.json`, `operation_response.json` | `preview` (calls), `fresh` (freshness), `result` (every read's answer, slice 7h) | `operation_request.json`, `operation_response*.json` |
| `v2/schema/lifecycle_request.json`, `lifecycle_response.json` | `call_id` on the request | `lifecycle_request.json`, `lifecycle_response.json` |
| `v2/schema/settings.json`, `setting.json`, `setting_put_request.json` | `contract_version` and `call_id` in the body | `settings.json`, `setting.json`, `setting_put_request.json` |
| `v2/schema/profiles/storage/reach.json`, `homes.json` | `read_at` to `taken_at`; `current`, `stale`; `quota_read` | `reach.json`, `homes.json` |
| `v2/schema/error.json` | RFC 9457 body: `type`, `title`, `status`, `detail`, `code`, `retry` | `error.json`, `error_apply_blocked.json`, `error_binding_conflict.json` |
| `v2/schema/call.json` | `GET /calls/{call_id}` (feature `calls`) | `call.json` |
| `v2/schema/stats.json` | `GET /stats` (feature `stats`) | `stats.json` |
| `v2/schema/common/field.json` | `Role`, `FieldValues` (no null), `Unit`, `Duration`, `AccountId` | n/a |
| `v2/schema/common/stale.json` | `stale` and the `current` iff `stale` invariant | `subjects_stale.json` |
| `v2/schema/common/standing.json` | `standing` | `subjects.json` |
| `v2/schema/common/effect.json`, `outcome.json` | as contract 1 | n/a |
| `v2/schema/common/records.json`, `activity.json`, `status.json` | the three `result` shapes | `records.json`, `activity.json`, `status.json` |
| `v2/schema/identity/{apply,operation,lifecycle,setting}.json` | the request-identity objects of design §5 | n/a |
| `v2/schema/identity/vector.json` | a JCS golden vector | `identity_{apply,operation,lifecycle,setting}.json` |
| `v2/registry/roles.json`, `kinds.json`, `units.json`, `constants.json` | closed vocabularies and Syndra's own constants | n/a |
| `v2/registry/features.json` | every key a feature introduces, listed under it | n/a |
| `v2/registry/errors.json` | problem+json codes with titles; adds `UNKNOWN_REQUEST_FIELD`, `CALL_IN_PROGRESS`, `CALL_UNSETTLED`, `UNKNOWN_METRIC`, `FRESH_READ_COOLDOWN`, `TARGET_UNREACHABLE`, `PLAN_TOO_LARGE`, `UNKNOWN_ROUTE` (added in slice 4: every non-2xx is a problem with a registered code, so the 404 an undeclared route answers needs one); `CALL_ID_REUSED` to 422; adds `APPLY_BLOCKED`, `BINDING_CONFLICT`; drops `SCOPE_ACKNOWLEDGEMENT_REQUIRED` | `error.json` |
| `v2/registry/operations.json` | adds `meaning`, `effect`, `result` per operation | `operation_response_result.json` |
| `v2/openapi.yaml` | fourteen routes, `x-feature` gates, problem+json errors, the query in the signature | n/a |
| `transport_derivation.json` | gains `raw_query_signatures` (introduced by major 2): four vectors; the existing keys are untouched | n/a |

Contract 1 files moved, unchanged, to `v1/` in slice 1a, and were deleted by
slice 1.
