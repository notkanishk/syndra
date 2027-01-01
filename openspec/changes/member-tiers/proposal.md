# Member dashboard and tiers

## Why

The makerspace's access policy is moving to tiers. Syndra becomes the access and membership system: it holds tier, clearances, stamps and vouches, expresses them as Zitadel roles, and UniFi Access is provisioned from those roles. Syndra's member side becomes each member's personal dashboard, opened to the whole university.

Tier names here are working names (policy question Q31 is open). Nothing is keyed to them.

The shape is decided in [ADR-008](../../../docs/adr/008-syndra-is-each-members-dashboard.md). The architecture is in [design.md](design.md).

## What changes

- Members see only their own record, and the names of others only where needed. The catalog stops sending every profile.
- A route-family table (`member`, `mentor`, `console`) with a guard test.
- The console moves to its own host, as a second Zitadel application with a silent sign-in.
- Tiers become bundles, which become Zitadel roles.
- Machine clearances become roles with an origin: who trained, when, an optional end date and the training-standard version.
- A Mentor section with a fixed list of logged, delegated acts.
- The dashboard shows facts other apps report through add-on reads (Pretty Print first).
- A UniFi Access add-on.
- Passport stamps and a vouch with a co-sign.

## Build order (owner)

1. Fix the catalog exposure, and empty the welcome bundle or make it view-only.
2. Tiers as bundles.
3. Machine clearances as roles.
4. UniFi Access add-on.
5. Passport stamps and the vouch co-sign, after one semester on a paper passport.

Separation (ADR-008 D3) lands before Syndra opens to the whole university. The Mentor section and the satellite facts are sequenced in [tasks.md](tasks.md).

## Out of scope

- Machine pages, QR codes, "Stop, unsafe" reports, helpers, achievements and public no-login pages. These belong to other apps and are decided later.
- Print jobs, machine status and faults. Syndra does not hold them.
- Machine interlocks and minimum occupancy.
