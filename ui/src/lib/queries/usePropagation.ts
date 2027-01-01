"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { request } from "@/lib/api-client";
import type { RetryState } from "@/lib/retry";

import { invalidateAfter } from "./invalidation";

/**
 * The role that set off a rule's row: the first role of the rule one step
 * before it, as it was when the row was written, so a later edit to the rule
 * doesn't rename it (task 1.6a).
 */
export interface RuleFrom {
  project_id: string;
  role_key: string;
}

export interface PendingRow {
  id: string;
  op_type: string;
  user_id: string;
  project_id: string;
  role_keys: string[];
  source: string;
  source_ref?: string;
  /** A rule's row: the role that set it off, kept when it was written. Absent on older rows. */
  rule_from?: RuleFrom;
  /** Shared by every write one triggering event produced. Empty on older rows. */
  cascade_id?: string;
  status: string;
  attempts: number;
  created_at: string;
  last_error?: string;
  /** Which system the row is for: "zitadel", or an add-on's target. */
  target?: string;
  /** Who queued it: a person's id, or a machine as "system:reconcile". */
  initiated_by?: string;
  /** Why it was queued. An add-on row says it as its change: it has no project or roles. */
  reason?: string;
  /**
   * On a Zitadel row, the reason as the operator said it; never one of
   * Syndra's own labels (backend `db.Said`). The only reason quoted.
   */
  said?: string;
  /**
   * Why it waits for the operator: "role_waits" (the role always waits),
   * "halted:<reason>" (meant to go, and the send stopped), "manual" (a bundle
   * or rule set to wait: rows from before migration 000078 only). Absent on
   * older rows.
   */
  wait_reason?: string;
  /**
   * Syndra sends it without anyone: a revocation, including a departed
   * member's account switched off on a connected system. The backend's own
   * rule (db.sendsOnItsOwn); never worked out from op_type here.
   */
  sends_on_its_own?: boolean;
  /**
   * The functions the add-on named when it last held this change for its version check (design-version-check
   * §14): present means it waits for an add-on update. The app's own words, never said to a member.
   */
  held_by?: string[];
  /** When a row Zitadel didn't take is tried again. Absent on a row never tried. */
  not_before?: string;
  /** Where it stands under the one retry model, when Syndra sends it again on its own. */
  retry?: RetryState;
}

/** Named for the screen that reads it, where "propagation" is never spoken. */
export type PendingPropagationRow = PendingRow;

export interface DrainResult {
  /** Set when what an action just sent is retrying: its next try, and which try. */
  retry?: RetryState;
  applied: number;
  failed: number;
  requeued: number;
  /** Of `requeued`, the changes the add-on held for its version check (their rows' `held_by`, design-version-check §14). */
  held?: number;
  /**
   * Rows whose Zitadel outcome was decided but whose state could NOT be
   * persisted (mark/requeue/ledger-reconcile failed). Such a row stays in_flight
   * and is neither applied nor failed — the next drain reclaims it. A non-zero
   * value means "state write failed; resume again to retry", even on HTTP 200.
   */
  errored: number;
  /**
   * Rows this pass made terminal because their retry budget ran out. A subset
   * of `failed`, reported apart from it because what an operator does next
   * differs: an ordinary failure names what the target said, and this one says
   * nobody will try again.
   */
  exhausted?: number;
  halted: boolean;
  reason?: string;
  /**
   * Whose pass produced `reason`. Its own field rather than a prefix on the
   * string, because the reasons are matched by callers as well as read.
   */
  halted_target?: string;
  /** On a pass halted as `busy`: when its system began answering busy without a break. */
  busy_since?: string;
  /**
   * One entry per target the drain ran a pass for.
   *
   * A drain dispatches every registered target through its own dispatcher, and
   * the passes fail independently: a Zitadel outage halts Zitadel's pass and
   * leaves a reachable NAS's queue moving. So "halted" beside "applied: 9" is an
   * ordinary result rather than a contradiction, and the only way to read it is
   * per target.
   */
  passes?: DrainPass[];
}

export interface DrainPass {
  target: string;
  applied: number;
  failed: number;
  requeued: number;
  /** As DrainResult's. */
  held?: number;
  abandoned: number;
  errored: number;
  exhausted?: number;
  halted: boolean;
  reason?: string;
  /**
   * On a pass halted because its system did not answer: how many of that
   * system's own changes it left waiting. A system with none is not halted at
   * all. Absent when the count could not be read.
   */
  waiting?: number;
  /** As DrainResult's. */
  busy_since?: string;
}

const KEYS = {
  pending: ["propagations", "pending"] as const,
};

/** The operator's "awaiting Zitadel" worklist (pending + in_flight rows). */
/** One read of the queue: what waits, and what Syndra stopped sending that this person has not marked seen. */
interface PendingRead {
  pending: PendingRow[];
  gave_up: PendingRow[];
}

const pendingRead = async (): Promise<PendingRead> => {
  const body = await request<Partial<PendingRead>>("/propagations");
  return { pending: body?.pending ?? [], gave_up: body?.gave_up ?? [] };
};

export function usePendingPropagations() {
  return useQuery({ queryKey: KEYS.pending, queryFn: pendingRead, select: (read: PendingRead) => read.pending });
}

/**
 * The changes Syndra stopped sending (out of tries, or refused) that this
 * person has not marked seen: what Home's "Syndra stopped sending" counts,
 * listed on Pending changes (re-audit R11). The same read as the queue.
 */
export function useGaveUpPropagations() {
  return useQuery({ queryKey: KEYS.pending, queryFn: pendingRead, select: (read: PendingRead) => read.gave_up });
}

/**
 * The operator's "Resume now" action: drains the outbox to Zitadel. On success
 * it invalidates both the pending list and the governance summary so the
 * sidebar badge and dashboard callout reflect the new depth immediately.
 */
export function useDrainPropagations() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async () =>
      request<DrainResult>("/propagations/drain", { method: "POST" }),
    onSuccess: () => invalidateAfter(qc, "access"),
  });
}

/**
 * Mark the changes Syndra gave up on as seen: until then Home and the rail
 * keep raising them (owner, 5 Nov 2026), whichever view the reader is in.
 */
export function useMarkGaveUpSeen() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async () => request<{ status: string }>("/propagations/gave-up/seen", { method: "POST" }),
    onSuccess: () => invalidateAfter(qc, "retriesSeen"),
  });
}

export const propagationQueryKeys = KEYS;
