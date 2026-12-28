// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Home } from "@/components/home/Home";
import type { SessionUser } from "@/lib/session";

/**
 * The headline on Today is arithmetic over six counts, and one of them had no
 * block on the page. "Six things need you" over a page carrying five is worse
 * than a missing number: it sends somebody hunting for a screen that is not
 * there, and then leaves them assuming they misread the page.
 */
const state = vi.hoisted(() => ({
  advanced: true,
  reason: "target_unreachable",
  stopped: [] as Array<{ target: string; product?: string; removals: number }>,
  unvouched: true,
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
      unreconciled_targets: state.unvouched
        ? [{ target: "truenas", since: new Date(Date.now() - 3600_000).toISOString(), reason: state.reason }]
        : [],
      merge_findings: 0,
      stopped_systems: state.stopped,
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
  state.reason = "target_unreachable";
  state.stopped = [];
  state.unvouched = true;
});


describe("why a system could not be checked", () => {
  it("says it in words, not in the value the row stores", async () => {
    state.reason = "target_unreachable";
    renderHome();

    expect(await screen.findByText(/did not answer when Syndra last tried/i)).toBeTruthy();
    expect(screen.queryByText("target_unreachable")).toBeNull();
  });

  it("tells apart the reason that needs fixing from the one that needs waiting", async () => {
    state.reason = "read_refused";
    renderHome();

    expect(await screen.findByText(/something to fix rather than wait out/i)).toBeTruthy();
  });

  // 7t-3: an add-on older than this Syndra is neither waited out nor fixed on
  // the system: the add-on is updated.
  it("says an outdated add-on is to be updated", async () => {
    state.reason = "addon_outdated";
    renderHome();

    expect(await screen.findByText(/add-on is older than this Syndra.*Update the add-on from the same release/i)).toBeTruthy();
  });

  // A version hold is its own reason, never "older than this Syndra" (PR 282 fix round 2, UNVERIFIED 4).
  it("says a system its add-on holds changed, never that the add-on is old", async () => {
    state.reason = "addon_held";
    renderHome();

    expect(await screen.findByText("It changed functions Syndra uses, so Syndra can't check it. Update the add-on.")).toBeTruthy();
    expect(screen.queryByText(/older than this Syndra/)).toBeNull();
  });

  // A reason nobody has worded yet is still said, in a general sentence, never as its code.
  it("says an unrecognised reason in words, not as its code", async () => {
    state.reason = "some_new_reason";
    renderHome();

    expect(await screen.findByText("It could not be checked, and Syndra has no words for why.")).toBeTruthy();
    expect(screen.queryByText("some_new_reason")).toBeNull();
  });

  // The caveat once sat inline in the sentence and its box overlapped the name and the time.
  it("puts the caveat on its own block, not inside the sentence", async () => {
    renderHome();

    const caveat = await screen.findByText(/Nothing found on it means nothing was looked at/i);
    expect(caveat.tagName).toBe("DIV");
    expect(caveat.className).toContain("mt-1");
    expect(caveat.closest("strong")).toBeNull();
    expect(caveat.parentElement?.querySelector("strong")?.contains(caveat)).toBe(false);
  });
});

// 9j.4b: a function the add-on stopped after its app accepted a change twice
// and didn't make it (design-version-check §12.2, §12.5's Home row). A
// narrowed record leaves the version report unchanged and still shows here.
describe("a system that didn't do what Syndra asked", () => {
  it("names the product and the system, counts who left, and opens the system", async () => {
    state.stopped = [{ target: "storage", product: "TrueNAS", removals: 2 }];
    renderHome();

    expect(await screen.findByText(/TrueNAS didn.t do what Syndra asked on Storage\. 2 people who left still have access\./)).toBeTruthy();
    expect(screen.getByRole("link", { name: /Open Storage/ }).getAttribute("href")).toBe("/system/targets/storage");
  });

  it("says one person, and says no one when none is kept", async () => {
    state.stopped = [{ target: "storage", product: "TrueNAS", removals: 1 }];
    const { unmount } = renderHome();
    expect(await screen.findByText(/1 person who left still has access\./)).toBeTruthy();
    unmount();

    state.stopped = [{ target: "storage", product: "TrueNAS", removals: 0 }];
    renderHome();
    expect(await screen.findByText(/TrueNAS didn.t do what Syndra asked on Storage\.$/)).toBeTruthy();
    expect(screen.queryByText(/who left/)).toBeNull();
  });

  // Fix round 1, P1: the group's own Unfold once left it out, so a stopped
  // system alone was counted by the headline and drawn nowhere.
  it("shows when it is the only thing, in Advanced and in Basic", async () => {
    state.unvouched = false;
    state.stopped = [{ target: "storage", product: "TrueNAS", removals: 0 }];
    for (const advanced of [true, false]) {
      state.advanced = advanced;
      const { unmount } = renderHome();
      expect(await screen.findByText("Systems that didn't do what Syndra asked")).toBeTruthy();
      expect(screen.getByText(/TrueNAS didn.t do what Syndra asked on Storage\./)).toBeTruthy();
      unmount();
    }
  });

  it("says the system once when its product is not known", async () => {
    state.stopped = [{ target: "storage", removals: 0 }];
    renderHome();
    expect(await screen.findByText(/^Storage didn.t do what Syndra asked\.$/)).toBeTruthy();
  });
});
