// @vitest-environment jsdom
import { motionInTests } from "@/test-utils/motion";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, within } from "@testing-library/react";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Home } from "@/components/home/Home";
import { TINT_MS } from "@/lib/motion";
import type { SessionUser } from "@/lib/session";

// route-home, layout 1c (chosen 2 Oct 2026): "Time-sensitive" on the left, work that
// changes on its own if you wait; "When you're ready" on the right, work that only waits.
// #27: a block with nothing in it gives up its seat, and the line under the headline says
// what was checked and is clear, so a missing block never reads as a missing check.

const state = vi.hoisted(() => ({
  advanced: true,
  requests: [] as unknown[],
  accounts: [] as unknown[],
  indicators: { unconfirmed_revocations: 0, holds_due: 0 } as Record<string, unknown>,
  indicatorsReal: true,
  governance: {} as Record<string, unknown>,
  onboarding: { welcome_bundle_configured: true, missed: [] as Array<{ user_id: string }> },
}));

const quiet = () => ({
  pending_requests: [],
  expiring_grants: [] as unknown[],
  cleanup_hints: [],
  pending_propagation: { count: 0, zitadel_reachable: true },
  drift: { count: 0, top: [] },
  unreconciled_targets: [] as unknown[],
  stopped_systems: [] as unknown[],
  merge_findings: 0,
  unconfirmed_writes: { count: 0, top: [] },
});

vi.mock("@/lib/queries/useServiceAccounts", () => ({
  useServiceAccounts: () => ({ data: state.accounts, isLoading: false, error: null, refetch: vi.fn() }),
  serviceAccountHref: (id: string) => `/system/service-accounts/${id}`,
}));
vi.mock("@/lib/queries/useGovernance", () => ({
  useGovernanceSummary: () => ({
    data: state.governance,
    isLoading: false,
    error: null,
    refetch: vi.fn(),
  }),
}));
vi.mock("@/lib/queries/useRequests", () => ({
  useRequestsAdmin: () => ({ data: state.requests, isLoading: false, error: null, refetch: vi.fn() }),
  useDecideRequest: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));
vi.mock("@/lib/queries/usePropagation", () => ({
  useGaveUpPropagations: () => ({ data: [] }),
  useMarkGaveUpSeen: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useDrainPropagations: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));
vi.mock("@/lib/queries/useUsers", () => ({
  useCreateGrant: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useUserAccess: () => ({ data: undefined }),
}));
vi.mock("@/lib/queries/useTargets", () => ({
  useTargets: () => ({ data: [{ target: "truenas", registered: true }], isLoading: false }),
}));
vi.mock("@/lib/queries/useOperations", () => ({
  useMissedOnboarding: () => ({ data: state.onboarding, isLoading: false, error: null, refetch: vi.fn() }),
}));
vi.mock("@/lib/queries/useIndicators", () => ({
  useAutoRetry: () => true,
  useIndicatorsRead: () => ({
    data: state.indicators,
    isPlaceholderData: !state.indicatorsReal,
  }),
}));
vi.mock("@/lib/ui-view", () => ({
  useIsAdvanced: () => state.advanced,
  useUiView: () => ({ view: "basic", setView: () => {} }),
}));
vi.mock("@/components/home/Makerspace", () => ({ Makerspace: () => <div /> }));
vi.mock("@/components/requests/Holding", () => ({ HoldingNote: () => null, alreadyHeld: () => false, ApproveButton: ({ onClick }: { onClick: () => void }) => <button type="button" onClick={onClick}>Approve</button> }));

const session = { id: "op", name: "Kanishk", email: "k@example.org" } as unknown as SessionUser;

function renderHome() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Home session={session} />
    </QueryClientProvider>,
  );
}

const request = {
  id: "r1",
  requester_id: "u7",
  project_id: "pLaser",
  role_key: "supervisor",
  justification: "Evening inductions.",
  status: "pending",
  created_at: "2026-10-16T06:00:00Z",
};

const grant = { id: "g1", user_id: "u3", project_id: "pLaser", role_key: "operator", expires_at: "2099-01-01T00:00:00Z" };

function everyBlock() {
  state.requests = [request];
  state.onboarding = { welcome_bundle_configured: true, missed: [{ user_id: "u9" }] };
  state.accounts = [{ id: "sa1", name: "Laser kiosk", owner_id: "" }];
  state.indicators = { unconfirmed_revocations: 0, holds_due: 0, retrying: 1, gave_up: 1, auto_retry: true, unconfirmed_operations: { truenas: 2 } };
  state.governance = {
    ...quiet(),
    expiring_grants: [grant],
    pending_propagation: { count: 12, zitadel_reachable: true },
    drift: { count: 4, top: [] },
    unreconciled_targets: [{ target: "truenas", since: "2026-10-01T22:10:00Z", reason: "refused" }],
    stopped_systems: [{ target: "truenas", product: "TrueNAS", removals: 1 }],
    merge_findings: 3,
    unconfirmed_writes: { count: 1, top: [{ id: "w1", op_type: "grant", user_id: "u3", sent_at: "2026-10-02T09:12:00Z" }] },
  };
}

beforeEach(() => {
  state.advanced = true;
  state.requests = [];
  state.accounts = [];
  state.onboarding = { welcome_bundle_configured: true, missed: [] };
  state.indicators = { unconfirmed_revocations: 0, holds_due: 0 };
  state.indicatorsReal = true;
  state.governance = quiet();
});

describe("Home's two columns", () => {
  // Every card Home can draw is drawn here, so the layout guards (test-setup, starvedShares) see each
  // one's rows. Counted off the source, so a new card is not let past by a fixture that leaves it empty.
  it("puts each block type in its column, in the board's order", () => {
    everyBlock();
    renderHome();

    const left = screen.getByRole("region", { name: "Time-sensitive" });
    const right = screen.getByRole("region", { name: "When you're ready" });
    const titles = (column: HTMLElement) =>
      within(column)
        .getAllByTestId("card-count")
        .map((n) => n.previousElementSibling?.textContent);

    expect(titles(left)).toEqual([
      "Drift",
      "Sent again on its own",
      "Direct access ending soon",
      "Systems Syndra could not check",
      "Systems that didn't do what Syndra asked",
      "Sent, and not seen back yet",
    ]);
    expect(titles(right)).toEqual([
      "Open requests",
      "New people without a bundle",
      "Service accounts to look at",
      "Waiting on a decision",
      "Not confirmed",
      "Pending changes",
    ]);
    // Limit: only Home.tsx is counted, so a card defined in another file is not.
    const source = readFileSync(join(dirname(fileURLToPath(import.meta.url)), "../Home.tsx"), "utf8");
    expect(screen.getAllByTestId("card-count")).toHaveLength(source.match(/<CardHeader\b/g)!.length);
  });

  it("says what each column is for", () => {
    everyBlock();
    renderHome();
    expect(screen.getByText("Access ends, stays wrong, or goes unseen if you wait.")).toBeTruthy();
    expect(screen.getByText("Nothing changes until you act.")).toBeTruthy();
  });

  // D-1 pass 3 (Q6, recommended, pending owner): the two groups stack, a region apart; a group with
  // nothing in it leaves, and the other takes the page's width, not half of it.
  it("a group with nothing in it leaves, and the other stands alone at full width", () => {
    state.requests = [request];
    renderHome();

    expect(screen.queryByRole("region", { name: "Time-sensitive" })).toBeNull();
    const ready = screen.getByRole("region", { name: "When you're ready" });
    const stack = ready.closest(".unfold")!.parentElement!;
    expect(stack.className).toContain("flex-col");
    expect(stack.className).toContain("gap-(--region-gap)");
    expect(stack.className).not.toMatch(/grid-cols-2/);
  });

  it("heads each group as a region, and sets its blocks two across where each can be 600 wide", () => {
    everyBlock();
    renderHome();
    for (const name of ["Time-sensitive", "When you're ready"]) {
      const group = screen.getByRole("region", { name });
      expect(within(group).getByRole("heading", { level: 2, name })).toHaveClass("type-section-title");
      const blocks = group.querySelector("[data-home-blocks]") as HTMLElement;
      expect(blocks.className).toContain("grid-cols-[repeat(auto-fit,minmax(min(100%,600px),1fr))]");
      expect(blocks.className).toContain("gap-4");
    }
  });

  // 5b: a block that empties while you are here is not unmounted; it fades, then its gap closes.
  it("a block that empties while you are here folds instead of vanishing", () => {
    Object.defineProperty(Element.prototype, "getAnimations", { value: () => [], configurable: true }); motionInTests(); // Unfold asks stillMotion() first
    try {
      everyBlock();
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const home = () => (
        <QueryClientProvider client={client}>
          <Home session={session} />
        </QueryClientProvider>
      );
      const view = render(home());
      expect(screen.getByText("Direct access ending soon")).toBeTruthy();

      state.governance = { ...(state.governance as object), expiring_grants: [] };
      view.rerender(home());

      // Still on screen, still the block it was, closing; the rest of its column has not moved.
      const folding = screen.getByText("Direct access ending soon").closest(".unfold")!;
      expect(folding).toHaveAttribute("data-phase", "closing");
      expect(screen.getByText("Drift")).toBeTruthy();
    } finally {
      delete (Element.prototype as { getAnimations?: unknown }).getAnimations;
    }
  });

  // A-08 §3: one switch moves everything one way. Advanced's blocks open by Unfold, Basic's own
  // sentence folds away, and the blocks both views have hold still.
  it("switching Basic to Advanced opens its blocks by Unfold and folds Basic's footnote", () => {
    Object.defineProperty(Element.prototype, "getAnimations", { value: () => [], configurable: true }); motionInTests(); // Unfold asks stillMotion() first
    try {
      state.advanced = false;
      state.requests = [request];
      state.governance = { ...quiet(), expiring_grants: [grant], drift: { count: 3, top: [] } };
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const home = () => (
        <QueryClientProvider client={client}>
          <Home session={session} />
        </QueryClientProvider>
      );
      const view = render(home());
      const requests = screen.getByText("Open requests");
      expect(screen.queryByRole("link", { name: "Review on Drift" })).toBeNull();
      const footnote = screen.getByRole("link", { name: "Drift" });
      expect(footnote.closest(".unfold")).toHaveAttribute("data-phase", "open");

      state.advanced = true;
      view.rerender(home());

      expect(screen.getByText("Open requests")).toBe(requests);
      expect(screen.getByRole("link", { name: "Review on Drift" }).closest(".unfold")).toHaveAttribute(
        "data-phase",
        "opening",
      );
      // Folding, not gone: it fades first and its gap closes after.
      expect(screen.getByRole("link", { name: "Drift", hidden: true }).closest(".unfold")).toHaveAttribute(
        "data-phase",
        "closing",
      );
    } finally {
      delete (Element.prototype as { getAnimations?: unknown }).getAnimations;
    }
  });

  // The calm line and the block grid hand over by Unfold, not by a ternary: the switch (or a
  // read) that flips one flips the other, and neither may swap in a single frame.
  it("hands the calm line over to the grid by Unfold when Advanced brings work", () => {
    Object.defineProperty(Element.prototype, "getAnimations", { value: () => [], configurable: true }); motionInTests(); // Unfold asks stillMotion() first
    vi.useFakeTimers();
    try {
      state.advanced = false;
      state.governance = { ...quiet(), drift: { count: 3, top: [] } };
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const home = () => (
        <QueryClientProvider client={client}>
          <Home session={session} />
        </QueryClientProvider>
      );
      const view = render(home());
      expect(screen.getByText("Nothing here needs you.").closest(".unfold")).toHaveAttribute("data-phase", "open");
      expect(screen.queryByText("Drift")).toBeNull();

      state.advanced = true;
      view.rerender(home());

      expect(screen.getByText("Nothing here needs you.").closest(".unfold")).toHaveAttribute("data-phase", "closing");
      // The grid opens one tint behind the calm line's fade, so no frame shows both words at rest.
      expect(screen.queryByText("Drift")).toBeNull();
      act(() => void vi.advanceTimersByTime(TINT_MS));
      expect(screen.getByText("Drift").closest(".unfold[data-phase]")).not.toBeNull();
      expect(screen.getByRole("region", { name: "Time-sensitive" })).toBeTruthy();
    } finally {
      vi.useRealTimers();
      delete (Element.prototype as { getAnimations?: unknown }).getAnimations;
    }
  });

  it("Basic: expiring access is time-sensitive, requests wait", () => {
    state.advanced = false;
    state.requests = [request];
    state.governance = { ...quiet(), expiring_grants: [grant] };
    renderHome();

    expect(
      within(screen.getByRole("region", { name: "Time-sensitive" })).getByText("Direct access ending soon"),
    ).toBeTruthy();
    expect(
      within(screen.getByRole("region", { name: "When you're ready" })).getByText("Open requests"),
    ).toBeTruthy();
  });
});

describe("the line under the headline", () => {
  it("names what was checked and is clear, each name a link", () => {
    everyBlock();
    renderHome();

    const line = screen.getByText(/Checked, nothing waiting/).parentElement!;
    expect(within(line).getByRole("link", { name: "Unfinished revocations" }).getAttribute("href")).toBe(
      "/governance/unconfirmed-revocations",
    );
    expect(within(line).getByRole("link", { name: "Holds due" }).getAttribute("href")).toBe("/review/holds");
    // A block that is on the page is not "nothing waiting".
    expect(within(line).queryByRole("link", { name: "Drift" })).toBeNull();
    expect(within(line).queryByRole("link", { name: "Requests" })).toBeNull();
  });

  // A-24 frame 2p drew the lines 24px apart on a phone. Staging, 19 Nov: lifted by -10px either side to keep the lines 24px apart, each link's 44px reach
  // covered the link on the line above and the Claims line. The floor is 44px (`--tap`: WCAG 2.5.5 AAA
  // and Apple's HIG, above 2.5.8's 24px), and two targets must not overlap. The reach is the line's own
  // until desktop, and a wrapped link never starts its line with a typed separator.
  it("keeps its links' 44px reach as their own line on a phone, never over the line above", () => {
    everyBlock();
    renderHome();
    const line = screen.getByText(/Checked, nothing waiting/).parentElement!;
    const links = within(line).getAllByRole("link");
    expect(links.length).toBeGreaterThan(0);
    for (const link of links) {
      expect(link).toHaveClass("min-h-[var(--tap)]", "desktop:min-h-0");
      expect(link.className).not.toMatch(/(^|\s)-m[ty]?-/);
    }
    expect(line.textContent).not.toContain("·");
  });

  it("a block that left because it is clear is named instead", () => {
    state.requests = [request];
    renderHome();

    const line = screen.getByText(/Checked, nothing waiting/).parentElement!;
    for (const name of ["Expiring access", "Drift", "Pending changes", "Unfinished revocations", "Holds due"]) {
      expect(within(line).getByRole("link", { name })).toBeTruthy();
    }
    expect(within(line).queryByRole("link", { name: "Requests" })).toBeNull();
  });

  it("never names something that has something waiting", () => {
    everyBlock();
    state.indicators = { unconfirmed_revocations: 2, holds_due: 1 };
    renderHome();
    expect(screen.queryByText(/Checked, nothing waiting/)).toBeNull();
  });

  it("does not claim what it has not read: revocations and holds wait for a real read", () => {
    everyBlock();
    state.indicatorsReal = false;
    renderHome();
    expect(screen.queryByRole("link", { name: "Unfinished revocations" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Holds due" })).toBeNull();
  });

  it("Basic names only the places Basic shows", () => {
    state.advanced = false;
    state.requests = [request];
    renderHome();
    const line = screen.getByText(/Checked, nothing waiting/).parentElement!;
    expect(within(line).getByRole("link", { name: "Expiring access" })).toBeTruthy();
    expect(within(line).queryByRole("link", { name: "Drift" })).toBeNull();
  });
});

describe("the calm line when nothing needs you", () => {
  it("is one line, and no second list of what was checked", () => {
    renderHome();
    expect(screen.getByText("Nothing here needs you.")).toBeTruthy();
    expect(screen.queryByText(/Checked, nothing waiting/)).toBeNull();
    expect(screen.queryByRole("region", { name: "Time-sensitive" })).toBeNull();
    expect(screen.queryByRole("region", { name: "When you're ready" })).toBeNull();
  });
});
