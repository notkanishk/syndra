## ADR-009: Syndra is the makerspace's access authority, with two faces

**Date:** 2027-01-02
**Status:** Accepted (owner, 2 Jan 2027). Extends [ADR-008](008-syndra-is-each-members-dashboard.md). Change: `openspec/changes/member-tiers`.

> **Syndra is the makerspace's access authority, with two faces: the console, where access is run, and the dashboard, each member's home.**

### Context

ADR-008 made Syndra each member's dashboard and put the console on its own host. It did not say what else may go into Syndra. Without that rule, every nearby idea (a directory, a status page, a store of another app's data, an add-on's own screens) has a case for being added. The access-policy research (outside this repo, cited here by file number) shows the cost: a public site mixed with an intranet stalled projects (07), and free text from members, drawn on staff pages, led to a real privilege escalation at NEMO (07).

### Decision

- **The core owns access only.** Tiers, clearances, roles, holds, stamps, vouches and the rules over them. It applies them (Zitadel and add-ons; one mutation path, trace first), observes and reconciles them, and records every change. Everything else is read live from the app that owns it.
- **Member module, outside the core.** Each person's profile, preferences and cosmetic extras. It is separate code, data and database role, like the vouch module (`openspec/changes/member-tiers/design.md`, "Member module").
- **Notify module, outside the core.** The same isolation again (design.md, "Notify module"). It tells a person about their own access events and the tasks waiting on them, and carries personal notices from staff. The dashboard inbox comes first, email later. Notify owns `notify.events`. The core, vouch and member roles may only insert into that one table, each in the same transaction as its own change (transactional outbox). Notify reads only its own schema, never the core's outbox. If notify is down, nothing waits for it and it catches up.
- **Personal notices from staff.** Staff send a notice to one person from the console, always under an access topic. Only that person and staff see it. There is no reply thread, and a notice is never edited.
- **Console: staff only, local network or VPN only, extremely focused.**
  - Test: does it decide, apply, observe or record access? If not, it is not console.
  - One view only, the old Advanced. The Basic view is retired (2 Jan 2027). The code still has both (`ui/src/lib/nav.ts:20`).
  - No cosmetic extras and no member copy.
  - Nothing on the dashboard reaches it: its own client and cookies, and console routes need the console client's token (ADR-008 D3).
- **Dashboard: member-facing, the home.**
  - Test: is it (1) the person's own access (see, request, Mentor acts), (2) their profile, preferences or cosmetic extras, or (3) a read-only view of their data in another app, with a link into that app (silent sign-in)? If none, it is not Syndra: it is a satellite app, an add-on or Zitadel.
  - Cosmetic extras are welcome (the owner's "delightful, not corporate" bar) and bounded. They change only how the dashboard looks and feels for that person. They live only in that person's preferences. They never read another person's data and never touch access. Each fails alone.
  - Seamless: one address, one sign-in, satellites open signed in. Home answers "what can I use, what's next, what needs me" first.
- **Neither face is** a people directory, a sign-in, a way to run or monitor systems, a store of other apps' data (except a fact an access rule reads, ADR-008 D2), or a home for other systems' UI. No public pages.
- **Profile rules.**
  - Name and email are read-only, from Google through Zitadel (one write place per fact).
  - The profile adds preferred name, pronouns, photo, bio, skills and interests.
  - Sensitive fields (phone, emergency contact, anything about health) wait for their own privacy decision.
  - Profiles are private by default. Other members see names only (`backend-invariants-guarded` 4.3).
- **Add-ons draw nothing.** An add-on is a data adapter. Syndra draws each system **per kind**, never per add-on or per product, through one kind interface (`kindOf`, not built yet; today the kind dispatch is split, for example `ui/src/components/kinds/MemberTargetCard.tsx:33`) and shared blocks. Each system's card fails alone (`ui/src/components/SystemBoundary.tsx:21`, PR 328). Anything that needs screens of its own is a satellite app.

### Enforcement

- Every `openspec/changes/*/proposal.md` starts with `Scope: console | dashboard | core | member | add-on` plus the clause of this ADR it serves. A tracker guard fails without it (`member-tiers` 12.1, not built yet).
- `openspec/FEATURES.md` files every change under a function.
- Reviews treat a scope breach as P1.
- Build rule: free text from members is untrusted everywhere, above all on staff pages (research file 07).

### Belongs elsewhere

Good ideas from the research that are not Syndra's. The list, with the app each belongs to, is in `openspec/changes/member-tiers/design.md`, "Satellite ideas".

### Rejected

Messaging that is not about one person's access:

- **Broadcasts** ("space closed Friday"): the mailing list or Discord.
- **Group messages** ("all laser users, the laser is down"): machine status, in the machines app.
- **Chat, direct messages and threads.**

Add-on UI:

- **UI served by an add-on.** The browser would have to reach a container on the internal network, and the person would sign in a second time.
- **Iframes of add-on pages.** Two design systems on one screen, and layout that jumps as each frame loads.
- **Add-on JavaScript in Syndra's pages.** Foreign code on Syndra's origin, running with the member's session.

Seen at other spaces (research files in brackets), and we will not do:

- A member directory or "find another cleared user": privacy and scope (05, 07).
- A public ban register: privacy, and it invites public argument (02, 04).
- A single-member veto or unexplained blocks: entrenches insiders (02, 05).
- Doors or machines that depend on a live Syndra call: cache locally (07); a failed sync once wiped a card list (04).
- Dead-man buttons and nagging lone-working checks: members bypass them (02, 04).
- Calendar expiry on everything: members push back, and training queues drive people away (03, 04). An end date is set per clearance.
- Billing, shop, events or a public site: scope (07).

### Consequences

- A new idea is judged by one of two tests. One that fails both is a satellite app, an add-on or Zitadel.
- A second system of a known kind needs no UI code. A new kind needs one kind module.
- The research shows no access model to be measurably safer than another (00, 05). This ADR is about scope, not a safety claim.
- The Basic view has to be removed from the console. Existing features have not yet been checked against this ADR (`member-tiers` 12.2).
