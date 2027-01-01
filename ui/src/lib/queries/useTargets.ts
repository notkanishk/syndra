"use client";

import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";

import { request } from "@/lib/api-client";
import type { EntitlementField } from "@/lib/fields";
import { sortByName } from "@/lib/sort";
import { invalidateAfter } from "./invalidation";
import { useReadAgain } from "./fresh";
import { readFrom, readOf, withRead, type Answered, type WithRead, type WireRead } from "./read";

/**
 * The add-on roster and the reads hanging off it.
 *
 * The roster is deployment configuration. It is fetched once and cached for a
 * long time on purpose: a target appearing or disappearing is a deploy, not an
 * event, and refetching it on a timer would make navigation flicker in response
 * to a poll.
 *
 * Everything else here is runtime state and is fetched per page.
 */

export interface TargetOperation {
  id: string;
  scope: string;
  confirm: boolean;
  available: boolean;
  unavailable_reason?: string;
  secret_params?: string[];
}

/**
 * The health monitor's reading of one system (design §13.2): the one owner of
 * "reachable". `answering` is the add-on answered its last probe and could
 * read its app; the two outages are named apart; `checking` is a system not
 * probed yet.
 */
export type ReachState = "answering" | "app_unreachable" | "addon_unreachable" | "checking";

export interface HealthState {
  state: ReachState;
  /** What the pipe saw, for `addon_unreachable` only (`no_answer`, `wrong_host`, `no_key`, `timeout`, `fault`). */
  cause?: string;
  /** When this state began; absent when it was already so at the first probe (not observed, so not stated). */
  since?: string;
  checked_at?: string;
  /** Whole seconds until the next probe, while it is down. */
  retry_after?: number;
  lifecycle?: string;
  /** The last three checks, oldest first. */
  recent: Array<"answered" | "missed">;
  /** The first miss of the current run. */
  missed_since?: string;
  /** When this Syndra process started. */
  started_at?: string;
  /** When the system last gave a good answer to a check; null when it never has. */
  last_answered_at?: string | null;
}

/** The one reading a row and a header show: the monitor's state. */
export type TargetStatus = ReachState;

/** Where a system's name came from (backend `systemName`). */
export type NameFrom = "operator" | "product" | "id";

export interface TargetSummary {
  target: string;
  /** What it is called (backend `systemName`): the operator's name, else the
   * accepted manifest's product, else the id title-cased. Every surface draws
   * the system by this. */
  name: string;
  /** Where `name` came from: the operator, the add-on's product, or the id. */
  name_from: NameFrom;
  registered: boolean;
  auth_mode: string;
  /** Whether that secret still loads — read now, not at start-up. */
  transport_status?: string;
  transport_error?: string;
  /** A manifest has been read and understood. Registration alone offers nothing. */
  callable: boolean;
  operations: TargetOperation[];
  manifest_fetched_at?: string;
  circuit_open: boolean;
  /** Why the add-on's latest manifest was not accepted (a contract it does
   * not speak, a field whose meaning changed); the last good one stays. */
  last_error?: string;
  /** When the system began answering busy, set only once the send has stopped for it (over half an hour). */
  busy_since?: string;
  /** What the add-on's manifest says that Syndra does not use, as
   * `path: value`, quoted and capped: shown raw, never acted on. */
  also_says?: string[];
  health?: HealthState;
  status?: TargetStatus;
  /** The accepted manifest's kind (storage, access, inventory, machine) and
   * what each field is (role, label, unit); the UI reads fields by role.
   * Both absent until a manifest is accepted: "not read yet", never a guess. */
  kind?: string;
  entitlement_schema?: EntitlementField[];
  /** The Zitadel project this system serves; null until chosen. */
  project?: { id: string; name: string } | null;
}

/** `enabled` is false for a member: their proxy refuses /targets. */
export function useTargets(enabled = true) {
  return useQuery({
    queryKey: ["targets"],
    queryFn: () => request<{ targets: TargetSummary[] }>("/targets"),
    enabled,
    // The roster used to be configuration, stale only at a restart. Each row
    // now carries live state (`status`, `health`, `circuit_open`), so it is read
    // as often as the rail's indicators are, and never cached longer than that.
    staleTime: 30_000,
    refetchInterval: 30_000,
    select: (data) => sortByName(data.targets ?? [], (t) => t.name, (t) => t.target),
  });
}

/** One app function the add-on checked (design-version-check §7): `holds` names the operation ids it holds. */
export interface VersionFunction {
  name: string;
  effect: "read" | "write";
  verdict: "unchanged" | "changed" | "missing" | "unread";
  detail?: string;
  holds?: string[];
  /** Records of a write that did not take, twice (design-version-check §12.5): absent when none, never empty. */
  observed?: ObservedRecord[];
}

/** One stored record: the subject whose apply made it, the add-on's reason, and whether it is that account's alone. */
export interface ObservedRecord {
  subject: string;
  detail: string;
  narrowed: boolean;
  /** RFC 3339 UTC, exactly as the add-on sent it: Try again sends it back untouched as its precondition. */
  seen_at: string;
}

/** `health.version_check`: one report, compared at one moment (`checked_at`, absent while `unread` or from an add-on before it). */
export interface VersionCheck {
  state: "unchanged" | "changed" | "unread";
  version?: string;
  note?: string;
  checked_at?: string;
  functions?: VersionFunction[];
}

/** What the add-on said about itself (`health.get`): present only under a read that has data. */
export interface TargetHealth {
  reachable: boolean;
  product?: string;
  product_version?: string;
  /** The add-on's check of the app functions it uses (design-version-check §7). */
  version_check?: VersionCheck;
  circuit_open?: boolean;
  lifecycle?: string;
  lifecycle_note?: string;
  in_flight?: number;
  drained?: boolean;
  log_head?: string;
  log_records?: number;
  snapshot_taken_at?: string;
  last_read_at?: string;
  key_expires_at?: string;
  /**
   * Which of three states the credential is in. `set` carries a date above;
   * `none` is a key issued deliberately without an expiry; `unrecorded` is a
   * date nobody told Syndra — the one worth acting on, because a key CAN expire
   * without Syndra knowing and a silently expired key looks like an outage.
   */
  key_expiry?: "set" | "none" | "unrecorded";
  /** Resources with auditing switched off (a storage system's shares).
   * Activity reports for a member on one of these can only ever come back empty. */
  unaudited_resources?: string[];
  /** Whether the resources could be read at all — "nothing is unaudited" and
   * "could not look" must not render as the same thing. */
  resources_readable?: boolean;
}

/**
 * GET /targets/{t}/health: Syndra's own records (the monitor, the log anchor)
 * beside the add-on's answer, which is a `Read` (design §13.3: a reply about a
 * system that may be down is 200 with `read: none` beside what Syndra holds).
 */
export interface TargetHealthReply {
  /** The monitor's reading, never the add-on's. */
  health?: HealthState;
  status?: TargetStatus;
  /** A "Try again" answer: the add-on's part is a live read; `health` and `status` are still the monitor's. */
  live?: boolean;
  /**
   * The backend's memory of this target's mutation log, when it is carrying a
   * finding. Two authorities in one payload on purpose: the add-on reports its
   * own chain head, and the add-on cannot be the source of truth about whether
   * its own record has been edited.
   */
  log_anchor?: LogAnchor;
  /**
   * Syndra's own records about a version hold, outside `read` so they stand whether or not the add-on
   * answered: the people whose removals wait unsent, and per changed function the waiting changes the
   * add-on refused naming it. Absent is unknown or none, never drawn as 0.
   */
  waiting_removals?: number;
  waiting_by_function?: Record<string, number>;
  addon: Answered<TargetHealth>;
}

export type TargetHealthWire = Partial<TargetHealth> & Omit<TargetHealthReply, "addon"> & { read?: WireRead };

/** The health reply as its two halves: the monitor and anchor always, the add-on's answer as a `Read`. */
export function healthReplyOf(body: TargetHealthWire, since = Date.now()): TargetHealthReply {
  const { health, status, live, log_anchor, waiting_removals, waiting_by_function, read, ...addon } = body;
  return { health, status, live, log_anchor, waiting_removals, waiting_by_function, addon: readOf(read, addon as TargetHealth, since) };
}

const readHealth = async (path: string) => healthReplyOf(await request<TargetHealthWire>(path));

export interface LogAnchor {
  target: string;
  /** Where the anchor stopped. It deliberately does not advance past a finding. */
  head: string;
  records: number;
  anchored_at: string;
  /** `records_decreased` or `head_rewritten`. Absent on a healthy anchor. */
  violation_reason?: string;
  violation_head?: string;
  violation_records?: number;
  violation_at?: string;
}

/** The health read's one cache key: the page's poll, Read again and Try again's awaited read all land here. */
export const targetHealthKey = (target: string | undefined) => ["targets", target, "health"];

export function useTargetHealth(target: string | undefined) {
  return useQuery({
    queryKey: targetHealthKey(target),
    queryFn: () => readHealth(`/targets/${target}/health`),
    enabled: Boolean(target),
    refetchInterval: 30_000,
  });
}

/** "Try again" on the health page: the same GET, read live from the add-on (`?fresh=true`). */
export const useTargetHealthAgain = (target: string) =>
  useReadAgain<TargetHealthReply>(targetHealthKey(target), `/targets/${target}/health`, readHealth);

/**
 * Clearing a tamper finding by adopting the head that produced it.
 *
 * Not "dismiss". There is no state where the finding is acknowledged and the
 * anchor is still frozen — that state detects nothing and reads as handled — so
 * resolving means re-baselining, and the copy says so.
 *
 * The cited head is what makes it an operator decision: re-baselining to
 * whatever the target reports at the moment of the click would adopt a chain
 * that changed again while the dialog was open, which is the event the anchor
 * exists to notice.
 */
export function useResolveLogFinding(target: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (input: { head: string; note: string }) =>
      request<LogAnchor>(`/targets/${target}/log-anchor/resolve`, {
        method: "POST",
        body: { head: input.head, note: input.note, confirmed: true },
      }),
    onSuccess: () => invalidateAfter(client, "target", { target }),
  });
}

/**
 * Whether an account on a target can be used yet, and who is waited on, in
 * the add-on's words (contract 2's standing). Observed, never desired.
 */
export interface Standing {
  usable: boolean;
  waiting_on: "member" | "operator" | "target" | "none";
  note?: string;
  next?: string;
}

export interface UnmanagedAccount {
  username: string;
  /** The target's own id for the account (contract 2's account_id). */
  account_id?: string;
  /**
   * The add-on's own service account on the target.
   *
   * A real, genuinely unmanaged account — and the one whose deletion removes
   * Syndra's access to the target altogether. The add-on refuses to adopt or
   * purge it whatever any caller asks; this is here so the row says so instead
   * of offering an action that will be refused.
   */
  self?: boolean;
  /** Whether the account can be used yet, and who is waited on. */
  standing?: Standing;
}

/**
 * What an adoption came back as.
 *
 * Three outcomes, and only one of them is "adopted". The endpoint used to
 * answer 200 for all three — a target that refused and a target that never
 * answered both produced "The account is now bound to that person" — on the one
 * action in the product that hands one person's data to another and has no undo.
 */
export interface AdoptionResult {
  status: "adopted" | "unconfirmed";
  detail?: string;
  operation?: string;
  warning?: string;
}

/** One account Syndra DOES manage, and who it belongs to. */
export interface BoundAccount {
  /** Whether the account can be used yet, and who is waited on; absent when the read did not list it. */
  standing?: Standing;
  target: string;
  subject_id: string;
  username: string;
  account_id?: string;
  bound_by: string;
  bound_at: string;
  last_seen_at: string;
}

export interface TargetInventory {
  target: string;
  /** Syndra's own count of the bindings it holds on this system. */
  bound?: number;
  /**
   * The accounts Syndra manages. The other half of "whose accounts are on this
   * target" — the inventory answered only which ones it does NOT manage, and
   * those are not the ones an operator acts on.
   */
  accounts?: BoundAccount[];
  unmanaged?: UnmanagedAccount[];
  truncated?: boolean;
  /** `read_truncated` when the read hit the add-on's cap. */
  reason?: string;
  read: WireRead;
}

const inventoryPath = (target: string | undefined) => `/targets/${target}/inventory`;

/** "Read again" on the inventory: the same GET, asking the target itself. */
export const useTargetInventoryAgain = (target: string | undefined) =>
  useReadAgain(["targets", target, "inventory"], inventoryPath(target), readFrom<TargetInventory>);

/** The inventory as a `Read`: a system with nothing to give is `none`, never an empty list (design §13.6). */
export function useTargetInventory(target: string | undefined) {
  return useQuery({
    queryKey: ["targets", target, "inventory"],
    queryFn: () => readFrom<TargetInventory>(inventoryPath(target)),
    enabled: Boolean(target),
  });
}

/**
 * Adopting an unmanaged account.
 *
 * Confirmed at the call, never only in a dialog: the backend refuses without it,
 * and a confirmation only the frontend enforces is a suggestion. Adopting the
 * wrong account hands a member somebody else's home directory, their shares and
 * their group memberships, and the next convergence makes that look intended.
 */
export function useAdoptAccount(target: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (input: { username: string; subjectId: string; accountId?: string }) =>
      request<AdoptionResult>(
        `/targets/${target}/inventory/${encodeURIComponent(input.username)}/adopt`,
        // The account the row showed, so a name handed to another account since is never adopted (7t-7).
        { method: "POST", body: { subject_id: input.subjectId, confirmed: true, ...(input.accountId ? { account_id: input.accountId } : {}) } },
      ),
    onSuccess: () => invalidateAfter(client, "target", { target }),
  });
}

/**
 * Reconciling one target now, rather than waiting for the six-hour sweep.
 *
 * It queues and does not apply, which is what makes it safe to press twice.
 */
export function useReconcileTarget(target: string) {
  const client = useQueryClient();
  return useMutation({
    // The pass's read, built once here: every reader takes its wait and state from the `Read`.
    mutationFn: async () => withRead(await request<TargetReconcileResult>(`/targets/${target}/reconcile`, { method: "POST" })),
    onSuccess: () => invalidateAfter(client, "target", { target }),
  });
}

/**
 * Letting a binding go — Syndra stops managing the account, and the account
 * itself is not touched.
 *
 * The other resolution the reconciliation names for a binding whose account is
 * gone. Confirmed at the call for the same reason adoption is: the backend
 * refuses without it, and a confirmation only this file knows about is a
 * suggestion.
 *
 * Reversible in the sense that matters — the account reappears in the unmanaged
 * inventory and can be adopted again — which is why it is a press and not a
 * typed name. The unrecoverable neighbour is `account.purge`, and the two must
 * not feel the same.
 */
export function useReleaseBinding(target: string) {
  const client = useQueryClient();
  return useMutation({
    // `version` is the binding as the page read it (an If-Match): the backend refuses when
    // Syndra's record of that person changed since, so a page left open cannot drop an account
    // the person was given in the meantime.
    mutationFn: ({ subjectId, version }: { subjectId: string; version?: string }) =>
      request<ReleaseResult>(
        `/targets/${target}/bindings/${encodeURIComponent(subjectId)}/release`,
        { method: "POST", body: { confirmed: true, version } },
      ),
    onSuccess: () => invalidateAfter(client, "target", { target }),
  });
}

/**
 * Try again on a function the add-on stopped (design-version-check §12.5): one row is sent to test it.
 * `seenAt` is the pressed record's time as this page read it (an If-Match). Every ending is a 200; the
 * only refusals are 422 CONFIRMATION_REQUIRED and 409 RETRY_REFUSED. The press resolves once the page
 * has read the health again, so its answer and what stands land together.
 */
export function useRetryFunction(target: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ fn, subject, seenAt }: { fn: string; subject: string; seenAt: string }) =>
      request<RetryReply>(`/targets/${target}/functions/${encodeURIComponent(fn)}/retry`, {
        method: "POST",
        body: { subject, seen_at: seenAt, confirmed: true },
      }),
    // Waited on: the answer is placed by what the read after it shows still standing. The press joins the
    // write's own invalidation's refetch (cancelRefetch: false) and waits on health alone: one health GET per press.
    onSettled: () => {
      invalidateAfter(client, "target", { target });
      return client.refetchQueries({ queryKey: targetHealthKey(target), type: "active" }, { cancelRefetch: false });
    },
  });
}

export interface RetryReply {
  ending: "took" | "other" | "same" | "untested" | "already" | "unsent" | "no_row" | "unproved";
  narrowed: boolean;
  subject: string;
  /** For `unsent` and `no_row` only: the shape every 503 carries. */
  why?: { reason?: string; cause?: string; detail?: string; retry_after?: number };
  version_changed?: boolean;
}

export interface ReleaseResult {
  status: string;
  operation?: string;
  detail?: string;
  /** Set when the add-on let go and Syndra's own copy did not. Pressing again
   * repairs it, and the copy says so. */
  warning?: string;
}

/**
 * The differences a reconciliation found and was not entitled to resolve.
 *
 * Three kinds, and the surface must keep them apart: the target moved and
 * Syndra did not, both moved differently, or the account is gone. They read as
 * one "out of step" only to somebody who does not have to act on them.
 */
export interface MergeFinding {
  id: string;
  target: string;
  subject_id: string;
  /** Empty for an account-level finding — `deleted_upstream` is about the
   * account existing, not about any value. */
  field?: string;
  outcome: "theirs_only" | "conflict" | "deleted_upstream" | "binding_conflict";
  /** What the target last reported, what Syndra wants, and what the target has
   * now. All three, because "what was it before" is the question asked first. */
  base?: unknown;
  ours?: unknown;
  theirs?: unknown;
  detected_at: string;
  last_seen_at: string;
  /** Whether the target's value can be held for this ONE subject. True only for
   * a lifecycle field the target turned off, which becomes a deny allowance.
   * Computed by the backend: which fields have a per-subject home is a fact
   * about the entitlement model, and a copy of that rule here would be a second
   * definition. */
  adoptable?: boolean;
  /** The sentence shown instead of an adopt button, when there is no home. */
  why_not?: string;
  /** What would have to change instead, with how far editing it reaches. */
  policy?: GoverningPolicy[];
  /** What somebody already chose. A decided finding is still standing: the work
   * it queued has not landed, and the row closes when a pass sees the target
   * agree. */
  decision?: string;
  decided_by?: string;
  decided_at?: string;
}

/** A mapping that produces a field's value, and its blast radius. */
export interface GoverningPolicy {
  mapping_id: string;
  project_id: string;
  role_key: string;
  value: string;
  holders: number;
}

/** The one read of a target's standing findings: its key and its fetch, for every reader. */
const mergeFindingsQuery = (target: string | undefined) => ({
  queryKey: ["targets", target, "merge-findings"],
  queryFn: async () =>
    (await request<{ findings: MergeFinding[] }>(`/targets/${target}/merge-findings`)).findings ?? [],
  enabled: Boolean(target),
});

export function useMergeFindings(target: string | undefined) {
  return useQuery(mergeFindingsQuery(target));
}

/**
 * Whose binding conflict still stands, on each of the given systems: one findings read per system,
 * however many rows ask (7t-6). A page that lists stopped changes asks it once, for the systems of
 * its `binding_conflict` rows, so a row is sent to Waiting on you only while something there waits.
 */
export function useStandingBindingConflicts(targets: string[]) {
  const distinct = [...new Set(targets.filter(Boolean))].sort();
  const reads = useQueries({ queries: distinct.map((target) => mergeFindingsQuery(target)) });
  const at = (target: string | undefined) => reads[distinct.indexOf(target ?? "")];
  return {
    /** The system's findings are still being read: no next step is shown yet, so none is swapped. */
    loading: (target: string | undefined) => Boolean(at(target)?.isLoading),
    /** A `binding_conflict` finding stands for this person on this system. */
    stands: (target: string | undefined, subject: string) =>
      Boolean(at(target)?.data?.some((f) => f.outcome === "binding_conflict" && f.subject_id === subject)),
  };
}

export type StandingBindingConflicts = ReturnType<typeof useStandingBindingConflicts>;

/**
 * A change a connected system never answered (A-09 §3–4): it may or may not
 * have happened, and only a person can say. Passwords never appear here; they
 * settle themselves (A-13 §5). No id is shown on the row; it belongs to Audit.
 */
export interface UnconfirmedOperation {
  id: string;
  operation: string;
  subject_id: string;
  /** Who asked: a person, or a `system:` actor when Syndra asked by itself. */
  actor_id: string;
  /** The account name (adopt, release, purge) or the setting's value. */
  about?: string;
  sent_at: string;
}

export function useUnconfirmedOperations(target: string | undefined) {
  return useQuery({
    queryKey: ["targets", target, "unconfirmed"],
    queryFn: async () =>
      (await request<{ operations: UnconfirmedOperation[] }>(`/targets/${target}/unconfirmed`)).operations ?? [],
    enabled: Boolean(target),
  });
}

/**
 * Records what the operator found. Nothing is sent to the target. The list is
 * not refreshed here: the dialog shows its result first, and the row leaves on
 * the read its Close asks for.
 */
export function useAnswerUnconfirmed(target: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (input: { id: string; happened: boolean }) =>
      request<{ id: string; happened: boolean }>(`/targets/${target}/unconfirmed/${input.id}/answer`, {
        method: "POST",
        body: { happened: input.happened },
      }),
    onSuccess: () => invalidateAfter(client, "target", { target }),
  });
}

export interface ResolveFindingInput {
  id: string;
  /** `adopted` and `kept` answer a binding conflict only (addon-contract 7t-7). */
  resolution: "keep_ours" | "take_theirs" | "reprovisioned" | "unbound" | "adopted" | "kept";
  reason: string;
  expires_at?: string;
  review_date?: string;
}

/**
 * Carrying out the operator's decision.
 *
 * The backend performs the resolution and only then closes the finding, and it
 * refuses the adoptions that have nowhere to live — a group value belongs to a
 * role mapping that reaches every holder of that role. Those refusals arrive
 * here as errors with the policy named in them, and they are rendered rather
 * than swallowed: the alternative is a button that silently does nothing.
 */
export function useResolveMergeFinding(target: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (input: ResolveFindingInput) =>
      request<{ resolved: boolean }>(
        `/targets/${target}/merge-findings/${encodeURIComponent(input.id)}/resolve`,
        {
          method: "POST",
          body: {
            resolution: input.resolution,
            reason: input.reason,
            ...(input.expires_at ? { expires_at: input.expires_at } : {}),
            ...(input.review_date ? { review_date: input.review_date } : {}),
          },
        },
      ),
    onSuccess: () => invalidateAfter(client, "target", { target }),
  });
}

export interface StaleBinding {
  subject_id: string;
  username: string;
  account_id?: string;
  /** Syndra's record of the binding as this read saw it; sent back with a release. */
  version?: string;
}

/** A reconcile pass as `useReconcileTarget` gives it: its `read` a `Read`. */
export type TargetReconcilePass = WithRead<TargetReconcileResult>;

export interface TargetReconcileResult {
  target: string;
  /** Absent on a pass that halted before counting: unknown, never 0. */
  bound?: number;
  queued: number;
  truncated?: boolean;
  /** The pass's read (design §13.3). A pass with no copy is a 503 `TARGET_NOT_READ`, never this body. */
  read: WireRead;
  /**
   * The pass stopped before concluding anything (`halt()` in the add-on
   * reconciler), and every count beside it is a zero that was never measured.
   *
   * This field was missing from the type, so the card read `0 accounts managed
   * · 0 fixes waiting` off a pass that had reached the target and given up —
   * three confident zeroes where the honest answer was "no idea".
   */
  halted?: boolean;
  reason?: string;
  /** The add-on's own sentence for a read it refused (reason `read_refused`, e.g. its records can't be read), with its next step; shown as written. */
  detail?: string;
  unmanaged?: UnmanagedAccount[];
  /** Bindings whose account is no longer on the target. Never converged — the
   * plan for one says "create", and acting on it would recreate an account
   * somebody deleted. Absent on a truncated read, which cannot conclude an
   * absence; `[]` when a whole read found none. */
  stale?: StaleBinding[];
}

/** Stopping or resuming an add-on's writing, without a redeploy. */
export function useSetLifecycle(target: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (input: { state: string; reason: string }) =>
      request<TargetHealth>(`/targets/${target}/lifecycle`, { method: "POST", body: input }),
    onSuccess: () => invalidateAfter(client, "target", { target }),
  });
}

/**
 * Choosing the Zitadel project a system serves (D3). Changes nobody's access;
 * the roster carries it, so the roster is read again.
 */
export function useSetTargetProject(target: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (projectId: string) =>
      request<{ target: string; project: { id: string; name: string } }>(`/targets/${target}/project`, {
        method: "PUT",
        body: { project_id: projectId },
      }),
    // The roster carries the project, so it is the whole list that is read again.
    onSuccess: () => invalidateAfter(client, "target"),
  });
}

/**
 * Naming a system: what members and every page call it. Blank goes back to
 * the default (the add-on's product, else the id). Changes nobody's access;
 * every roster carries the name, so each is read again.
 */
export function useSetTargetName(target: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (name: string) =>
      request<{ target: string; name: string; name_from: NameFrom }>(`/targets/${target}/name`, {
        method: "PUT",
        body: { name },
      }),
    // Both member reads carry the name: the cards' and the rail's.
    onSuccess: () => invalidateAfter(client, "target", { extra: [["me", "targets"], ["me", "systems"]] }),
  });
}

/** One place a group opens, as the target read it from its folder permissions. */
export interface ReachPlace {
  share: string;
  folder?: string;
  path: string;
  access: "read" | "change";
}

/** What each of a system's own groups opens (A-02 §3). */
export interface TargetReach {
  read: WireRead;
  groups?: Record<string, ReachPlace[]>;
}

const reachPath = (target: string | undefined) => `/targets/${target}/reach`;

/** "Read again" on what each group opens: the same GET, asking the target itself. */
export const useTargetReachAgain = (target: string | undefined) =>
  useReadAgain(["targets", target, "reach"], reachPath(target), readFrom<TargetReach>);

export function useTargetReach(target: string | undefined) {
  return useQuery({
    queryKey: ["targets", target, "reach"],
    queryFn: () => readFrom<TargetReach>(reachPath(target)),
    enabled: Boolean(target),
  });
}

/** A field's values, for the mapping dialog's pickers (D6–D7). */
export interface MappableValues {
  field: string;
  label: string;
  single: boolean;
  values: string[];
  labels?: Record<string, string>;
  enumerable: boolean;
  builtin_count?: number;
  builtin_examples?: string[];
  read: WireRead;
}

export function useMappableValues(target: string | undefined, field: string, enabled = true) {
  return useQuery({
    queryKey: ["targets", target, "mappable-values", field],
    queryFn: () => readFrom<MappableValues>(`/targets/${target}/mappable-values?field=${encodeURIComponent(field)}`),
    enabled: Boolean(target) && enabled,
    // Read when the dialog opens, every time: a group made on TrueNAS a minute
    // ago must be offered.
    staleTime: 0,
    retry: false,
  });
}

/** The add-on's name for where home folders go. */
export const HOME_ROOT = "home_root";

/** One system-wide choice an add-on keeps, such as where home folders go. */
export interface TargetSetting {
  name: string;
  label: string;
  value: string;
  set_by?: string;
  set_at?: string;
  values: string[];
  labels?: Record<string, string>;
  values_read: boolean;
}

/** GET /targets/{t}/settings. */
export interface TargetSettings {
  read: WireRead;
  settings?: TargetSetting[];
}

export function useTargetSettings(target: string | undefined) {
  return useQuery({
    queryKey: ["targets", target, "settings"],
    queryFn: () => readFrom<TargetSettings>(`/targets/${target}/settings`),
    enabled: Boolean(target),
  });
}

export function useSetTargetSetting(target: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ name, value }: { name: string; value: string }) =>
      request<TargetSetting>(`/targets/${target}/settings/${name}`, { method: "PUT", body: { value } }),
    onSuccess: () => invalidateAfter(client, "target", { target }),
  });
}

/** One managed account's home folder limit and where it comes from (A-03 §3). */
export interface AccountHome {
  subject_id: string;
  username: string;
  gives_home: boolean;
  /** The largest its roles give, in bytes; absent is no limit. */
  roles_limit?: number;
  roles_limit_from?: { project_id: string; role_key: string };
  own?: {
    allowance_id: string;
    bytes: number;
    reason: string;
    actor_id: string;
    set_at: string;
    expires_at?: string;
    review_date?: string;
    review_due?: boolean;
  };
  own_ended?: { bytes: number; ended_at: string };
  home?: string;
  used_bytes?: number;
  quota_bytes?: number;
}

/** GET /targets/{target}/homes: every managed account's home and limit, read from the add-on. */
export interface TargetHomes {
  read: WireRead;
  accounts: AccountHome[];
}

export function useTargetHomes(target: string | undefined) {
  return useQuery({
    queryKey: ["targets", target, "homes"],
    queryFn: () => readFrom<TargetHomes>(`/targets/${target}/homes`),
    enabled: Boolean(target),
  });
}
