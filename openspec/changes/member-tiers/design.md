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

 add-on ==signed event==> SYNDRA BACKEND (machine family)
```

## Add-ons are two-way

| Direction | What |
|---|---|
| Syndra to the app | Names only (`backend-invariants-guarded` 4.3), roles in the sign-in token, clearances |
| App to Syndra | Per-person facts: use, faults, finished inductions, print history |
| Syndra acts on them | Holds, reminders, requests for a person to decide, the dashboard |

**Guardrail.** An add-on fact can only narrow access or open a request for a person. Only a person in Syndra widens access, including lifting a hold.

- A reported fault puts a hold on a clearance.
- "Induction done by trainer X" opens a request. The trainer confirms it in the Mentor section.

Without this, whoever takes over a satellite can grant clearances. Use never shortens or extends access in this change; a trainer or an operator sets an end date.

**How facts arrive.** The same pattern as the Zitadel webhook:

1. The add-on sends a signed event that carries the fact, with its own event id (`backend/internal/handlers/router.go:445` for the signed route).
2. Syndra drops a redelivery by that id (precedent: `DedupKey`, `webhook_translate.go:85`, `aggregateID:eventType:sequence`).
3. Syndra records the fact with which add-on sent it and when. A rule reads this copy.
4. A scheduled run of the add-on contract's read catches any missed push. The event is the fact; the read only fills gaps, as `enrichGrantPayload` does for the webhook (`webhook_translate_enrich.go:26`).

Apps never write into Syndra's tables. Syndra still never calls an app.

This goes beyond the add-on contract as designed. It pushes nothing today, and it reads per-person records live and never copies them (`addon-contract/design.md:1082`). Tasks 6.3 and 6.4 add the event route and the scheduled read, and must amend that contract.

## Who owns each fact

| Fact | Data owner | Who writes |
|---|---|---|
| Tier | Syndra (a bundle) | Operator; the backend when a vouch completes |
| Clearance and its origin | Syndra record explains; the Zitadel role is the holding | A trainer through a delegated act; an operator |
| Passport stamps | Syndra | A Mentor through a delegated act |
| Who trains what ("trains X") | Syndra (an access fact) | Operator |
| Vouch and co-sign | Syndra | The voucher offers; a second Mentor or above co-signs |
| Which role opens which door or machine | Syndra (a mapping) | Operator |
| Facts an access rule acted on | Syndra's copy, with source and time | The `machine` route, from a signed add-on event |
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
| Console mutations | Exact-`Origin` check, as `isForeignOrigin` (`ui/src/lib/request-url.ts:53`). It builds the expected origin from request headers (`request-url.ts:36`); the console takes it from config |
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
| `machine` | Signed or keyed calls: `/api/webhooks/zitadel`, `/api/action/inject`, add-on events, the API-key profile route (`router.go:210`) | Signature or key |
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

## Lessons from other spaces (access-policy research, outside this repo)

- Check a clearance at job submit and at job start. Never kill a running job when a clearance ends.
- A failed or empty sync never empties an access list.
- A withdrawal is proven: read again after it and see that it took effect.

## Open

- Use-based rules ("unused for six months, re-brief"). The data path is defined above; only the rule is open. Base it on machine or print logs, not door events.
- The print queue re-reads roles from Zitadel (userinfo or refresh), never from Syndra. How often is open.
