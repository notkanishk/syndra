# What Syndra does

Syndra's functions, and the changes that build each one. The tracker's **Map**
tab reads this file and draws a tree from it: function, then change, then the
change's sections, then its tickets. It shows what work is left, and where.

Each `- ` line names one change by its folder under `openspec/changes/` (archive
included). A change belongs to exactly one function. A change listed nowhere
shows under **Not yet filed**, and a line that names no change shows there as
an error. So a new change is filed by adding one line here.

What may be built at all is decided in `docs/adr/009-what-syndra-is.md`: the
console, the dashboard, the access core, the member module, the notify module, or an add-on.

## People and access

Who holds which role, and how they get it and lose it: roles, bundles,
requests, end dates and automatic rules.

- advanced-role-crud
- bundle-lifecycle-repair
- bundle-versioning
- grant-expiration-scheduler
- member-tiers
- people-bulk-and-dashboard-depth
- rules-on-the-pipeline

## Tokens and claims

What an app reads about a person when they sign in: the claims in the token,
shaped once and delivered by Zitadel Actions v2.

- action-key-autorotation
- claims-delivery-integrity
- claims-shaping
- role-mapping-query-shape
- zitadel-actions-v2-deployment

## Zitadel and sign-in

Zitadel as the source of people, projects and roles, read live; its events;
signing in to Syndra; the extra passwords for Samba and Wi-Fi.

- 2026-07-29-backend-owned-onboarding-and-security-boundary
- 2026-07-29-zitadel-diagnostic-ui
- live-directory-identity-completeness
- live-webhook-listener
- live-zitadel-data-source
- login-doorway
- onboarding-failure-is-not-silent
- shadow-password-vault
- zitadel-event-trigger-propagation
- zitadel-management-client

## Keeping Syndra and Zitadel in agreement

Drift: a change made in Zitadel and not through Syndra is found, explained and
decided, never silently trusted.

- 2026-07-29-wave-2-part-4-zitadel-state-projection-and-drift-control
- one-truth-many-checks
- reconciliation-as-merge

## Connected systems

Carrying access into the systems people use: the add-on contract, the TrueNAS
add-on and its storage, the LDAP sync, and the outbox that delivers each change.

- addon-contract
- addon-platform
- addon-shutdown-grace-period
- addon-transport-derived-keys
- apply-reads-back-what-it-wrote
- connected-systems-index
- person-storage-and-sign-ins
- provisioning-intents
- sync-service
- truenas-reconcile
- unconfirmed-and-self-settling
- undelivered-is-not-delivered

## The interface

The screens, words and feel: Basic and Advanced views, the design system,
copy, motion, the phone, and the design reviews built from the boards.

- alphabetical-names
- basic-advanced-ia
- character-and-soul
- dashboard-ux-elevation
- extension-of-you
- ia-screen-completion
- landing-label-and-member-trim
- live-only-production-ui
- mobile-touch-view
- obsidian-clarity-redesign
- one-control-surface
- operator-runbook-surfaces
- plain-language-copy
- reconcile-build
- refinement-sweep
- second-pass
- ui-capability-gap-closure
- violet-and-motion
- wave-2-part-1-frontend-palette-finalization
- 2026-07-29-wave-3-frontend-remainder-and-consolidation

## Code health and security

One answer in one place, audits and their fixes, invariants held by tests.

- 2026-07-29-contract-hardening-and-test-foundation
- architecture-deepening
- audit-2026-10
- backend-invariants-guarded
- codebase-audit-and-hardening
- july-2026-audit-remediation
- one-path
- syndra-core-architecture
- wave-1-production-trust-hardening
- wave-2-part-2-backend-coherence

## Running it

Deploying, production and staging, time zones, rate limits, the public repo.

- bun-native-migration
- one-time-zone
- production-environment-and-rename
- public-repository-readiness
- rate-limits
- wave-2-part-3-operational-polish
