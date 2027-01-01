# Member dashboard and tiers: tasks

Decisions: [ADR-008](../../../docs/adr/008-syndra-is-each-members-dashboard.md). Design: [design.md](design.md). Tier names are working names (Q31). `P3` means after the add-on contract is on main.

## 1. Before opening to all of the university

The catalog fix is `backend-invariants-guarded` task 4.3 (members get names, never the directory). Do it there.

- [ ] 1.1 **Empty the welcome bundle, or make it view-only.** A sign-up then grants no music or lights. This changes production data. `ready-for-human`
- [ ] 1.2 **One route-family table, with a guard test.** Every route is in `member`, `mentor` or `console`; the test fails on a route with none. Signed machine calls and health checks must be listed too; name their place. `ready-for-agent`

## 2. Separation

- [ ] 2.1 **Keep the ID token in the member session.** The callback drops it today (`ui/src/app/auth/callback/route.ts:125`). `ready-for-agent`
- [ ] 2.2 **Run one image as `ui-member` and `ui-console`.** `SYNDRA_SURFACE` picks the side; each has its own client id, session secret and `__Host-` cookie. `ready-for-agent`
- [ ] 2.3 **Sign in to the console silently.** No `prompt`, no `max_age`; send `id_token_hint` and `login_hint`. Fix how the hints cross hosts first. `ready-for-agent`
- [ ] 2.4 **Route admins to the console, with a fixed switch.** Off the network they stay on the dashboard and the switch says why. Fix how that is detected. `ready-for-agent`
- [ ] 2.5 **Console routes check the token's client.** `client_id` must be the console's, with the admin role. `ready-for-agent`
- [ ] 2.6 **Sign out of both.** Call Zitadel `end_session` and clear both cookies. `ready-for-agent`
- [ ] 2.7 **Create the second Zitadel application, DNS name and Caddy site block.** The console answers only the local network or VPN. `ready-for-human`
- [ ] 2.8 **Find which Zitadel login UI production runs.** v1 or v2; the silent hop was read for v2. `ready-for-human`
- [ ] 2.9 **Test on staging that the hop is silent.** Include a browser restart. Only a login screen there justifies the one-time-code backstop (ADR-008). `ready-for-human`
- [ ] 2.10 **Watch for a Zitadel release with PR 13264, and upgrade.** It gives the v2 session cookie an expiry. `ready-for-human`

## 3. Tiers as bundles

- [ ] 3.1 **Define one bundle per tier.** Names wait for Q31; key nothing to them. `needs-triage`
- [ ] 3.2 **Give and remove tiers through the bundle path.** Show a member their tier on the dashboard. `needs-triage`

## 4. Clearances as roles with an origin

- [ ] 4.1 **Record who trained, when, end date and training-standard version.** The Zitadel role is the holding. `needs-triage`
- [ ] 4.2 **Add the print "maker" level as a clearance.** Pretty Print reads it from the sign-in token. `needs-triage`
- [ ] 4.3 **Show a member their clearances and where each came from.** `needs-triage`

## 5. The Mentor section

- [ ] 5.1 **Build the delegated-act list and its audit.** One `mentor` route family; only an operator undoes an act. `needs-triage`
- [ ] 5.2 **Sign off a clearance as the first act.** Through the one grant path, trace first. `needs-triage`
- [ ] 5.3 **Give the Mentor section its fixed nav place.** Shown to Mentor and above only. `needs-triage`

## 6. Satellite facts on the dashboard

- [ ] 6.1 **P3 Show Pretty Print status and use through an add-on read.** Display only; no rule reads it. `needs-triage`
- [ ] 6.2 **P3 Tell Pretty Print to drop its grant-writing service user.** It reads roles from its sign-in token. Their change. `ready-for-human`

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
