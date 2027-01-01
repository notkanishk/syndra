# Member dashboard and tiers: tasks

Decisions: [ADR-008](../../../docs/adr/008-syndra-is-each-members-dashboard.md). Design: [design.md](design.md). Tier names are working names (Q31). `P3` means after the add-on contract is on main.

## 1. Before opening to all of the university

The catalog fix is `backend-invariants-guarded` task 4.3 (members get names, never the directory). Do it there.

- [ ] 1.1 **Empty the welcome bundle, or make it view-only.** A sign-up then grants no music or lights. This changes production data. `ready-for-human`
- [ ] 1.2 **One route-family table, with a guard test.** Every route is in `member`, `mentor`, `console`, `machine` or `public` (design.md); routes register through it and the family picks the wrapper; the test fails on a route with none. `ready-for-agent`

## 2. Separation

Order: 2.0, 2.7 (its staging part), 2.8 and 2.9 come before 2.2 to 2.6.

- [ ] 2.0 **Record what each client's token carries.** Decode a staging token from the member client and the console client; record `aud`, `client_id` and `typ`. Both apps must issue JWT access tokens. `ready-for-human`
- [ ] 2.2 **Run one image as `ui-member` and `ui-console`.** `SYNDRA_SURFACE` picks the side; each has its own client id and session secret. `SESSION_SECRET` has no fallback to the API key (`ui/src/lib/session.ts:174`), and `ui-member` never holds the API key. Every console cookie is `__Host-`, the PKCE cookie too. `ready-for-agent`
- [ ] 2.3 **Sign in to the console silently.** The member server route answers 303 with `login_hint` only; no `prompt`, no `max_age`, no `id_token_hint`. Identity comes from the console's own token. Origin and return target come from config and a validated relative path. Console mutations require the exact `Origin`; one with no `Origin` is refused (`ui/src/lib/request-url.ts:53-55` passes it today). Build with 9.1: one silent authorize path. `ready-for-agent`
- [ ] 2.4 **Route admins to the console, with a fixed switch.** Off the network, Caddy redirects to a fixed member URL with a flag and expires the console cookie; the switch reads the flag and says why. No detection code. `ready-for-agent`
- [ ] 2.5 **Every route family checks the token's client.** `client_id` is on a closed list (`member` and `mentor`: member client; `console`: console client), and a non-access token is refused. Console also needs the admin role. `ready-for-agent`
- [ ] 2.6 **Sign out of both.** A fixed chain: member logout, console logout, `end_session`, back to the member host. `ready-for-agent`
- [ ] 2.7 **Create the second Zitadel application, DNS name and Caddy site block.** Staging first. The console answers only the local network or VPN and redirects others (2.4). Check Caddy sees the real client IP: hairpin NAT could expose the console. `ready-for-human`
- [ ] 2.8 **Find which Zitadel login UI production runs.** v1 or v2; the silent hop was read for v2. `ready-for-human`
- [ ] 2.9 **Test on staging that the hop is silent.** With `login_hint` only; include a browser restart. Only a login screen there justifies the one-time-code backstop, or an `id_token_hint` in its own encrypted `__Host-` cookie, validated first (ADR-008). `ready-for-human`
- [ ] 2.10 **Watch for a Zitadel release with PR 13264, and upgrade.** It gives the v2 session cookie an expiry. `ready-for-human`

## 3. Tiers as bundles

- [ ] 3.1 **Define one bundle per tier.** Names wait for Q31; key nothing to them. `needs-triage`
- [ ] 3.2 **Give and remove tiers through the bundle path.** Show a member their tier on the dashboard. `needs-triage`

## 4. Clearances as roles with an origin

- [ ] 4.1 **Record who trained, when, end date and training-standard version.** The Zitadel role is the holding. `needs-triage`
- [ ] 4.2 **Add the print "maker" level as a clearance.** Pretty Print reads it from the sign-in token. `needs-triage`
- [ ] 4.3 **Show a member their clearances and where each came from.** `needs-triage`

## 5. The Mentor section

- [ ] 5.1 **Build the delegated-act list and its audit.** One `mentor` route family; actor, subject and co-signer are distinct; no act grants a role that authorises acts; dates are server time; only an operator undoes an act. `needs-triage`
- [ ] 5.2 **Sign off a clearance as the first act.** Through the one grant path, trace first. `needs-triage`
- [ ] 5.3 **Give the Mentor section its fixed nav place.** Shown to Mentor and above only. `needs-triage`

## 6. Satellite facts on the dashboard

- [ ] 6.1 **P3 Show Pretty Print status and use on the dashboard.** From its add-on; use changes no access. `needs-triage`
- [ ] 6.2 **Tell Pretty Print to drop its grant-writing service user.** After 4.2. It reads roles from its sign-in token. A satellite that can write grants breaks D2 today. Their change. `ready-for-human`
- [ ] 6.3 **P3 Store the add-on facts that rules read.** Only types from the add-on's declared list that a rule or a request reads; only clearances mapped to its target and subjects bound to it; never tiers, Mentor, trainer or admin roles. Unique on (add-on id, fact id); occurred-at from the fact, received-at in server time. `needs-triage`
- [ ] 6.4 **P3 Add the `facts` contract feature and read it.** A new contract feature: one read of everything since a cursor, committed last, on its own schedule (design.md; `addon-contract/design.md` §9.1). The add-on never calls Syndra. Settle the buffer bound and what a lost window reports. `needs-triage`
- [ ] 6.5 **P3 Test that an add-on fact never widens access.** The intake's only writes are the fact store, a withdrawal and a request; the test fails if it imports a grant function or lifts a hold. `needs-triage`
- [ ] 6.6 **P3 Act on facts.** A fault places a hold (a withdrawal through the one path, trace first, the fact as the reason); a finished induction opens a request. Both land in the Mentor section. One fact id places a hold at most once; over the add-on's daily cap, open a request instead. The request carries no authority: the trainer's confirmation passes every 5.1 check. `needs-triage`
- [ ] 6.7 **P3 Let an add-on ask to be read now.** Add when fact latency matters, and only with the owner's yes (a narrow exception to decision 11). A signal with no data on an internal-only route, never in Caddy; signals merge into one `facts` read with a minimum gap. `needs-triage`

## 7. UniFi Access add-on

- [ ] 7.1 **P3 Add the contract features UniFi needs.** A proven withdrawal; a failed or empty read never removes access. `needs-triage`
- [ ] 7.2 **P3 Build the UniFi Access add-on.** Provisions from Zitadel roles; no unlock scope. `needs-triage`
  - Consider time windows on door and tier access, including a keyholder who opens the space (research files 03, 06; core rules and this add-on). Check fire egress first.

## 8. Passport stamps and vouch

After the paper passport's first semester.

- [ ] 8.1 **P3 Record passport stamps with giver and date.** `needs-triage`
- [ ] 8.2 **P3 Vouch with a co-sign.** Compute D24 and D25 from stamp dates and distinct givers. `needs-triage`

The vouch boundary (design.md, "Vouch boundary"; owner accepted, 2 Jan 2027). 8.3 to 8.10 are all after the add-on cutover.

- [ ] 8.3 P2 **Give vouch its own schema and role.** Schema `vouch`, role `syndra_vouch` (no `public` privileges, connection limit, timeouts), own pool and DSN; live-DB test that the role cannot read or write `public`. `ready-for-agent`
- [ ] 8.4 P2 **Make stamps and the act log append-only.** Column privilege on `given_at`; distinctness `CHECK`; quota under advisory lock. Mutation-check each. `ready-for-agent`
- [ ] 8.5 P2 **Build `internal/vouch`.** The four calls (Offer, CoSign, Withdraw, Standing) and two ports (`deps.go`); repoguard tests for imports and for SQL and migrations staying on their side. `ready-for-agent`
- [ ] 8.6 P1 **Build `TierRaiser` on Syndra's side.** Re-observe both Mentors, closed tier list, one step, idempotent on vouch ID, daily cap to request, trace before Zitadel. Tests for forged, replayed and over-cap calls. `ready-for-agent`
- [ ] 8.7 P2 **Fail closed, and retry from `cosigned`.** Standing is its own fetch behind the section error boundary. `ready-for-agent`
- [ ] 8.8 P3 **Dump and restore vouch alone.** `pg_dump -n vouch` in the deploy step and a rehearsed vouch-only restore on staging. `ready-for-agent`
- 8.9 is not a task here. Running the backend as a non-superuser, so schema privileges bind both ways, is `backend-invariants-guarded` 4.4 (P2).
- [ ] 8.10 P3 **Record the vouch boundary in an ADR.** With the split path (the second backend container, ADR-008 D3). `ready-for-agent`

## 9. Sign-in sessions (separate from the split)

Members sign in daily: a session ends after at most 12 hours with no renewal (`ui/src/app/auth/callback/route.ts:145`).

- [ ] 9.1 **Renew the session silently.** `needs-triage`
- [ ] 9.2 **Fix the comment that says sessions last weeks.** `ui/src/middleware.ts:121`. `ready-for-agent`

## 10. Member module

Profile, preferences and cosmetic extras, outside the core ([ADR-009](../../../docs/adr/009-what-syndra-is.md); design.md, "Member module"). Mirrors 8.3 to 8.7. P3 is after cutover; the schema, role and guard tests are P2.

- [ ] 10.1 P2 **Give the member module its own schema and role.** Schema `member`, role `syndra_member` with no rights on `public` or `vouch`, own pool, DSN and timeouts; live-DB test that the role cannot read or write either. `ready-for-agent`
- [ ] 10.2 P2 **Guard the member module's border.** `backend/internal/member` imports no access code; only `member` route-family handlers import it; repoguard tests, also that its SQL and migrations stay in `member.*` and no other SQL names that schema. `ready-for-agent`
- [ ] 10.3 P3 **Store profile, preferences and cosmetic extras.** Name and email come from the core's identity read, read-only. Fields: preferred name, pronouns, photo, bio, skills, interests. No sensitive fields. Private by default. Member text is untrusted everywhere. `needs-triage`
- [ ] 10.4 P3 **Let the member module fail alone.** Its own fetch behind the section error boundary; a failure shows only its own sections. `needs-triage`
- [ ] 10.5 P3 **Dump and restore the member schema alone.** `pg_dump -n member` in the deploy step and a rehearsed restore on staging. `needs-triage`
- [ ] 10.6 P3 **Let members pick a dashboard theme.** A cosmetic extra (owner, 2 Jan 2027): a few named themes beyond light and dark, chosen on Profile and stored with the member's preferences (10.3). Each theme is a token set in `ui/src/app/globals.css`, authored in full for both light and dark, and passes contrast checks; it changes look only, never structure. The console keeps its own look. `needs-triage`

## 11. From the research

Access-policy research (outside this repo), cited by file number. All P3, after cutover.

- [ ] 11.1 P3 **Remind before a clearance ends, with a refresher.** A trainer or an operator sets the end date (ADR-008 D2); renewal by use stays open. Core and dashboard. Files 03, 06. `needs-triage`
- [ ] 11.2 P3 **Hold part of a person's access for a limited time.** Names a tool or area, with reason, end and restore condition; training history stays. Core, console and dashboard. Files 00, 03, 06. `needs-triage`
- [ ] 11.3 P3 **Scope trainer rights to their own area.** Extends "who trains what"; no settings rights. Core. Files 06, 07. `needs-triage`
- [ ] 11.4 P3 **Show what a member needs next.** Prerequisites, how to get each clearance and who trains, with a "request training" button that feeds a demand list staff can see. Dashboard and console. Files 01, 04, 05, 06. `needs-triage`
- [ ] 11.5 P3 **Show a supervision rule beside each clearance.** Alone, buddy, monitor or staff. Core rule, shown on the dashboard. Files 01, 03. `needs-triage`
- [ ] 11.6 P3 **Record written, time-limited exceptions.** With grantor, reason and automatic end. Core and console. Files 05, 06. `needs-triage`
- [ ] 11.7 P3 **Give vouchers duties.** A cap on live vouchees and a consequence for misuse. Core. Files 02, 06. `needs-triage`
- [ ] 11.8 P3 **Tell members what is recorded about them and who sees it.** On the profile. Dashboard. File 04. `needs-triage`

## 12. Enforcing ADR-009

- [ ] 12.1 P3 **Guard the `Scope:` line on every proposal.** A tracker check: every `openspec/changes/*/proposal.md` starts with `Scope: console | dashboard | core | member | add-on` and the ADR-009 clause it serves. Add the lines to existing proposals. `ready-for-agent`
- [ ] 12.2 P3 **Audit existing features against ADR-009.** Once; the owner rules on anything borderline. The Basic view is retired by the ADR and still in the code (`ui/src/lib/nav.ts:20`). `ready-for-human`
- [ ] 12.3 **Design the member journey and the dashboard home.** A `syndra-designer` pass on first visit, Welcome, passport, first clearance and everyday use, plus the home's structure and the list of cosmetic extras, on interactive boards. `ready-for-human`

## 13. Notify module

A person's own access events, and personal notices from staff ([ADR-009](../../../docs/adr/009-what-syndra-is.md); design.md, "Notify module"). All after cutover.

- [ ] 13.1 P2 **Give the notify module its own schema and role.** Schema `notify`, role `syndra_notify` with no rights on `public`, `vouch` or `member`, own pool, DSN and timeouts; live-DB test that the role cannot read or write them. The guard test asserts exactly the crossing grants: the core's role, `syndra_vouch` and `syndra_member` have `USAGE` on `notify` and `INSERT` on `notify.events`, and no other right in the schema. `ready-for-agent`
- [ ] 13.2 P2 **Guard the notify module's border.** `backend/internal/notify` imports no access code, and other modules only add events; repoguard tests for imports and for SQL and migrations staying on their side. `ready-for-agent`
- [ ] 13.3 P3 **Build the inbox and the `notify.events` consumer.** Read and unread, notices on the dashboard home; only a person's own events and waiting tasks. Down or behind, it blocks nothing and catches up. `needs-triage`
- [ ] 13.4 P3 **Let staff send a personal notice.** One member, a required access topic, attached to the record when sent with an action; no reply, no edit; audit of sender, time and topic; text untrusted everywhere. `needs-triage`
- [ ] 13.5 P3 **Send email through one `Sender` port.** No detail in the email; rate limits; each kind can be turned off except safety and legal; channel choices live in the member module. `needs-triage`

## 14. What members may ask for

Members see only what staff offer them, under names staff choose (owner, 2 Jan 2027). Goes with [backend-invariants-guarded 4.3](../backend-invariants-guarded/tasks.md) (members get names, never the directory): one fix for what a member can see. Today `GET /api/v1/catalog` (`services/views.go` `Catalog`) gives any signed-in member every Zitadel project, role and application.

- [ ] 14.1 P2 **Let staff choose what members may ask for, and what it is called.** Per role and per bundle, in the console, one write place: "Members may ask for this" (off by default) and the name members see (empty means the Zitadel name, `coalesce(display_name, key)`, as today). Stored in Syndra, never written to Zitadel. The member name is shown only on the member face; the console keeps the Zitadel name with the member name beside it. Audit each change. `needs-triage`
- [ ] 14.2 P2 **Filter the member's catalogue on the server.** A member's catalogue read returns only what is askable, under its member name, and nothing else: no other projects, roles, applications or Zitadel keys. Later also narrowed by tier eligibility. Operators keep the full catalogue. Tests: a member read never contains a role that is not askable; a member name replaces the Zitadel name; an empty member name falls back. `needs-triage`
- [ ] 14.3 P2 **Draw the requests page from the member catalogue only.** The Ask list, request rows and the member home use the member name everywhere a member sees this role or bundle, including notices and history. `AskForAccess.tsx` (`useCatalogProjects`) and `RequestsScreen.tsx` (`useGlobalRoleCatalog`) read the filtered catalogue. Builds with the member home and requests redesign. `needs-triage`
