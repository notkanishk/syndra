# Design: member dashboard and tiers

Decisions: [ADR-008](../../../docs/adr/008-syndra-is-each-members-dashboard.md). Tier names are working names (policy question Q31 is open).

## Architecture

```
                 Google Workspace (sole IdP)
                            |
                         Zitadel   <- holding is observed here (roles, grants)
       one OIDC client per app; claims shaped only by Actions v2 from Syndra
     ___________|_______________________________________________
    |             |              |              |               |
 ui-member    ui-console    Pretty Print   machines app    achievements
 <member-host> console.<..>  (print queue)    (future)        (own app)
    |             |              |              |
    | member,     | console      | reads roles  | reads roles
    | mentor      | family       | from token   | from token
    v             v              |              |
 +----------------------------------------+     |
 | SYNDRA BACKEND: the one mutation       |     |
 | authority. Postgres: bundles, clearance|     |
 | origin, stamps, vouches, act log,      |     |
 | intent ledger, outbox                  |     |
 +----------------------------------------+     |
    | add-ons, internal network only; Syndra never calls an app
    +-> truenas add-on  -> TrueNAS        target; statistics up
    +-> unifi add-on    -> UniFi Access   target; standing up
    +-> print add-on    -> Pretty Print   names down; per-person facts up
    +-> machines add-on -> machines app   names down; per-person facts up (future)

 Facts travel up because Syndra reads them. No add-on calls Syndra.
```

## Add-ons are two-way

| Direction | What |
|---|---|
| Syndra to the app | Names only (`backend-invariants-guarded` 4.3), roles in the sign-in token, clearances |
| App to Syndra | Per-person facts: use, faults, finished inductions, print history. Syndra reads them |
| Syndra acts on them | Holds, reminders, requests for a person to decide, the dashboard |

**Guardrail.** An add-on fact can only narrow access or open a request for a person. Only a person in Syndra widens access, including lifting a hold.

- A reported fault puts a hold on a clearance.
- "Induction done by trainer X" opens a request. The trainer confirms it in the Mentor section. The request carries no authority: the confirmation passes every delegated-act check (Mentor model), whatever the fact claims.

Without this, whoever takes over a satellite can grant clearances. Use never shortens or extends access in this change; a trainer or an operator sets an end date.

### Holds

- A hold is a role withdrawal through the one existing path, trace first, with the add-on fact as the recorded reason.
- A lift is an ordinary grant by a trainer or an operator. A "fault cleared" fact never lifts a hold.
- The fact intake's only writes are the fact store, a withdrawal and a request. It imports no grant function.

### Scope

- An add-on reports facts only about clearances mapped to its own target and subjects bound to that target, as the contract already checks per-person statistics (`addon-contract/design.md:688`, §9.6).
- Never tiers, Mentor, trainer or admin roles.
- Each add-on has a daily cap on holds, set in configuration. Over the cap, Syndra opens a request instead.
- Accepted risk: a taken-over add-on can still deny use up to the cap, then fill the request list.

### How facts arrive

Syndra pulls. Add-on contract decision 11 stands: the add-on never calls Syndra (`addon-contract/design.md` §9.1). The precedent is the statistics collector.

1. The app may push events to its own add-on, which folds them into its buffer, as the contract already allows for UniFi (`addon-contract/design.md:1114`).
2. A new contract feature, `facts`, is one read of everything since a cursor. Syndra runs it on its own schedule, every few minutes.
3. Syndra stores the facts, then commits the cursor last, as the statistics collector commits its watermark. A failed read leaves the cursor, and the next run reads again.

Deferred (ADR-008): a data-free "read me now" signal from the add-on that runs this read early. It needs the owner's yes.

Latency is minutes, and that is accepted: a hold or a request does not need seconds. Stopping a machine is the machines app's job.

### What is stored

- Each add-on declares a closed list of fact types in its manifest.
- Syndra stores only the types a rule or a request reads (a fault, a finished induction). An undeclared or unread type is not stored.
- Use and print history on the dashboard stay live reads that Syndra never stores (`addon-contract/design.md:1082`).
- A row records the add-on, its fact id, the fact's occurred-at and Syndra's received-at in server time.
- (add-on id, fact id) is unique and kept for the life of the row, so one fact id places a hold at most once.

Apps never write into Syndra's tables. Syndra still never calls an app.

## Who owns each fact

| Fact | Data owner | Who writes |
|---|---|---|
| Tier | Syndra (a bundle) | Operator; the backend when a vouch completes |
| Clearance and its origin | Syndra record explains; the Zitadel role is the holding | A trainer through a delegated act; an operator |
| Passport stamps | Syndra | A Mentor through a delegated act |
| Who trains what ("trains X") | Syndra (an access fact) | Operator |
| Vouch and co-sign | Syndra | The voucher offers; a second Mentor or above co-signs |
| Profile, preferences, cosmetic extras | Syndra, member module (no access rule reads it) | The person |
| Which role opens which door or machine | Syndra (a mapping) | Operator |
| Facts a rule or a request reads | Syndra's copy, with source and time | Syndra, from the add-on's `facts` read |
| Which machine is in which room | Machines app | Machines app |
| Door credential and card enrolment | UniFi Access | UniFi add-on, from roles; staff at the reader |
| Print jobs | Pretty Print | The member |
| Machine status, faults, helpers | Machines app | Members and room leads |
| Achievements | Achievements app | Its own members and Mentors |

The rule (D2): if an access rule reads it, it is Syndra's, as its own copy where an add-on sent it. Otherwise it is not.

Syndra does not hold or edit the room-to-machine map. A door rule that ever needs it reads it from the machines add-on like any other fact.

## Separation

| Part | Mechanism |
|---|---|
| Two hosts | `<member-host>` and `console.<member-host>`. Different origins (RFC 6454) |
| One build | One image, two containers (`ui-member`, `ui-console`), chosen by `SYNDRA_SURFACE` |
| Two Zitadel applications | Own client id and session secret each; JWT access tokens. No fallback for `SESSION_SECRET` (today `ui/src/lib/session.ts:174` falls back to the API key). `ui-member` never holds the API key |
| Cookies | The hosts are same-site, so `SameSite` protects nothing between them. Every console cookie is `__Host-`, the PKCE cookie too (today path `/auth/callback`, `ui/src/app/auth/callback/route.ts:66`), or the member host can plant one |
| Console mutations | Exact-`Origin` check; a mutation with no `Origin` is refused. `isForeignOrigin` passes it today (`ui/src/lib/request-url.ts:53-55`) and builds the expected origin from request headers (`request-url.ts:36`); the console takes it from config |
| Redirects | Console origin and return target come from config and a validated relative path, never from request headers (RFC 9700 §4.11, ASVS 5.1.5) |
| Edge | Caddy site block for the console answers only the local network or VPN |
| Route families | One table, below; routes register through it |
| Token check | Each signed-in family pins `client_id` to a closed list; a non-access token is refused (RFC 9700 §2.3) |
| Later, optional | A second backend container from the same binary, registering `member`, `mentor` and `public` only; workers run in one only |

### Route families

| Family | Who | Wrapper checks |
|---|---|---|
| `member` | Signed-in person | Member client's access token |
| `mentor` | Mentor and above | Member client's access token, role observed from Zitadel |
| `console` | Admin | Console client's access token, admin role |
| `machine` | Signed or keyed calls: `/api/webhooks/zitadel`, `/api/action/inject`, the API-key profile route (`router.go:210`) | Signature or key |
| `public` | `/healthz*` | None |

A route with no family fails the guard test. The family picks the wrapper.

Why `client_id` and not `aud`: Zitadel puts every client id of the project, and the project id, in `aud`, so a member-client token passes today's check (`backend/internal/auth/jwt.go:212`) for either client. `Validate` (`jwt.go:204`) never checks the token type, so an ID token works as a bearer (RFC 9068 §4, RFC 8725 §3.11). `client_id` in a JWT access token is Zitadel behaviour; RFC 9068 §2.2 only defines the claim. Task 2.0 confirms both on staging.

### The sign-in hop

1. The member signs in at `<member-host>`.
2. An admin is routed to `console.<member-host>`. The member host's server route answers 303 to the console's login with `login_hint` only.
3. The console sends an authorize request with no `prompt` and no `max_age`. Zitadel's session answers silently.
4. The console takes identity only from its own token, and sets its own cookie.

A switch in a fixed place goes between the two sides. Off the network, the console's Caddy block redirects to a fixed member URL with a flag and expires the console cookie. The switch reads the flag and says the console works on the makerspace network. No detection code.

Sign-out is a fixed chain: member logout, console logout, `end_session`, back to the member host (ASVS 3.3.1). The chain still completes off the network, through the redirect above.

There is no `id_token_hint` (ADR-008, Rejected). Zitadel limits and the backstop are in ADR-008.

## Mentor model

A Mentor section on the member dashboard, in a fixed place in the nav, shown only to Mentor and above. Mentors change no settings and administer nothing; they attest a fact about a person.

- A closed list of delegated acts: give a stamp, sign off a clearance they train, co-sign a vouch.
- The backend checks each act when asked: the actor holds the role now (observed from Zitadel, not read from a token up to 12 hours old), and the act fits (a trainer signs off only what they train; an operator writes who trains what).
- The actor is never the subject. Voucher, co-signer and subject are all distinct (NIST 800-53 AC-5).
- No delegated act grants Mentor, trainer or any role that authorises delegated acts. Those are console-only, so two colluding Mentors cannot make Mentors.
- Stamp dates are server time, so D24 cannot be backdated.
- Residual collusion is accepted: two Mentors can raise a member one tier. It is logged, and an operator undoes it.
- An act that grants goes through the one existing grant path, with the Mentor as actor and the trace written before the Zitadel call.
- Every act is logged in its own audit, in the `mentor` route family. Only an operator undoes one.

## Tiers as bundles

A tier is a bundle. Its roles reach Zitadel through the existing bundle path, and the token carries them. No new grant path. A sign-up proves identity only, so the welcome bundle is empty or view-only.

## Clearances as roles with an origin

A clearance (a machine or a room brief) is a Zitadel role. Syndra records beside it:

- who trained,
- when,
- an optional end date,
- the training-standard version.

The role is the holding; the record explains it. Pretty Print's "maker" level is one such clearance, read from the sign-in token. A clearance is withdrawn the same way it is given.

## Passport stamps and the vouch

Stamps are dated records with a giver. The two vouch rules (D24, D25 of the access policy) compute from them with no extra data:

- **D24:** four weeks from the Welcome stamp to the vouch, compared from stamp dates.
- **D25:** the person has worked with two Mentors or above, counted as distinct givers among the stamps, the voucher and the co-signer.

## Vouch boundary

Owner accepted, 2 Jan 2027. The vouch system stays in the backend process, behind its own border. Nothing here is built yet; tasks 8.3 to 8.10.

- **Process.** Package `backend/internal/vouch`. No background goroutines, so the per-request panic recovery covers it. Reached only by `member` and `mentor` route-family handlers.
- **Data.** Schema `vouch` (stamps, offers, co-signs, act log) in the same cluster. No foreign keys cross the schema; people are Zitadel user ids as text.
- **Role and pool.** Role `syndra_vouch` has `USAGE` on `vouch`, nothing on `public`, and one insert-only crossing to `notify.events` ("Notify module"), so vouch code cannot write grants, the ledger or the outbox (NIST 800-53 AC-6). Its own small pool, with `CONNECTION LIMIT`, `statement_timeout` and `lock_timeout` on the role, plus the existing rate limiter on vouch routes.
- **Records.** Stamps and the act log are `INSERT` and `SELECT` only (AU-9). Column privileges leave out `given_at`, so the database clock is the only possible date. Voucher, co-signer and subject distinct is a `CHECK`. The quota is counted under `pg_advisory_xact_lock`.
- **Interface.** Four calls: Offer, CoSign, Withdraw, Standing. Two ports: `RoleObserver` (Syndra's Zitadel reader) and `TierRaiser`. No second credential: the route family's verified token.
- **Role read.** `RoleObserver` is asked live at Offer and at CoSign. If Zitadel is unreachable, both are refused with "try later" (fail closed). Standing still answers from vouch tables.
- **Tier raise.** CoSign commits `cosigned`, then calls `TierRaiser.Raise`. Syndra does not trust the caller: it observes again that both Mentors hold the role; allows only the next tier, from a closed list that never includes Mentor, trainer or admin; refuses actor = subject; is idempotent on the vouch id; has a daily cap, over which it opens an operator request; writes the trace before the Zitadel call, through the one path. A failed raise leaves the vouch `cosigned`, and the co-sign is retried.
- **Failure.** Vouch sections show their own error boundary. Standing is its own fetch, never joined into the dashboard payload. Access state is untouched.
- **Deploy and backup.** No new container, secret or migration runner. Vouch migrations sit in the same stream and touch only `vouch.*`; a guard test checks both directions. Add `pg_dump -n vouch` so vouch restores alone.

Rejected:

- **Import guards only.** They stop Go calls, not SQL. One shared superuser pool lets a vouch bug write the grant tables, and a slow vouch query starves Syndra.
- **Its own container.** Vouch cannot work without Syndra, so it buys no independence. It adds a credential, a migration runner, a deploy step and a health check. A service that asks Syndra to raise a tier is the pattern ADR-008's guardrail forbids.
- **A separate database.** Same shared fate as a schema, with a second DSN and dump.

Accepted risks: a compromised backend process owns both. Until the backend is not a superuser (`backend-invariants-guarded` 4.4), Syndra-to-vouch data is protected by guard tests only. A failed migration blocks both. Mentor collusion, as above.

## Member module

Owner, 2 Jan 2027: keep the data and logic for members' cosmetic things apart from the core, as for vouch ([ADR-009](../../../docs/adr/009-what-syndra-is.md)). Nothing here is built yet; tasks 10.

- Package `backend/internal/member`, schema `member`, role `syndra_member` with no rights on `public` or `vouch`, own pool and timeouts. One insert-only crossing to `notify.events` ("Notify module").
- Reached only from `member` route-family handlers.
- Holds profile, preferences and cosmetic extras. Reads name and email from the core's identity read, read-only.
- Never imports access code. A failure shows only its own sections.

## Notify module

Owner, 2 Jan 2027 ([ADR-009](../../../docs/adr/009-what-syndra-is.md)). Nothing here is built yet; tasks 13.

- Package `backend/internal/notify`, schema `notify`, role `syndra_notify` with no rights on `public`, `vouch` or `member`, own pool and timeouts.
- One way, a transactional outbox. Notify owns `notify.events`. The core's role, `syndra_vouch` and `syndra_member` each write their event there in the same transaction as their own change. Notify consumes it on its own. If notify is down, nothing else waits, and it catches up.
- The crossing is insert-only: those three roles get `USAGE` on schema `notify` and `INSERT` on `notify.events`, with no `SELECT`, `UPDATE` or `DELETE` there and nothing else in the schema. Notify reads only its own schema.
- The existing outbox in `public` stays for Zitadel and add-on work. Notify never reads it.
- The core's grant binds only once the backend is not a superuser (`backend-invariants-guarded` 4.4).
- Scope: a person's own access events (a clearance ending, a hold placed and why, a request answered, a training slot), tasks waiting on them (a vouch that needs their co-sign), and personal notices.
- Channels. First the in-app inbox (read and unread) and notices on the dashboard home. Email later, behind one `Sender` port (for example the Google Workspace relay). The member module stores each person's channel choices.
- Rules. An email carries no detail, only "you have something new, open your dashboard". Sends are rate limited. A person can turn off each kind except safety and legal.

### Personal notices

- Staff send a notice to one member from the console, always with an access topic they pick: clearance, hold, tier, vouch, training, request or exception.
- A notice is attached to the record when sent with an action, so a hold never arrives unexplained. It can also be sent alone, still with a topic.
- Seen only by that member and staff: in the member's inbox, and beside the clearance or hold on their dashboard. Example: "Your laser hold lifts once you redo the brief with Rey Mysterio."
- No reply thread. The member replies in person or by the makerspace's usual email.
- The audit log records sender, time and topic. A notice is never edited; a correction is a new notice.
- The text is untrusted everywhere (ADR-009 build rule).

## Satellite ideas

Good ideas from the research that are not Syndra's (ADR-009). File numbers are the research files.

- A QR code per machine with status and a short fault or near-miss report: machines app (03, 08).
- An out-of-order machine holds the queue and never kills a running job: Pretty Print and machines app (08).
- Machine interlocks with re-tap, offline cache and fail-safe behaviour: interlock add-on (03, 07).
- A quiz or online induction feeding clearances: a learning system, sending facts through an add-on (02, 07).
- Bookings that check clearance, with no-show cancellation: machines app (06).
- Buddy check-in or "who is here": machines app, once someone owns missed check-ins (01, 02, 04).
- Project storage tags and clear-out notices: a storage tool (04, 06).
- Badges and signed first pieces: achievements app (01, 05).
- An incident log with no-blame review: a safety tool; a resulting hold is recorded in Syndra (01, 03).

## Lessons from other spaces (access-policy research, outside this repo)

- Check a clearance at job submit and at job start. Never kill a running job when a clearance ends.
- A failed or empty sync never empties an access list.
- A withdrawal is proven: read again after it and see that it took effect.

## Open

- Use-based rules ("unused for six months, re-brief"). Use is a live read today, so the rule design also says what it may store. Base it on machine or print logs, not door events.
- The print queue re-reads roles from Zitadel (userinfo or refresh), never from Syndra. How often is open.
