import type { QueryClient, QueryKey } from "@tanstack/react-query";

import { NAME_BUNDLES_KEY, NAME_CATALOG_KEY } from "./useNameCatalog";

/**
 * The ONE place a write learns which reads it made stale.
 *
 * Every mutation hook calls `invalidateAfter(qc, kind, scope)` and nothing
 * else; no hook names a query key to invalidate. Before this each hook listed
 * its own, and they disagreed: approving a request missed People and Pending
 * changes, draining missed People, and two hooks for the same kind of change
 * covered different sets. `invalidationMap.test.tsx` fails a mutation that
 * does not call this; the lint rule in `ui/eslint.config.mjs` fails a raw
 * `invalidateQueries` anywhere else.
 *
 * The rail's counts are `["governance", "indicators"]`, so any write that can
 * move a count includes `["governance"]` (see RAIL_KINDS in the test).
 */
export type WriteKind =
  /** Who holds what changed: a grant, a hold, a revoke, a decision, a publish, a rule, a mapping. */
  | "access"
  /** A bundle's own definition: create, roles, includes, welcome, discard. Reaches nobody. */
  | "bundle"
  /** A bundle's name: the bundle reads and the name resolver's copy. */
  | "bundleRename"
  /** A request was filed or withdrawn. */
  | "request"
  /** A drift finding was triaged. */
  | "drift"
  /** Roles: create, or set which wait. */
  | "role"
  /** A service-account mark. */
  | "serviceAccount"
  /** An expiry was acknowledged or the acknowledgement cleared. */
  | "expiryNote"
  /** A claim shape, its profile, or a debug session. */
  | "claimShape"
  /** The signing key rotated. */
  | "signingKey"
  /** A target's own state: settings, lifecycle, project, findings, bindings. */
  | "target"
  /** A member's own storage credential. */
  | "storageCredential"
  /** A member confirmed a physical action: what they hold and what is unsettled changed. */
  | "memberAction"
  /** Term dates. */
  | "terms"
  /** The welcome-claims switch. */
  | "welcomeClaims"
  /** Changes Syndra gave up on were marked seen: Home and the rail stop raising them. */
  | "retriesSeen"
  /**
   * Zitadel was read again for a person (the person page's look-again): what
   * Syndra observed moved, so every standing and observed count may have.
   */
  | "observed"
  /** A write on the Zitadel screen settled (even unknown): every reader of Zitadel's records re-reads. */
  | "upstream"
  /** Zitadel answered again after it was down: every read asks again. */
  | "reconnected";

export interface WriteScope {
  target?: string;
  appId?: string;
  /** The one person a write is about, when it is about one ("observed"). */
  user?: string;
  /** Keys only the calling hook knows (its own list or a local constant). */
  extra?: readonly QueryKey[];
}

const GOVERNANCE: QueryKey = ["governance"];

const ACCESS: readonly QueryKey[] = [
  ["users"],
  ["bundles"],
  ["roles"],
  ["review"],
  ["me", "targets"],
  ["requests"],
  ["propagations"],
  ["targets"],
  // Every access change is in the log, and Home's "New people without a bundle"
  // reads operations.
  ["audit"],
  ["operations"],
  GOVERNANCE,
];

/** Pure: the keys a write of this kind makes stale. Exported for the test. */
export function keysFor(kind: WriteKind, scope: WriteScope = {}): QueryKey[] {
  const { target, appId, user } = scope;
  const keys: QueryKey[] = (() => {
    switch (kind) {
      case "access":
        return [...ACCESS];
      case "bundle":
        return [["bundles"]];
      case "bundleRename":
        return [["bundles"], NAME_BUNDLES_KEY];
      case "request":
        return [["requests"], GOVERNANCE];
      case "drift":
        // A revoke queues a removal, and an adopt can queue what a rule gives.
        return [["drift"], ["users"], ["propagations"], GOVERNANCE];
      case "role":
        return [["roles"], ["roles-that-wait"], ["projects"], NAME_CATALOG_KEY];
      case "serviceAccount":
        return [["service-accounts"], ["users"], GOVERNANCE];
      case "expiryNote":
        return [["review", "expiring-grants"], GOVERNANCE];
      case "claimShape":
        return [appId ? ["claim-shape", "app", appId] : ["claim-shape"], ["claim-debug"], ["applications"]];
      case "signingKey":
        return [["zitadel", "rotation"], ["claims"], ["audit"]];
      case "target":
        return [target ? ["targets", target] : ["targets"], ["audit"], GOVERNANCE];
      case "storageCredential":
      case "memberAction":
        return [["me", "targets"]];
      case "terms":
        return [["terms"], ["insights"]];
      case "welcomeClaims":
        return [];
      case "retriesSeen":
        // The rail's count and Pending changes' "Syndra stopped sending" list.
        return [GOVERNANCE, ["propagations"]];
      case "observed":
        // That person's access view (standings, holdings); every person's when
        // no one is named. A holder list refetches when it is next opened.
        // Their access over time too: its "held today" is the same standing.
        return user ? [["users", "access", user], ["users", "history", user]] : [["users"]];
      case "upstream":
        return [
          ["upstream"],
          ["drift"],
          // A role created or renamed here changes the names every screen resolves.
          NAME_CATALOG_KEY,
          // The same records the everyday screens read: a person's access, a
          // role's holders and the catalogue, the queue of changes to send.
          ["users"],
          ["roles"],
          GOVERNANCE,
          ["propagations"],
        ];
      case "reconnected":
        // The empty key prefix matches every query.
        return [[]];
    }
  })();
  return [...keys, ...(scope.extra ?? [])];
}

export function invalidateAfter(qc: QueryClient, kind: WriteKind, scope: WriteScope = {}) {
  void invalidated(qc, kind, scope);
}

/** The same invalidation, resolved once every active query it marks stale has been read again: for a write whose answer waits on that read. */
export function invalidated(qc: QueryClient, kind: WriteKind, scope: WriteScope = {}) {
  return Promise.all(keysFor(kind, scope).map((queryKey) => qc.invalidateQueries({ queryKey })));
}
