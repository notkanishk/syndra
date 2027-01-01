# Design — Basic / Advanced IA and real claim shaping

> **2 Jan 2027 (owner): the Basic view is retired.** Members have their own dashboard (ADR-008), so the console is for operators only and always shows what Advanced showed, in Advanced's nav order. There is no view switch, no `ui_view` cookie (a stale one is ignored) and no `useUiView`/`useIsAdvanced`; `nav.ts` holds one `OPERATOR_NAV`, and `useViewer` (`ui/src/lib/viewer.tsx`) says only who is looking. §1's two views are history. The navigation contract still holds: structure never moves with data, and navigation lives only in `nav.ts`.

**Roadmap phase:** 5 (operator experience).
**Related:** [core architecture](../syndra-core-architecture/design.md) · [application-claims spec](../syndra-core-architecture/specs/application-claims/spec.md) · [zitadel-actions-v2-deployment](../zitadel-actions-v2-deployment/design.md) · supersedes the visual layer of [obsidian-clarity-redesign](../obsidian-clarity-redesign/proposal.md).

## 1. The two views

`ui_view: basic | advanced`, persisted per browser in `localStorage`, never called `mode` (`GET /api/v1/system/mode` already means demo-vs-live backend state, and two "modes" in one product is how the previous IA drifted).

Three rules the switch keeps:

1. **The URL does not change.** Switching reveals panels in place. Losing your place is the fastest way to make a view switch feel punitive.
2. **No dead ends.** Where something can only be resolved in Advanced, Basic names the cause and offers one scoped jump that sets the view, stays on the URL, and scrolls the revealed panel into view — `UiViewProvider.revealInAdvanced`, which scrolls the `#app-scroll` container rather than calling `scrollIntoView` (that would also move the page sideways in a narrow viewport).
3. **Basic is not Advanced-minus-features.** It is a smaller job done completely.

Advanced is operator-only and is not rendered for members at all — not greyed, not present-but-403. `middleware.ts` enforces the same rule with an allowlist rather than a denylist, so a new operator route is protected the day it is added rather than the day somebody remembers it.

The allowlist is **derived from `MEMBER_NAV` itself**: `memberMayVisit` is `leafMatches` over `navLeaves(MEMBER_NAV)`, and `MEMBER_ROUTES` is those leaves' hrefs. Middleware calls it rather than holding routes of its own.

It was a copy — `/`, `/requests`, `/login` in `middleware.ts` — and it drifted the day `addon-platform` gave members a third row: the rail offered every member `Network storage` and middleware redirected them off it. A route a member may reach *is* navigation structure, and this change's own rule is that navigation structure lives in one file. Deriving rather than restating is what makes that true at compile time: a row added to `MEMBER_NAV` is reachable in the same commit, where a second list plus an equality test is only correct between test runs.

Reachability is therefore exactly the rule the rail highlights with, including a leaf's `pattern` if one is ever added — otherwise a sub-path belongs to its parent, so `/storage/{target}` is reachable the day it exists, and `/` matches exactly or it would admit everything. `/login` needs no seat: a valid session is already sent away from it by an earlier guard, and an absent one never reaches the member check.

`middleware.test.ts` asserts a member reaches every row `MEMBER_NAV` renders, and a source guard fails if middleware names a member route itself — a second list agreeing with the first passes every behavioural test and then drifts again. `MEMBER_ROUTES` keeps one literal assertion, not as a source of truth but as a canary: widening what a member can reach should fail a test on the way in rather than arrive as a side effect of adding a rail row.

**The family seat (addon-contract 3.10).** A member's rail is the three static rows, then one row per connected system Syndra has read whose kind is not storage. Data-driven rows in a file whose rule is "structure never moves" are held the way the operator's per-target System rows are (`targetNav`): the array stays static and the seat is a *family* leaf, `Connected systems` (`/systems`), last in `MEMBER_NAV`, with `family: "systems"` and the pattern `^/systems/[^/]+$`. `memberNav(systems)` replaces the seat with its rows (`leaf(name, "/systems/{target}")`, alphabetical by `name` through `lib/sort.ts`, no count); nothing qualifies, nothing is drawn (no placeholder). The rows are registrations (deployment configuration), never entitlements, and the seat is last, so nothing above it ever moves; a system read for the first time and found to be storage drawing no row is a registration-time event, like registering it. Reachability needs no data: the seat's pattern admits every `/systems/{target}` at the Edge, and the seat's own href is no page (not reachable, not in `MEMBER_ROUTES`, never a crumb; a row's page names its own crumb with `useCrumb` once its read lands). `Sidebar`, `TouchNav` and `GoToHost` draw `memberNav(useMySystems(member).data)` (GET /me/systems: registry and database only, never an add-on call; the account sheet's `accountNav` reads the same), and the touch bar's count rule is unchanged: four destinations are tabs, a fifth is the sheet; while a member's systems are being read the bar holds an empty seat of its own height, so it never draws three tabs and then four. Tests: every href `memberNav(fixture)` renders passes `memberMayVisit` and middleware; row order is identical with zero and non-zero counts.

### Basic hides the machine's words on a page, never a section (addon-contract 7r)

A system page carries two kinds of content: what an operator decides on, and the machine's words (ids, lifecycle controls, what an add-on also says, a finding's exact payload, a glossary term). Basic hides the second kind through `AdvancedOnly` (`components/ui/AdvancedOnly.tsx`, an `Unfold` on `useIsAdvanced`). The rule: a part may be hidden in Basic, a section may not. Every region keeps its seat, its heading and its anchor, so the order of what remains is the same in both views and an in-page jump (`ReadLine`, `SectionPill`) lands in the same place; hiding a part opens and folds to its height, with the parent's row gap handed back (`gap`). Applied on the TrueNAS system page and its Mappings page: operation ids, Maintenance, "What the add-on also says", a mapping's ids and a merge finding's exact sides and glossary term; the statistics retention control, the region's last card, and the usage card's dropped-values lines inside its fold (A-23 R2, slice 7s). `TargetOverview.test.tsx` asserts the section ids are identical in both views.

Two corollaries. A state that makes a hidden part the next step (an add-on paused, its Maintenance Advanced only) never reveals the part by data: the visible card carries the step, and in Basic it is a control that switches to Advanced and goes there (`revealInAdvanced`; in Advanced it says only "Open Maintenance"). And `AdvancedOnly` takes the region's `className`, so a hidden part in a flex row leaves no empty box (no line break, no gap). Jumps land below the sticky section band: `--section-band` is the band's height, the scroller's `scroll-padding-top` and `glideTo`'s clearance.

### Structure never moves

`ui/src/lib/nav.ts` is the single navigation contract, consumed by both the rail and the breadcrumb so the two cannot disagree. Both trees are static arrays; counts are looked up by key. A count going 0 → 12 therefore cannot reorder anything, and a section with nothing in it renders a hollow `0`. This is asserted directly: the rail is rendered twice, with all-zero and all-non-zero indicators, and the row order must be identical.

`/projects/{id}` belongs to Projects while `/projects/{id}/roles/{key}` belongs to Roles, which a prefix match gets wrong — nav entries therefore carry a `pattern` regex rather than a prefix list.

The last Advanced entry is a leaf of its own, `Makerspace settings` (`/settings`): choices that belong to the whole makerspace rather than to a group, today the term dates (reconcile-build 6.67). Advanced only; operator-only by omission from `MEMBER_NAV`, which makes middleware refuse a member it. Nothing above it moves.

## 2. Claim shaping — where the shape lives

### The defect

| | Before | After |
|---|---|---|
| Compiler writes | a finished claim map | facts (`roles`, ids, profile attributes) |
| Actions v2 emits | the raw cache map, keys namespaced `syndra.<projectID>.` on multi-project | `claims.Shape(profiles, facts)` |
| Simulator emits | `{iss, sub, aud, source, project, <claim_name>: …}` | `claims.Shape(profiles, facts)` — the same call |
| `claim_name` / `format_type` | read only by the simulator | read by both |

### Shape on read, not on compile

Shaping at compile time would mean a format edit applied only to users whose cache happened to be rebuilt afterwards — an edit that takes effect per-user at random is worse than no edit. Shaping on read costs one Redis-cached profile lookup (`claim_shape:<projectID>`, invalidated on every save so an edit is never one TTL late) and keeps the Actions v2 latency budget intact. Profile attributes (email, name, title, team) are captured at compile time because a directory call is affordable there and is not affordable inside the token path.

Every failure path in `claimProfilesRead` returns the built-in default profile rather than an empty set: emitting roles under the default key is a degraded token; emitting nothing is a locked door.

### Per-application overrides, honestly

Verified against the documented `preaccesstoken` payload (`function`, `userinfo`, `user`, `user_metadata`, `org`, `user_grants`): **there is no client or application identifier.** An override therefore cannot be resolved by "which app asked".

The model that is actually true: a token issued for a project carries the project default **and** every override key on that project; each application reads its own key. Claim keys are validated unique within a project (a token carries one project; see ADR-002), and the UI states the arrangement rather than letting an operator discover a sibling's key by decoding a production token — `emitted_keys` names the owner of every key, and the preview dims the ones this app does not read.

### The collision the old namespacing hid

Two projects nobody has configured both default to `roles`. The old code prefixed every multi-project key with `syndra.<projectID>.`, which prevented the collision and simultaneously guaranteed no application ever received the key it asked for. Now: keys are explicit and validated, and keys are never rewritten. *(28 Oct 2026: the collision guard is gone too. A token carries one project, and a token spanning two carries no Syndra claims. ADR-002.)*

## 3. Removal is source-specific

There is never a generic "Revoke role". A person can hold one role three ways, so a generic action is ambiguous at best and destructive at worst. The action is named after the thing being removed and the confirmation states the residual outcome — what they are left holding. `DELETE /users/{id}/grants/{grantId}` deletes the ledger row and enqueues the delta in one transaction; it is deliberately not the Zitadel-side grant delete, which removes a different object and leaves this row to restore the access at the next compile.

**The delta, not a revoke.** The first implementation enqueued an unconditional revoke after deleting the row — which made the dialog lie. "They will still hold this role via Lab Tech" was rendered on screen while the queued write removed the role from Zitadel anyway; the access came back only at the next compile. The fix reuses the closure machinery every other cascade already uses (`userBaseHoldings` → `effectiveClosure` → `closureDelta`), with one new simulation helper, `userBaseHoldingsExcludingGrant`, which excludes by **grant id** rather than by (project, role) — excluding by pair would blind the base to a role a bundle still carries and reintroduce the same bug from the other side.

The response reports `revoked_roles` and `retained_roles` so the promise the dialog made is checkable rather than assumed.

## 4. Verification

```bash
cd backend && go test ./... && go vet ./...
cd ui && bun run test && bun run lint && bun run build
```

Manually verified in a browser (dev server, backend down): both themes, the Basic and Advanced rails, breadcrumbs, and the error state. Hydration was checked and one real mismatch fixed — locale-dependent dates rendered on both server and client; dates now format in a fixed locale and anything derived from "now" renders client-side only (`components/ui/Time.tsx`).

The delta behaviour is pinned by a mutation check: reintroducing the unconditional revoke fails four of the six new tests.

**Not verified against a live backend**: the claim editor's write path, the simulator's payload, and the role→members and delete-grant endpoints have unit tests but have not been exercised against Postgres + Redis + Zitadel.
