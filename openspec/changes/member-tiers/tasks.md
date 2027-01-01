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

## 8. Passport stamps and vouch

After the paper passport's first semester.

- [ ] 8.1 **P3 Record passport stamps with giver and date.** `needs-triage`
- [ ] 8.2 **P3 Vouch with a co-sign.** Compute D24 and D25 from stamp dates and distinct givers. `needs-triage`

## 9. Sign-in sessions (separate from the split)

Members sign in daily: a session ends after at most 12 hours with no renewal (`ui/src/app/auth/callback/route.ts:145`).

- [ ] 9.1 **Renew the session silently.** `needs-triage`
- [ ] 9.2 **Fix the comment that says sessions last weeks.** `ui/src/middleware.ts:121`. `ready-for-agent`
