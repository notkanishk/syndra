## 1. Guards

- [x] 1.1 `TestEveryRouteCarriesAGate` — every registered route names one of
      five gates, `/healthz` excepted by argument. Gates are matched by name
      rather than by shape: a misspelled wrapper containing the word "Auth"
      would pass a shape test.
- [x] 1.2 `TestEveryMutationDecodesStrictly` — follows one delegation hop,
      because a two-line handler that hands off to a shared body is the normal
      shape here. `HandleActionInject` is excepted with its reason: Zitadel owns
      that payload and may extend it.
- [x] 1.3 `TestNoHandlerBypassesItsOwnSeam` — a handler calling a service
      directly while a seam for that exact function sits in `deps.go`.
- [x] 1.4 `TestTheLogSpeaksOneVocabulary` — a fixed subsystem set, and severity
      never in the tag. Walks `backend/` and `addons/`: one product, one
      operator log, read by one person during one incident.
- [x] 1.5 `TestOnlyTheTracedPathWritesZitadelGrants` — with an allowlist that
      refuses to rot, since an entry naming a file that no longer exists is a
      permission granted to nobody, sitting where the next reader will trust it.

## 2. The drifts the guards found

- [x] 2.1 `[CACHE WARN]` / `[CACHE ERROR]` / `[CACHE]` and `[ZITADEL ERROR]` /
      `[ZITADEL]` — severity in the tag fragments the subsystem's own index.
- [x] 2.2 `drain.go` wrote both `[DRAIN]` and `[PROPAGATION]`, in one file, for
      one job. The add-on had the same drift: `[SERVE]` for a line that is
      `[STARTUP]`'s.
- [x] 2.3 `handleGetUserDirectGrants` called `services.UserDirectGrants`
      directly while `svcUserDirectGrants` sat in `deps.go` — an untestable
      handler and a dead seam that reads as live.
- [x] 2.4 Two seams over `services.ResolveEntitlements`: four call sites went
      through a file-local wrapper and one through `deps.go`. The wrapper now
      delegates to the seam, so one substitution covers all five.
- [x] 2.5 Three `fmt.Errorf(... %v)` wraps in the orchestrator dropped the error
      chain, against 571 sites that use `%w`.

## 3. Verification

- [x] 3.1 `go build ./... && go vet ./... && go test ./...` in `backend/` and
      `addons/truenas`.
- [x] 3.2 Every guard mutation-checked: a route stripped of its gate, a handler
      past its seam, a mutation decoding leniently, a severity tag, a second
      subsystem name, a new direct Zitadel writer, and a rotted allowlist entry.
      Each fails the guard that names it.

## Open

- [ ] 4.1 **Enqueue rule propagation instead of calling it.** The untraced rule-propagation path (`openspec/NEXT.md`). Dormant, and
      the fix belongs in its own change: enqueue rather than call.
- [ ] 4.2 **Move the last dependency seams into `deps.go`.** Five dependency seams live outside `deps.go`
      (`mapping_plan.go`, `rotation_status.go`, `system.go` ×3). Harmless where
      they are, but the pattern says one place, and 136 of 141 are in it.
- [x] 4.3 P2 **Members get names, never the directory.** `GET /api/v1/catalog` (`handlers/router.go`, `withUserAuth`) answers any signed-in member with every user's full profile (`services/views.go` `Catalog`): name, username, email, title, team and status; only `Joined` is stripped. It exists to turn ids into names, and `reconcile-build` 6.29's role picker reads its projects. Owner, 1 Jan 2027: members get only names. For a non-operator, each user is `id`, `name` and `kind` (Zitadel's human or machine kind; an operator-marked service account still shows as human, and no member screen reads it); operators keep the full profile. One place decides the shape, in the service, so no handler can send a member more. Tests: a member's reply carries no email, username, title, team or status, and an operator's still does. Check every member-side reader of `users` from `/catalog` first (`useAccountHref`, the member screens); none may need more than a name.
      Built 2 Jan 2027: `services.Catalog(ctx, operator)` gives a member `models.CatalogName` (id, name, kind) and skips the service-account read; the handler passes `isOperator`. Readers checked: members only resolve names (`useNameResolver`); Go to's people, `useCatalogUsers` and `useAccountHref` (which reads `/service-accounts`, not `/catalog`) are operator-only. `projects` and `applications` stay as they are; `member-tiers` 14.2 filters them for members.
- [x] 4.8 P2 **The backend, not the proxy, keeps other people's data from members.** The UI proxy blocks some routes for members (`ui/src/app/api/proxy/[...path]/route.ts` `isMemberAllowed`), but the backend is published on the host (`docker-compose.yml`, `${BACKEND_HOST_PORT:-8080}:8080`), so a member with their own access token can call it directly. Found: `GET /projects` (`withUserAuth`, `handlers/router.go`) returns `sample_members` (up to three real names per project) and member counts (`services/views.go` `ListProjects`). P3 in the same ticket: `retired_by` and `published_by` actor ids on `/bundles`, `/bundles/{id}`, `/bundles/{id}/versions` and `/rules/mapping`, and holder counts on `/roles` and `/applications`. Fix as 4.3 did: shape each in the service by who reads it. Tests: a member's raw reply carries none of it.
      Built 2 Jan 2027: the eleven `withUserAuth` reads no member screen makes (`/system/mode`, `/bundles*`, `/projects`, `/topology`, `/rules/mapping*`, `/roles`) are `withOperatorAuth`. `route.test.ts` fails when a `withUserAuth` route is one the proxy refuses a member. Fix round 1 (review of PR 336): `/applications` is `withOperatorAuth` too, and out of the proxy's member allowlist: members read app names from `/catalog`, and the person page reads `/applications` and `/roles` only for an operator (`enabled`). Both guards take `withUserAuth(` anywhere in the chain, and `routeLines` fails on a registration it cannot read.
