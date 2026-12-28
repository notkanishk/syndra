// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { seedAutoRetry } from "@/test-utils/drain";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import PendingChangesPage from "@/app/governance/pending/page";
import type { PendingRow } from "@/lib/queries/usePropagation";
import { motionInTests } from "@/test-utils/motion";
import type { BundleRow } from "@/lib/queries/useBundles";
import type { MappingRuleRow } from "@/lib/queries/useMappingRules";

const pending = vi.hoisted(() => ({ data: [] as PendingRow[] }));
const gaveUp = vi.hoisted(() => ({ data: [] as PendingRow[] }));
const summary = vi.hoisted(() => ({ reachable: true }));
const bundles = vi.hoisted(() => ({ data: [] as BundleRow[] }));
const rules = vi.hoisted(() => ({ data: [] as MappingRuleRow[] }));
const load = vi.hoisted(() => ({ loading: false }));
const names = vi.hoisted(() => ({ users: {} as Record<string, string> }));

vi.mock("@/lib/queries/useFieldSchema", async (orig) => (await import("@/lib/__fixtures__/field-schema-mock")).withRosterNames(orig));
vi.mock("@/lib/queries/useNameResolver", () => ({
  useNameResolver: () => {
    const miss = { value: undefined, resolved: true } as const;
    return {
      resolveUser: (id: string) =>
        names.users[id] ? { value: { display_name: names.users[id], email: "" }, resolved: true } : miss,
      resolveProject: () => miss,
      resolveRole: () => miss,
      resolveBundle: () => miss,
    };
  },
}));

vi.mock("@/lib/queries/usePropagation", () => ({
  useGaveUpPropagations: () => ({ data: gaveUp.data, isLoading: false }),
  usePendingPropagations: () => ({ ...pending, isLoading: load.loading, error: null, refetch: () => {} }),
  useDrainPropagations: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));

// A stopped row says where it is decided by its own wait_reason and its system's standing findings,
// read once for the whole list (useStandingBindingConflicts, 7t-6): never per row, so a per-row read
// of findings or health fails the test.
const conflicts = vi.hoisted(() => ({ calls: [] as string[][], loading: false, standing: [] as string[] }));
vi.mock("@/lib/queries/useTargets", async (orig) => ({
  ...(await orig<typeof import("@/lib/queries/useTargets")>()),
  useStandingBindingConflicts: (targets: string[]) => {
    conflicts.calls.push(targets);
    return {
      loading: () => conflicts.loading,
      stands: (target: string | undefined, subject: string) => conflicts.standing.includes(`${target}|${subject}`),
    };
  },
  useMergeFindings: () => {
    throw new Error("a stopped row must not read the findings");
  },
  useTargetHealth: () => {
    throw new Error("a stopped row must not read the system's health");
  },
}));

vi.mock("@/lib/queries/useBundles", () => ({
  useBundles: () => ({ ...bundles, isLoading: false, error: null }),
}));

vi.mock("@/lib/queries/useMappingRules", () => ({
  useMappingRules: () => ({ ...rules, isLoading: false, error: null }),
}));

vi.mock("@/lib/queries/useGovernance", () => ({
  useGovernanceSummary: () => ({
    data: { pending_propagation: { count: 0, zitadel_reachable: summary.reachable } },
  }),
}));

function row(overrides: Partial<PendingRow> = {}): PendingRow {
  return {
    id: "o1",
    op_type: "add",
    user_id: "u1",
    project_id: "p1",
    role_keys: ["trained"],
    source: "rule",
    source_ref: "rule-1111-2222",
    cascade_id: "cas-8841-aaaa",
    status: "pending",
    attempts: 0,
    created_at: "2026-07-31T09:42:00Z",
    ...overrides,
  } as PendingRow;
}

function renderPending() {
  const client = seedAutoRetry(new QueryClient({ defaultOptions: { queries: { retry: false } } }), true);
  return render(
    <QueryClientProvider client={client}>
      <PendingChangesPage />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  pending.data = [];
  gaveUp.data = [];
  conflicts.calls = [];
  conflicts.loading = false;
  conflicts.standing = [];
  summary.reachable = true;
  bundles.data = [];
  rules.data = [];
  load.loading = false;
  names.users = {};
});

describe("Pending changes", () => {
  it("says why each row waits, warning only when a send stopped", () => {
    pending.data = [
      row({ id: "o1", role_keys: ["supervisor"], wait_reason: "role_waits", cascade_id: "c1" }),
      row({ id: "o2", role_keys: ["trained"], wait_reason: "halted:zitadel_offline", cascade_id: "c2" }),
      row({ id: "o3", cascade_id: "c3" }),
    ];
    renderPending();
    // Said in the change's own cell, not in a column of its own that is blank for most rows.
    expect(screen.queryByText("Why it\u2019s waiting")).not.toBeInTheDocument();
    const chosen = screen.getByText("Supervisor always waits for you");
    expect(chosen).toHaveClass("text-muted");
    const stopped = screen.getByText(/^Zitadel didn't answer at \d\d:\d\d$/);
    expect(stopped).toHaveClass("text-warn-text");
  });

  // A change the add-on held for its version check (its row's held_by, design-version-check §14): an add-on
  // update lifts it, so that is its line, over its retry, and no function is named (PR 282 fix round 2).
  it("says a held change waits for its add-on to be updated, naming no function", () => {
    pending.data = [
      row({
        id: "h1",
        op_type: "apply",
        target: "truenas",
        held_by: ["user.update"],
        sends_on_its_own: true,
        retry: { state: "retrying", attempt: 1, next_at: "2026-07-31T09:52:00Z" } as unknown as PendingRow["retry"],
      }),
    ];
    renderPending();
    expect(screen.getByText(/^Waits for .+'s add-on to be updated$/)).toHaveClass("text-warn-text");
    expect(screen.queryByText(/user\.update/)).not.toBeInTheDocument();
    expect(screen.queryByText(/within a minute/)).not.toBeInTheDocument();
  });

  // PR 282 fix round 3: the held line sits beside the wait reason, never over it, so a role that always
  // waits for you still says so while its add-on is held, and says only that once the hold lifts.
  it("keeps a held change's own wait reason beside the hold", () => {
    pending.data = [row({ id: "w1", op_type: "apply", target: "truenas", role_keys: ["printer"], wait_reason: "role_waits", held_by: ["user.update"] })];
    const { unmount } = renderPending();
    expect(screen.getByText(/^Waits for .+'s add-on to be updated$/)).toBeInTheDocument();
    expect(screen.getByText(/always waits for you$/)).toBeInTheDocument();
    unmount();

    pending.data = [row({ id: "w1", op_type: "apply", target: "truenas", role_keys: ["printer"], wait_reason: "role_waits" })];
    renderPending();
    expect(screen.queryByText(/add-on to be updated/)).not.toBeInTheDocument();
    expect(screen.getByText(/always waits for you$/)).toBeInTheDocument();
  });

  it("says why Zitadel refused a change Syndra stopped sending, and keeps the try count for the ones that ran out", () => {
    gaveUp.data = [
      row({ id: "g1", status: "failed", wait_reason: "refused:not_allowed", last_error: "zitadel api 403" }),
      row({ id: "g2", status: "failed", wait_reason: "refused:not_found", last_error: "zitadel api 404", cascade_id: "c2" }),
      row({ id: "g3", status: "failed", attempts: 5, last_error: "out of retries after 5 attempts", cascade_id: "c3" }),
      row({ id: "g4", status: "failed", last_error: "unknown", cascade_id: "c4" }),
    ];
    renderPending();
    expect(screen.getByText("Zitadel refused it: Syndra's service account isn't allowed to make this change, so Syndra stopped sending it.")).toBeInTheDocument();
    expect(screen.getByText("Zitadel refused it: it no longer has this person, project or role, so Syndra stopped sending it.")).toBeInTheDocument();
    expect(screen.getByText("Zitadel didn't answer after 5 tries, so Syndra stopped sending it.")).toBeInTheDocument();
    // A row from before the cause was kept says what it always said.
    expect(screen.getByText("Zitadel refused it, so Syndra stopped sending it.")).toBeInTheDocument();
  });

  // 7t-4: the system's own refusal is shown as it said it, once, after "{system} refused it:".
  it("shows the system's stored reason, never twice and never double-prefixed", () => {
    gaveUp.data = [
      row({
        id: "t1",
        target: "truenas",
        status: "failed",
        wait_reason: "target_refused",
        last_error: "An account named rey already exists and is bound to another subject. If it is not theirs, release it from that subject, then adopt it here.",
        cascade_id: "c1",
      }),
      row({ id: "t2", target: "truenas", status: "failed", wait_reason: "target_refused", cascade_id: "c2" }),
    ];
    renderPending();
    expect(
      screen.getByText(
        "TrueNAS refused it: An account named rey already exists and is bound to another subject. If it is not theirs, release it from that subject, then adopt it here. Syndra stopped sending it.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText("TrueNAS refused it and gave no reason, so Syndra stopped sending it.")).toBeInTheDocument();
    // Not a conflict on a bound person: the row's own next step, and no link to decide it elsewhere.
    expect(screen.queryByText("Decide it under Waiting on you")).not.toBeInTheDocument();
    expect(screen.getAllByText(/Give it again from their page once the reason is fixed\./)).toHaveLength(2);
  });

  // 7t-6: a refusal on a person's binding conflict says so by its wait_reason (binding_conflict),
  // worded as the refusal it is, and sends that row, and only that row, to Waiting on you.
  it("sends a binding conflict's row to Waiting on you while the conflict stands there", () => {
    const said = "The account rey, recorded for this person, is gone, and its number is now held by a different account, kofi.";
    gaveUp.data = [
      row({ id: "t1", target: "truenas", status: "failed", wait_reason: "binding_conflict", last_error: said, cascade_id: "c1" }),
      // Decided or closed since: its conflict no longer stands, so it has the ordinary step.
      row({ id: "t2", user_id: "u2", target: "truenas", status: "failed", wait_reason: "binding_conflict", last_error: said, cascade_id: "c2" }),
      row({ id: "t3", target: "truenas", status: "failed", wait_reason: "target_refused", last_error: "It is held.", cascade_id: "c3" }),
    ];
    conflicts.standing = ["truenas|u1"];
    renderPending();
    expect(screen.getAllByText(`TrueNAS refused it: ${said} Syndra stopped sending it.`)).toHaveLength(2);
    // Only the row whose conflict stands gets the link; the same person's plain refusal does not.
    expect(screen.getAllByRole("link", { name: /Decide it under Waiting on you/ })).toHaveLength(1);
    expect(screen.getByRole("link", { name: /Decide it under Waiting on you/ })).toHaveAttribute("href", "/system/targets/truenas#waiting");
    expect(screen.getByText(/Waiting on you is on TrueNAS.s page\./)).toBeInTheDocument();
    expect(screen.getAllByText(/Give it again from their page once the reason is fixed\./)).toHaveLength(2);
    // One read for the list, of the binding conflicts' systems: never per row.
    expect(conflicts.calls.every((targets) => targets.join() === "truenas,truenas")).toBe(true);
  });

  // D-1 #29: every stopped row has the same narrow seat, with a link or without one.
  it("keeps each stopped row's link in the same narrow seat, and an empty seat in its place", () => {
    gaveUp.data = [
      row({ id: "t1", target: "truenas", status: "failed", wait_reason: "binding_conflict", last_error: "Held.", cascade_id: "c1" }),
      row({ id: "t3", target: "truenas", status: "failed", wait_reason: "target_refused", last_error: "It is held.", cascade_id: "c3" }),
    ];
    conflicts.standing = ["truenas|u1"];
    renderPending();
    const seats = Array.from(document.querySelectorAll("[data-card-row]")).map((r) => r.querySelector("[data-action-seat]"));
    expect(seats).toHaveLength(2);
    expect(seats.every((x) => x?.getAttribute("data-seat") === "narrow")).toBe(true);
    expect(within(seats[0] as HTMLElement).getByRole("link", { name: /Decide it under Waiting on you/ })).toBeTruthy();
    expect(within(seats[1] as HTMLElement).getByRole("link", { name: "Their page" })).toBeTruthy();
  });

  it("says it is looking, never a step then a swap, while the system's findings are read", () => {
    gaveUp.data = [row({ id: "t1", target: "truenas", status: "failed", wait_reason: "binding_conflict", last_error: "Held.", cascade_id: "c1" })];
    conflicts.loading = true;
    renderPending();
    expect(screen.getByText(/Looking up what to do next\./)).toBeInTheDocument();
    expect(screen.queryByText(/Give it again from their page/)).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /Decide it under Waiting on you/ })).not.toBeInTheDocument();
  });

  // 7t-6: a stale plan in plain words, and its own next step: the next check queues it again; a
  // withdrawal then sends on its own, anything else comes back here.
  it("says a stale plan in plain words, with what happens next", () => {
    gaveUp.data = [
      row({ id: "t1", target: "truenas", status: "failed", wait_reason: "plan_stale", sends_on_its_own: true,
        last_error: "Their account changed after this change was approved, so it was not sent.", cascade_id: "c1" }),
      row({ id: "t2", user_id: "u2", target: "truenas", status: "failed", wait_reason: "plan_stale",
        last_error: "Their account changed after this change was approved, so it was not sent.", cascade_id: "c2" }),
    ];
    renderPending();
    expect(
      screen.getAllByText("TrueNAS refused it: their account there changed after this change was approved, so Syndra stopped sending it."),
    ).toHaveLength(2);
    expect(screen.queryByText(/PLAN_STALE/)).not.toBeInTheDocument();
    expect(screen.getByText(/Syndra sends it again on its own after its next check of TrueNAS/)).toBeInTheDocument();
    expect(screen.getByText(/It comes back here after Syndra's next check of TrueNAS/)).toBeInTheDocument();
    expect(screen.queryByText(/Give it again from their page/)).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /Decide it under Waiting on you/ })).not.toBeInTheDocument();
  });

  it("says two writes belong to one cascade rather than leaving them looking unrelated", () => {
    pending.data = [row({ id: "o1" }), row({ id: "o2", role_keys: ["door"] })];
    renderPending();
    expect(
      screen.getByText(/These 2 changes come from one edit/),
    ).toBeInTheDocument();
    // The sentence holds 180px, so at 320 the band wraps "What this set off" under it (it ran 25px past the card).
    const band = screen.getByText(/These 2 changes come from one edit/).closest(".row-divider");
    expect(band).toHaveClass("flex-wrap");
    // Wrapped, the link keeps the right end.
    expect(screen.getByRole("link", { name: /What this set off/ }).parentElement).toHaveClass("ml-auto");
    expect(screen.getByText(/They are sent together or not at all\./)).toBeInTheDocument();
    // One link for the batch, in its band: not one per row (A-17 G2).
    expect(screen.getAllByRole("link", { name: /What this set off/ })).toHaveLength(1);
  });

  it("does not claim a lone write is a cascade", () => {
    pending.data = [row()];
    renderPending();
    expect(screen.queryByText(/share cascade/)).not.toBeInTheDocument();
  });

  it("keeps writes from different events apart", () => {
    pending.data = [
      row({ id: "o1", cascade_id: "cas-aaaa" }),
      row({ id: "o2", cascade_id: "cas-bbbb" }),
    ];
    renderPending();
    // Two separate single-write groups, so neither gets the shared-cascade line.
    expect(screen.queryByText(/share cascade/)).not.toBeInTheDocument();
  });

  it("explains a disabled confirm in visible copy, not a tooltip", () => {
    summary.reachable = false;
    pending.data = [row()];
    renderPending();

    expect(screen.getByText(/Sending waits until Zitadel answers/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^Send / })).toBeDisabled();
  });

  // Zitadel not answering is ONE Notice, the shell's, above the page title. The
  // page used to add its own beneath the lede ("Zitadel is not answering."), so
  // the same fact was said twice, in two places, on this page only.
  it("leaves the Zitadel-not-answering Notice to the shell", () => {
    summary.reachable = false;
    pending.data = [row()];
    renderPending();

    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByText(/Zitadel is not answering/)).toBeNull();
  });
});

/**
 * Caused by: a name, never a bare handle standing in for one.
 */
describe("Pending changes · caused by", () => {
  it("names the bundle, and shows no handle", () => {
    bundles.data = [{ id: "bundle-1111-2222", name: "Woodshop access" }];
    pending.data = [row({ source: "bundle", source_ref: "bundle-1111-2222" })];
    renderPending();

    expect(screen.getByText("Woodshop access")).toBeInTheDocument();
    expect(screen.queryByText(/b_bund/)).not.toBeInTheDocument();
  });

  it("names the rule by the role that set it off (A-21 §Q3)", () => {
    rules.data = [
      {
        id: "rule-1111-2222",
        source_project: "p1",
        source_role: "trained",
        target_project: "p2",
        target_role: "door",
        holder_count: 3,
        created_at: "2026-01-01T00:00:00Z",
      },
    ];
    pending.data = [row({ source: "rule", source_ref: "rule-1111-2222" })];
    renderPending();

    expect(screen.getByText(/^Rule from Trained in/)).toBeInTheDocument();
    expect(screen.queryByText(/gives Door/)).not.toBeInTheDocument();
    expect(screen.queryByText(/R_rule/)).not.toBeInTheDocument();
  });

  it("names the role kept on the row, so editing the rule later doesn't rename it (task 1.6a)", () => {
    // The rule now starts from Visitor; the row was written when it started from Trained.
    rules.data = [
      {
        id: "rule-1111-2222",
        source_project: "p1",
        source_role: "visitor",
        target_project: "p1",
        target_role: "advanced",
        holder_count: 3,
        created_at: "2026-01-01T00:00:00Z",
      },
    ];
    pending.data = [
      row({ source: "rule", source_ref: "rule-1111-2222", rule_from: { project_id: "p1", role_key: "trained" } }),
    ];
    renderPending();

    expect(screen.getByText(/^Rule from Trained in/)).toBeInTheDocument();
    expect(screen.queryByText(/Visitor/)).not.toBeInTheDocument();
  });

  it("says Automatic rule for a rule since retired, even with the role kept on the row", () => {
    pending.data = [
      row({ op_type: "revoke", source: "rule", source_ref: "rule-gone", rule_from: { project_id: "p1", role_key: "trained" } }),
    ];
    renderPending();

    expect(screen.getByText("Automatic rule")).toBeInTheDocument();
    expect(screen.queryByText(/Rule from/)).not.toBeInTheDocument();
  });

  it("never leaves the handle as the only label, even before the lookup resolves", () => {
    pending.data = [row({ source: "bundle", source_ref: "bundle-9999-0000" })];
    renderPending();

    expect(screen.getByText("Bundle")).toBeInTheDocument();
    expect(screen.queryByText(/b_bund/)).not.toBeInTheDocument();
  });

  it("links What this set off to Change history, never showing the c_ handle", () => {
    pending.data = [row({ cascade_id: "cas-8841-aaaa" })];
    renderPending();

    const link = screen.getByRole("link", { name: /What this set off/ });
    expect(screen.queryByText(/c_8841/)).not.toBeInTheDocument();
    expect(link).toHaveAttribute("href", "/operations/cascades?cascade=cas-8841-aaaa");
  });

  // A grant made by hand has no edit behind it. It used to carry a bare dash
  // under "Given by hand", which read as a value that failed to load.
  it("shows no handle, and no dash, for a change made by hand", () => {
    pending.data = [row({ source: "direct", source_ref: undefined, cascade_id: undefined })];
    renderPending();

    const cell = screen.getByText("Given by hand").parentElement as HTMLElement;
    expect(cell.textContent).toBe("Given by hand");
  });

  // A project nothing could name is words, not a dash before the role.
  it("reads Unknown project, not a dash, before the role of a change", () => {
    pending.data = [row()];
    renderPending();

    expect(screen.getByText(/Unknown project/)).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/give —/);
  });
});

/**
 * A connected system's change has no project or roles. It used to read
 * "give /" and "Given by hand", which said nothing true.
 */
describe("Pending changes · a connected system's change", () => {
  const apply = (overrides: Partial<PendingRow> = {}) =>
    row({
      op_type: "apply",
      project_id: "",
      role_keys: [],
      source: "direct",
      source_ref: undefined,
      cascade_id: undefined,
      target: "truenas",
      ...overrides,
    });

  it("says which system and why, and that the check queued it", () => {
    pending.data = [apply({ initiated_by: "system:reconcile", reason: "Joins Staff." })];
    renderPending();

    expect(screen.getByText(/TrueNAS account:/)).toBeInTheDocument();
    expect(screen.getByText(/Joins Staff\./)).toBeInTheDocument();
    expect(screen.getByText("Check for differences")).toBeInTheDocument();
    expect(screen.queryByText("Given by hand")).not.toBeInTheDocument();
    expect(screen.queryByText(/^give$/)).not.toBeInTheDocument();
  });

  it("says what every such row does when it was queued before the reason was kept", () => {
    pending.data = [apply({ initiated_by: "system:reconcile" })];
    renderPending();

    expect(screen.getByText(/brought in line with their roles/)).toBeInTheDocument();
  });
});

/** route-pending.dc.html: search, a status on every row, a folding band for one edit. */
describe("Pending changes · board layout", () => {
  it("keeps Send enabled while there are changes to send, counting all of them", () => {
    pending.data = [row({ id: "o1" }), row({ id: "o2", cascade_id: "c2" })];
    renderPending();
    expect(screen.getByRole("button", { name: "Send 2 changes" })).toBeEnabled();
  });

  it("keeps a disabled Send changes, with no count, when nothing is waiting", () => {
    pending.data = [];
    renderPending();
    expect(screen.getByRole("button", { name: "Send changes" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: /Send 0/ })).not.toBeInTheDocument();
  });

  it("names no count until the list has been read", () => {
    load.loading = true;
    renderPending();
    expect(screen.getByRole("button", { name: "Send changes" })).toBeInTheDocument();
    expect(screen.queryByRole("searchbox", { name: /Search pending changes/ })).not.toBeInTheDocument();
  });

  it("has four columns, and the extra reason column is gone", () => {
    pending.data = [row()];
    renderPending();
    for (const heading of ["Who", "Change", "Caused by", "Waiting"]) {
      expect(screen.getByText(heading)).toBeInTheDocument();
    }
  });

  it("marks a role that always waits, and says a revocation also sends on its own", () => {
    pending.data = [
      row({ id: "o1", role_keys: ["supervisor"], wait_reason: "role_waits", cascade_id: "c1" }),
      row({ id: "o2", op_type: "revoke", cascade_id: "c2", sends_on_its_own: true }),
    ];
    renderPending();
    expect(screen.getByRole("img", { name: "Waits for you" })).toBeInTheDocument();
    expect(screen.getByText(/also sends on its own within a minute/)).toBeInTheDocument();
  });

  // The row says what the backend's rule says (sends_on_its_own), not what its
  // op_type suggests: a departed member's account switched off on a connected
  // system goes on its own; an ordinary change there waits for Send.
  it("says a revocation on a connected system (a departed member's account switched off) also sends on its own", () => {
    pending.data = [
      row({ id: "o3", op_type: "apply", target: "truenas", cascade_id: "c3", sends_on_its_own: true }),
    ];
    renderPending();
    expect(screen.getByText(/also sends on its own within a minute/)).toBeInTheDocument();
  });

  it("an ordinary change on a connected system waits for Send, and says nothing of going on its own", () => {
    pending.data = [row({ id: "o4", op_type: "apply", target: "truenas", cascade_id: "c4" })];
    renderPending();
    expect(screen.queryByText(/also sends on its own/)).toBeNull();
  });

  // S4: this list holds only pending and in-flight rows; a failed row is
  // terminal, so no line here may promise to try it again or show raw text.
  it("never promises to retry a failed row, nor shows the system's raw text", () => {
    pending.data = [row({ status: "failed", last_error: "no such role" })];
    renderPending();
    expect(screen.queryByText(/Syndra will try again/)).toBeNull();
    expect(screen.queryByText(/no such role/)).toBeNull();
  });

  // The one retry model: a change Zitadel didn't take says why, when Syndra
  // sends it again (in IST, whatever the browser's zone), and which try.
  it("shows a retrying change's next try in IST, and which try", () => {
    pending.data = [
      row({
        id: "o1",
        attempts: 1,
        not_before: "2026-11-05T08:35:00Z",
        retry: { state: "retrying", try: 2, of: 6, next_try: "2099-11-05T08:35:00Z" },
      }),
    ];
    renderPending();
    expect(
      screen.getByText("Zitadel didn't answer. Syndra sends it again at 14:05 (try 2 of 6)."),
    ).toBeInTheDocument();
  });

  it("a revocation that waits for you does not claim to send on its own", () => {
    pending.data = [row({ id: "o2", op_type: "revoke", wait_reason: "role_waits", cascade_id: "c2", sends_on_its_own: true })];
    renderPending();
    expect(screen.queryByText(/also sends on its own/)).toBeNull();
  });

  it("says a batch's shared reason once, in its band, not on every row", () => {
    const waits = { role_keys: ["supervisor"], wait_reason: "role_waits" };
    pending.data = [
      row({ id: "o1", user_id: "u1", ...waits }),
      row({ id: "o2", user_id: "u2", ...waits }),
    ];
    renderPending();
    const said = screen.getAllByText(/Supervisor always waits for you/);
    expect(said).toHaveLength(1);
    expect(said[0]).toHaveTextContent(/These 2 changes come from one edit/);
  });

  it("folds a batch to its band and opens it again", () => {
    pending.data = [
      row({ id: "o1", role_keys: ["alpha"] }),
      row({ id: "o2", role_keys: ["beta"] }),
    ];
    renderPending();
    const fold = screen.getByRole("button", { name: "Fold these 2 changes" });
    expect(fold).toHaveAttribute("aria-expanded", "true");
    fireEvent.click(fold);
    expect(screen.queryByText("alpha")).not.toBeInTheDocument();
    expect(screen.getByText(/These 2 changes come from one edit/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Open these 2 changes" }));
    expect(screen.getByText("alpha")).toBeInTheDocument();
  });

  it("gives a lone change no fold", () => {
    pending.data = [row()];
    renderPending();
    expect(screen.queryByRole("button", { name: /these \d changes/ })).not.toBeInTheDocument();
  });

  describe("search", () => {
    beforeEach(() => {
      names.users = { u1: "Zoey Stark", u2: "Tiffany Stratton" };
      pending.data = [
        row({ id: "o1", user_id: "u1", role_keys: ["booking"], cascade_id: "c1" }),
        row({ id: "o2", user_id: "u2", role_keys: ["welder"], cascade_id: "c2" }),
      ];
    });
    const type = (value: string) =>
      fireEvent.change(screen.getByRole("searchbox", { name: /Search pending changes/ }), {
        target: { value },
      });

    it("narrows by person, and says sending still sends all of them", () => {
      renderPending();
      type("tiffany");
      expect(screen.queryByText("Zoey Stark")).not.toBeInTheDocument();
      expect(screen.getByText("Tiffany Stratton")).toBeInTheDocument();
      expect(screen.getByText(/1 of the 2 changes match\. Sending sends all 2, in order\./)).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Send 2 changes" })).toBeEnabled();
    });

    it("keeps a narrowed batch's band, counting the whole edit and saying how much is shown", () => {
      pending.data = [
        row({ id: "o1", user_id: "u1", role_keys: ["booking"] }),
        row({ id: "o2", user_id: "u2", role_keys: ["welder"] }),
        row({ id: "o3", user_id: "u2", role_keys: ["laser"] }),
      ];
      renderPending();
      type("tiffany");
      expect(screen.getByText(/These 3 changes come from one edit/)).toBeInTheDocument();
      expect(screen.getByText(/They are sent together or not at all\. 2 of 3 shown\./)).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Fold these 3 changes" })).toBeInTheDocument();
    });

    it("keeps the band even when one row of the batch is all that matches", () => {
      pending.data = [
        row({ id: "o1", user_id: "u1", role_keys: ["booking"] }),
        row({ id: "o2", user_id: "u2", role_keys: ["welder"] }),
      ];
      renderPending();
      type("tiffany");
      expect(screen.getByText(/These 2 changes come from one edit/)).toBeInTheDocument();
      expect(screen.getByText(/1 of 2 shown\./)).toBeInTheDocument();
    });

    // A-05 §2.10: a search is not a new list. What matches holds still; what does not fades where it was.
    it("fades the changes a search drops, and holds the one that matches", () => {
      motionInTests();
      renderPending();
      const tiffany = screen.getByText("Tiffany Stratton");
      type("tiffany");
      expect(screen.getByText("Tiffany Stratton")).toBe(tiffany);
      expect(tiffany.closest("[data-leaving]")).toBeNull();
      expect(screen.getByText("Zoey Stark").closest("[data-leaving]")).not.toBeNull();
      expect(screen.getByText("Zoey Stark").closest("[data-closing]")).not.toBeNull();
    });

    it("narrows by role", () => {
      renderPending();
      type("booking");
      expect(screen.getByText("Zoey Stark")).toBeInTheDocument();
      expect(screen.queryByText("Tiffany Stratton")).not.toBeInTheDocument();
    });

    it("says so when nothing matches, rather than claiming nothing is waiting", () => {
      renderPending();
      type("zzz");
      expect(screen.getByText(/No pending change matches/)).toBeInTheDocument();
      expect(screen.queryByText("Nothing is waiting for you to send.")).not.toBeInTheDocument();
    });

    it("keeps the read line, and says nothing about order, when nothing is searched", () => {
      renderPending();
      expect(screen.queryByText("They are sent in this order.")).not.toBeInTheDocument();
      expect(screen.queryByText(/changes match/)).not.toBeInTheDocument();
    });
  });

  it("shows the resolved empty state with no search, and Send off", () => {
    renderPending();
    expect(screen.getByText("Nothing is waiting for you to send.")).toBeInTheDocument();
    expect(screen.queryByRole("searchbox", { name: /Search pending changes/ })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^Send / })).toBeDisabled();
  });
});

/**
 * The operator's reason, where the change is kept (task 1.8a): quoted once on
 * each Zitadel row that has one, nothing when empty. A connected system's row
 * says its reason as its change, unquoted.
 */
describe("Pending changes · the reason", () => {
  it("quotes the operator's reason on every row of the change, once each", () => {
    pending.data = [
      row({ id: "o1", source: "bundle", source_ref: "b1", reason: "term start", said: "term start" }),
      row({ id: "o2", role_keys: ["advanced"], reason: "term start", said: "term start" }),
    ];
    renderPending();
    expect(screen.getAllByText("“term start”")).toHaveLength(2);
  });

  // The reason column also holds Syndra's own labels; the backend's `said` leaves them out.
  it("never quotes a label of Syndra's kept as the reason", () => {
    pending.data = [
      row({ id: "o1", op_type: "revoke", source: "direct", source_ref: "g1", reason: "Direct access removal" }),
      row({ id: "o2", role_keys: ["advanced"], reason: "Mapping rule cascade" }),
    ];
    renderPending();
    expect(screen.queryByText(/“/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Direct access removal|Mapping rule cascade/)).not.toBeInTheDocument();
  });

  it("says nothing where none was given", () => {
    pending.data = [row({ id: "o1", source: "direct", source_ref: "" })];
    renderPending();
    expect(screen.queryByText(/“/)).not.toBeInTheDocument();
  });

  it("leaves a connected system's reason as its change, unquoted", () => {
    pending.data = [
      row({ id: "o1", op_type: "apply", target: "truenas", project_id: "", role_keys: [], reason: "home quota raised" }),
    ];
    renderPending();
    expect(screen.getByText(/home quota raised/)).toBeInTheDocument();
    expect(screen.queryByText(/“home quota raised”/)).not.toBeInTheDocument();
  });
});
