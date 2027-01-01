# Syndra — Next Steps

> Single pickup point. Everything open, in one place, as of **2026-10-16**.
> Sources consolidated here: `ROADMAP.md` phases 4–6, `docs/AUDIT.md` deferrals, open `changes/*/tasks.md`, and tooling debt.
> [< Index](INDEX.md) · [Architecture](changes/syndra-core-architecture/design.md) · [Roadmap](changes/syndra-core-architecture/ROADMAP.md)

## How to read this

Four buckets, in the order they actually unblock each other:

1. **Code** — write it whenever.
2. **Operator-gated** — needs a live Zitadel/LLDAP and a human at the console. Nothing in code blocks these; they block *declaring things done*.
3. **Spec & docs debt** — why `openspec/specs/` was empty for so long, and what still can't be archived.
4. **Tooling debt** — OpenLore's UI blind spot.

---

## Cut line for the add-on contract (owner, 28 Dec 2026)

Tasks are in [`changes/addon-contract/tasks.md`](changes/addon-contract/tasks.md).

**Before main:** 9j (PRs 301 and 302, plus the add-on build), 9k (PR 296), sync PR 300, the settings-lifecycle half of 7n.1, 6.10d (its words decided 29 Dec 2026; 6.10d-1 and 6.10d-3 built in PR 317, fix round 2 pushed). Then the gates: 6.10 (48 h of statistics on staging), 9i (done 29 Dec 2026), 4.5 (done 30 Dec 2026, reads from staging: 33 pass, 0 fail), 4.6, 2.6 (done but the home limit, which waits on 4.6), the Fable final security review (done, PR 318), and 1.10 (rehearse on staging, then deploy).

**After cutover** (marked `P3`): 9l, 10a, 1.7b, 4.4b, 6.10t, 7u, 7w.

*29 Dec 2026:* every build before main is merged (9j: PRs 301, 302, 304, 307, 309; 9k: 296; sync: 300; 7n.1: 305; 6.10d: 306, 310; follow-ups 311 to 313). What is left is the gates, each the owner's. *29 Dec 2026:* the final security review's P2 and three P3s are fixed on `fix/security-final-review` (addon-contract 11.1); fix round 1 replaces the P2 refusal with the owner's decision: an admin account is handled like any other, and the storage card says it is a TrueNAS admin. Its staging run against the real NAS proves the three new `user.query` fields before production. The rest are P3, after cutover (11.2). *2 Jan 2027:* the add-on UI plan's step 1, each system fails alone (`SystemBoundary`), is built on `feat/system-boundary` (addon-contract 11.3); fix round 1 applies the review's three P2s, and its P3s wait in 11.2. *2 Jan 2027:* the add-on UI plan's step 2, no storage words in the core contract (health's `unaudited_resources`, the password keys in `common/status`), is built on `feat/contract-generic-status` (addon-contract 11.4); its fix round says the moved keys for any kind on the page. The owner named the readability flag `audit_readable` (2 Jan 2027).

---

## Basic view retired (2 Jan 2027)

The console has one view, what Advanced showed (owner; `basic-advanced-ia` BIA-43, PR on `feat/drop-basic-view`). Its layout gate is a staging run after deploy if no local replay was recorded.

---

## Member dashboard and tiers (1 Jan 2027)

Decided: [ADR-008](../docs/adr/008-syndra-is-each-members-dashboard.md); work in [`changes/member-tiers/tasks.md`](changes/member-tiers/tasks.md). Syndra will read per-person facts from add-ons (a `facts` feature, after cutover; add-ons still never call Syndra). Before opening to the university: member-tiers sections 1 and 2 (`backend-invariants-guarded` 4.3, names only on a member's `/catalog`, and 4.8, operator-only reads behind the backend's own gate, are built).

Waits on the owner: emptying the welcome bundle (production data), decoding a staging token from each client (member-tiers 2.0), the second DNS name, Zitadel application and Caddy block, which login UI production runs, the staging test of the silent hop, and the Zitadel upgrade with PR 13264. Open questions (finding a person, names on public pages, anonymous stops, print clearance, use-based rules) are listed in the ADR.

*2 Jan 2027:* [ADR-009](../docs/adr/009-what-syndra-is.md) says what Syndra is (console and dashboard). The vouch boundary, the member module, research tickets and the ADR's guard are in member-tiers 8, 10, 11 and 12; add-on UI slices in addon-contract 11.5 to 11.10. The notify module and personal staff notices are member-tiers 13. Events cross by an insert-only `notify.events` table.

---

## Tracker sweep, 27 Dec 2026

For the owner to decide. Nothing here has been closed or merged. `ready-for-human`

**Close candidates (15).** Each reads as already decided, built or declined.

- ~~`addon-contract:5.3a`~~: closed by the owner, 29 Dec 2026.
- `addon-platform:9.11`: Built; the plan step is left out on purpose.
- `addon-transport-derived-keys:9.11`: Proposed separately as the reconciliation-as-merge change.
- `architecture-deepening:6`: Taken up as the addon-contract change.
- `audit-2026-10:4.3`: Not done, by choice.
- `character-and-soul:5.3`: Says not building.
- `july-2026-audit-remediation:OE15`: Deliberately declined.
- `july-2026-audit-remediation:OE21`: Declined: would change `role_keys` JSON.
- `one-control-surface:9.2`: Left as built, deliberately.
- `one-path:2a.12`: Left on purpose: the editor shows what it edits.
- `plain-language-copy:6.3`: Decided: GiB kept to match TrueNAS.
- `second-pass:2f5d802d`: Records a deliberate deviation; no action left.
- `second-pass:a39537fb`: Records an audit result; nothing moved.
- `second-pass:c5b36f00`: Built as the action-key-autorotation change.
- `violet-and-motion:VM-27`: Deliberately not shipped.

**Possible duplicates (8 groups).** Each group reads as one piece of work written more than once.

- Publish the design system after the owner's OK: `addon-contract:7u-6`, `claims-shaping:10.11`, `extension-of-you:A3.7`, `extension-of-you:C1.5`, `extension-of-you:P13.9`, `second-pass:05aacd63`.
- Check each route's accessibility by hand: `basic-advanced-ia:BIA-36`, `ia-screen-completion:ISC-43`, `mobile-touch-view:bcfb0191`, `obsidian-clarity-redesign:OCR-S2-19`, `obsidian-clarity-redesign:OCR-S3-10`.
- Finish the open bundle-versioning follow-ups: `bundle-lifecycle-repair:6.1`, `bundle-versioning:06c11191`, `bundle-versioning:6899625c`, `bundle-versioning:cc197d97`.
- Add motion tokens to the design system artifact: `extension-of-you:C1.6`, `extension-of-you:P13.8`.
- Check dense rows and dialogs with real data: `mobile-touch-view:5d76d184`, `mobile-touch-view:15.5`.
- Route the other errors through one envelope: `one-path:573f68b1`, `one-path:5ac49e97`.
- Build the unbuilt closing motions from A-05: `reconcile-build:6.14`, `truenas-reconcile:E13`.
- Finish the polish the area passes skipped: `refinement-sweep:L4`, `second-pass:a14b0917`.

---

## 0n. Parked design picks, kept for when we return (swept 20 Nov 2026)

Owner, 20 Nov 2026: "look for more such 'picks kept for when we return' items and add them to next.md so that they are not forgotten". One place for every design the owner picked or accepted and then parked. Each line says what was decided, what is still open, and where the drawing lives. Items already tracked in their own section are listed by name only.

**Not tracked anywhere else until now**
- **N25 Jump to anything** (benched 14 Oct; **revived 20 Nov**). Picked: 3b "Ask", a display-face field with the Syndra mark, results by kind, a preview pane, deterministic questions answered from Insights with a "Read as" line, and `@` `#` `/` scope chips for People, Roles and Pages. Open: the look, which is the owner's (4a Glass, 4b Halo or 4c Edge-lit), then the build. Only navigation-only Go to is built (`GoTo.tsx`). Drawing: the canvas board `route-additions` (frames jx-*, gl-*) and `verdicts.md` N25; it is being redrawn as A-26 with an interactive prototype. A-25 moment 6 (the light behind Go to) is superseded by it. **Chosen 21 Nov (A-26 §0, round 4) and built** on `feat/addon-contract-a26-goto` (PR into `feat/addon-contract`), with the owner's two additions (Roles in aqua; the hand's edge on the pane). Ask is Advanced only (see the A-26 task entry). `ready-for-human`: the owner judges it on staging.
- **N24 A role's sheet** (benched 14 Oct). Picked: 1a, a Modal lg opened by any role name that leads nowhere else, with folds per route (bundle and version, by hand, by rule), state in the link (`?role=`), and "Follow it on the map". Open: build (`RoleSheet`, `GET /roles/{project}/{key}/holders`). Drawing: `route-additions`, `verdicts.md` N24. `ready-for-agent`
- **N26 Send one batch** (benched 14 Oct). Picked: 5b, a Select seat on each batch and single change in Pending changes, the bar reading "Send 7 changes", and the rest keeping their order. Open: build (`POST /outbox/drain` with `batches`/`rows`, refusing a partial batch with `409 BATCH_PARTIAL`). Drawing: `route-additions`, `verdicts.md` N26. `ready-for-agent`
- **A-07 §35 The Zitadel key guide as a dialog (2c)** (benched Oct). The four inline steps are built; the dialog is not, because replacing the key is rare. Open: the owner's word to revive it. `needs-info`
- **A-23 O3 busiest day and O5 export on Usage** ("not now", Oct/Nov). Open: the owner's word to revive them. `needs-info`
- **A-25 Syndra alive: complete.** Built and merged: the boundless glide, the member's room, the edge, the lamp, the rail's glide, the trail (carried) and the ember (PR 239). Moment 6 is superseded by A-26 (N25 above). The last step, Q10 the older lights, was decided by the owner on 21 Nov 2026: `flash` is a flat tint (RULES G32), the lit card keeps its edge-centred pool (an owner-approved exception). That small change is on `feat/addon-contract-a25-older-lights` (PR 241) and waits only for a merge. Nothing left for A-25.

**Already tracked in their own section** (listed here so the parked set is whole)
- A-24 Q19 term in review, Q12 a year of days, Q16 the name carries you, §4.1 the ledger line (`GET /me/today`), Q5 the mark's lime and dim, §5 "what stays" before a revoke, Q11's write-path follow-ups: section 0l.
- D-1 Q7 page transitions, when and the leaving page: section 0j.
- Deleting a TrueNAS account from Syndra: section 0k.
- A-19 Go to's entry on a phone in Basic: "An extension of you (A-19), wave 1 navigation".

Swept: `verdicts.md` (every BENCHED and pending block), every `from-design/A-*.md` and `D-1`, `FINAL.md`, the canvas's `benched-additions.md`, and every `changes/*/tasks.md`. Nothing else is parked: N27 Daylight is done, LDAP sync is gone, and A-20 P18 is built.

---

## 0j. Density, alignment and motion, D-1 (18 Nov 2026)

Source: `from-design/D-1-density-and-alignment.md` and boards `design/d1-density-1..4`; tracked as addon-contract **7u**. Pass 1 (tokens and shared parts, #200), pass 2 (seats, #201), pass 3 (Home, #202), pass 4 (type, #203), pass 5's code side (#204) and the motion pass (#205) merged; the owner round (Q4 the Name row, Q5 silence in table rows, the Home folders row held while read, the pill's transform-only glide) built on branch `feat/addon-contract-d1-owner`. Open: pass 5's publish (BRIDGE steps 2 and 3, after the owner's OK). **Owner (18 Nov 2026): Q1–Q8 decided**, "yes, do recommended" for Q1–Q6 and Q8; Q7 flipped: page transitions are wanted, and a designer is specifying them (D-1 §7a). Open: **page transitions**, built from that spec when it lands.

## 0l. The craft, A-24 (owner, 18 Nov 2026: "yes to all A-24 recommendations")

Source: `from-design/A-24-the-craft.md` and boards `design/a24-the-craft-1..3`; tracked as addon-contract **7w**, one PR per wave. Waves 1 to 3 are merged (7w-1 to 7w-3); wave 4, ceremony, is on staging for the owner (7w-4). Three answers are **not now**, and wait here:

- **Q12 · A year of days** on Insights' Usage (§10 vivid): once counting has run a term. The record began 6 Nov 2026, so a year would be mostly empty before then. Needs a daily series for twelve months, where the card reads thirty days. `needs-triage`
- **Q16 · The name carries you** from a row to its page's title (§2 vivid): a spike inside the Next 16 slice (0h2), with `<ViewTransition>`, kept only if it is still welcome on the hundredth open. It is one written exception to `--travel-cap`. `needs-triage`
- **Q19 · The term in review** (§4.2): a view on Insights that opens on a term's last day; its own slice, later. `needs-triage`
- **The ledger line** (§4.1 warm, wave 2): not built, because no read gives one operator's acts today and how many are in Zitadel. The smallest read, proposed in A-24 §13: `GET /me/today`, read-only, `{decided, sent, in_zitadel, since}` from `audit_logs` joined to each act's outbox rows. Needs the owner's word before it is built. `needs-info`
- ~~**Access over time** (§9 vivid, Q11, wave 3)~~ **built** (owner, 19 Nov 2026: "i dont see the access over time chart anywhere"; addon-contract 7w-5): `GET /api/v1/users/{id}/access-history?since=`, operators, the card in Advanced. What the records cannot date is drawn as not on record, never a guessed day (7w-5 lists each case). One follow-up, not built: `direct_grant.upserted` names only the ledger row, which a removal deletes, so a grant given by hand and since ended has no start on record. Keeping the given day on the removal's audit row (`details.given_at`, from the DELETE's own RETURNING) would date every such run from then on; it changes a write path, so it waits for the owner's word. Beside it, for the same reason: a `bundle.unassigned` row names the bundle, not the version the person held, so an ended bundle's roles are worked out from the move or the assignment before it; pinning the version on the row (`details.version_id`) would make that a record. And a gap no read can close: retiring a bundle (`RetireBundleAndEnqueue`) deletes every assignment at once with one `bundle.retired` row and none for each holder, so a retired bundle's roles are not drawn at all; a row per holder would bring them back. `needs-triage`
- **The mark's lime and dim** (Q5, wave 3): not built, because `/governance/indicators` does not carry every block Home counts (onboarding gaps, owner-less service accounts, merge findings, unvouched access), so "nothing waits" cannot be proved; the rail says only what it can, amber while Zitadel isn't answering. The smallest read that brings lime and dim back: those counts added to the indicators answer (read-only, the same summary Home reads); then the mark reads them as Home's headline does. `needs-info`
- **What stays, before a revoke** (§5): traced (A-24 §13: the Zitadel user, the TrueNAS account locked not deleted, the home folder and files all stay), not yet said in the confirm, because it changes a consent. `needs-info`
- **The plates, the lit card and the first arrival** (Q9, §3.3, §3.2, wave 4): built on `feat/addon-contract-a24-w4` and deployed to staging for the owner to judge at true size before merge. Plates off again is `PLATES_SHOWN`; the lit card and the door each have one gate (`lit-card` in MemberAccess, `takeFirstArrival` in Home). `ready-for-human`
- **The access token in the client payload** (found in wave 4): fixed by PR #214, addon-contract 7x; see 0m.

## 0k. Deleting a TrueNAS account from Syndra (owner, 18 Nov 2026: implement later)

Research only, nothing built: [`changes/addon-contract/research-account-delete.md`](changes/addon-contract/research-account-delete.md) (15 Nov 2026, read against TrueNAS TS-25.10.7's middleware). Its answer: a purge deletes the account, its personal group and its quota row, and re-owns the home folder to root, mode 700, never removing it; on → off → deleted, with a hold; the exact account confirmed twice (a plan-gate surface and the add-on's `expect`); the physical-operation pipeline reused; a tombstone so a dead number is never inherited silently; no snapshots taken by Syndra. Its slice plan is numbered 7u-0 to 7u-5, written before D-1 took 7u: renumber when it is scheduled. **Owner, before any build: the research's 12 open questions (§7)**, among them the hold's length, the home's fate after a purge, snapshots, the purge key's own TrueNAS user, `effect: "physical"`, the per-sweep cap, and the two drifts to fix first (the "cannot remove one" comments, and `purgeAccount` never checking that the account is off). [needs-info]

Slices 9a (the real TrueNAS 25.10.7 capture, 28 Dec), 9b (`compat.Check`), 9c (the contract), 9e (the strict decode), 9f (`unchecked` reads) and 9g (the backend's hold) built, with the owner's 27 Dec follow-ups (Q10, Q13, Q14; Q12, refusing `/values` and `/settings` through a changed function, waits on an add-on build); design: [`changes/addon-contract/design-version-check.md`](changes/addon-contract/design-version-check.md) (revised 23 Nov 2026 after the owner's rulings). What the TrueNAS add-on does on a TrueNAS version it was not tested on: it compares the method schemas it relies on and decodes strictly. One rule for every version: an unchanged function works, writes included; a changed one is held (reads marked `unchecked`, writes wait for an add-on update); a missing one is withdrawn. No Trust step. Slices: `addon-contract/tasks.md` §9, 9a to 9i. 9b and 9e now run on 9a's real capture, which confirmed `group.create`'s bare id and showed two shapes the stand-in had wrong (a free-form `service_data`, a nullable ACL entry `id`; fixed in `feat/9a-real-capture`); until 9d, an unexpected reply's `details.verdict` and a read's `unchecked` mark are the old whole-version gate's (an untested major marks every read `unchecked`). 9h-a (28 Dec, `feat/vc-9h-a`): the hold decides per change (design §14, the owner's Q14 yes): the add-on holds only an apply that needs a changed function and names them, the outbox records them (`held_by`), nothing halts the pass, and health counts held changes per function (`waiting_by_function`) and says `checked_at`; a system-made row whose re-plan reads through a changed function is held on the functions the plan names (`stale.functions`, 28 Dec, the owner's yes). 9d (28 Dec, `feat/vc-9d`): the add-on decides, per function, on `core.get_methods` per service; `TRUENAS_SUPPORTED_MAJORS` is gone. Open, the owner's: whether a lock with a home wanted may be held by a changed reach read. Next: 9h (the UI, PR 282).

TrueNAS 27 readiness: `addon-contract/tasks.md` §9l. A dropped connection mid-write was already read as "may have acted", now proved by a test (9l.A2); every read before an apply's first write (update, create, adoption) now answers "nothing was sent", and after any write nothing in the outcome says so. **Owner: the move to `auth.login_ex` (9l.A1) needs a new setting naming the API key's user on staging and prod; say whether to add it.** [ready-for-human]

The TrueNAS client move to `api-client-go` is designed and parked until the NAS runs TrueNAS 26 (owner, 28 Dec 2026): `addon-contract:10a`. Until then the add-on runs our patched copy of the archived client (`addons/truenas/third_party/api_client_golang`, PR 290; its `CHANGES.md`, and [`changes/addon-platform`](changes/addon-platform/tasks.md) §38), which fixes the close race that could panic the add-on. Upstream is archived, so the copy goes only with that move.

## 0m. The access token was in every signed-in page (19 Nov 2026)

`getSession()` returned the Zitadel access token, and the layout and Home handed that session to client components, so the token sat in the page's RSC payload where any script could read it. Fixed on `feat/addon-contract` (addon-contract 7x): the session carries no token; the proxy reads it through `getAccessToken()`. **Main has the same code, so production is still exposed until contract 2 ships.** Owner: hotfix main now (the 7x diff applies there as-is), or wait for contract 2. [ready-for-human]

## 0. The second pass (A-20), first wave

Source: `from-design/A-20-second-pass.md`; plan and tasks in [`changes/second-pass`](changes/second-pass/tasks.md). Built so far: **P5** (one word per state across the System group) and **P8** (the forecast on Drift, Remove, Give, bulk and Cancel; the rail's count set from the answer). Open from them: the plain-language guard for state words, "people" for counts in the System group, a backend `recent` array on `/zitadel/health` so Offline survives a reload, and the rail counts for bulk decisions. **P11** (Technical detail, the one fold for the machine's words across the System group) is built on `feat/a20-p11-system`; open from it: `ErrorState` body under Technical detail, `RoleRef` showing a role key outside System, and the signing key rotated by Syndra itself (owner chose hands-off; replaces the unbuilt four-step guide).

## 0p. Dependency hygiene (28 Dec 2026)

From `fix/security-patch-dec`. Next.js 15.5.31, Go 1.27.5 (every module and build image), pgx 5.13, golang.org/x/text bumped, and the high and critical npm advisories fixed within their majors. `govulncheck` and `bun audit --audit-level=high` now fail CI. Open, all the owner's: enable Dependabot alerts and security updates in the repo settings. Production Zitadel runs v4.23.2, the fixed version for GHSA-p245-g2qx-8h8p (confirmed by the owner, 28 Dec 2026). **Next 16 slice: starts right after contract 2 reaches main, must land before 31 Jan 2027 (the date Next 15 reaches end of life).**

## 0i. Production's TrueNAS add-on cannot make a home folder (14 Nov 2026)

**Decided:** latent in production (no home place chosen; owner 14 Nov: no hotfix), fixed in contract 2 (7k). Found by addon-contract slice 7k (PR 182). Production's add-on on main has the same home-folder bug: `addons/truenas/home.go:115-116` (`homeFields`), and its callers in `apply.go:760-766` (update) and `apply.go:990-998` (create). It sends `home = <place>/<name>` with `home_create: true`. TrueNAS takes `home` as the parent (middlewared `plugins/account.py`, TS-25.04 to TS-25.10.7) and refuses it, because that folder does not exist yet. Production's logs and database show 0 occurrences (checked read-only, 14 Nov). It would fire the moment a home-folder place is chosen while a role gives homes:
- every create with a home would be refused;
- every update for a member without a home would be refused as a whole, because groups, the lock and SMB ride in the same `user.update`.

So no home place should be chosen in production before contract 2 ships.

## 0h. Add-on contract 2 on the wire (11 Nov 2026)

Branch `feat/addon-contract`; tasks in [`changes/addon-contract`](changes/addon-contract/tasks.md). Status (13 Nov 2026): every slice through 6e (the wire, the TrueNAS write-ahead log, the author's guide, `results`, `freshness`, `calls`, `stats` and their UIs, the system names of 3.10) is merged into `feat/addon-contract`, and **nothing of it is on main**; slice 7 is in progress. **Open.** Built in 7b/7c: **5.3d** (adopting the account a crashed TrueNAS create left behind), **6.3r** (a recorded `/calls` answer for an adoption or release settling itself through the handlers' binding half; until then those two stay with a person who repeats them), **6b.f1** (age a kept copy from the add-on's `Date` header, RFC 9111 §4.2.3). A release later: **1.7b** (drop `account_uid`). Needs design: **4.4b** (a kit-owned account for an app that cannot hold the `conformance-` prefix). Triage: **5.3a** (where TrueNAS and the contract differ). **Open, blocks the #53 cutover: 7t, one account identity** ([`changes/addon-contract/tasks.md`](changes/addon-contract/tasks.md) 7t). 7t-1 (15 Nov 2026) made `boundAccount` the rule of every add-on caller, through one module (`addons/truenas/identity_resolve.go`: apply, plan, the account operations, `storage.status`, `activity.get`, adoption, the standing/statistics reads); 7t-2 put attribution on the wire and 7t-3 made the backend attribute by it alone (a binding conflict is a standing finding); 7t-4 (15 Nov 2026) landed the UI: `MergeFindings` renders the add-on's words with one action, Stop tracking; the pending page shows the stored reason and its next step; the account list says why a stopped pass was not read; 7t-5 is the spec (design 9.4b, ADR-007). 7t-6 (15 Nov 2026) made the backend's mirror follow the add-on: no unique index on a name or number (a reused number moves to its new holder, audited), `target_binding_conflicts` retired (kept unread one release for the rollback, dropped with 1.7b), a change stopped on a person's binding conflict says so by its own `wait_reason` on Pending changes and Withdrawn access, and `PLAN_STALE` settles `plan_stale` in plain words. 7t-7 (17 Nov 2026, owner ruling on Q5) added the other answers to a binding conflict: adopt the holder when the add-on marks it adoptable (the one `account.adopt`, which now moves the binding, with the shown `account_id` as a precondition), keep a twice-claimed account for one of the two people, and Check again (the Check now pass, audited). **The cutover carries migrations 000088 to 000101** (088 contract 2, 089-095 the contract-2 slices, **096** the `binding_conflict` finding outcome, **097** the outbox's `binding_conflict` wait reason, **098** the mirror's unique indexes dropped, **099** the `plan_stale` wait reason, **100** the `adopted` and `kept` resolutions of a binding conflict, 7t-7, **101** a statistics gap's `kind` (7s, backfilled from each stored reason)); each down is written and run live (098's down resolves duplicate mirror rows by keeping the newest, audited, before it restores the indexes). **Deploy order (7t-3): the add-on with or before the backend, from one commit (`deploy.yml` does); a 7t-3 backend reads a `/subjects` without `conflicts` (an add-on before 7t-2, or contract 1) as unusable, so a backend deployed alone stops every drift pass, the account list and the home folders as `addon_outdated` rather than calling every account deleted (DEPLOY.md).** **Owner Q2:** legacy policy B (an unmarked binding outside the id range whose number another name holds halts as a conflict) is built and pending your confirmation. The owner's staging and production runs: **1.10** (start the new backend against the contract-1 add-on first and see `ErrUnsupportedContract` once, then the kit against the v2 add-on, then the merge, and after each deploy no `target_refused` row from the window), **2.6**, **4.5**, **4.6**, **6.10** (48 hours of collection; its first run found two faults, fixed in 6.10a to 6.10c and 6.10e to 6.10q (6.10n: `main`'s auditing, watching `builtin_users`, now counts; 6.10o: a locked home hatches the total alone), so run it again after they deploy, and confirm on that read what TrueNAS answers for `locked` and a locked dataset's mountpoint, set by hand or not (6.10e, 6.10m, UNVERIFIED); 6.10d, a home dataset's limit, decided and built 28 Dec 2026 (read from the dataset holding the home for every home in a share, never written on a home that is its own dataset, a skipped write said with the limit held; open: 6.10d-1, words for a home outside a home place; 6.10d-3, words for a limit not set because where the home is could not be read; 6.10d-2, the review's follow-ups, built; 6.10d-4, the card's home placed and counted from one read, built 29 Dec 2026); 6.10t, sessions coverage extended back from the middleware audit log, first needs a read-only NAS check that its `params` carry the watch and ignore lists). Decided (13 Nov 2026): the live activity-share fix (`service_data.service`) ships with contract 2, no hotfix on main; statistics days are makerspace days (IST, ruling O1). Decided (14 Nov 2026, slice 7h): `result` is core in contract 2 and the per-read pockets and feature `results` are gone (no contract-2 add-on has shipped); the rollback below is unchanged, since production's contract-1 pair never read a contract-2 read reply. **Cutover step (owner, slice 7m, 14 Nov 2026): before contract 2 ships, set `LOCALE=en-GB` in the `.env` of staging and production** (the UI has no locale of its own any more; unset, dates take the UI server's default format). **Release rule (owner, 11 Nov 2026): nothing of the add-on contract reaches main or production until every slice is built, thoroughly tested locally, then tested properly and fully on dev (staging); only then production.** Slices merge into `feat/addon-contract` only. **Protected GitHub Environment for production deploys: skipped for now (owner, 11 Nov 2026)**: the in-file checks (main ancestry, `ci-ok` passed, SHA-only checkout) cover a dispatch from main, and a dispatch from another branch runs that branch's own workflow file, which an Environment limited to main would close; add it (Settings → Environments → `production`, deployment branches: main; then `environment: production` on the prod job) the day anyone besides the owner gets write access. **Versions (slice 7q, 14 Nov 2026):** every patch and minor is taken and every version pinned exactly (Go 1.27.4, alpine 3.24.4, postgres 15.20, redis 7.4.12, Bun 1.4.4, Actions by SHA); the deploy that carries it recreates the postgres and redis containers (a minor release, no dump and restore; DEPLOY.md). **Owner to decide, the majors:** PostgreSQL 18, Redis 8, Next.js 16 (with ESLint 10, TypeScript 6/7, Vitest 5, jsdom 31, jest-dom 7); the table with risk and migration is in tasks.md 7q. **Cutover step (7q): just before merge to main, re-run the read-only check that production has no GIN/GiST index and no `bpchar` column and no `btree_gist`, `ltree` or `pg_trgm` extension (`select extname from pg_extension`, for 15.19's ltree btree item) (the 15.19/15.20 REINDEX notes); none: no action.** **Cutover step (7r): none for the bindings.** The add-on matches a contract-1 binding (no `uid_kind`) by name and rewrites it with the real uid and the marker at the first apply that finds its account; a bound account that is off with no recorded wish says so without a claim until then. **Cutover pre-check (7t, a must, since policy B halts on it):** read-only, the operator's, from a copy of production's add-on `state.db`: list the bindings with no `uid_kind` whose `username` the NAS no longer has. Expected zero. Any hit is released (Stop tracking) or adopted before the deploy, so policy B's halt surprises nobody. **Cutover pre-check (7t-6, read-only, the operator's):** on production, `SELECT id, username, converged_subject_id, bound_subject_id, detected_at FROM target_binding_conflicts WHERE resolved_at IS NULL`. Expected zero. Any open row is decided in the contract-1 UI (Decide who owns it) before the deploy: after it nothing reads that table, and the sweep raises from the add-on's own `conflicts` whatever still stands. **Rollback rules.** The rollback itself: dispatch `deploy.yml` from main with `ref=<previous production commit SHA>` (`gh workflow run deploy.yml -f ref=<sha>`, the SHA from the deploy run history; it must be on main with `ci-ok` passed), which deploys the old code through the current file and its stop order; never a revert commit, never the old commit's own workflow. **The first rollback across 000088 to a pre-088 backend MUST first run `scripts/rollback-mirror-indexes.sh --apply` on production (000098's down SQL by hand: the binding mirror's unique indexes back, duplicates resolved newest-kept and audited; idempotent), and again before any forward deploy that re-runs 000088 (7t-6: without the indexes the contract-1 backend records two people on one account silently, and 000088's unique index then fails on the forward deploy, dirty), then `schema_migrations` reset to 87 by hand on production, then `sudo /usr/local/bin/syndra-push-staging-dump` there so staging restores the reset copy, then the dispatch** (DEPLOY.md, Rollback, has both); later rollbacks start on the newer clean schema by themselves. **The backend and every deployed add-on roll back together, never the backend alone** (a `freshness` add-on beside a backend that never sends `fresh` answers every `/subjects` from its copy, and drift then skips every pass, silently; a `calls` add-on's `no_change` beside a pre-6c backend is read as succeeded, and 000092's down folds `no_change` into `succeeded`); `deploy.yml` ships both from one commit. A backend that reads both reply shapes (6a) may deploy before or with the add-on, never the add-on alone. **000093's down drops the collected statistics** (the add-ons' buffers still hold theirs; a re-deployed 6d-2 collects again). Slice 7i (owner's ruling of 14 Nov 2026): admins trace usage to a person (Insights names who; what names a person is kept with whom it names, `named_subjects` by 000094, and a member's own view hides what names anyone else); **000094's down deletes points that name anyone** and keeps such gaps with 000093's withheld reason. `STATS_COLLECTION_ENABLED=false` stops collection only; retention always runs. Known limitation: the Home count includes rows a `/calls` read could settle until someone opens the list (a periodic settle if it matters). **Before a kit run on staging:** set `TRUENAS_STATS_COLLECT_EVERY=0` (the collector's NAS reads move `target_reads` under the freshness checks) and quiet the backend's 30 s HEALTH probe (the kit reads its `/health` reads as the add-on's); name a test item the `operations.physical` run may leave checked out; the camera scan needs HTTPS and no `Permissions-Policy: camera=()` at the production Caddy (not in the repo). **6.10r** (21 Nov 2026): a target that cannot be read shows no count, list or date on its page, says so once above its account cards with Read again, and reads "Not read" on the systems list; inside the cooldown the line keeps its reason, counts down after it, and Read again keeps focus; a truncated check says its missing accounts were not checked.

Slice 8 reachability (8a–8h), owner-approved 21 Nov. 8a built (the contract files and the guide); 8f built (the kit takes the app down, `outage.*`, `no-false-zero`; CI runs it against the reference; fix round 1: a start follows every stop tried, hooks time out); 8b built (transport and monitor; fix round 1: one defer path, `no_key`, pages read the last probe; fix round 2: deferred rows show their next try, `Retry-After` capped at an hour, a target in maintenance halts the send on its switch; fix round 3: Make active is in force at once); 8c built (one `read` on every read route, 503 `TARGET_NOT_READ`, no Syndra-held copy, `ResolvesValue` fails closed, the router-read table test; fix round 1: the dormant list's cooldown is 503 too, one no-manifest fallback); 8d built (writes say `NOTHING_SENT` or `unconfirmed` through `writeOutcome`; a held system is refused undialed; revocations recorded, then landed on `succeeded`; fix round 1: only a held system's revocation waits unescalated, landed is audited with its settle, Syndra's own faults are 500; fix round 2: folded with 8c onto `HealthState.Down`, one why and one sentence; fix round 3: an unreached write stays unreached, one `ACTION_UNAVAILABLE`, §13.1's sentences row by row); 8e built (the UI reads one `Read` through `readOf`, §13.1's sentences in copy guide section 19 at both ends, `NOTHING_SENT` and `unconfirmed` on every write, recorded-not-landed on revocations, the four monitor states; fix round 1: retries worded by outcome, one live region per press, kept copies dated, dormant rows steady through a cooldown, the backend dates "no account here"). 8g code built (the TrueNAS add-on's reads with nothing kept answer `TARGET_UNREACHABLE` or `NO_CURRENT_READ` through one helper, a write whose lookup died sent nothing, the kit runs it with the app hooks over a stub NAS in CI; fix of 22 Nov: `/health` answers within 2 s while the NAS hangs, so a blackholed NAS is `app_unreachable`, and the kit's `outage.hang` asks it of every add-on; fix round 1: an answer within 10 s counts when the call gets no answer, the kit waits past it, and from checking an outage takes three misses; fix of 22 Nov: `health.get` answers in time while the NAS hangs, fix round 1: only silence arms the reconnect floor, one deadline per request, the collector's calls 60 s; fix round 2: a busy NAS or queue answers `TARGET_BUSY`, never an outage, the collector's pages 5 s a call (the rate is assumed; measure one page on staging), no dial or ping cut short; fix round 3: a busy apply spends no try, busy past 30 min halts the send and says since when, `/health` never answers busy, a stopped app is never busy; follow-up: a busy run goes stale after a quiet gap, and who sends a busy change next is said only when true; fix round 1: the gap follows the drain's tick and the row's deferral, and the busy step without the drain is "press Send on Pending changes"; fix round 2: the gap is twice the tick plus the deferral, the target page says busy only once a pass halted, and the busy step waits for the system to be free, not to answer; fix round 3: one rule halts the pass and tells the page, read from the answer, not a later clock; fix of 23 Nov: an add-on started with the NAS down no longer withdraws its reads from the manifest, so system health says `app_unreachable`, and a withdrawn operation reads `read_refused`, never an outage; fix round 1: the kit restarts the add-on with the app down, and every refusal before sending says who, never "no answer"; fix round 3: an unregistered target is `read_refused` `not_configured`, said by the copy guide). 8g next: the staging run with the add-on stopped and the app unreachable, which is also 8e's layout gate.

Version check 9h (28 Dec 2026): the UI (9h-b) is built on `feat/vc-9h-ui`, reading 9h-a's `waiting_by_function` and `checked_at` as optional; its layout gate is the staging run after both deploy. Fix rounds 1 to 3 done (PR 282); round 2 adapted it to 9h-a and 9d (held rows from `held_by`, Home's `addon_held`); round 3 made the revocation reply read the version report and the held step say held rows send themselves. Still deferred: usage's unchecked line and when Syndra checks again after busy (addon-contract tasks.md 9h). 9k (shares with no minimum outside Home) is fixed. Version check 9j (28 Dec 2026): the owner decided the board (option A, the notice acts) and its six questions; the seam the three builds share is fixed on `feat/9j-contract` (design-version-check §12.5: `observed[].seen_at`, `function.retry`, the Try again route with `seen_at` as its If-Match and its eight endings, all 200; copy guide §19's 9j rows); fix round 1 landed the registry entry, the policy entry, the label and the audit noun. The UI (9j.5) is built on `feat/9j-ui`, against fakes of the seam; its layout gate is the staging run after 9j.4 deploys. The owner decided (28 Dec) the words for a refused Try again, the reworded "Nothing was tested", the label "Retries a stopped function once" and its noun "a retry of a stopped function", "does not offer", and the add-on's 409 sentence. Fix round 1 on PR 302 (28 Dec) took the owner's words for refusals, the version-changed row, the people lead and the answer's form. Fix round 2 adapted it to the contract split (stopped from `observed`, changed from the verdict; both: update first, then Try again) and gave `row_settled` the owner's words. Fix round 3 took the owner's 28 Dec words (refusals, one send at a time, Try again off on a changed function, one notice per function) and the round-2 review. Fix round 4 took the owner's rulings (Read again says nothing when only a function both changed and stopped is left; the revocation's step is the reply's own while a function is stopped) and the round-3 review. Open, the owner's: the backend's `retryRefused` sentence (PR 301), which the UI no longer shows. 9j.4 (the backend's Try again) is built on `feat/9j-backend` with fix rounds 1 to 4 applied (PR 301; round 3 applied the owner's one field, one fact rule, verdict and state the schema's alone and `observed` alone saying stopped, and his words for a held row, `row_settled` and `RETRY_REFUSED`; round 4 his words for the both-steps held row, `check_in_progress` and a revocation's reply while a function is stopped; the add-on (PR 304) and UI (PR 302) adapt to the rule in their own rounds), but not its events or Home item: those are 9j.4b, on their own branch (tasks 9j.4). The add-on side (9j.1 to 9j.3) is built on `feat/9j-addon`: the second try, the hold and `function.retry`; its 409 sentence is the owner's (28 Dec). Fix rounds 1 to 4 done (PR 304; round 2 split the verdict from the stopped records; round 3 took the owner's words for a hold that could not be recorded and the round-2 review; round 4 added `details.stopped` and the owner's stopped and both words, and made the gate read one snapshot). Owner-pending from round 4: three add-on sentences (copy guide, 29 Dec).

Version check 9j.4b (28 Dec 2026): the two events, once per hold (migration 000105), and Home's item in both views are built on `feat/9j-events`, to merge after `feat/9j-backend` (PR 301); the audit lines name the system, the function and a narrowed account, and narrowing is logged (owner, 28 Dec; fix round 2); fix round 3 adapted it to the contract split, put a narrowed account mid-sentence, and made the revocation reply read the person removed; fix round 4 applied the owner's "may wait" for a function stopped for everyone, a narrowed record for the person removed staying certain (tasks 9j.4b). Follow-ups from the final reviews of PR 302 and PR 307 are on `fix/9j-followups` (tasks 9j.6): the revocation reply's `holds` finding, malformed records dropped once, a 503's own verdict read, one health GET per Try again; its live-DB count test still to run. Fix round 2 (29 Dec): a 503 is a stop only when it says `details.stopped` (owner; the schema's on PR 304), never `unchanged` alone; Try again joins the health refetch, `invalidated` gone. Fix round 3 (29 Dec): a refusal with a verdict decides alone, a kept report's record never making it a stop; its details are one `addons.VersionHold`. Fix round 4 (29 Dec): any refusal decides (`VersionHold.Refused`), verdict or none; the report only when there is none.

Storage lifecycle (A-27): decided 21–22 Nov; disposable test session (Closing + staff access) next, then slices L0–L7.

## 0h2. Upgrades after contract 2 (owner, 14 Nov 2026)

The majors slice 7q left out, in this order (detail: [`changes/addon-contract/tasks.md`](changes/addon-contract/tasks.md) 7q):
1. Contract 2 ships: the staging checks, the owner's 48-hour statistics check (6.10; `syndra-addon-call` adopts a test home for `rey_student`, the one subject it may adopt for, and releases it, `scripts/README.md` step 4c), then the cutover.
2. One Next 16 slice, with TypeScript 6.0, ESLint 10, Vitest 5, jsdom and jest-dom. Next 16 drops `next lint`, so the ESLint config is redone there anyway. It also carries page-to-page transitions (D-1 §7a, owner 18 Nov 2026): React `<ViewTransition>` needs React 19.3, which Next 16 brings; on 15.5 it would need React's experimental build.
3. Redis → Valkey 9 (the latest stable major; 9.2 now) (the Linux Foundation's BSD-licensed, drop-in fork; it avoids Redis 7.4+'s RSALv2/SSPL and Redis 8's AGPLv3). Everything in Redis is rebuildable (production, read-only, 14 Nov: 63 keys, 1.8 MB: `facts:` warmed at backend start, `claim_shapes:` and `claim_mode:` republished from Postgres every minute, the `claims:`/`events:` keyrings re-read from Zitadel, `claims:gen` and `claims:projects` from the publish pass, transient `claims:tel` and `claims:calls`). So: in a window while Zitadel is reachable, start Valkey 9 on a FRESH volume (no question of reading Redis 7.4's RDB/AOF); the backend republishes config and keyrings within a minute and warms facts at start; start the claims data plane only after that first warm and publish, so no sign-in gets a token without claims.
4. PostgreSQL 15 → 18, rehearsed: a staging dump, restore and the full suites; then production in a short maintenance window after the deploy's automatic `pg_dump`, on a date the owner picks, within about six months (15 is end-of-life in November 2027).
5. TypeScript 7 (the Go-native compiler) once Next supports it officially.

## 0g. A departed member's account goes off on its own (10 Nov 2026)

Branch `chore/drop-invalidate-users`; tasks in [`changes/addon-platform`](changes/addon-platform/tasks.md) §37. A person the directory reports gone (or whose account an operator denied) now has their NAS lock sent by the background runner within a minute of the drift sweep queueing it, instead of waiting for Send. The instruction is the lifecycle switch alone (`enabled`, `smb_enabled`) and the add-on never makes an account that is wanted off. Open, both the owner's: **37.5** Zitadel's event target delivers user events (production has had only grant events, last 15 Sep; DEPLOY.md troubleshooting has the steps), and **37.8** the first runner-sent lock on the real NAS comes back `applied` with `locked: true` (middleware source says a password-disabled account can be locked; not yet seen). Fixed on the way (`fix/queued-row-word`): a plan dialog's flat result rows labelled every queued row "Waiting for you to send" even when it goes on its own; `PlanRow` now says who sends it by `goesItself`, as the folds and result sentence do: "On its way", "Waiting for you to send", or "Not in {system} yet" while background sending is unknown (`PlanReviewQueuedWord.test.tsx`).

## 0f. Sent, and not seen back yet: only Zitadel's writes (8 Nov 2026)

Branch `fix/unseen-card`. Production's card showed 19 rows, every one a TrueNAS add-on write from 14 to 22 Oct; all 23 of Zitadel's applied writes were confirmed. `db.AppliedButUnobserved` listed every target, while `ConfirmFromObservation` only ever confirms Zitadel's, so an add-on write stayed on Home (and on its person's "Sent, not seen back yet" filter) forever, said as something Zitadel accepted and labelled "A grant". Now the list is Zitadel's writes only (`db/propagations.go`); an add-on write is checked by its own reconciliation. Also settled: an add a later delivered revoke took back (the mirror of the existing revoke-then-add clause, `db/observations.go`). Row words are a verb ("Sent 25 days ago to give it", "to revoke it"), and the card says its next step ("Each one clears when Zitadel shows it. If one stays, open the person to see what they hold."). Tests: `db/confirmation_live_test.go`, `HomeUnconfirmedWrites.test.tsx`.

## 0f. Every message in its place, A-22 (8 Nov 2026)

Branch `feat/a22-messages`; design in `design_handoff_syndra/reconcile-2026-10/from-design/A-22-every-message-in-its-place.md` (rules G20 to G31 in `RULES.md`, "Messages (A-22)"; copy guide §11). Owner said yes to Q1 to Q7 and ruled that "give" is only a verb. Built: the dismiss says what it keeps (`ModalFooter.cancel`, Keep it, Keep it waiting, Keep them), a sheet becomes its result, one result slot per surface, Will be revoked / Revoked, Will be applied, Not + the act's word, Pending changes' one send word (Sent 7 of 9, no card when the empty state says it), `system` through the plan words, the rule editor as two steps in a lg sheet, and the guard tests (`plain-language.test.ts`: give as a noun in UI and backend sentences, the retired result words). Open: UNVERIFIED by eye (both themes, 390 phone), the signing-key guide's step bars (A-22 §3.34), and a browser pass on the new cancel sheets. Closed in `fix/leftovers` (8 Nov): the dormant sweep's result is one `ActionOutcome` in the act's words, "Removed" / "Not removed", no "Dismiss this result" (`components/targets/DormantAccounts.tsx:299` `sweepResult`); the failure words that had no test now have one (Not extended, Not recorded, Not looked up, Not cancelled, Not adopted); "this person" for an actor Syndra can't name stands without the raw id (`components/names/UserName.tsx:76`, a development identity on staging read "Set by this person dev_admin"). A Zitadel › Users replace plans its removals beside its gives (`Action.Alongside`, `services/planner.go:58`; `handlers/discovery.go` `zitadelActs` gives first), so a role both rules reach is held, and the plan shown is the plan applied.
Branch `feat/a22-messages`; design in `design_handoff_syndra/reconcile-2026-10/from-design/A-22-every-message-in-its-place.md` (rules G20 to G31 in `RULES.md`, "Messages (A-22)"; copy guide §11). Owner said yes to Q1 to Q7 and ruled that "give" is only a verb. Built: the dismiss says what it keeps (`ModalFooter.cancel`, Keep it, Keep it waiting, Keep them), a sheet becomes its result, one result slot per surface, Will be revoked / Revoked, Will be applied, Not + the act's word, Pending changes' one send word (Sent 7 of 9, no card when the empty state says it), `system` through the plan words, the rule editor as two steps in a lg sheet, and the guard tests (`plain-language.test.ts`: give as a noun in UI and backend sentences, the retired result words). Checked by eye on staging, 8 Nov: Pending changes, a person's page, Give a role and Revoke (sheet, result) at 390 in both themes. Found and fixed (`fix/sheet-focus`): after a sheet became its result, focus fell to <body>, outside the dialog and behind the inert app; `useDialogFocusTrap` now puts it back on the safe control, the result's Close (`Modal.test.tsx`). `MetaRow` no longer starts a wrapped line with a dot (a person's id on a phone). The signing-key guide's §3.34 was built in the A-22 commit (`ModalHeader` with "Step N of 2", the bars under it, `SigningKeyGuide.tsx`); not seen by eye, since staging's stand-in hides the key and production needs a real sign-in. Also checked on staging, 8 Nov, with a role marked to wait and two rules sharing a target: the cancel sheet at 390 in both themes ("Cancel giving Community in Navidrome to Raquel?", Keep it waiting first, Cancelled, focus on Close); a Zitadel › Users replace of Audio-Dash community with admin where both reach Homeassistant community wrote only the Audio-Dash add and revoke and kept the shared role (PR 132); an actor Syndra can't name reads "This person, 8 Nov" with no id. The A-22 boards failed on the canvas ("This page couldn't render") because the canvas's design-system copy predates the board root's router; patched on the canvas (v53) and the six A-21/A-22 boards resized to fit under the canvas's height limit (BRIDGE.md, "Two canvas limits"). Open: resync the design system to the canvas from current code (BRIDGE step 2), which also brings A-20 to A-22's parts; the dialog board's two phone frames draw the sheet at the top on the canvas (correct locally).

## 0e. A stand-in Zitadel on staging (8 Nov 2026)

Branch `feat/staging-world`: `zitadel.NewWorldClient` answers every `ZitadelClient` call from a world file (production's users, title/team metadata, projects, roles, applications, token settings, grants), and grant and role writes save back to it; `syndra-world-export` writes that file from a live Zitadel through `zitadel.WorldReader`, which has no write methods. On with `ZITADEL_FAKE_WORLD` and only without `ZITADEL_DOMAIN` (both refuses the start); the directory, holdings, drift and planner run unchanged over it, and the Zitadel page says it is the stand-in. How it refreshes: DEPLOY.md, staging. **Live** (checked 10 Nov 2026): production's nightly push runs the export (02:33 IST, 37 users, 14 projects, 65 grants) and sends `prod-world.json`; staging's `.env` sets `ZITADEL_FAKE_WORLD`; the backend logs `[ZITADEL] Source=world`; the give and revoke checks of 8 Nov (§0f) ran on it.

Branch `fix/stand-in-quiet`: the stand-in has no actions, event listener or claims setup, so behind `zitadel.IsStandIn()` the claims configuration check reads nothing and settles the CONFIG_DRIFT and CANNOT_CHECK findings it raised, the keyring reads nothing, and the automatic key replacement is off with `off_reason: "stand_in"` (nothing to rotate). The Zitadel page shows one quiet line in place of claims delivery, the signing key and its overdue Notice. The sample-data count (`db.CountDemoResidue`, `countActors`) leaves out audit rows that name a development identity only as actor, since operators sign in to staging as one; demo projects and users as targets still count. Production unchanged; both paths tested (`handlers/stand_in_test.go`, `zitadel/__tests__/page.test.tsx`).

## 0e. Fixes from the browser pass on staging (8 Nov 2026)

Branch `fix/browser-pass`. (1, 2) A bulk plan's before-line and result count changes, not people: `travels()` in `lib/plan-groups.ts` reads each row's `goes`/`waits`, so Community – Basic to 3 people with Navidrome community waiting says "Apply sends 6 changes to Zitadel now. 3 wait for you to send." and after Apply "6 are in Zitadel now. 3 wait for you to send."; Manage bundles' before-line reads the same. (3) A send no longer names a system that did not answer as skipped when it had nothing of its own queued: `propagation.unanswered` counts the target's rows (`db.CountPendingForTarget`) and returns an empty pass for none; a halted pass carries `waiting`, and the outcome says "Its 2 changes are still waiting"; same for Zitadel's pass, so Home's send and Pending changes both read true. (4) The direct revoke and bundle removal dialogs, when they only cancel a waiting change, are titled as the act ("Cancel the waiting give of Community in Navidrome?"), dismiss with "Keep it", and hold what they said before the press (`useHeldAtPress`) so the act's refetch never re-derives a warning above the result. (5) The new rule dialog brings its second list into view when its search changes. Done (`fix/leftovers`, 8 Nov): a mixed row whose straight-away roles halted with no retry carries `unsent` (`services/delivery.go:77` `Delivery.Unsent`, set at `handlers/bulk.go:196`; `lib/plan-groups.ts:333`), so the result says "2 are in Zitadel now. 2 wait for you to send. 2 didn't go to Zitadel."; the background runner's add-on halt goes through `unanswered`, so a target with nothing queued records no halt (`services/propagation/revocations.go:94`). Open: none.

## 0c. Release coherence (6 Nov 2026)

Branch `release/coherence`: groups A (delivery and one retry model), B (rule consent), C (Zitadel screens and the key, migration 000081), D (PR 113, names and upstream errors) and PR 114 (`internal/access`) merged, with one closure (`access.Closure`; B's `models.HeldRole` is `access.Role`). On top: rule retire says `retireOutcome`; the rule editor's preview is the backend what-if over the unsaved rule; Zitadel › Users give shows the rule preview; the degraded "before" line is exact per act; a give halted before it went is retried on its own (`db.ScheduleRetry`); retries show in Basic (Home block, rail pill) and a give-up stays until **Mark seen**; every outcome and retry state ends on a next step or "Nothing for you to do." (`nextStepOf`, `retryNextStep`, copy guide §5). `Notice` requires a next step or `nothingToDo` by type (1.8l); Mark seen is per person (migration 000082); a role undo that fails says so (`role.not_restored`, 1.8m). Re-audit fixes (1.8n, `fix/reaudit`): give-ups listed on Pending changes and linked from Home, per system; retries that go on their own say so and when, everywhere; the drain-off setting is in the indicators; exact partial-failure classes; the Zitadel › Users revoke count from the server's own removal walk. Revocation copy with the drain off (1.8o) done. Final verification (1.8p, `fix/final-n`): a refusal by Zitadel is said as one, with its cause, on every result; the rail pill says "Syndra stopped sending"; no drain promise before the indicators are read; Approve waits for the rule preview. Open: deploy checks 1.8g, 2a.16.

## 0d. One refresh path, W2b and W2c (5 Nov 2026)

Branch `fix/one-refresh-path`; detail in [`changes/one-path`](changes/one-path/proposal.md). Backend: `cache.Refresh` is the one post-commit refresh; the drain (including failed and exhausted rows), service-account mark/unmark and bundle rename now call it. UI: `lib/queries/invalidation.ts` maps writes to keys and every mutation hook uses it; both are guard-tested. Closed on `fix/one-refresh-rest`: every refresh site is on `Refresh`, guard allow-list empty, webhook refreshes after its write, `directory.InvalidateAll` deleted. `directory.InvalidateUsers` removed with its race guard (owner, 10 Nov 2026: nothing in Syndra edits people). Every invalidation goes through `invalidateAfter` too (W2c, 10 Nov 2026: `HomeLimit.tsx`, `UnconfirmedChanges.tsx`, `DegradedBanner.tsx` moved; a lint rule keeps it so). Nothing open.

## 0d. One access core (one-path W2a, 5 Nov 2026)

Branch `feat/one-closure-core`; change [`changes/one-path`](changes/one-path/tasks.md) §W2a. `internal/access` is the one closure (`Ends`, `Closure`, `Fired`) and the one "left" (`Left`); the compiler, person view, cascades, drift, what-if and mapping cohort all call it. User-visible: rule roles end with their source (token, person and role pages); mapping blast radii drop people who have left; drift raises a rule target whose source is only in Zitadel; bundle and rule lists show observed holding, recorded numbers labelled; the rule editor, a person's bundle dialog and a bundle's role removal preview the whole chain from the backend. The holding index and each role's standing (W3b, 10 Nov 2026) are built: one latest-row read and rule for the outbox (`db.Deliveries`), shared by the standing, the planner and the cascades; five standings plus null, on each person's own basis; `holdings` for the pickers ([`one-path` design.md W3b](changes/one-path/design.md)). Open: the snapshot cost on the bundle and rule lists; triage any new rule-target drift after deploy.

## 0d. One retry core (one-path W1d, 5 Nov 2026)

Change: [`changes/one-path`](changes/one-path/tasks.md), branch `fix/one-retry-core`, migration 000080.

**What it does.**
- Every Zitadel call goes through `internal/extcall`. Reads are retried with jittered, capped backoff. A write is resent only after a 429.
- Any other failure of a write is never resent. `AddUserGrant` and `AddProjectRole` read back instead, which ends the orphan role left after a 503 on create.
- A requeued outbox row now waits (`not_before`, 1m doubling to 30m) before a batch claim takes it again. A spent budget still lands in failed.

**Open.**
- "Next try at" on the pending worklist #ready-for-agent.
- The add-on transport onto `extcall` (W1e).
- `roles.go` still rolls back when the read-back cannot confirm (W1a).
## 0d. One time zone (5 Nov 2026)

Owner: "get everything in one IST time zone." Change [`changes/one-time-zone`](changes/one-time-zone/tasks.md), branch `fix/history-in-ist`, migration **000079** (000078 is the rules branch's, 000080 the retries branch's: 000079 must not be applied before 000078 exists, or golang-migrate skips 000078).

- **Built.** `internal/clock` and `ui/src/lib/time.ts` are the one zone (from `TZ`, default `Asia/Kolkata`). Every day, date sentence and end date goes through them; "until <date>" is the whole IST day, "N days" ends as the Nth calendar day does. Guards on both sides.
- **History.** Snapshots re-keyed exactly from `taken_at`. Daily sign-in totals through 5 Nov are recounted exactly from Zitadel's event log by the backend, on the first daily pass after 5 Nov ends. Future hold end/review dates at exactly UTC midnight move to the end of that day. N-day grant ends are not rewritten (no day to recover).
- **Operator-gated.** Run on staging against production's copy first; read the production counts in `tasks.md` 4.5 before deploy; confirm the `[FINDINGS] sign-in totals … recounted` log line. UNVERIFIED: that the deployment's Zitadel credentials can read the event log back to 3 Nov (Zitadel keeps events; the lookup endpoint already reads them).
- **Also resolves** the action-key change's "TZ must be set" gate: the quiet window is read in `clock.Loc`, which defaults to IST.
## 0d. Rules on the pipeline (5 Nov 2026)
## 0d. One path, W2d: names (5 Nov 2026)

Branch `fix/one-name-path`; detail in [`changes/one-path`](changes/one-path/proposal.md). One role-name helper (`ui/src/lib/names.ts`), ids out of the audit CSV name columns and three screens, one backend sort (`internal/textsort`), guards on both. Open: one person-fallback phrase, the six backend "id as name" returns, Go `roleLabel`, SQL `ORDER BY` collation (UNVERIFIED).

## 0d. One path, W1b: the error envelope (5 Nov 2026)

Branch `fix/error-envelope`; detail in [`changes/one-path`](changes/one-path/proposal.md). Raw Zitadel and add-on text no longer reaches the screen at 502/503 for the raw codes, the proxy speaks the same envelope, and the reference is kept. `writeUpstream` is now at every raw call site and `rawUpstreamCodes` is gone (branch `fix/one-name-path`). Open: the remaining hand-built bodies in `bundles.go`, `access.go`, `claimserve/door.go` and the add-on.
## 0d. One add-on pipe (W1e/W1f, 5 Nov 2026)

Branch `fix/one-addon-pipe`; change [`changes/one-path`](changes/one-path/tasks.md). Every add-on call now goes through `addons/pipe.go` (breaker, trace before a write, idempotency key), lifecycle changes leave an `addon_operations` row and an audit line, and the TrueNAS plan and apply share one `decide`. Open from it:

- ~~The add-on's setting endpoint does not read the `Idempotency-Key` header yet.~~ Gone with contract 2 (`changes/addon-contract` slice 1): every write, the setting and lifecycle included, carries its `call_id` in the body and is answered at most once.
- Plan and apply can still disagree on a new account's home folder when it already exists.
- No UI wording for `lifecycle.set` rows (Unconfirmed changes, audit vocabulary).
- Not yet run against the real add-on: production use (2 mappings, 6 bindings) is covered by the recorded-fixture and contract tests only. Check one lifecycle flip and one setting write after deploy, then read the new row and its id as the body's `call_id` (contract 2; the `Idempotency-Key` header is gone). #ready-for-human

## 0c. Dead-schema cleanup: stopped, and guards added (5 Nov 2026)

Change [`rules-on-the-pipeline`](changes/rules-on-the-pipeline/tasks.md), ADR-006, migration 000078, branch `feat/rules-on-the-pipeline`.

- **Mapping rules now go through the outbox.** Every direct write (a grant, an approval, a bulk give, a replace or revoke, an adopted drift) runs through `db.FollowRules`, which enqueues the closure difference as `source='rule'` rows in the same transaction. The webhook fires no rules: a Zitadel-side change is drift. The untraced orchestrator is deleted, and the repo guard allows one Zitadel writer, the drain.
- **One closure.** `access.Closure` (was `models.RuleClosure`; one-path W2a) is called by the compiler, every cascade, the access views and the mapping cohort. A live test asserts that Zitadel is sent exactly what `cache.CompileFacts` derives on A→B→C.
- **Dead schema removed** (was 0c, stopped earlier the same day). `confirmation_mode` was traced read by read and is inert under roles (design.md). The reads, the writes, the endpoints and the one-time move are gone, and so is `app_claim_overrides`'s reader. Migration 000078 refuses unless `confirmation.model = 'roles'` and refuses while the table has a row.
- **Open:** run 000078 on staging first (it refuses safely). Before the first production rule, try one on staging. The other "who holds what" readers the audit found are listed in tasks §6.

## 0b. Syndra replaces the action signing key itself

Source: owner, 5 Nov 2026, "Automatic + button". It reverses #71. Change: [`changes/action-key-autorotation`](changes/action-key-autorotation/tasks.md), ADR-005, migration 000077, on branch `feat/action-key-autorotate`.

**What it does.**
- Syndra replaces both target keys a few days before the 90-day limit, in a quiet window, and checks them with a test sign-in.
- "Replace now" and a by-hand guide are on System › Zitadel.
- The event listener's key is under the keyring now, so no key change needs a restart.
- Production's key was 92 days old, so the first quiet window after deploy replaces it.

**Open, owner** (#ready-for-human):
- Set `TZ` in production's `.env`. Unset, the 03:00–05:00 window is UTC.
- Confirm the backend's service account still holds `action.target.write`.
- After the first replacement, read the Zitadel row and the audit.

## 0c. Rate limits that never get in the way

Source: owner, 5 Nov 2026, "it should never come in the way of legitimate use". Change: [`changes/rate-limits`](changes/rate-limits/tasks.md), branch `feat/rate-limits`.

**What it does.**
- On the three signed doors (`/api/action/inject` in both processes, and `/api/webhooks/zitadel`), only failed signatures are counted, per source IP (30 a minute). A signed call is never counted.
- A member's own storage password and shadow-credential writes are limited per person (10 a minute, 50 an hour).
- Redis down allows everything. `SYNDRA_RATE_LIMITS=off` turns all of it off.
- The counts are under `rate_limits` on `/healthz/claims`.

**Open, owner** (#ready-for-human):
- After deploy, read `rate_limits` on production's `/healthz/claims`.
- Confirm Caddy writes the client's address as the last `X-Forwarded-For` entry. This is unverified on the live box.

## 0d. One path per operation — W1a, the Zitadel screens (5 Nov 2026)

Source: owner, 5 Nov 2026, "follow same pipe for same operation". Change: [`changes/one-path`](changes/one-path/tasks.md), branch `fix/zitadel-screen-pipes`.

**What it does.**
- Every role create, rename and delete, from Zitadel › Projects or Access › Roles, goes through `services/roles.go` `writeRole`: the trace first (the `roles` row and an audit row in one transaction), then Zitadel, then a read-back on any error before anything is undone. A 503 that landed no longer leaves an orphan role.
- A role delete is refused while Syndra gives the role, and while anyone holds it in Zitadel until the operator confirms the named people by their count.
- Zitadel › People gives, replaces and removes through the person page's pipe. A role a bundle or a rule still gives is kept, not revoked.

**Open:**
- The code left (one error envelope, one outcome-to-HTTP map, plan and apply agreeing on new homes) touches add-on files, so it waits until the add-on contract reaches main (owner, 31 Dec 2026). Task 1.13 is done.
- After deploy, delete an unheld role on the dev box and read both audit rows. #ready-for-human

## 1. Code

### A-20 second pass — [`changes/second-pass`](changes/second-pass/proposal.md)

Owner said "all yes" on 5 Nov 2026. **P1 (names link by default, G14) is built** on `feat/a20-names-link`; P2 to P8 are in other branches and add their own sections to that change. Open from P1: the resolver does not know which ids are service accounts, so a bare `UserName` opens `/users/:id`; only rows that call `useAccountHref` reach `/system/service-accounts/:id`.
### A-20 P18 built (5 Nov 2026)

Since you were last here: migration 000076 keeps previous and current sign-in per person; Home's calm panel and working headline and My access's calm rung say "since Tuesday". See `changes/second-pass/tasks.md` (P18). Open: nothing; the migration backfills current from each person's latest act, so the first sign-in after deploy names that day.
### A-20 second pass, P9 (built 5 Nov 2026)

The design system's cards tell the truth about motion and phone, the README names every token, four cards render, five gain previews: see [`changes/second-pass`](changes/second-pass/tasks.md) section P9. Open: publish the resynced bundle (BRIDGE steps 2-3, `ready-for-human`); `text-warn-ink/[.78]` in CommandBlock.

### A-20 second pass (P4, P7 built)

Headings leave with the rows and errors carry four parts: see [`changes/second-pass`](changes/second-pass/tasks.md). Open: pass `fine` to `ErrorState` from Zitadel-facing pages.

### LDAP / sync — **gone**

Deleted on 2026-08-10 by [`changes/addon-platform`](changes/addon-platform/proposal.md),
group 11. `sync/`, the `provisioning_intents` queue, the four intent routes and
the Argon2id password vault are removed; migration `000034` drops the tables and
the credential columns. The items that used to be listed here — SC2's error
classification, SC6's per-UID routing, SC7's bounded context, LLDAP integration,
LLDAP reconciliation, OE7/OE13/OE14 — are not open work any more. There is
nothing to resume.

**One consequence outlives it:** every member who enrolled before the cutover
must set a new storage credential. Their hash went with the vault, and it could
not have been converted anyway — TrueNAS takes plaintext and nothing else. The
member view renders the re-enrolment state; the operator communication is the
thing to do before this deploys.

### A-20 second pass, P13 P16 P17 (built 5 Nov 2026)

[`changes/second-pass`](changes/second-pass/tasks.md): the claims page's leftovers, Pending's person and role filters as one model, and the small sweep. Open: the TrueNAS offer's Advanced link waits on P10's `AdvancedLink`; one "Nothing matches that." for every emptied search.

### A-20 second pass, P2 P3 P6 (built 5 Nov 2026)

[`changes/second-pass`](changes/second-pass/tasks.md): the welcome as the title's second sentence (Home on a calm day only), the shell's Notices under the page header, the phone top bar's mark and Go to. Open: a look on a real phone (bar at 360px, the bloom). Go to for members is deliberately not built (A-20 P6).

### A-20 second pass, P10 P14 P15 P19 (built 5 Nov 2026)

[`changes/second-pass`](changes/second-pass/tasks.md): `AdvancedLink` (Basic to an Advanced page switches the view on the way; `ArrowLink`, `NextStep`, tiles and Home's footnote use it), one breakpoint (`tablet:`) and the tap floor as `var(--tap)`, the phone form on three more lists, the top bar's chip as the first name, no drift sound for members, and Back keeping a person's folds, the claims editor's open line, a query-only change's scroll and a remembered Requests status. Open: a look on a real phone at 360 and 700px, the tab bar now at 44px; Select mode's place; EOY-P5.4 and P5.5 are closed.

### Basic / Advanced IA — what the redesign left open

- **BIA-35** — exercise the claim editor, the simulator, role → members and `DELETE /users/{id}/grants/{grantId}` against a live Postgres + Redis + Zitadel. Unit-tested only; the write paths have never run against a real database.
- **BIA-36** — the per-route manual a11y checklist (empty / loading / error / dense / ultra-wide / narrow / keyboard / light-theme contrast). The components are built to pass it; nobody has walked it.
- **BIA-38** — ~~field hints written inside their `<label>`~~ **done
  2026-08-27.** There were eight, not the three a cruder grep suggested. Swept
  with the rest of `one-control-surface` group 8, and guarded against the
  source so a ninth cannot be written.
- **BIA-37** — legacy path alignment (`/policies` → `/automation/rules`, `/graph` → `/automation/access-map`, `/operations` → `/system/events`) behind redirects. Cosmetic, deliberately deferred: the nav labels are already right, only the URLs lag.
- **Claim template versioning (C5)** — a claim profile edit takes effect on the next token with no record of what the previous shape was. If an app breaks after an edit, the audit row says who changed it, not what it was. **Trigger:** the first production claim change that needs comparison or reversal. Build it as an immutable snapshot tied to the application and the audit event, not a draft/publish lifecycle — a bundle edit reaches people, a claim edit reaches a token shape, and the question asked of it is "what was it before".

### IA screen completion — what the second handoff drop left open

- **ISC-42** — exercise migrations `000019` and `000023`, the enriched drift read and the restored upstream console against a live Postgres + Redis + Zitadel. Unit-tested only. `cascade_id` in particular has never been written by a real cascade — on the outbox or, now, on `audit_logs`.
- **ISC-43** — per-route manual a11y checklist for the twelve screens this change touched. Same checklist as BIA-36; these routes were rebuilt after it was written.
- ~~**ISC-44**~~ — **closed.** `audit_logs.cascade_id` (migration `000023`) is stamped inside `enqueueCascadeRows`, which already minted the id and discarded it; the eleven audit inserts that sat one line above it moved inward, and a source guard fails if a twelfth appears. Rows written before the column keep their object id, unlinked, and are deliberately not backfilled. Change history answers `?cascade=`.
- ~~**ISC-45**~~ — **decided: one app lives in one project**, matching Zitadel and the UNIQUE constraint the schema already carries. The design diagram showing one app reading four projects was the thing that was wrong. Reopens on a real integration needing roles from two projects in one token — that is a product event, not a refactor. See `ui-capability-gap-closure` design Decision 14.
- **Hardware sync state on the person page (C9b)** — blocked on the same contract E1 needs: per user and device, the desired version, last attempt, result, error and timestamp. Raw grant ids (C9a) shipped; this half cannot until the bridge defines that shape.
- ~~**Expiring-access acknowledgement (C4)**~~ — **built** (migration `000024`), with the **reopens-when-the-grant-changes** rule. Implemented as a stored `acknowledged_expires_at` plus one join condition comparing it to the grant's current date: no trigger, no sweep, nothing a future write path can forget, and verifiable without a live database. Per-row only, grouped rather than hidden. See `ui-capability-gap-closure` design Decisions 18–19.
- ~~**Drift evidence for sweep-detected rows (C8)**~~ — **built.** `GET /governance/drift/{id}/origin` reads the creating event from Zitadel's own log (`POST /admin/v1/events/_search`) and the triage row grows a *Who made it?* affordance. On demand, one row at a time: the queue holds dozens and firing a call per row on load would be a burst against the identity provider to answer a question nobody put. Three answers kept distinct — the lookup failed, the log does not reach back that far, or the event names nobody — because collapsing any pair puts a claim on the row that nothing supports. **Deliberately NOT a merge base:** a base infers an actor from a snapshot delta and Zitadel has the actor written down, so the base would be the worse oracle. See `design.md` §11. **Unobserved:** written against Zitadel's published schema, never against a live instance — first contact is expected to correct something, and the decoder is tolerant on purpose (`type` is an object, every field optional).

### Operator runbook surfaces — what the reset work left open

- **ORS-18** — `reset-data.sh all --apply` has never committed. `demo --apply` has now run for real against the live deployment (48 rows, one transaction, real accounts untouched), and `all`'s plan rehearses and rolls back clean, but the `TRUNCATE ... RESTART IDENTITY CASCADE` has never been allowed to commit. Worth a `pg_dump` before the first one.
- **ORS-19** — `CountDemoResidue` matches audit rows on actor and target user id, and the seeder writes audit actors as display names (`becky.lynch`, `bianca.belair`), so two of its four seeded audit rows are invisible to the count. Harmless while any other table carries residue — the banner still fires — but it would under-report on a database where audit rows are all that remain. Fix by matching the seeder's actor strings, or by giving seeded audit rows a marker.
- **Wider fixture drift** — the residue check and the reset script both read the demo catalog's project and user ids, and a `demo` package test fails when the script's copy diverges. Nothing guards a *new table* the seeder starts writing: it would be missed by both, silently. Worth revisiting if the seeder grows.

### Login doorway — what the brand handoff left open

- ~~**App-wide violet**~~ — **shipped.** Both themes now point at the violet ramp, and lime returned as the `Healthy` role rather than being retired. The token swap was the easy half; the half that could not be mechanical was finding every place the old accent stood in for "this is fine", since violet must never mean good or safe. Also brought the six motion roles, the contained-orb mark and the first favicon. See `changes/violet-and-motion/`.
- **The one thing left from it:** the GitHub social preview. GitHub exposes no REST endpoint, so `gh` cannot set it — the file is staged at `docs/assets/social-preview.png` and wants a manual upload at `github.com/notkanishk/syndra/settings`.
- ~~**Unauthenticated pages fetch authenticated data**~~ — **fixed.** `NameResolverProvider` takes an `enabled` gate fed by the session the root layout already resolves, covering all three of its requests including the per-miss `POST /lookup`; `/login` now issues zero proxy requests and logs nothing. Both `enabled` and `hasSession` default to `true`, so a caller who forgets the prop gets working name resolution rather than blank names.
- ~~**Ambience toggles**~~ — **shipped on.** Breathing pool and animated grain are CSS `@keyframes` inside `@media (prefers-reduced-motion: no-preference)`, animating the two properties the choreography never touches. Measured 120fps, worst frame 9.3ms.

### Bundle lifecycle — what the live deployment found

Fixed by [`changes/bundle-lifecycle-repair`](changes/bundle-lifecycle-repair/proposal.md) on
2026-09-09, after an operator tried to create a bundle, put roles in it, publish
it and assign it. All four steps misbehaved. Recorded here because two of the
findings are about classes of defect rather than about bundles.

- ~~**A new bundle published an empty v1**~~ — **fixed.** Creation requires at
  least one role and writes the working copy and v1 from one slice. Bundles
  already created empty stay valid; the guard is on creation.
- ~~**Publish and holder-move issued no approval**~~ — **fixed.** They were the
  last two rehearsed mutations recomputing their own diff at apply time, and the
  shared dialog disables Apply without a `plan_id`, so **every publish that
  reached a holder was a dead end on screen.** The identical defect was found
  and fixed for mapping rollback, whose code says so; these two were missed.

  **The class:** a surface can join the rehearsal contract in the UI without
  joining the plan gate in the backend, and the failure is silent — a disabled
  button, not an error.

  **Why it recurred, found by auditing afterwards:** the surface list was split
  across three files — six constants in `plan_gate.go`, four in
  `mapping_plan.go`, one in `entitlements.go`. So "which surfaces participate"
  could not be answered by reading one place, and reading `plan_gate.go` alone
  gave a confident wrong answer that omitted five surfaces *including
  `mappings.rollback`, the first instance of this very defect*. An auditor
  starting where the mechanism lives would have missed the precedent. All
  eleven now live in `plan_gate.go`, which says why. A full audit of all eleven
  (2026-09-09) found the other nine coherent.
- ~~**The assign panel previewed the working copy**~~ — **fixed.** An assignment
  pins the published version, so it promised roles the apply would not grant.
  This is the **fifth** instance of working-copy-vs-published confusion
  (`bundle-versioning` §6.1–6.3, §7.1 were the first four). `GET
  /bundles/{id}/roles` now takes `?published=true` and the handler states which
  callers must ask which, guarded at the boundary by a test.
- ~~**Disabled controls gave no reason**~~ — **fixed** on the rehearsal dialog,
  where `disabled` is now derived from the reason string. `Button` has supported
  visible `reason` copy since the touch work and states the rule; nothing
  enforces it. **Not swept:** other disabled controls across the product may
  still be silent. A `repoguard`-style check is plausible but not obvious —
  plenty of disabled states are self-evident from the control's own label.

### TrueNAS add-on — owed after the October reconcile

The reconcile slice (Storage B1–B2, Connected systems B3, #57) is being built under `changes/truenas-reconcile`; its decisions are in `design_handoff_syndra/reconcile-2026-10/BUILD-NOTES.md`.

- **Network storage on a person's page** (owner, 2026-10-15; designed 3 Nov in A-10; **built**, see A-10 below). A read-only section for operators: the person's account on TrueNAS, their home folder use against its limit, the folders they can open, and any limit or hold of their own, each with "Set on TrueNAS's page →". Every write stays on the system's page (one write place, many read places). The reads exist: `GET /targets/{t}/homes`, the member's own places, allowances.
- **Composed roles, created by administrators** (owner, 2026-10-14; details to be settled with the owner before building). Today TrueNAS maps one role to the wide base groups. The goal is an operator flow that composes a role from others: a tier role carries resource roles, and those resource roles map to resource groups (`mk-<resource>-<ro|rw>`, AGDLP). The model already exists as `mapping_rules`, kept depth-1 so `effectiveClosure` (`services/cascade.go:108`) and `EnforceMappingRules` agree.
  - **Unblocked** (5 Nov 2026, rules-on-the-pipeline): rules now go through the outbox and follow chains to their end, so composed roles need not stay depth-1.
- **What happens to a home folder after someone leaves** (owner, 2026-10-14). Today it is kept, always: Syndra never moves or deletes a home (truenas-reconcile D10). The choice to build: keep it (today), archive it (owner becomes root, private, the shape the 14 Oct cleanup of old folders used), or delete it after N days. It should be settable per system, with the date the person left shown beside each kept folder.
- **Role kind (core / extra)**: designed, not owed until a screen needs it. The only SQL touch points are `backend/internal/db/roles.go:31,62,81`.

### Reconcile build — what design gave, in its order

Steps 1 (foundations), 2 (never sample data) and 3 (roles that wait for you) are built in [`changes/reconcile-build`](changes/reconcile-build/tasks.md). Step 4 (screens) is under way: Bundles v2 with included bundles, My access with extend requests, and Insights (reads, trends, as-of dates, lenses, recent use). Migration 000056 ships with step 3. Migration 000058 switches every deployment to `confirmation.model = roles`; production's roles stay as they are, and the owner marks which ones wait later. The open tasks there carry their triage tags. Insights' open questions are in `design_handoff_syndra/reconcile-2026-10/to-design/Q-06-from-the-build.md` §7.

**Every board compared and rebuilt (20 Oct 2026).** The live app was compared against every board, desktop and phone, Basic and Advanced (`changes/reconcile-build/compare-2026-10-20/`), then each screen was brought to its latest-dated decision (tasks 6.71–6.89, migration 000066 `asked_until`), and recompared on the dev box. Open: the in-pane React #418 (6.70); needs-API gaps named in 6.79, 6.80, 6.89 (system check times, account sort and group, revocation try limit and next try); populated-state checks once a deployment with real data and a reachable Zitadel is available.

**A-07 built (23 Oct 2026).** Design's last answer and its index, `design_handoff_syndra/reconcile-2026-10/FINAL.md` (which wins over every older file), are built (tasks 6.91–6.97, migration 000067 `service_accounts`): service accounts as their own kind under System, marked once in Syndra and out of every people flow; Home's five-row cap; People `?bundle=none` with Give a bundle; degraded actions that wait instead of switching off; unknown ids in both views; Extend on a person's ending rows; Insights' Ending soon at 14 | 30; the term dates dialog 2b. Still open from A-07, waiting on the API: Zitadel's last-used time (the 90-day stale check and Last used column), the next retry time on Revocations.

**Motion on every interaction (24 Oct 2026).** A full audit against FINAL §4 found the gaps a route-by-route check missed: arrows that snapped, focus rings that vanished, links and rows with no tint or press, copy confirmations that each did their own thing, search that dropped rows at once, Insights' views replaying arrive, loading that skipped S7. All of them now use the table's patterns (task 6.102). Q-08 answered by A-08 (24 Oct, accepted by the owner) and built (task 6.103): press is `--tint-3`, links end on accent with the underline tinted in, Basic ↔ Advanced opens and closes by Unfold, a search's dropped rows close at once and returning rows open then tint in, seats 16/24, Discard in place, a late Notice opens by Unfold. Open: the `Motion coverage` board isn't copied into `design_handoff_syndra/` yet (the answer and FINAL are).

**Motion to FINAL §4 (23 Oct 2026).** Every surface in FINAL's motion map now uses its one pattern (tasks 6.98–6.101). Motion v2 is in `design/`, and the boards are refreshed to Design's final 23 Oct versions. The moves are: one glide to a section, with a landing flash; tab and segment indicators that glide; arrive capped at row five that never replays on back, filter or sort; the header tints in before the cards; phone sheets rise from the edge; one status seat that crossfades; rows leave by S5 on every list; a re-sort fades; emptied Home blocks fold; field errors tint. Nothing loops except breathe, no count moves and no card scales.

Design answers A-04 to A-06 (17 Oct 2026) are built on `feat/design-answers-04-06`, stacked on #46: one role picker for asking and giving, Ask to keep it, the cancel step inside the sheet, dialog results with a word, AnchoredPanel and controls, motion v2, copy sweeps (Retire, ends, On its way), term dates as one setting edited on Makerspace settings (6.67), and Retire keeps a bundle's or rule's history (6.66, migration 000065). Live-DB run passed on the dev box and the owner answered 6.65 (19 Oct 2026). Open: Q-07 (design to draw Makerspace settings), Change history's retire entry names the bundle by id trace only, unwired cancel-step writes (holds, target revoke/sweep, mapping writes refuse safely), phone sheet rise from edge, Extend from a person's page for grants beyond 30 days.

### Architecture deepening — the 16 Oct review

Seven candidates where one question is answered by several copies, ranked, in [`changes/architecture-deepening`](changes/architecture-deepening/tasks.md) with the review page beside them. Top: one access-change planner, so a plan's preview and its apply are the same code. Its first slice (bulk assign and remove bundle) is built on `feat/planner-bundles` (tasks 1.1); one outbox insert, delivery decided only by the planner, and the bulk reason on bundle ops on `feat/planner-foundations` (1.5, 1.4, 1.8); rule rows carrying the rule on `feat/planner-rule-rows` (1.6); single acts (give, revoke, approve, a person's bundles) asking before the press on `feat/planner-single-actions` (1.2, A-21 §Q2-Q3); every other access change (bulk give, remove and extend, request decisions, adopting drift, publish and move; extend as a single act; one rule-preview source) through the planner on `feat/planner-everything` (1.3, 1.2a, 1.2b), with the `X-Syndra-Cancel-Ack` header deleted; plans and results grouped by how each change travels on `feat/plan-groups` (1.7, A-21 §Q1); system work (expiry, the welcome bundle, a rule's edit, a bundle retired) and the last direct paths (Drift › Revoke, Zitadel › Users) through the planner on `feat/planner-system` (1.9), with `services.Deliver` deleted. Rule chains naming each hop with the role kept on the row, and the reason shown where it is kept, on `feat/planner-chains-reasons` (1.6a, 1.8a). Candidate 1 is complete.

### Design answers of 3 Nov — A-09 to A-12, ready to build

Claude Design is retired. Design now lives on the Syndra Project canvas, and the process is `design_handoff_syndra/BRIDGE.md`. Every open design question got an answer and a board (`reconcile-2026-10/from-design/A-09…A-12`, boards in `reconcile-2026-10/design/a09…a12-*.dc.html`). Each answer ends in "For code".
- **A-09:**
  - Contrast tokens: audit 3.2. **Built** (`feat/contrast-and-stale`).
  - Unconfirmed add-on changes in the system page's Waiting on you, settled by "Say what happened": audit 2.9. **Built** with A-13's self-settling passwords on `feat/unconfirmed-and-self-settling` (`changes/unconfirmed-and-self-settling`, migration 000070). Open there: adopt/release can't be settled from a read Syndra makes (2.5), and the rotate resend schedule (2.6). The SQL waits on a live-DB run.
- **A-10: built** on `feat/person-storage-and-sign-ins` ([`changes/person-storage-and-sign-ins`](changes/person-storage-and-sign-ins/tasks.md), migration 000069):
  - the read-only Network storage card per system on the person's Access tab, from `GET /users/{id}/targets`;
  - last sign-in per app on the person page, the app page's meta and 30-day strip, and the audited Look up sign-ins (the owner's 1a).
  - Open: confirm Zitadel's `events/_search` shape on first contact, and the live-DB run of migration 69.
- **A-11:** the claims-shaping flow, built on one explain step that live and every preview call:
  - a trail of five checks;
  - draft preview;
  - test people;
  - a save summary;
  - history;
  - what the app reads;
  - moving off Actions v1, as advice.
- **A-12 (built 3 Nov, `feat/three-loose-ends`):**
  - Home's calm line swaps by Unfold for data changes too.
  - The phone bulk bar becomes one primary verb plus "More changes".
  - Copy for 6.34 f and g.
- **Owner, 3 Nov:**
  - **Sign-ins: 1a.** Keep each person's last sign-in per app and daily totals per app with no names; any operator sees these, with no lookup log. "Who signed in, and when" comes from Zitadel's own log only through a deliberate, reasoned and audited "Look up sign-ins".
  - **Passwords: self-settling (A-13).** A lost reply is resent once at once with the same password. The member sees "Changed" only on a confirmed done. History and Audit mark "Sent again automatically", with both times. Passwords never reach an operator. Built (`changes/unconfirmed-and-self-settling` §3–4).
  - **Stale data: A-13 (d).** A stale card recedes to the ground with a line-strong edge, and its text stays full strength. No dim on text, no amber outline. **Built** with audit 3.2: `Card stale`, `StatusDot ring`.
  - **Claims:** no v1 gate or readiness checklist. The owner removes Actions v1 himself. A-11 is redone around rich per-app shaping: rename roles, choose roles, nested claims, role-conditional claims, more attributes, app templates. "Start from a token" is dropped.
  - **Yes:** Revoke is the primary phone verb for "Departed, still has access"; single-folder holds are left out until needed.
- **Claims debug mode** (owner): its toggle lives only on the app's claims part, beside the preview and the checks. A-14 redraws claims shaping around it.
- **A-14 replaces A-11** (claims shaping, rescoped).
  - Templates come from `docs/research/2026-11-03-app-claims.md`: every app wants a flat list; renames break NetBird and GitLab; claims must be sent as `[]`, never left out.
  - **Gap for code, found while checking:** the live path shapes with every profile in the project (`claimProfilesRead(projectID)`), so each app's override reaches every app in that project. Per-app shapes need the request's `application.client_id` mapped to its app. Zitadel sends it from v4.0. Built 3 Nov (ADR-003): the backend logs "a request named no application.client_id" once per project if prod doesn't send it.
  - **Backend built** (`changes/claims-shaping`, ADR-003, migration 000071): one shape per app by client id, the grown shaper and templates, versions, drafts, the five-check explain step, debug mode and the lazy Actions v1 seed. The API contract is in its `design.md`. **UI built** on `feat/claims-shaping` (tasks §8): the claims part per A-14 §1–§8, the apps index's Claims column, the project default on the project's page. Still open: "what the app reads" (7.2b), and confirming that prod sends `client_id` (7.4b #ready-for-human: the claims page now says it in check 4 when the newest calls name no app). **Built 5 Nov** on `feat/claims-pre-v1-off`, before Actions v1 goes off: test people are the preview's picker, now at parity with the door for someone Zitadel lists no project for (7.2a); the live check of a person's last captured sign-in against the preview (7.5); the project-not-listed notice (7.6); the `client_id` check (7.4a).
- **Owner, 3 Nov, on A-14:**
  - text formats for roles: Advanced only, with a warning;
  - debug mode captures one chosen account at a time (default: the operator), never everyone;
  - a save the app will act on needs "I understand";
  - an app with no shape gets the basic default (the project's shape, else the built-in `roles` list);
  - new: "Copy another app's shape" (from any project) as a draft beside the templates. Role renames copy only for keys that exist in this project.
  - Design's call in A-14, flagged for the owner: the project default is set on the project's page only (one write place). Copies aren't linked; NetBird and its clients stay in step by copying again.
- **A-15 (claims page, calm by default; Q-15 after the owner saw A-14 live): built** on `feat/claims-page-calm` (`changes/claims-shaping` §9). Layout only, no API change: the page opens on a summary of what the app gets beside one verdict line; the roles table is the work, its fields quiet until touched; claim rows, Add a claim and Lands in fold into "Claim rows" in Advanced and leave Basic entirely; the checks wait one step away until one fails; Save unfolds with the first edit; Sign-ins, Debug mode and History are rows of one tools card. Open: the owner's call on the fold's name (4a "Claim rows" built, 4b "Custom claims" is one constant), and the summary's own loading skeleton (9.9).
- **A-16 (the claims editor, simple for the common case; owner accepted every recommendation, 4 Nov): built** on `feat/claims-editor-simple` (`changes/claims-shaping` §10). One list of claims is the editor: the roles claim first and folded with its state line, the rest A to Z, each line opening its own editor in place; Add a claim is a menu of finished claims with Zitadel's own keys greyed; the token is shaped in the list's order (`internal/claims` `ordered`, so preview == live); a top-level key Zitadel never lets an action set (`sub`, `aud`, … `urn:zitadel:iam*`, Z-g) is refused at save. The owner's Q3 sweep of lone ghost buttons across the rest of Syndra is **done** with A-17 (the guard is app-wide, `SWEPT` is gone). Open: the DS bundle resync for `RoleWordsTable dense`, `Input`/`Select dense` and `ClaimRow`'s removal [ready-for-human: needs Chrome and a publish].
- **Owner, 4 Nov ("alphabetical, always"): built** on `fix/alphabetical-names` (`changes/alphabetical-names`, RULES.md). Every list or picker of names sorts by its shown name through `ui/src/lib/sort.ts`, mostly once in the list hooks. The Preview picker no longer puts you first and groups service accounts after the people. Lists ordered by send order, time, relevance or a column heading keep that order.
- **A-17 (refinement sweep, every screen; 4 Nov): built** on `feat/refinement-sweep-build` ([`changes/refinement-sweep`](changes/refinement-sweep/tasks.md)), one commit per area:
  - RULES.md gains G1–G19.
  - The shared parts carry those rules: FoldChevron, EmptyState's action, ArrowLink headers, `accentSoft` and `link-tint` retired, ActionOutcome's word required, ModalFooter's `cancel` slot, PageHeader owning header→content, FilterBar's `read`, ChosenChip.
  - Every screen in §2 was moved onto them; the claims card stays as A-16 merged it.
  - Guards check em dashes, text buttons, lone ghosts, hand-made chevrons, alpha text, Cancel outside the slot, nav eyebrows, negative-margin read lines and raw actor ids.
  - **Owner's answers, applied 5 Nov:** Cancel first (ghost) in every dialog footer; Pending's empty button is a disabled "Send changes"; 28px under every header; client id in the app tools card, project and person ids as CopyableValue in Advanced meta, grant ids out of headings; "Grant direct access" is now "Give a role" everywhere (audit lines read "Gave a role"); Zitadel's mythology card deleted (text kept for relocation) and the login line has no dash. **Pending A-18:** Q3 ("Nine roles across six rooms", left as it is) and where the mythology text goes [ready-for-human].
  - **Left:** names linking by default (G14) [needs-triage]; a "partly done" outcome kind [needs-triage]; polish listed in the tasks' L4 [ready-for-agent].

### Character and soul (A-18) — what the build left open

[`changes/character-and-soul`](changes/character-and-soul/proposal.md) is built. Open:

- ~~**Record a first sign-in** (one timestamp, written once), so the one-time welcome can exist.~~ Built 5 Nov 2026 (migration 000075; see `changes/character-and-soul` 5.1). Quiet hours built too (5.2).

### An extension of you (A-19), wave 1 navigation — what the build left open

[`changes/extension-of-you`](changes/extension-of-you/proposal.md) section A is built on `feat/a19-wave1-nav` (P1 the name arrives with you, P3 "Waiting for you to send" lands on you, P4 Go to; the owner said "all yes", 5 Nov). Section B (P2, P11, P12, P14) is the parallel build's. Open:

- **Resync and publish the design bundle** with `GoTo`, `GoToPanel` and `Kbd` (`ui/.design-sync`, previews written) [ready-for-human: needs Chrome and a publish].
- **Roles that wait** keeps the whole-queue "Waiting for you to send": its rows are roles, not people. Narrow it by role only if the owner wants that [needs-triage].
- **A phone Go to in Basic.** Basic's tab bar has no sheet, so the phone Input is reached through the sheet only (Advanced). Whether to add an entry is a structure question [needs-triage].
- Second wave: P6, P7 and P10 are built on `feat/a19-motion-keys` (below). P5 Back keeps your place, P8 and P9 are other builds.

### Audit of 27 Oct — remediation in batches

The outside audit (`docs/from another side/AUDIT-2026-10-27.md`) has been checked claim by claim (`docs/from another side/AUDIT-2026-10-27-REVIEW.md`). Batch 1 fixes the claims cache, the route gates, the proxy, the sign-in redirect, the add-on's integrity and the screens that claimed unread data. Batches 2 to 4 fix partial reads passed off as whole, one answer per fact, keyboard, scale and dead code (`changes/audit-2026-10/tasks.md`). 3.2 is built (A-09 §1–2 tokens and text floors; stale data recedes instead of dimming, A-13 (d)). 2.9 is built in `changes/unconfirmed-and-self-settling` (A-09 §3–5 as revised by A-13 §5).

### Actions v2 before any app moves off v1 — the 27 Oct review

`docs/from another side/ACTIONS-V2-REVIEW-2026-10-27.md` (with `FEATURE-MAP-2026-10-27.md` beside it, a test map of every feature set). The shaper is sound; the gaps are in what feeds it and what the screen claims. Checked against the code:

- **Decided 28 Oct: one project per token** (ADR-002). Zitadel lists only the token's role audience in `user_grants`; a token spanning two projects (an app asking for another project's `:aud`) carries no Syndra claims, and keys are unique within a project only. Dependent roles come through rules in the app's own project.
- ~~**Preview isn't the live path.**~~ **Closed 5 Nov** (`changes/claims-shaping` 7.2a, 7.5, 7.6). The parity property (`TestSnapshotAnswerEqualsThePreview`) now runs the door, `Door.Answer` on a decoded payload, so the `user_grants` gate is compared too, and the preview applies the same gate: a person Zitadel lists no project for previews as nothing, and check 5 says why. The page shows a notice when Zitadel won't list the app's project at all (roles not asserted with no served call, or a cross-project refusal), and the preview compares each person's last captured sign-in with what it shows. Left: the welcome switch's first 10 minutes aren't previewed (off on prod); a degraded answer (Redis down) is only seen by the live check.
- **The smoke test checks shape only** (`scripts/smoke-test-action-v2.sh`): swap for a fixture with exact `append_claims`.
- ~~**Smaller:** the Postgres fallback in the handler has no overall deadline under Zitadel's 3s; an absent `user_grants` is a silent empty 200.~~ **Built 3 Nov 2026** in [`changes/claims-delivery-integrity`](changes/claims-delivery-integrity/tasks.md) S0 and S1 (branch `feat/integrity-s0-s1`, migration 000072): one 250ms deadline per call, a Redis client whose deadlines hold, every call counted by outcome class (`GET /api/v1/claims/delivery`, `GET /healthz/claims`). Absent `user_grants` is Zitadel's own `omitempty` for "no role audience", so it counts `no_grants` per app; a renamed or project-less grant list counts `contract_fault`. Next there: S1b (the write side at scale), then S2 (the snapshot). Owner: record S0a's proof from `/healthz/claims` after a real sign-in.
- **Built 3 Nov 2026: S1b and S2** of [`changes/claims-delivery-integrity`](changes/claims-delivery-integrity/tasks.md) (branch `feat/integrity-s1b-s2`, migration 000073). Facts are one hash per person (`facts:{u}`); a warm reads the global tables and the directory once per pass and is paced. The token path reads only an in-memory config snapshot (shapes and failure modes, reloaded within 1s of any save through `claims:gen`) and one bounded `HGET`; a last-known-good copy answers through a Redis outage for up to the project's bound (default 6h, `claim_profiles.claim_lkg_max_age_seconds`); no Postgres or Zitadel. Its own listener on `:8090` starts before migrations; `:8080` still serves the route. The parity test above is the equivalence property in `services/claim_equivalence_test.go`. **Owner:** (1) the Caddy edit in `changes/zitadel-actions-v2-deployment/DEPLOY.md` (route `/api/action/*` to `:8090` with `lb_try_duration 2s`) #ready-for-human; (2) confirm the 6h last-known-good default #needs-info; (3) the dev-box drill (Redis stop, Postgres stop, a backend restart under 2s: 0 non-served in `/healthz/claims`) #ready-for-human. The first deploy of S2 answers fail closed for the seconds between listen and the first publish; every later restart starts from the snapshot already in Redis.
- **Built 3 Nov 2026: S3, S4 and S5** of [`changes/claims-delivery-integrity`](changes/claims-delivery-integrity/tasks.md) (branch `feat/integrity-s3-s5`, migration 000074). Silent ends: a sign-in correlator (`CLAIMS_NOT_CALLED`, `CLAIMS_NOT_SERVED`, `SIGNIN_EVENTS_MISSING`; a first sign-in before access is counted, not alarmed), a read-only reconciler of Zitadel's Actions setup (R1–R9, `CONFIG_DRIFT`, `CANNOT_CHECK`), one findings table, a dead-man ping while `/healthz/claims` is ok, Home's claims line, System › Zitadel's Claims delivery (Live, Configuration), explain check 6, and a signing keyring read from Zitadel (rotation follows within seconds, no restart; the env key is the fallback). **Owner:** (1) grant the service account `IAM_OWNER_VIEWER` (S4-perm) #ready-for-human; (2) create the dead-man check and set `SYNDRA_DEADMAN_URL` (S3-alert) #ready-for-human; (3) the dev-box proofs: unbind an execution, rotate the key #ready-for-human. Steps in `changes/zitadel-actions-v2-deployment/DEPLOY.md`. ~~Next there: S6 (probes), S7 (process split).~~
- **Built 3 Nov 2026: S6 and S7** of [`changes/claims-delivery-integrity`](changes/claims-delivery-integrity/tasks.md) (branch `feat/integrity-s6-s7`, no migration). The claims target runs in its own container (`claims`, `cmd/claims`, a narrow `Dockerfile.claims`) on `:8090`, so a backend deploy does not touch it; its counters, calls and signals reach the backend through Redis. The backend keeps `:8080/api/action/inject` (same code) until Caddy moves. Compose cgroup limits (backend 1.5 CPU / 2GB, Redis 768MB, claims 256MB). The L1 probe posts a signed canary to `SYNDRA_EXTERNAL_URL` every minute and must get its exact claims (`PROBE_L1`, `CERT_EXPIRING` under 14 days); the deploy job waits for it. L2 (a real canary token) is built and off until `SYNDRA_CANARY_*` is set. Start-up refuses a short or unprintable claims key, a non-https `SYNDRA_EXTERNAL_URL` with `ZITADEL_DOMAIN` set, and a half-set canary. `SYNDRA_DEADMAN_URL` now reaches the backend container (compose never passed it). **Owner, before merging:** the prod key is ≥ 32 printable bytes and `SYNDRA_EXTERNAL_URL` is https (one-line checks in DEPLOY.md), or the backend will refuse to start #ready-for-human. **Owner, after:** (1) the Caddy edit (S2-caddy, now pointing at the claims container) #ready-for-human; (2) the L2 canary in Zitadel (S6-canary) #ready-for-human; (3) ten backend deploys on the dev box with zero data-plane restarts (S7's named proof) #ready-for-human. Not built: the Redis ACL user (needs a new secret and a Redis restart; follow-up in DEPLOY.md), the System › Zitadel "Probes" part in the UI (the data is on `GET /api/v1/claims/delivery` as `probes`).
- **Built 3 Nov 2026: welcome roles at a first sign-in** (SC4 option b, P11) in [`changes/claims-delivery-integrity`](changes/claims-delivery-integrity/tasks.md) (branch `feat/welcome-claims-toggle`, no migration). Owner: "add a toggle in syndra so that can easily later switch it". One switch in Makerspace settings (card "First sign-in", Off · On, **off by default**, recorded in the change history). On, a token that names no project, for a person (never a machine user) whose Zitadel account is under 10 minutes old and who has no facts in the app's project, is answered with the app's own shape over the welcome bundle's roles for that project: what onboarding's cascade would send, less every role that waits. Counted `served_welcome`, which the correlator reads as delivered. **Owner:** turn it on before term start once the first-sign-in count on System › Zitadel says it matters #ready-for-human.
- **Built 4 Nov 2026: a token's roles come from Zitadel's payload** (V2-ROLES in [`changes/claims-delivery-integrity`](changes/claims-delivery-integrity/tasks.md), branch `fix/v2-roles-from-zitadel`, no migration, ADR-004 amended). The prod defect that had to close before Actions v1 is retired: roles given in Zitadel directly (the operator's admin role, older and console grants) never reached a v2 token, since facts came only from Syndra's records. Now the roles are the payload's `user_grants` roles for the project, Syndra's facts only enrich them, and a person with no facts gets the roles alone (`served_roles_only`, delivered) instead of `degraded_no_facts`. Previews and the correlator read Syndra's observed Zitadel grants, so preview still equals live. ~~**Open:** facts (names, team) for a Zitadel-only holder: the compiler should also target the projects their observed grants name.~~ Closed below (V2-NAMES). **Owner:** deploy before turning Actions v1 off #ready-for-human.
- **Built 4 Nov 2026: a token's names come from Zitadel's payload** (V2-NAMES in [`changes/claims-delivery-integrity`](changes/claims-delivery-integrity/tasks.md), branch `fix/v2-names-from-zitadel`, no migration, ADR-004 amended). The identity attributes (given_name, family_name, name, username, email) come from the payload's `user`, Zitadel's `query.User` (`human.first_name` / `last_name` / `email`, `username`). They take precedence over Syndra's cached facts, which only fill gaps. `name` is `first + " " + last` exactly as v1 built it, and a machine user's names are `""`. A person with no facts now keeps the seeded v1 shape's names, and their token counts `served` unless the shape asks for a facts-only attribute. Previews read the same fields from the directory. **Owner:** deploy with V2-ROLES before turning Actions v1 off; the note is in the [deploy doc](changes/zitadel-actions-v2-deployment/DEPLOY.md) #ready-for-human.
- **UX the review proposes:** preview a draft before saving, a whole-token view for one person, the effective claim (override or default) on the apps index, and a v1→v2 comparator. Worth doing in that order once the key rule is decided.

### Phase 5 — Automation & Governance

- **Service Catalog Abstraction** — the spec'd service→bundle request mapping still falls back to project/role. [`specs/service-catalog`]
- ~~**Untraced rule propagation**~~ — **Resolved 5 Nov 2026** by [`rules-on-the-pipeline`](changes/rules-on-the-pipeline/proposal.md) (ADR-006). Rules fire from Syndra's own record through the outbox, follow the whole chain, and no longer fire from webhooks. The orchestrator is deleted, and the repo guard's KNOWN GAP entry with it.
- **Rate Limiting** — webhook, action-injection, and shadow-password endpoints are unthrottled. **Blocked on one decision: in-process vs Redis-backed.** Redis is already a dependency, so the cost difference is small; the real question is whether limits must hold across replicas.
- **Advanced Filters** — multi-dimensional user search (project, role, account age, grant staleness).
- **Bulk Operations** — mass grant/revoke with preview, per-user outcomes, idempotent retry.
- **Observability** — metrics, alert thresholds, dashboard integration beyond structured logs.
- **CI/CD** — automated test runs, migration validation, container build verification. Nothing exists today; every check in this repo is run by hand.

### Phase 6 — IdP Lifecycle (the big one)

- **Google Workspace Account Poller.** Nothing built yet. Separate container, monthly Admin SDK Directory API poll, verifies every Zitadel user still has an active Google account, deactivates suspended/deleted ones via the Management API. The deactivation then cascades through the existing webhook pipeline (`user_deactivated` → cache invalidation → LLDAP membership revocation via provisioning intents), so the downstream half is already built and tested. Design: `changes/syndra-core-architecture/design.md` §10.
- **⌘K command palette** — optional, struck from spec in the May 2026 audit. Only if operator navigation demand shows up.

### A-19 · An extension of you

Wave 2 · motion and keys is built on `feat/a19-motion-keys` (`changes/extension-of-you/tasks.md` section C): `lib/motion/` is the one motion module, every design-system card has generated Moves and Phone lines (`ui/.design-sync/moves.json`), `?` opens the Keys sheet, ↑ ↓ and Enter work on row links in `ArriveList`, and six dead ends are closed (Q9, Q10, Q11 and the rest). Open: resync and publish the bundle with the lines, `GoTo`, `Kbd` and `KeysSheet`, and the Design System's `tokens.css` motion tokens `ready-for-human`; arrow keys on the queues (Pending, Requests, Expiring, Holds), whose rows are not whole-row links `needs-triage`.

Wave 1 · feel is built (P2 forecast tense, P11 Appearance Device, P12 scrim/layer/tap tokens, P14 Drift revoke wording): `changes/extension-of-you/tasks.md`. Open: EOY-F9 (copy guide forecast table), EOY-F10 (dialog forecasts, rail count at the answer), EOY-F11 (`--tap` adoption). Second wave P5, P6, P7, P10; third P8, P9, P13.
Wave 1 · feel is built (P2 forecast tense, P11 Appearance Device, P12 scrim/layer/tap tokens, P14 Drift revoke wording): `changes/extension-of-you/tasks.md`. Open: EOY-F9 (copy guide forecast table), EOY-F10 (dialog forecasts, rail count at the answer), EOY-F11 (`--tap` adoption). Wave 2 · place is built on `feat/a19-place` (P5 Back keeps your place, P8 your last view, P9 intent prefetch; `tasks.md` section C). Open there: EOY-P5.4 (other open folds), EOY-P5.5 (scroll keyed by path only), EOY-P9.2 (project and bundle prefetch). Still ahead: P6, P7, P10 (parallel build), P13.
Wave 1 · feel is built (P2 forecast tense, P11 Appearance Device, P12 scrim/layer/tap tokens, P14 Drift revoke wording): `changes/extension-of-you/tasks.md`. Hygiene (P13), F9 and F11 are built (`feat/a19-hygiene`, section C of the tasks). Open: EOY-F10 (dialog forecasts, rail count at the answer); nine design cards still without a preview, the per-card "Not for", Moves and Phone lines, and the bundle resync (design-sync tool, [ready-for-human]). Second wave P5, P6, P7, P10; third P8, P9.

---

## 2. Operator-gated

- **A 2xx was being read as evidence of state.** `applied` has always meant
  Zitadel returned 2xx — an acknowledgement of RECEIPT — and every surface read
  it as proof the access existed. That is how a row could sit `applied` for a
  grant no call was ever made for. Fixed 2026-09-10: the drain reads Zitadel
  back after each accepted write and records `confirmed_at`, a separate fact
  from `applied`. An unobserved write is never a failure — Zitadel's read path
  is a projection over its eventstore and can legitimately lag a good write, so
  it stays applied and waits. Age at twenty minutes is what makes one a finding,
  surfaced on Home.

- **Auto-onboarding had never once succeeded, and said nothing.** Five real
  accounts between 4 Aug and 9 Sep each fired a `user_created` event, each
  reached `TriggerOnboarding`, and each recorded `failed · no welcome bundle
  configured`. `processUserCreated` returned nil regardless, so the webhook
  event said `completed` and Zitadel got a 200 and never retried. The one
  honest record was on no screen. Fixed 2026-09-10: real faults propagate and
  retry, a missing bundle is its own outcome rather than a defect, and a
  reconciler answers "who joined and got nothing" from state instead of from
  having heard an event. A welcome bundle has since been set (production,
  10 Nov 2026: one of two bundles is `is_welcome`).

- **A deactivated person kept every account Syndra manages.** Grants survive
  deactivation in Zitadel, so every mapped role survived with them and the
  downstream account stayed enabled — with its own credential, which goes on
  working. `processUserDeactivated` invalidated a cache and did nothing else;
  the cascade it was documented to trigger ran through the LLDAP bridge, which
  was deleted. Fixed 2026-09-10 in the resolver, where the directory's verdict
  is now a third cause of a disabled account. Only a POSITIVE report of
  inactive/locked/deleted disables anything: a failed lookup must never be able
  to disable the whole makerspace at once.

- **Webhooks were never dead, and twice I said they were.** `webhook_events`
  reads empty because the self-mutation guard drops Syndra's own changes before
  recording them — by design, to stop a feedback loop. Zero rows means "nobody
  changed anything out of band", not "the pipe is broken". Both times the
  conclusion came from an absence. The guard drops the loop risk and the
  legitimate housekeeping together, which is why the grant index could only
  ever mirror OTHER people's changes and why the claim cache was never
  invalidated for Syndra's own.


None of these are code. All need a live instance and a human.

- **~~Walk the whole bundle sequence on the live deployment~~ Done, 2026-09-09** (`bundle-lifecycle-repair` 5.3). Deployed to the dev box and walked end to end, through the API against real Postgres and then through a browser: creation refused without roles; v1 written with its roles and reporting zero unpublished changes (the `bundle_roles`/`bundle_version_roles` pair §4b listed as unproven); the publish rehearsal carrying a `plan_id` at last; `PLAN_REQUIRED` without a citation; `PLAN_REQUEST_MISMATCH` when the working copy moved under a live approval; holders repinned; a publish that leaves them behind applying with `apply: 0`; `NOTHING_TO_PUBLISH` on an empty draft; the move endpoint gated the same way; and the assign panel listing the published roles while naming the unpublished remainder. Test data removed afterwards, deployment back to its prior state.

  **It found four things no test here would have.** All of them live past a step no operator could reach, so making publishing appliable is what exposed them — a shadowed variable that made an applied move report nothing, a dialog naming the wrong version on the step that reports what happened, "Applied to 0 people." for an act that succeeded, and an empty-cohort sentence saying "role" on a bundle screen. Recorded as `bundle-lifecycle-repair` §7. The general lesson is the one this repo already has a commit title for: walking a sequence live finds what asserting its parts cannot.
- **~~Deploy `reconciliation-as-merge`~~ Done, 2026-08-19.** Four migrations (`000041`–`000044`) applied to the dev deployment at `2085e91`; `schema_migrations` reads `44 | not dirty`, database dumped to `/root/syndra/backups/pre-000044-*.sql.gz` first. Backend, UI and the TrueNAS add-on rebuilt — the add-on had to be, because `/subjects` now serves each account's state in entitlement vocabulary and without it every subject classifies as baseless. Target `callable`, eight operations, a live reconcile read the real NAS and concluded `bound 0 · queued 0 · current`, and the NAS is untouched.

  **~~What the deployment has NOT exercised: the classifier's own comparison.~~ Done, 2026-08-24.** An account was provisioned through the whole path against the real NAS (rehearse → apply → drain → `user.create`), then changed behind Syndra's back by removing it from its managed group. The sweep classified it `theirs_only` with `base`/`ours`/`theirs` correct, `adoptable: false`, the reason given, and the owning mapping named with its holder count. `keep_ours` recorded the decision and honestly reported `resolved: false` — the finding stays open until a reconciliation sees the target agree — and the next apply restored the group and cleared it. A plan approved before the restore was refused as `PLAN_STALE`, which is the fingerprint gate working. Everything created was removed afterwards and the NAS is byte-for-byte as it was.

- **Add-on shutdown drain** (`addon-shutdown-grace-period` 3.3) — stop the add-on with a mutation in flight and confirm the settle completes and the terminal status is written. The fix and its guard are in: `stop_grace_period: 30s` now exceeds the add-on's `shutdownTimeout`, and a test fails if that inverts. But everything asserted so far is *numbers*. Only this proves the drain actually survives a real stop, which it had not done for the whole life of the add-on — Docker's 10s default was cutting a 20s drain in half, invisibly, because a truncated drain and a clean stop look identical from outside.
- **~~One TrueNAS API key~~ Done, 2026-08-13.** The full chain is live against the real NAS: key minted on a dedicated user, `wss://` authenticated, version read (`TrueNAS-25.10.5`), all four health reads answering, and the real account inventory returned. The one thing it immediately broke is recorded as 7.4b — `system.version` returns a `TrueNAS-` prefix the recorded fixture never had, and the version gate silently refused every mutation on a supported release. What remains unproven is `audit.query` / `sharing.smb.query`: they belong to `activity.get`, which has no backend route yet, so those two roles are configured and untested. Previous entry:
- **A drain with a mutation actually in flight** (`addon-shutdown-grace-period` 3.3) — the stop itself is observed live: the drain runs, the process exits itself in ~1s against a 30s grace, exit 0, no SIGKILL. **The behaviour is now covered in process** (3.3a): the real server, routes, authenticator and lifecycle, with a target call that has not answered yet — `Shutdown` does not return while the handler is inside it, a second mutation mid-drain is refused, and the released one completes and writes its terminal record. Mutation-verified with `Close`, which abandons it. What is left is narrow and needs hardware: the same thing against a real NAS whose call is genuinely slow. The stub answers in milliseconds, so the window has to be manufactured — which is fine for asserting this side of the call and proves nothing about the NAS side.
- **~~Enable SMB auditing on the shares~~ Done, 2026-08-24** (`addon-platform` 34.12). Both shares now read `audit.enable: true`, `watch_list: []`, `ignore_list: ["builtin_guests"]` — unscoped, so every managed account is recorded. Syndra could not have done it and should not be able to: `sharing.smb.update` answers `EACCES` because the add-on's credential holds `SHARING_SMB_READ` and not write.

  **What it immediately broke is fixed** (`addon-platform` §35). The add-on read `audit.enable` alone, so a share scoped by a watch list to groups a member is not in would have been reported as watching them, and their empty activity report would have read as *did nothing* instead of *nobody was watching* — the one distinction that field exists to draw. It never actually misled anybody, and only because the operator left the watch list empty. The recorder was recording `audit` as `dict` and nothing inside it, which is why no guard could have caught it; it records one level down now.

- **A successful SMB connection** (`addon-platform` 34.13) — 691 audit rows over the retained week, every one `AUTHENTICATION`, with auditing on and scoped to nobody. So either nothing has connected since it was switched on — consistent with the 553 `NT_STATUS_NO_SUCH_USER` failures already recorded — or the release emits nothing else for these shares. One mount as a managed account settles it, and until it does the `share` field and every non-authentication event type stay unrecorded and unguarded.
- **A failing disk on the NAS** — one uncorrectable error on `sde`, standing since 2026-07-06. Surfaced on the target page now that `health.get` has a caller (34.8), which is how it was found. Not a Syndra problem; it is the first thing that surface was built to show.
- **~~The live deployment has no add-on at all~~ Done, 2026-08-26.** The public name reaches a reverse proxy that forwards to a separate application host; `/opt/syndra` there is now current `main` and carries the add-on. `ADDON_TARGETS=truenas`, `ADDON_TRUENAS_BASE_URL`, the `TRUENAS_*` block and `COMPOSE_PROFILES=truenas` are in its `.env` (backed up first); the NAS key is mounted from `secrets/truenas-addon/api.key` at 0640 root:65532 rather than passed in the environment, and the transport secret was minted by `truenas-addon-secret` on first start. The add-on read `TrueNAS-25.10.5` at startup, the backend registered it with a matching pinned key, `smoke-test-addon.sh truenas` passes legs 1 and 2, and a reconcile reported `bound=0 queued=0 unmanaged=2 halted=false`.

- **The production add-on is deployed, healthy, and has never been used.** Verified 2026-09-08 against the production application host: schema `45 | not dirty`, target registered with the pinned key matching, `TrueNAS-25.10.5` answering, the key's privilege set confirmed read-only apart from `ACCOUNT_WRITE`. What is empty is the content — `target_role_mappings` 0 rows, `target_account_bindings` 0 rows, and no non-`admin` role granted anywhere in the directory. So no member can be provisioned yet, and nothing is wrong: the add-on has no instruction to carry out. The step from here is not deployment but meaning — a group and share on the NAS, a role, a mapping, one person — written down as *Putting TrueNAS into day-to-day use* in `DEPLOY.md`.

  **And one coupling nothing enforces.** A member's mount instructions are
  built from the values their entitlements resolve to — group names on this
  target — and rendered as `smb://<share host>/<value>`
  (`ui/src/components/storage/MyStorage.tsx`, `ConnectionInstructions`). The
  string is therefore true only where a group's name is also a share's name.
  The deployment can satisfy that by naming them alike, and `DEPLOY.md` now
  says to; the honest fix is a share name of its own in the manifest, so the
  page stops inferring one object's name from another's.

  Two things to settle while doing it. **`TRUENAS_VERIFY_TLS=false`** on production, because `drive.makerspace.tools` is a direct DNS record and the NAS serves its own `CN=localhost` certificate: the API key is handed to whatever answers for that address. It is LAN-only and the risk is bounded, but the fix is a real certificate on the NAS rather than a permanent exception. And the add-on's **start-up version probe failed** on the last restart (`no route to host` — the NAS was still coming up), which is non-fatal by design since every call re-probes, but it means the last `[STARTUP]` line in the log says the opposite of the current state and should not be read as one.

  Two things worth carrying forward. First, **the production and dev deployments now point at the same NAS** (`drive.makerspace.tools`) — two backends reconciling one target, which is fine only while neither has anything bound. Second, the log anchor is empty on a fresh add-on (`the target reported no chain head`, non-fatal) and stays that way until the first mutation.

  **What it still has NOT exercised:** nothing is bound on the production target, so its classifier, findings and resolutions have not run against real state there. The dev deployment has done that (see above); production has not.
- **Actions v2 key lifecycle** — `make zitadel-actions-register`, then `make zitadel-actions-rotate-key`, verify the new key lands in both the response and `.action-signing-key` with the old one in `.action-signing-key.previous`; swap env var, restart, confirm `make zitadel-actions-verify` passes.
- **Actions v2 smoke** — `go run ./backend/cmd/api` + `scripts/smoke-test-action-v2.sh`, expect 200 with an `append_claims` array.
- **Live directory smoke** — confirm `[DIRECTORY] Source=zitadel` at startup; `/users`, `/projects`, `/bundles`, `/applications` show real Zitadel entities, not Rey/Bianca/Laser-Lab. Then the demo-mode regression: unset `ZITADEL_MACHINE_KEY_PATH`, restart, expect `[DIRECTORY] Source=demo`.
- **Application/metadata smoke** — `/applications` shows real app names per project typed `OIDC Client` / `API` / `SAML SP`; setting a user's `title` metadata in the Zitadel console reflects on `/users` within ~30s.
- **Event-trigger end-to-end** — live verification of the lifecycle event path.
- **Grant expiry smoke** — seed a grant with `expires_at=NOW()+'10s'`, confirm the row is removed, audit + intent rows written, and the `[SCHEDULER] Sweep complete duration=...` line appears.
- **Session name on a live login** (`PBD-33`) — sign in against the live Zitadel and confirm the shell header and the Today greeting render the operator's *name*, not their subject id. This was the defect `people-bulk-and-dashboard-depth` fixed, and it cannot be confirmed from a test: the demo/fixture path never had it, because those sessions always carry a name.
- **Bulk rehearsal against real data** (`PBD-34`) — run one `POST /grants/bulk` rehearsal over a real cohort and confirm each per-person verdict matches what that person's own screen says. The rehearsal is the only thing standing between a bulk remove and an unrecoverable surprise, so it is worth checking once against data nobody wrote as a fixture.
- **Build the target plane's redesign** (`design_handoff_syndra/target-plane/`). The commission came back on 2026-08-27: two boards, twenty figures (`T1`–`T5`, `S1`–`S15`), a prose reply and an inventory that verifies against them. `BUILD-NOTES.md` is the reconciliation and overrides the reply where they disagree.

  **The structural finding:** health and maintenance are one question — *not answering* while somebody is draining it for a credential rotation is a different fact from *not answering* at 04:00 — and the built page has them six panels apart. The redesign is a band (Syndra's reach, the target's own readings, the maintenance state) then three regions: waiting on a person, people and their access, what runs here. Panels 3 and 4 leave for a mapping screen that does not exist yet, so **nothing may be removed from the built page until it does**.

  **One drawn promise the backend refuses:** the decided-and-waiting row says deciding again replaces the queued work. `RecordMergeDecision` guards on `decision IS NULL` and fails closed, because the two resolutions it sits between are recreate-the-account and stop-managing-it. Invert the copy; do not relax the guard.

  Still open: what routes sit behind *apply it again* / *stop wanting it*; which index readings can co-occur; and that a member reads nothing when an operator sets read-only — `MyStorage` carries no lifecycle field, in neither backend nor UI.
- **Insights and extend-request live-DB tests have never run.** The Insights reads (trends, snapshots, usage, lens, includes) and extend requests are unit-tested only. With migrations through `000062` on a test database, run `insights_trends_live_test.go`, `insights_snapshots_live_test.go`, `usage_live_test.go`, `insights_lens_live_test.go`, `bundle_includes_live_test.go` and `requests_live_test.go` with `SYNDRA_TEST_DATABASE_URL` set. [ready-for-human] (`reconcile-build` 4.2.11)
- **Sign-in events are on (17 Oct 2026).** Zitadel sends `oidc_session.added` and `user.token.added` to the event webhook; Recent use fills in once #46 is deployed. (`reconcile-build` 4.2.12)
- **Obsidian-clarity UI checklists** (`OCR-S2-19`, `OCR-S3-10`) — per-route manual pass over empty / loading / error / dense / ultra-wide / narrow / keyboard / light-theme contrast. Browser-driven, can't be automated as specified.

---

## 3. Spec & docs debt

- **Copy follows the writing guide.** `openspec/changes/plain-language-copy/design.md` is the contract for every UI string; `plain-language.test.ts` checks the word list. Three open items live in its tasks.md §6: a person picker for adopting an account, filtering Zitadel grants by resolved name, and GiB vs GB.

**Fixed 2026-07-30:** `openspec/specs/` was empty — every spec lived as an unpromoted delta under `changes/*/specs/`, so OpenLore skipped its spec index entirely and `check_spec_drift` / `search_specs` / `orient`'s `specDomains` all returned nothing. Five changes are now archived and seven capabilities consolidated (`access-governance`, `automation-policies`, `backend-api-testing`, `contract-quality`, `operational-readiness`, `production-security-boundary`, `user-management`). Spec index builds: 46 sections.

**Still blocked — six changes are complete but cannot be archived.** They have no `specs/` directory at all, so there is no delta for `openspec archive` to merge. Their requirements were never written down anywhere:

| Change | Blocker |
|---|---|
| `advanced-role-crud` | no `specs/` |
| `codebase-audit-and-hardening` | no `specs/` |
| `live-webhook-listener` | no `specs/` |
| `provisioning-intents` | no `specs/` — **and now superseded**: the pipeline it describes is deleted. Archive it with a supersession note rather than authoring a spec for a subsystem that no longer exists. |
| `shadow-password-vault` | no `specs/` — **and now partly superseded**: the hash, the algorithm and the salt parameters are gone (migration 000034); existence and rotation metadata survive. |
| `zitadel-management-client` | no `specs/` |

Archiving them with `--skip-specs` would clear `changes/` but permanently lose the requirements — don't. Each needs spec deltas authored from the shipped code first (`## ADDED Requirements` + `### Requirement:` + `#### Scenario:`). `backend-owned-onboarding-and-security-boundary` had this exact problem and was fixed by reformatting its existing spec to delta headers; the other six need the content written, not just reformatted.

**Status conflicts to resolve.** `INDEX.md` marks these "In progress" but their `tasks.md` shows zero open tasks. One of the two is lying:

- `wave-1-production-trust-hardening`
- `wave-2-part-1-frontend-palette-finalization`
- `wave-2-part-2-backend-coherence`
- `wave-2-part-3-operational-polish`

**Stale roadmap entry.** `ROADMAP.md` Phase 5 lists **Welcome Bundle Configuration** as open, describing `GetWelcomeBundle` as convention-based name matching to be replaced. It shipped: migration `000012_welcome_bundle_flag`, `is_welcome` column, operator-gated `PUT /api/v1/bundles/{id}/welcome`, UI on the bundles page. Tick it.

**Do not archive `syndra-core-architecture`.** Its `tasks.md` is empty, so it looks archivable, but it's the living architecture and roadmap hub — `CLAUDE.md` links directly into it and Phases 5–6 are still open.

---

## 4. Tooling debt

**OpenLore parses `.tsx` with the wrong grammar.** 94 of 94 `.tsx` files degrade with 5558 error regions; 0 of 46 `.ts` files degrade. Every symbol and call edge in the UI layer is a **lower bound** — this is why `orient` reports `fanIn: 0` on functions that demonstrably have callers, and why any dead-code claim about `ui/` needs a grep to confirm.

Located contributor: `getTSParser()` hardcodes `tsModule.default.typescript` and never selects `.tsx`, though `tree-sitter-typescript` exports both grammars (`dist/core/analyzer/call-graph.js:134`, openlore 2.1.7).

Patching that line is a measurable but **partial** win: function count 2743 → 2872, plus 24 more files with extracted bodies. `parse-health` still reports 94/5558, so the grammar is not the whole cause — the rest needs upstream triage.

**The patch is deliberately not applied.** It only ever lived in a package-manager cache, so it evaporates on any cache clear or version bump — an index that silently loses 129 functions when the cache rotates is worse than one that's consistently a lower bound. The current index is stock-parser output (2743 functions). File the upstream issue against openlore 2.1.7 with the line reference above; re-measure when it lands.

Everything else is healthy: index tracks HEAD, embeddings are local-semantic (`Xenova/all-MiniLM-L6-v2`, on-device, no API key), spec index builds (46 sections), MCP runs under `bunx` pinned to `openlore@2.1.7`.

> Runner note: the toolchain is `bunx`, not `npx` (`.mcp.json`, `.claude/settings.json`). Version is pinned because unpinned `bunx openlore` resolved to a stale 2.1.6 while `npx` fetched 2.1.7 — pin both or they drift apart.

**Design System publishing (5 Nov 2026).** This repo's Claude Code session owns BRIDGE steps 2–3 (publish the Syndra Design System artifact, refresh the canvas copy), each after the owner's OK in that session. Today's converter is `ui/.design-sync/ds-artifact/ds_merge.py`. When a Claude Code release lets `/design-sync` target a Design System artifact (2.1.316's only pushes to standalone claude.ai/design), or the `design-system-from-code` skill ships, run it once beside `ds_merge.py`, compare the published files, then retire `ds-artifact/`.

**Trotec Ruby (laser), later.** Feasible as a second add-on (account provisioning by role, disable on revoke, self-service password); not as SSO, which Ruby lacks. Assessment, the five read-only checks (done 5 Nov) and the build slice: `docs/research/2026-11-05-trotec-ruby.md`. Owner first creates a dedicated Ruby admin account for Syndra. `ready-for-agent` once prioritised

**Standalone claude.ai/design closes 14 Dec 2026.** Checked 5 Nov: nothing in `ui/.design-sync` or `ui/.ds-sync` makes a network call or uploads there. The only mentions are code comments and `config.json`'s `projectId` (`7133b076-…`, an identity field the scripts never send anywhere); the `--remote` anchor is a local copy of `ds-bundle/_ds_sync.json`. Nothing to stop. Whether to delete the old Claude Design project, and whether to drop `projectId`, is the owner's call. `needs-triage`

---

## 4a. Add-on platform — complete but for one observation

`changes/addon-platform` is done bar **34.13**, which is not code: it needs a
successful SMB connection nothing in this repo can make happen. Every other row
is ticked, including the four handover screens this section used to list as
owed. (It said "three rows unticked" and "each has a backend endpoint and no
screen"; both were true when written and neither is now. The entry below is what the section looked like
before, kept because the reasoning about §13/§17 is still the thing to read
first.) The backend's IAM half, the TrueNAS add-on,
the dispatcher joining them, the lifecycle trigger that fires it, the unmanaged
inventory, provisional plans, the mutation-log anchor, and the retirement of the
LLDAP bridge are all in and green. What remains is a **visual pass on three
screens**, handed to the design agent with
[`HANDOVER-UI.md`](changes/addon-platform/HANDOVER-UI.md).

**Start at the header of [`tasks.md`](changes/addon-platform/tasks.md), then §13
and §17.** The header names the pattern behind nearly every defect on the branch
— two internally-consistent definitions of one thing — and says which rows are
still open and why. §13 and §17 record the same
class of defect, found twice: the add-on had never spoken to a real NAS (§13),
and the backend and the add-on had never spoken to each other (§17) — the
backend's envelopes carried fields the add-on's strict decoders never declared,
so every real `/apply` and `/operations/*` call would have been answered 400.
Neither suite could see it, because each was written against its own fake and
the two fakes agreed with each other. The contract is an artifact now
(`addons/contract/*.json`), asserted from both ends.

**~~What the handover covers, and nothing else does yet.~~ All four are built**
— `ConvergeEntitlements.tsx`, `MappingManagement.tsx`, `DormantAccounts.tsx`
and the allowance surfaces. Listed as they were scoped:

1. **Entitlement plan-then-apply UI** (9.3–9.6) — `POST /targets/{t}/entitlements/rehearse` and `.../apply`. The apply carries the plan id, never the original submission.
2. **Mapping management with version history** (9.7–9.8) — `rehearse-edit`, `rehearse-delete`, and `PATCH`/`DELETE` citing a plan id. The blast-radius acknowledgement is enforced by the backend; the UI has to show the number.
3. **Dormant-account housekeeping** (9.11–9.12) — the only one that also needs a listing endpoint.
4. **Allowance authoring and review-date surfacing** (9.22, 9.25).
5. **Connection instructions** (10.8) — the account name is already on the member page; the mount instructions are not.
6. **A button for the revocation composition** (6.17) — **built.** `TakeAwayDialog`, reached from `PeopleOnTarget`, calls `POST /targets/{t}/users/{id}/revoke-access` through `useRevokeTargetAccess`. Its copy is fixed by the backend and shown verbatim: this target cannot end a session. The line above described it as having no caller, which stopped being true and was not corrected here.

**It has now run end to end — against a stand-in, not a NAS.** The dev LXC ran
the whole platform: migrations 25→34 against a clone of the live database, both
binaries in their own containers over mutual TLS, and a stand-in middleware
speaking TrueNAS's JSON-RPC on the far end. Rehearse → apply → drain creates the
account under the name the plan promised; a replayed plan is refused; a
provisional plan issued against the add-on's mirror is refused at dispatch as
`PLAN_STALE` when the subject has moved; the mutation log deleted is detected.
**Start at the header of `changes/addon-platform/tasks.md`, then §13 and §17.**
§19 records the fourteen defects the first deployment found, seven of which
every test in both suites passed straight through.
§23–§31 record a full audit of the branch afterwards, and the header of that
file is the part to read first: **the recurring defect is two
internally-consistent definitions of one thing** — two fakes agreeing with each
other, `btrim` against `TrimSpace`, the proxy allowlist against the router, a
comment against the code beside it. Each side correct, tested, agreeing with
itself. Look wherever two things have to agree and nothing makes them.

**Partly operator-gated still, and §2 above has moved ahead of this
paragraph.** The full chain HAS touched the real NAS since 2026-08-13 — key
minted, `wss://` authenticated, version read, health reads answering, real
inventory returned — and this paragraph predates that. What remains untouched
is narrower: What that leaves untested is TrueNAS's own behaviour
rather than Syndra's: the filter syntax `user.query` actually accepts, what
`user.update` does with a `groups` list, the auth rate limiter and its ten-minute
lockout, and whether `builtin` is on every supported major. Point `TRUENAS_URL`
at the real one, run the same sequence, and read the mutation log afterwards.
The bring-up is now written down — DEPLOY.md step 5a for the proxy and
"Bringing up the TrueNAS add-on" for the NAS identity, the transport secret
(minted by the deployment itself — `truenas-addon-secret` in the compose file)
and the start order, which is now two `.env` lines and `docker compose up -d`.

**The transport under that bring-up changed after it was written.** The
certificate ceremony is gone: one secret per target, both keys derived from it
at both ends (`addon-transport-derived-keys`). Sequencing was meant to be the
other way round — the live bring-up first, so a NAS-side failure and a
transport-side failure could never be diagnosed together — and it was not, so
the first real bring-up carries a transport that has never handshaked outside a
test. Worth knowing while reading the failure, not a reason to redo it.

**`activity.get` now has a caller.** It was implemented by the add-on and
declared by the backend from the day the platform landed, and no route ever
dispatched it — which is why `audit.query` and `sharing.smb.query` sat
configured and unexercised. `GET /targets/{t}/activity` reaches it and the
person's Activity tab renders it beside Syndra's own feed, deliberately as a
second card (`addon-platform` §33). Whether the real NAS answers those two
methods as the fixture says is now a question somebody can ask from a screen.

**One of those questions is answered, and the answer contradicts what the branch
said.** The API key's permission set does cover `user.create`/`user.update`
without FULL_ADMIN — `ACCOUNT_WRITE` is enough — but the same role is what
`user.delete` requires, and TrueNAS publishes no narrower one. So the standing
key **can** delete an account, which `nas.go`, `.env.example` and the design all
denied. The injected purge key is an audit and blast-radius separation, not the
capability separation claimed. Corrected in place; recorded as
[`addon-platform` §32](changes/addon-platform/tasks.md) — including the design's
own account of the purge key (`design.md` line 224), which this entry used to
list as the one copy still unreworded and which now carries the correction.

**And the deployment manifest was carrying the branch's recurring defect.**
Four variables the add-on reads were passed by no Compose service, so no
deployment could set them — `TRUENAS_SHARE_HOST` worst of the four, because
unset it makes the manifest omit its connection block exactly as designed, so
the member page dropped its mount instructions and nothing reported a fault.
Wired, and guarded by a test that reads the add-on's own source against the
Compose service block (§32.3).

## 4b. Test infrastructure debt

- **~~`internal/db` has no live-database harness.~~ Half done, 2026-09-09.** The harness exists (`livedb_test.go`): it skips unless `SYNDRA_TEST_DATABASE_URL` is set, migrates that database and truncates between cases, so `go test ./...` stays green without a Postgres. It was written because the withdrawal rule decides whether a revoke is owed, and a source-level guard proves only that something is called — the seven cases in `withdraw_live_test.go` are mutation-checked against a real database. What is still owed is the list below: nothing yet uses it for the INTERLEAVINGS, which is what the original entry was about. Run it against a throwaway database — a scratch one on the development LXC's own Postgres does the job.

  Previous entry:  Every assertion in that package is a migration-coherence or SQL-text guard, so anything that only manifests as an interleaving of two transactions is asserted structurally rather than executed. Three review findings in a row bottomed out here: apply-vs-deregistration, enqueue-vs-deregistration, and disable-during-dispatch. The fixes are in and guarded by source-level checks; what is missing is a test that actually runs them.

  `golang-migrate` is already a dependency, so the harness is small: connect to a `SYNDRA_TEST_DATABASE_URL`, migrate up once, skip every live test when the variable is unset so `go test ./...` stays green without a database. What it needs is a throwaway Postgres — there is none on the development machine (no Docker, no `psql`), which is why this is debt rather than done.

  Also blocked on it: the live-row half of 2.18 (a plan persists and expires), 2.20 (a fingerprint mismatch mutates nothing), 2.22 (scan plan rows for a submitted secret), 1.11's real interleavings, and 1.21/2.46's — a concurrent apply for one subject genuinely serializing, the settled state equalling the higher version, and a grant overtaken by a later revoke actually terminating `superseded` rather than being asserted to.

### Duplicated-judgement audit — 2026-09-09

After the drift incident, a full sweep for the shape that caused it: two pieces
of code answering the same semantic question, written separately, one of them
never taught about a new source. Five were fixed in `bundle-lifecycle-repair`
(see §7–9 there). What that audit found and left:

- ~~**Untraced rule propagation is worse than "untraced".**~~ Resolved 5 Nov 2026
  (rules-on-the-pipeline: one closure, enqueued). What the audit found:
  `zitadel.EnforceMappingRules` is single-hop where `collectUserRoles` is a
  fixpoint, so on a chain `A→B→C` it grants B and never C — while the compiled
  token carries C. The token and Zitadel disagree, and the drift sweep does not
  conclude absence for rule-derived roles, so nothing raises it. Fixing the
  trace and fixing the arity are the same change: enqueue the closure delta
  rather than walking rules by hand.

- **Three closures over "what does this user effectively hold", and one of them
  fails open.** `collectUserRoles` (views), `userBaseHoldings`+`effectiveClosure`
  (cascade) and `CompileUserCache` (cache) agree on rules (all fixpoint) and on
  bundles (all through the pinned version). Two real divergences remain:
  *queued revocations* are subtracted by the cascade and by neither of the other
  two, so mid-revocation the cascade says gone, `UserExpectsRole` says expected
  and the token still carries it. ~~and `cache/deps.go`'s `bundleRolesFor` LOGS
  AND RETURNS NIL on a read error~~ **Fixed 2026-09-18:** `bundleRolesFor`
  returns the error and `CompileUserCache` fails the compile, like its two
  neighbours. A blip no longer mints a token missing the person's bundle roles
  (`TestCompileUserCache_AnUnreadableBundleIsNotAnEmptyOne`, mutation-checked).

- **"Who holds this role" has ~~three~~ two implementations that disagree by
  design.** ~~`GetEffectiveUserCounts` (no rules),~~ (gone — the holder counts
  now come from `RoleHolderFacts`, one snapshot), `MappingHolders` (rules, one
  hop), `collectUserRoles` (fixpoint). `roles.go` names the gap honestly, but the
  number feeds the rule editor's "Nobody holds the first role yet, so saving
  changes nothing today" — printed above a Save that reaches the rule-derived
  cohort. The role-members page and the role-catalog count will show different
  numbers for the same role.

- **Four hand-written copies of the allowance in-force predicate**
  (`db/allowances.go`) agree character-for-character today. Pure latent trap:
  add a column and the enforcement read and the screen read start disagreeing
  about whether a suspension is active. `unconfirmedRevocationPredicate` shows
  the right shape — a named `const` both readers share.

- **~~Two `fetchAllZitadelGrants`~~ (sweep and reconciliation) with
  independently declared page sizes and caps, each commented as mirroring the
  other.
  Resolved, 2026-09-11.** (`one-truth-many-checks`, "The last two readers"):
  both loops are deleted. The drift sweep reads
  `db.LatestOrgObservation`/`db.AllObservedGrants`; reconciliation's handler
  calls `observe.Org` and reads the store back. One paged listing (the
  observer's) instead of three.

Deliberately NOT consolidated: the five outbox direction predicates
(`revoke OR withdraws_only`, `revoke, replace OR withdraws_only`, and three
more). They look duplicated and are not — each answers a different question and
states its reason. Left alone on purpose.

- **~~The person page reports bundle access before it has been delivered.~~
  Done, 2026-09-09.** The marker exists and it is per SOURCE, not per role: a
  role delivered directly and queued by a bundle is one the person genuinely
  has. Fed from the outbox, which holds a row exactly while Syndra still owes
  the change — no new bookkeeping, and no dependence on the six-hour drift
  sweep, which is far too old to date a grant made a minute ago.

  The report also turned up the larger half. Removing an assignment whose
  grants had never been sent QUEUED THEIR OPPOSITE: three adds and three
  revokes for the same three roles, netting to nothing, with three phantom
  entries under Unfinished revocations describing access nobody ever received.
  A revoke now cancels the undelivered delivery it answers instead — see
  `changes/undelivered-is-not-delivered`.

- **Disabled controls that still give no reason.** `Button` renders a visible
  `reason` under a blocked control and `Button.tsx` states the rule, but nothing
  enforces it. A sweep on 2026-09-09 fixed the four where an operator gets
  genuinely stuck — the maintenance-state buttons on a target (blocked by an
  unmarked Reason field, *during an incident*), `HoldDialog`,
  `GrantDirectAccess` (the "until a date" preset silently requires a date) and
  `TakeAwayDialog`. Still silent, in rough order of how stuck they leave you:

  - `TargetOverview.tsx:1068` "Record the owner" and `:1155` "Accept this log
    and start over" — both also require their free-text note on top of the
    typed confirmation, and only the typing ceremony explains itself
  - `policies/page.tsx:572` "Check rule" — greyed while the footer says "Check
    the rule before you can save it", so the instruction points at a dead control
  - `TokenFormatEditor.tsx:418` "Save token format" — also needs a claim name
  - `UnexplainedAccess.tsx:500` "Adopt" (dead for service accounts),
    `zitadel/projects/page.tsx:253` (role key immutable while editing, unstated),
    `audit/page.tsx:106` (export on an empty table)

  A `repoguard`-style check is plausible but not obvious: plenty of disabled
  states are self-evident from the control's own label ("No changes", "On",
  "Already active"), so a blanket rule would be mostly false positives.

- **Carrying a `reason` remounts the button.** `Button` wraps itself in a
  `<span>` to render the reason beneath, so a control whose reason clears goes
  from wrapped to bare and React replaces the DOM node — losing focus for
  anyone who tabbed to it before filling the field in. Pre-existing and shipped
  (`RenameBundleDialog` has toggled `reason` since the touch work); it surfaced
  as two tests holding a stale node. Fixing it means either always wrapping,
  which shifts layout wherever buttons sit in a flex row, or rendering the
  reason as a sibling the caller places. Not worth doing under a deploy.

- **`ui/` has no typecheck in its gate.** `bun run build` typechecks the app and
  skips `src/**/__tests__`, and `tsc --noEmit -p tsconfig.json` currently fails
  there with real errors: two fixtures missing required fields (`holds_due` on
  `Indicators`, `unpublished_changes` on `MappingHistory`), and several
  `downlevelIteration` complaints from the shared `tsconfig` target. None are
  caused by a recent change — they accumulated because nothing runs that
  command. Small to fix; worth doing alongside adding it to the gate, since
  otherwise it re-accumulates.

## 4c. Owed operator surfaces

- **~~Accepted-but-unconfirmed writes have no dashboard.~~ Built, 2026-09-10.** `db.AppliedButUnobserved` (migration 000047, `one-truth-many-checks`) already recorded the gap between a write Zitadel accepted and a read that has since observed it; nothing surfaced it. It is now in the governance summary (`UnconfirmedWrites`, threshold 20 minutes — long enough that Zitadel's own read-projection lag never pages anybody, short enough that no surface can call a write "in force" on an hour-old acknowledgement) and on the home queue, counted toward the "nothing needs you" decision the same way `unreconciled_targets` is above. Deliberately not folded into `pending_propagation`: that block means "not sent yet", this means "sent, accepted, and not yet seen land" — opposite ends of the write path. Each row's next move is the person's own page rather than a resend, since there is nothing left to resend.

- **~~The unreconciled-target record has no dashboard.~~ Built.** It is in the governance summary and on the home queue, and it counts toward the "nothing needs you" decision — which was the point, since an unread target produces no findings and a blind week otherwise renders exactly like a quiet one (`addon-platform` 1.14a). The note below is the state before that.

  <details><summary>Previous entry</summary> `target_reconciliation` (migration 000026, change `addon-platform` 1.14) records when Syndra last saw each target for itself and since when it has not. The on-demand sweep returns it on `DriftResult`, so [Reconcile now] shows it; the scheduled sweep writes it and nothing reads it back. `db.GetUnreconciledTargets` exists for that consumer and currently has none.

  This mattered most in exactly the case it was built for: a nightly sweep that has been unable to reach a target for a week looks, on every surface an operator actually opens, like a week with no drift. The natural home is the governance summary beside the drift count — which needs `TargetReconciliation` moved to `internal/models` first, since `models` must not import `db`. Deliberately not done inline with 1.14: a backend field with no rendering is not "saying so" to anybody, and inventing the callout unprompted is a design decision the IA change owns (`basic-advanced-ia`).
  </details>

- **~~The log-integrity finding reaches one surface, and should reach the summary.~~ Closed by deletion, deliberately.** `db.ListCompromisedLogs` no longer exists: it extended `anchorSelect`, whose `WHERE ($1 = '' OR target = $1)` needs an argument, and passed none — so pgx refused every call it was ever given. Having no caller is what hid that. The finding still reaches the operator on the target's own health card, which is where they act on it, and the listing comes back when a surface wants it, with a test. The note below is the state before that.

  <details><summary>Previous entry</summary> `addon_log_anchors` (migration 000033) records where each add-on's mutation-log head was and refuses to move past a truncation or a rewrite. `GET /api/v1/targets/{target}/health` now carries the finding (§19.6), so an operator who opens that target sees it — but `db.ListCompromisedLogs` still has no consumer, so nothing tells them to open it. The governance summary is the home, beside the drift count and the unreconciled-target record above; all three are the same missing callout.

  </details>

- **~~A target whose first manifest read fails stays uncallable for a quarter of an hour.~~ Closed.** `ResolveOperation` makes one on-demand capability read when the manifest is missing — single-flighted per target, rate-limited by its own cooldown, and reached only from the missing-manifest path (`addon-transport-derived-keys` 11.7). Compose ordering was considered and rejected: the add-on is profile-gated, so a `depends_on` fails `docker compose up` on every deployment that runs no NAS. The note below is the state before that.

  <details><summary>Previous entry</summary> `cmd/api/main.go` calls `addons.RefreshAll` once at start-up and then on a `periodic.Runner` tick; a target whose add-on was still starting during that first pass has no accepted manifest, and every operation on it is refused with `ErrNoManifest` (`internal/addons/registry.go:90`) until the next tick. Met on the dev deployment: `docker compose up -d` raced the add-on's start, and `POST /targets/truenas/bindings/{subject}/release` answered `502 addon: no accepted manifest for this target: truenas` while the add-on was up, healthy and answering `/capabilities`. A `docker compose restart backend` cleared it.

  Availability rather than correctness — nothing is written, and the refusal is honest about what the backend knows. What makes it worth fixing is that the failure is invisible from the target's own side: the add-on is running, its health is green, and the operator surface says `callable: false` with a `last_error` from a read minutes old, so the machine an operator inspects is the one that is fine.

  The fix is a bounded refresh-and-retry on `ErrNoManifest` in the dispatch path, single-flighted per target so a burst of refused calls produces ONE capability read rather than one each — the retry must not become the thing that keeps a starting add-on down. Retried once, never in a loop: a target that genuinely has no manifest must still refuse quickly. Complemented by Compose ordering, which narrows the window rather than closing it — `depends_on` cannot promise the add-on has served a manifest by the time the backend asks, and a fix that relies on ordering alone reappears the first time a restart takes longer than expected.
  </details>

## 4d. Production walk as a fresh operator — 2026-09-11

Walked every operator view on production as a throwaway admin (`testuser`),
Basic and Advanced, desktop and 400px, and drove a bundle give → send →
read-back on that account. Everything found is fixed under
[`one-truth-many-checks`](changes/one-truth-many-checks/tasks.md) §4 ("Holding
is observed"). What is still open, and whose it is:

- ~~**Owner decision — welcome bundle.**~~ Done: the owner flagged one under
  Bundles → "Default for new members" (production, checked 10 Nov 2026).
- **Owner decision — TrueNAS objects.** Group, dataset and share (one name for
  all three keeps the member mount line true), the role key, and the Zitadel
  project that carries it. Syndra's key is `ACCOUNT_WRITE` only; the objects
  must exist on the NAS before the first mapping validates.
- ~~**Member landing still lists Syndra's decision, then marks it.**~~
  **Done 2026-09-18.** `UserAccessView` now carries `observed_role_count` and
  the basis, and each `ProjectAccessView` carries `observed_role_keys` — one
  response, one read, from `observedRolesByProject`. The headline counts what
  Zitadel holds rather than summing `effective_role_keys` (which put "two
  permissions" above two rows both saying the role had not arrived), and a
  project the person holds that no record explains now appears on their own
  page instead of being visible only to an operator. `MemberAccess` dropped its
  second call to `useUpstreamUserGrants`.
  **Still open here:** `PersonAccess` (the operator's view of the same person)
  keeps its own `useUpstreamUserGrants` call for grant ids and grantor names,
  which `UserAccessView` does not carry. Same store, second request — worth
  folding when that component is next touched.
- **Screens walked 2026-09-19, six faults fixed.** One event renderer for
  Lately and the Audit page (`components/audit/EventLine.tsx`) — `target_id` is
  a person on most actions and a bundle on a bundle edit, and only the audit
  page dispatched on that, so the same row read "Community · Basic" on one
  screen and "Unknown account 9e93893d-…" on the other. The thing acted on is
  named inside the sentence now, not appended after a dash. A person's project
  card states the read once (heading = evidence, row = verdict) instead of
  repeating "In Zitadel · read 22:51" on every line. Access Zitadel holds that
  no record explains is named on the holder's own page instead of rendering as
  "0 roles". Drift filters moved into the URL (`lib/drift-filters.ts`) and grew
  person, role, age and origin. Home's greeting wraps, its headline lost the
  word that made it read oddly, and its onboarding card stopped counting a
  missing default bundle as a person. One date dialect across all four screens.
- **Filters behind one button; the glossary popover escapes its card.** Six
  controls along the Drift header wrapped into five stacked full-width rows and
  pushed the queue below the fold — they are one panel now
  (`components/ui/FilterPanel.tsx`), behind a button carrying the active count,
  with tabs above it. And `Term`'s definition portals to the body: every Card is
  `overflow-hidden`, so a popover inside one was sliced off at the card's edge.
  Both reusable, so the next screen that needs either gets it right by default.
- **App-wide consistency sweep, 2026-09-20.** A caught error's own `message`
  was rendered straight to the page in six components — a status line or a
  decoder complaint in front of somebody giving a person access, which §8 of
  the copy guide forbids. All six route through `describeFailure` now, and
  `plain-language.test.ts` guards the shape with the one argued exception
  (`MergeFindings`) named. Also: "holder" as a noun (banned by the guide) on
  two screens; the People page counting its own rows as "accounts"; "Nothing
  here." as an empty title; a page with no gap between its header and its
  content; a heading hand-reimplementing `type-section-title`; a card title
  written as a raw 22px so it alone did not scale; and eleven near-duplicate
  ink opacities (`/[.82]`, `/[.78]`, `/[.74]`, `/[.66]`, three of them within
  4% of each other) collapsed onto the plain scale.
- **Test account.** `testuser` (Syndra admin, the throwaway account)
  held the Ops Admin bundle and a 30-day direct grant during the walk; both were revoked and read back as gone. Remove the account when the
  walk is over. Its password was rotated on first login (Zitadel forced it).

## 5. Declined / deliberately kept

Don't re-litigate these without new information.

- **OE15** — `golang-migrate` kept. Its dirty-state guard on mid-migration failure is worth the one dependency; a stdlib runner would drop that recovery.
- **OE21** — `sortedKeys` → `slices.Sorted(maps.Keys(…))` declined. `sortedKeys` returns a non-nil empty slice, `slices.Sorted` returns `nil`, and `zitadelByPair[k]` is allocated before its `RoleKeys` loop — so a Zitadel grant with zero roles would flip `"role_keys": []` to `null` in the reconciliation response. Six lines is not worth a JSON contract change.

### A-20 second pass, P12 Insights to the rules (built 5 Nov 2026)

On `feat/a20-p12-insights` ([`changes/second-pass`](changes/second-pass/tasks.md) P12): five chip seats with a hollow count, receded (not dashed) unused nodes, Notice-toned warn/danger answers, StatusDot everywhere, "Back to the map" / "Keep this answer", Trends freshness and a distinct failed read, and the phone's plain node list under the answer. Open: the Timeline track is still hand-drawn [needs-triage]; Drift and Expiring all-clear lines (sweep L4) not re-checked [needs-triage].
