# Member dashboard and tiers

## Why

The makerspace's access policy is moving to tiers. Syndra becomes the access and membership system: it holds tier, clearances, stamps and vouches, expresses them as Zitadel roles, and UniFi Access is provisioned from those roles. Syndra's member side becomes each member's personal dashboard, opened to the whole university.

Tier names here are working names (policy question Q31 is open). Nothing is keyed to them.

The shape is decided in [ADR-008](../../../docs/adr/008-syndra-is-each-members-dashboard.md). The architecture is in [design.md](design.md).

## What changes

- Members see only their own record, and the names of others only where needed. The catalog stops sending every profile.
- A route-family table (`member`, `mentor`, `console`, `machine`, `public`) with a guard test.
- The console moves to its own host, as a second Zitadel application with a silent sign-in.
- Tiers become bundles, which become Zitadel roles.
- Machine clearances become roles with an origin: who trained, when, an optional end date and the training-standard version.
- A Mentor section with a fixed list of logged, delegated acts.
- Add-ons become two-way: Syndra reads per-person facts from them through a new contract feature, `facts`. A fact can only narrow access or open a request for a person. The dashboard shows them (Pretty Print first).
- A UniFi Access add-on.
- Passport stamps and a vouch with a co-sign, behind its own schema and database role.
- A member module for profile, preferences and cosmetic extras, outside the core ([ADR-009](../../../docs/adr/009-what-syndra-is.md)).
- A notify module outside the core: a dashboard inbox for a person's own access events, personal notices from staff, and email later.

## Build order (owner)

1. Fix the catalog exposure, and empty the welcome bundle or make it view-only.
2. Tiers as bundles.
3. Machine clearances as roles.
4. UniFi Access add-on.
5. Passport stamps and the vouch co-sign, after one semester on a paper passport.

Separation (ADR-008 D3) lands before Syndra opens to the whole university. The Mentor section and the satellite facts are sequenced in [tasks.md](tasks.md).

## Out of scope

- Machine pages, QR codes, "Stop, unsafe" reports, helpers, achievements and public no-login pages. These belong to other apps and are decided later.
- Running print jobs, machine status or faults. Syndra does not own them; it keeps a copy only of a fact a rule or a request reads.
- The machines app's floor map: which machine is in which room, the 3D map, and machine pages that link to their spot.
- Use-based rules. An end date is set by a trainer or an operator.
- Machine interlocks and minimum occupancy.
