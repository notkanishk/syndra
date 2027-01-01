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
    +-> print add-on    -> Pretty Print   per-person records up; nothing down
    +-> machines add-on -> machines app   per-person status up (future)
```

Facts from satellites are for display. No add-on is ever a source of access: no rule, bundle or mapping reads them.

## Who owns each fact

| Fact | Data owner | Who writes |
|---|---|---|
| Tier | Syndra (a bundle) | Operator; the backend when a vouch completes |
| Clearance and its origin | Syndra record explains; the Zitadel role is the holding | A trainer through a delegated act; an operator |
| Passport stamps | Syndra | A Mentor through a delegated act |
| Vouch and co-sign | Syndra | The voucher offers; a second Mentor or above co-signs |
| Which role opens which door or machine | Syndra (a mapping) | Operator |
| Door credential and card enrolment | UniFi Access | UniFi add-on, from roles; staff at the reader |
| Print jobs | Pretty Print | The member |
| Machine status, faults, helpers | Machines app | Members and room leads |
| Achievements | Achievements app | Its own members and Mentors |

The rule (D2): if an access rule reads it, it is Syndra's. Otherwise it is not.

## Separation

| Part | Mechanism |
|---|---|
| Two hosts | `<member-host>` and `console.<member-host>`. Different origins (RFC 6454) |
| One build | One image, two containers (`ui-member`, `ui-console`), chosen by `SYNDRA_SURFACE` |
| Two Zitadel applications | Own client id, session secret and host-only `__Host-` cookie each (RFC 6265bis) |
| Edge | Caddy site block for the console answers only the local network or VPN |
| Route families | One table puts every route in `member`, `mentor` or `console`; a guard test fails on a route with none |
| Console check | Token `client_id` is the console's client, and the admin role is held |
| Later, optional | A second backend container from the same binary, with no console routes; workers run in one only |

The table must also list signed machine calls (Actions v2, webhooks, add-ons) and health checks. The three family names do not cover them; naming them is open.

### The sign-in hop

1. The member signs in at `<member-host>`. The member session keeps the ID token.
2. An admin is routed to `console.<member-host>`. The console sends an authorize request with no `prompt` and no `max_age`, plus `id_token_hint` and `login_hint` from the member session, passed through the server.
3. Zitadel's session answers silently. The console gets its own token and cookie.

A switch in a fixed place goes between the two sides. Off the network, an admin stays on the dashboard and the switch says the console works on the makerspace network. Sign-out calls `end_session` and clears both cookies. Zitadel limits and the backstop are in ADR-008.

Two build details are not fixed yet: how the hints cross from the member host to the console host, and how the member side knows it is off the network.

## Mentor model

A Mentor section on the member dashboard, in a fixed place in the nav, shown only to Mentor and above. Mentors change no settings and administer nothing; they attest a fact about a person.

- A closed list of delegated acts: give a stamp, sign off a clearance they train, co-sign a vouch.
- The backend checks each act when asked: the actor holds the role now, and the act fits (a trainer signs off only what they train).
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
- Base expiry on machine or print logs, not on door events.
