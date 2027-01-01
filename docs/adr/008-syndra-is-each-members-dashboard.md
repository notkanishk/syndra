## ADR-008: Syndra is each member's dashboard, and the console is a second host

**Date:** 2027-01-01
**Status:** Accepted (owner, 1 Jan 2027). Change: `openspec/changes/member-tiers`.

### Context

The access policy is moving to tiers, and Syndra is to open to the whole university. Other member-facing apps exist or are wanted (a 3D print portal, Pretty Print; a machines app; achievements). Today member and admin share one UI, one host, one session cookie and one Zitadel client:

- One cookie, `syndra_session`, at path `/` (`ui/src/lib/session.ts:67`, `ui/src/app/auth/callback/route.ts:147`).
- One client id (`ui/src/app/auth/callback/route.ts:29`) and one backend audience (`backend/internal/handlers/router.go:475`).
- The backend picks member or operator route by route (`router.go:464`, `:523`). A wrong wrapper opens a route to every member. This happened: `GET /api/v1/catalog` (`router.go:65`) answers any signed-in person with every user's full profile (`backend/internal/services/views.go:453`; `backend-invariants-guarded` task 4.3).

The same-origin policy is the only isolation the browser gives. Script that runs on a member page runs with the operator's session if an operator is signed in.

### Decision

- **D1, one front door.** Syndra's member side is each member's personal dashboard. Syndra holds the access facts. Pretty Print, a future machines app and achievements stay their own apps. They sign in through Zitadel as ordinary OIDC clients and report per-person status and use back to Syndra through add-on reads, for display.
- **D2, ownership rule.** Anything an access rule reads belongs to Syndra; nothing else does. Syndra: tiers, machine clearances (including Pretty Print's "maker" level), passport stamps, vouches. Not Syndra: print jobs, machine status, faults, helpers, achievements. No add-on is ever a source of access. Pretty Print drops its grant-writing service user and reads roles from its sign-in token like any other app (decided by the owner; the change is theirs).
- **D3, one sign-in, two hosts, one build.**
  - Members and admins sign in at `<member-host>`. After sign-in an admin is routed to `console.<member-host>`. A switch sits in a fixed place on both sides.
  - **Never a second login.** The console is its own Zitadel application and completes its sign-in silently from the Zitadel session. Its authorize request sends no `prompt` and no `max_age`. It sends `id_token_hint` and `login_hint` from the member session, passed through the server. The member session must therefore keep the ID token: today the type has it (`ui/src/lib/oidc.ts:132`) and the callback drops it (`ui/src/app/auth/callback/route.ts:125`).
  - One LXC and one image run as two UI containers, `ui-member` and `ui-console`, picked by an env var such as `SYNDRA_SURFACE`. Each has its own Zitadel client id, session secret and host-only `__Host-` cookie (RFC 6265bis).
  - Caddy gets a second site block for the console, answering only the local network or VPN. An admin off the network lands on their dashboard, and the Console switch says it works on the makerspace network.
  - One backend. One table assigns every route to a family (`member`, `mentor`, `console`), with a guard test. A console route needs a token issued to the console's client (the `client_id` of a Zitadel JWT access token, RFC 9068), not only the admin role.
  - Optional, once the member side faces the internet: a second backend container from the same binary that registers no console routes. Background workers run in one only.
  - Sign-out ends the Zitadel session (`end_session`) and clears both cookies.
- **D4, Mentors.** A Mentor section on the member dashboard, in a fixed place in the nav, shown only to Mentor and above. Its own `mentor` route family and audit. A fixed list of logged, delegated acts (give a stamp, sign off a clearance they train, co-sign a vouch) through the one existing grant path. Only an operator undoes one.

Tier names are working names (policy question Q31 is open). Nothing is keyed to them.

### Rejected

- **A separate member app.** Syndra already holds the facts the dashboard shows. Revisit when any of these is true: a second person ships member code; a feature needs its own tables outside a satellite service; the member side needs its own release rhythm.
- **A fresh sign-in or step-up for the console.** The owner's rule is never a second login.
- **`/console` as a path on the member host.** Same origin (RFC 6454), so a script on a member page could still act as the operator. It defeats the split.
- **A separate LXC.** Both UIs use one backend and one database, so it isolates little for real cost.
- **A third console for Mentors.** Another app to maintain. The middle role is a role, not an app (access-policy research, outside this repo).

### Consequences

- The silent hop rests on Zitadel v4.23.2 behaviour, read in its source:
  - The v2 login reuses a live session silently.
  - `prompt=none` is unreliable in v2 (issues 12165, 12258).
  - The v2 `sessions` cookie has no expiry, so a browser restart drops it (issue 12434, fixed by PR 13264, not in v4.23.2).
  - The default external-login check lifetime is 240h. After a dropped Zitadel session, the hint lets Google sign the person straight through.
  - Backstop, built only if a staging test shows a login screen: the backend hands the console a session with a single-use, short-lived, host-bound code and re-checks the admin role.
- Production needs a second DNS name, a second Zitadel application and a Caddy site block.
- The catalog fix (4.3) and the route table close the same class of fault. Both come before Syndra opens to the university.
- Feature work the satellites do (print, machines, achievements) never waits on a Syndra release.

### Open, not decided here

- How a person is found for a stamp (a one-time code from the recipient, or a name search).
- Whether pages open without sign-in show any person's name.
- What an anonymous "Stop, unsafe" does to a machine.
- How the print queue checks a clearance, and when a withdrawal takes effect there.
- Machine pages, QR codes, helpers, achievements and public no-login pages: other apps, decided later.
