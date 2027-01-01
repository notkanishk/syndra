## ADR-008: Syndra is each member's dashboard, and the console is a second host

**Date:** 2027-01-01
**Status:** Accepted (owner, 1 Jan 2027). Change: `openspec/changes/member-tiers`.

**Notes (2 Jan 2027).** [ADR-009](009-what-syndra-is.md) extends this with what Syndra is and is not. The vouch system runs in the backend process behind its own schema, database role and pool, and Syndra re-checks every tier raise it asks for (D2, D4). Shape: `openspec/changes/member-tiers/design.md`, "Vouch boundary".

### Context

The access policy is moving to tiers, and Syndra is to open to the whole university. Other member-facing apps exist or are wanted (a 3D print portal, Pretty Print; a machines app; achievements). Today member and admin share one UI, one host, one session cookie and one Zitadel client:

- One cookie, `syndra_session`, at path `/` (`ui/src/lib/session.ts:67`, `ui/src/app/auth/callback/route.ts:147`).
- One client id (`ui/src/app/auth/callback/route.ts:29`) and one backend audience (`backend/internal/handlers/router.go:475`).
- The backend picks member or operator route by route (`router.go:464`, `:523`). A wrong wrapper opens a route to every member. This happened: `GET /api/v1/catalog` (`router.go:65`) answers any signed-in person with every user's full profile (`backend/internal/services/views.go:453`; `backend-invariants-guarded` task 4.3).

The same-origin policy is the only isolation the browser gives. Script that runs on a member page runs with the operator's session if an operator is signed in.

### Decision

- **D1, one front door.** Syndra's member side is each member's personal dashboard. Syndra holds the access facts. Pretty Print, a future machines app and achievements stay their own apps. They sign in through Zitadel as ordinary OIDC clients and Syndra reads per-person facts about them through add-ons (D2).
- **Add-ons are two-way (owner, 1 Jan 2027).** Syndra to the app: names only (`backend-invariants-guarded` 4.3), roles in the sign-in token, clearances. App to Syndra: per-person facts (use, faults, finished inductions, print history), which Syndra reads; the add-on never calls Syndra. Syndra acts on them: holds, reminders, requests for a person to decide, and what the dashboard shows.
- **D2, ownership rule.** Anything an access rule reads belongs to Syndra; nothing else does. Syndra: tiers, machine clearances (including Pretty Print's "maker" level), passport stamps, vouches. Not Syndra: print jobs, machine status, faults, helpers, achievements.
  - **Guardrail.** An add-on fact can only narrow access (a reported fault puts a hold on a clearance) or open a request for a person. Only a person in Syndra widens access, and lifting a hold widens access. Example: the machines app reports "induction done by trainer X"; Syndra opens a request; the trainer confirms it in the Mentor section. Otherwise whoever takes over a satellite could grant clearances.
    - A hold is a role withdrawal through the one existing path, trace first, with the add-on fact as the recorded reason. A lift is an ordinary grant by a trainer or an operator. A "fault cleared" fact never lifts a hold.
    - An add-on reports facts only about clearances mapped to its own target and subjects bound to that target (`openspec/changes/addon-contract/design.md:688`). Never tiers, Mentor, trainer or admin roles.
    - Each add-on has a daily cap on holds. Over the cap, Syndra opens a request instead.
    - The fact intake writes three things only: the fact store, a withdrawal and a request. It imports no grant function.
  - **What is stored.** Each add-on declares a closed list of fact types in its manifest. Syndra stores only the types a rule or a request reads (a fault, a finished induction), with which add-on reported it and when. The rule reads that copy, so what an access rule reads is still Syndra's. Use and print history on the dashboard stay live reads that Syndra never stores (`openspec/changes/addon-contract/design.md:1082`).
  - Use never shortens or extends access in this change. A trainer or an operator sets an end date.
  - **How facts arrive: Syndra pulls.** This keeps add-on contract decision 11 (`openspec/changes/addon-contract/design.md` §9.1). A new contract feature, `facts`, is one read of everything since a cursor. Syndra commits the cursor last, as the statistics collector commits each metric's watermark. The app may push events to its own add-on, which folds them into its buffer (same section). Apps never write into Syndra's tables.
    - A fact is unique on (add-on id, fact id) for the life of the row, so one fact places a hold at most once, however often it is read.
    - A fact carries occurred-at. Syndra records received-at in server time.
  - Pretty Print drops its grant-writing service user and reads roles from its sign-in token like any other app (decided by the owner; the change is theirs).
- **D3, one sign-in, two hosts, one build.**
  - Members and admins sign in at `<member-host>`. After sign-in an admin is routed to `console.<member-host>`. A switch sits in a fixed place on both sides.
  - **Never a second login.** The console is its own Zitadel application and completes its sign-in silently from the Zitadel session. Its authorize request sends no `prompt` and no `max_age`. It sends `login_hint` only: the member host's server route answers with a 303 to the console's login, which carries it. The console takes identity only from its own token. No `id_token_hint`, so the member session keeps dropping the ID token (`ui/src/app/auth/callback/route.ts:125`).
  - One LXC and one image run as two UI containers, `ui-member` and `ui-console`, picked by an env var such as `SYNDRA_SURFACE`. Each has its own Zitadel client id and session secret. `SESSION_SECRET` has no fallback (today `ui/src/lib/session.ts:174` falls back to the API key), and `ui-member` never holds the API key.
  - The two hosts are same-site, so `SameSite` protects nothing between them. Every console cookie is host-only `__Host-` (RFC 6265bis), the PKCE cookie too (today path `/auth/callback`, `ui/src/app/auth/callback/route.ts:66`), or the member host can plant one (login CSRF). Console mutations require the exact `Origin`, and one with no `Origin` is refused (`isForeignOrigin` passes it today, `ui/src/lib/request-url.ts:53-55`). The console origin and the return target come from config and a validated relative path, never from request headers (RFC 9700 §4.11).
  - Caddy gets a second site block for the console, answering only the local network or VPN. The console block redirects an off-network client to a fixed member URL with a flag, and expires the console cookie. The switch reads the flag and says the console works on the makerspace network. Syndra runs no network detection.
  - One backend. One table assigns every route to a family, with a guard test. Routes register through the table, so the family picks the wrapper.
    - `member`, `mentor`, `console`: signed-in people.
    - `machine`: signed or keyed calls (`/api/webhooks/zitadel`, `/api/action/inject`, the API-key profile route, `router.go:210`).
    - `public`: `/healthz*`.
  - Every signed-in family pins `client_id` to a closed list (`member` and `mentor`: the member client; `console`: the console client), and refuses a token that is not an access token (RFC 9700 §2.3). `aud` cannot do this: Zitadel puts the project's client ids and the project id in it. Today the backend checks `aud` only (`backend/internal/auth/jwt.go:212`) and never the token type, so an ID token passes as a bearer (RFC 9068 §4, RFC 8725 §3.11). Zitadel sends `client_id` in JWT access tokens (its behaviour; RFC 9068 §2.2 only defines the claim), so both apps must be set to JWT.
  - Optional, once the member side faces the internet: a second backend container from the same binary that registers `member`, `mentor` and `public` only. Background workers run in one only.
  - Sign-out is a fixed chain, because one host cannot clear the other's cookie: member logout, console logout, Zitadel `end_session`, back to the member host.
- **D4, Mentors.** A Mentor section on the member dashboard, in a fixed place in the nav, shown only to Mentor and above. Its own `mentor` route family and audit. A fixed list of logged, delegated acts (give a stamp, sign off a clearance they train, co-sign a vouch) through the one existing grant path. Only an operator undoes one.
  - The actor is never the subject. Voucher, co-signer and subject are three people (NIST 800-53 AC-5).
  - No delegated act grants Mentor, trainer or any role that authorises delegated acts. Those are console-only.
  - "Trains X" is an access fact an operator writes. "Holds the role now" is observed from Zitadel, not read from a token. Stamp dates are server time.

Tier names are working names (policy question Q31 is open). Nothing is keyed to them.

### Rejected

- **A separate member app.** Syndra already holds the facts the dashboard shows. Revisit when any of these is true: a second person ships member code; a feature needs its own tables outside a satellite service; the member side needs its own release rhythm.
- **Add-on push into Syndra.** Contract decision 11 rejects it: it needs an inbound route on the backend, a write credential per add-on and a retry queue in the add-on, and it breaks the rule that the add-on is the least trusted part. Push buys lower latency, which a hold or a request does not need.
- **`id_token_hint` on the console hop.** The ID token would sit beside the access token in one cookie, past the ~4096-byte limit (browsers drop it silently: a login loop), and would cross hosts in a URL. It only binds with `prompt=none` (OIDC Core §3.1.2.1), which is unreliable here. If the staging test proves a hint is needed, it goes in a separate encrypted `__Host-` cookie, validated first.
- **A fresh sign-in or step-up for the console.** The owner's rule is never a second login.
- **`/console` as a path on the member host.** Same origin (RFC 6454), so a script on a member page could still act as the operator. It defeats the split.
- **A separate LXC.** Both UIs use one backend and one database, so it isolates little for real cost.
- **A third console for Mentors.** Another app to maintain. The middle role is a role, not an app (access-policy research, outside this repo).

### Deferred

- **Signal, then read.** The add-on sends Syndra a "read me now" signal with no data, and Syndra runs the same `facts` cursor read early. Nothing in the signal is believed, so the add-on needs no write credential and no retry queue (the scheduled read catches a lost signal) and stays the least trusted part.
  - Its cost is one inbound route, internal network only, never in Caddy. Signals merge into one read with a minimum gap, so a flood cannot force repeated reads.
  - Deferred because nothing that acts on a fact needs seconds. Adding it later changes nothing else: the cursor read, the stored facts and the guardrail stay.
  - It is a narrow exception to decision 11's "the add-on never calls Syndra", so building it needs the owner's yes. Add it when fact latency matters.

### Consequences

- The silent hop rests on Zitadel v4.23.2 behaviour, read in its source:
  - The v2 login reuses a live session silently.
  - `prompt=none` is unreliable in v2 (issues 12165, 12258).
  - The v2 `sessions` cookie has no expiry, so a browser restart drops it (issue 12434, fixed by PR 13264, not in v4.23.2).
  - The default external-login check lifetime is 240h. After a dropped Zitadel session, the hint lets Google sign the person straight through.
  - Backstop, built only if a staging test shows a login screen: the backend hands the console a session with a single-use, short-lived, host-bound code and re-checks the admin role.
- Accepted risk: the silent hop means a stolen member browser session reaches the console (NIST 800-63B §4.2.3). The split defends against member-origin script and wrapper mistakes, not a stolen browser. Step-up adds little on a network-only console. The 12-hour session cap stays.
- Accepted risk: two Mentors acting together can raise a member one tier. The act is logged and an operator undoes it.
- Production needs a second DNS name, a second Zitadel application and a Caddy site block.
- The add-on contract gains a feature, `facts`. Its direction does not change: Syndra reads, the add-on never calls Syndra, and Syndra never calls an app.
- Accepted: a fact reaches Syndra minutes after it happens. Stopping a machine is the machines app's job.
- Accepted risk: a taken-over add-on can deny use, by holding clearances on its own target up to the daily cap, then filling the request list. It can never widen access.
- The catalog fix (4.3) and the route table close the same class of fault. Both come before Syndra opens to the university.
- Feature work the satellites do (print, machines, achievements) never waits on a Syndra release.

### Open, not decided here

- How a person is found for a stamp (a one-time code from the recipient, or a name search).
- Whether pages open without sign-in show any person's name.
- What an anonymous "Stop, unsafe" does to a machine.
- How the print queue checks a clearance, and when a withdrawal takes effect there. It re-reads roles from Zitadel (userinfo or refresh), never from Syndra.
- Use-based rules ("unused for six months, re-brief"). The data path is open too if the rule needs stored use: use stays a live read (D2).
- Machine pages, QR codes, helpers, achievements and public no-login pages: other apps, decided later.

### Out of scope

- The room-to-machine map belongs to the machines app. Syndra does not hold or edit it. A door rule that ever needs it reads it from the machines add-on like any other fact.
- The machines app's floor map: which machine is in which room, the 3D map, and machine pages that link to their spot.
