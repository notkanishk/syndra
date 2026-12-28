// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Home } from "@/components/home/Home";
import type { SessionUser } from "@/lib/session";

/**
 * A write Zitadel accepted is not the same fact as a write Zitadel has since
 * shown back — `one-truth-many-checks` gave the gap between them a name and a
 * threshold, and this is the block that makes it visible. It must only ever
 * show what the backend has already decided is old enough to be a finding:
 * the threshold lives once, on the backend, so this page never guesses at its
 * own answer to "how long is too long" — the frontend only renders the count
 * and the list it is handed, and asserts they agree.
 */
const state = vi.hoisted(() => ({
  advanced: true,
  unconfirmed: { count: 0, top: [] as Array<Record<string, unknown>> },
}));

vi.mock("@/lib/queries/useServiceAccounts", () => ({
  useServiceAccounts: () => ({ data: [], isLoading: false, error: null, refetch: vi.fn() }),
  serviceAccountHref: (id: string) => `/system/service-accounts/${id}`,
}));
vi.mock("@/lib/queries/useGovernance", () => ({
  useGovernanceSummary: () => ({
    data: {
      pending_requests: [],
      expiring_grants: [],
      cleanup_hints: [],
      pending_propagation: { count: 0, zitadel_reachable: true },
      drift: { count: 0, top: [] },
      unreconciled_targets: [],
      merge_findings: 0,
      unconfirmed_writes: state.unconfirmed,
    },
    isLoading: false,
    error: null,
    refetch: vi.fn(),
  }),
}));
vi.mock("@/lib/queries/useRequests", () => {
  // One array, as the query cache gives: a fresh one per render reads as a new list.
  const none: never[] = [];
  return {
    useRequestsAdmin: () => ({ data: none, isLoading: false, error: null, refetch: vi.fn() }),
    useDecideRequest: () => ({ mutate: vi.fn(), isPending: false }),
  };
});
vi.mock("@/lib/queries/usePropagation", () => ({
  useDrainPropagations: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));
vi.mock("@/lib/queries/useUsers", () => ({
  useCreateGrant: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));
vi.mock("@/lib/queries/useTargets", () => ({
  useTargets: () => ({ data: [{ target: "truenas", registered: true }], isLoading: false }),
}));
vi.mock("@/lib/queries/useOperations", () => ({
  useMissedOnboarding: () => ({
    data: EMPTY_REPORT,
    isLoading: false,
    error: null,
    refetch: vi.fn(),
  }),
}));
vi.mock("@/lib/ui-view", () => ({
  useIsAdvanced: () => state.advanced,
  useUiView: () => ({ view: "basic", setView: () => {} }),
}));
vi.mock("@/components/home/Makerspace", () => ({ Makerspace: () => <div /> }));
vi.mock("@/components/names", async () => {
  const actual = await vi.importActual<typeof import("@/components/names")>("@/components/names");
  return {
    ...actual,
    UserName: ({ id }: { id: string | null | undefined }) => <a href={`/users/${id}`}>{id}</a>,
    UserAvatar: () => <span />,
    RoleRef: ({ roleKey }: { roleKey: string | null | undefined }) => <span>{roleKey}</span>,
  };
});

// One object, as the query cache gives: a fresh one per render reads as a new list.
const EMPTY_REPORT = { welcome_bundle_configured: true, missed: [] };

const session = { id: "u1", name: "Charlotte", email: "charlotte@example.org" } as unknown as SessionUser;

function renderHome() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Home session={session} />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  state.advanced = true;
  state.unconfirmed = { count: 0, top: [] };
});

describe("Home shows a write Zitadel accepted and has not confirmed", () => {
  it("stays off the page when nothing is old enough to be a finding — an empty state, not a fault", async () => {
    renderHome();
    await screen.findByText(/last checked/);
    expect(screen.queryByText("Sent, and not seen back yet")).toBeNull();
    expect((await screen.findAllByText(/Nothing here needs you/)).length).toBeGreaterThan(0);
  });

  it("never appears for a write the backend already confirmed — count 0 means no block", async () => {
    // A confirmed write never reaches this summary field at all (the backend
    // only lists rows with confirmed_at IS NULL past the threshold); count 0
    // stands in for that case here since the frontend cannot see confirmed_at
    // directly and must trust the backend's count.
    state.unconfirmed = { count: 0, top: [] };
    renderHome();
    expect(await screen.findByText(/last checked/)).toBeTruthy();
    expect(screen.queryByText("Sent, and not seen back yet")).toBeNull();
  });

  it("says what happened, what it is not, and names the age", async () => {
    state.unconfirmed = {
      count: 1,
      top: [
        {
          id: "outbox-1",
          op_type: "grant",
          user_id: "u-pending",
          project_id: "p1",
          role_keys: ["member"],
          applied_at: new Date(Date.now() - 45 * 60 * 1000).toISOString(),
        },
      ],
    };
    renderHome();

    expect(await screen.findByText("Sent, and not seen back yet")).toBeTruthy();
    // What happened, in one sentence.
    expect(screen.getByText(/Zitadel accepted this change and hasn.t shown it back yet/)).toBeTruthy();
    expect(screen.getByText(/If one stays, open the person to see what they hold\./)).toBeTruthy();
    // The age — the reason it is on screen at all.
    expect(screen.getByText(/45 min ago/)).toBeTruthy();
    // The name is the one link to their page; no second button to the same place.
    expect(screen.getByRole("link", { name: "u-pending" })).toHaveAttribute("href", "/users/u-pending");
    expect(screen.queryByRole("link", { name: "Look at their access" })).toBeNull();
  });

  it("keeps the header count and the list in agreement", async () => {
    state.unconfirmed = {
      count: 2,
      top: [
        {
          id: "outbox-1",
          op_type: "grant",
          user_id: "u-a",
          project_id: "p1",
          role_keys: ["member"],
          applied_at: new Date().toISOString(),
        },
        {
          id: "outbox-2",
          op_type: "revoke",
          user_id: "u-b",
          project_id: "p1",
          role_keys: ["member"],
          applied_at: new Date().toISOString(),
        },
      ],
    };
    renderHome();

    await screen.findByText("Sent, and not seen back yet");
    expect(screen.getByRole("link", { name: "u-a" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "u-b" })).toBeTruthy();
    expect(screen.getByText(/to revoke it$/)).toBeTruthy();
    // "grant" stays out of UI text, and the write is said as a verb.
    expect(screen.queryByText(/A grant|A revocation/)).toBeNull();
  });

  it("draws no roles seat for a row with no roles, and caps the rows at five", async () => {
    state.unconfirmed = {
      count: 7,
      top: Array.from({ length: 7 }, (_, i) => ({
        id: `outbox-${i}`,
        op_type: "grant",
        user_id: `u-${i}`,
        project_id: "p1",
        applied_at: new Date().toISOString(),
      })),
    };
    renderHome();

    await screen.findByText("Sent, and not seen back yet");
    expect(screen.queryByText("—")).toBeNull();
    expect(screen.getAllByRole("link", { name: /^u-\d$/ })).toHaveLength(5);
    expect(screen.getByRole("link", { name: "and 2 more" })).toHaveAttribute("href", "/users?attention=unseen");
  });

  it("counts toward the headline in Advanced", async () => {
    state.unconfirmed = { count: 1, top: [] };
    renderHome();
    expect(await screen.findByText("One thing needs you.")).toBeTruthy();
  });

  // Basic's headline does not count it, so Basic must not show the block: the
  // count and the block have to agree about which view they are in.
  it("drops out of Basic entirely", async () => {
    state.unconfirmed = { count: 1, top: [] };
    state.advanced = false;
    renderHome();
    expect((await screen.findAllByText(/Nothing here needs you/)).length).toBeGreaterThan(0);
    expect(screen.queryByText("Sent, and not seen back yet")).toBeNull();
  });

  // RULES: a reason is what someone reads to decide, so it wraps in full on a
  // phone too. It used to be cut off ("A grant, accepted 2 ...").
  it("wraps the reason instead of cutting it off", async () => {
    state.unconfirmed = {
      count: 1,
      top: [
        {
          id: "outbox-1",
          op_type: "grant",
          user_id: "u-a",
          project_id: "p1",
          role_keys: ["member"],
          applied_at: new Date().toISOString(),
        },
      ],
    };
    renderHome();

    await screen.findByText("Sent, and not seen back yet");
    const reason = screen.getByText(/to give it$/);
    expect(reason.className).not.toContain("truncate");
    expect(reason.className).toContain("[text-wrap:pretty]");
  });

  // jsdom has no layout: the classes are the rule.
  it("keeps the roles cell on a row with no roles, and no empty seat line on a phone", async () => {
    state.unconfirmed = {
      count: 1,
      top: [{ id: "outbox-1", op_type: "grant", user_id: "u-a", project_id: "p1", applied_at: new Date().toISOString() }],
    };
    renderHome();

    const row = (await screen.findByRole("link", { name: "u-a" })).closest("[data-card-row]") as HTMLElement;
    const roles = row.querySelector('[class*="tablet:w-[250px]"]') as HTMLElement;
    expect(roles).toBeTruthy();
    expect(roles.textContent).toBe("");
    expect(roles.className).toContain("max-tablet:empty:hidden");
    expect(row.className).toContain("max-tablet:[&>[data-action-seat]:empty]:hidden");
  });
});
