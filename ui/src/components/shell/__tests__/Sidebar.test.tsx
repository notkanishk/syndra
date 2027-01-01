// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import Sidebar from "@/components/shell/Sidebar";
import { navLeaves, OPERATOR_NAV } from "@/lib/nav";
import type { Indicators } from "@/lib/queries/useIndicators";

const pathname = vi.hoisted(() => ({ value: "/" }));
const view = vi.hoisted(() => ({ audience: "operator" as string, isOperator: true }));
const indicators = vi.hoisted(() => ({
  data: undefined as Indicators | undefined,
  isPlaceholderData: false,
}));
const targets = vi.hoisted(() => ({ data: [] as Array<{ target: string; name: string }> }));
const mine = vi.hoisted(() => ({ data: [] as Array<{ target: string; name: string; kind?: string }> }));

vi.mock("next/navigation", () => ({ usePathname: () => pathname.value }));
vi.mock("@/lib/viewer", () => ({ useViewer: () => view }));
vi.mock("@/lib/queries/useTargets", () => ({
  useTargets: () => targets,
}));
vi.mock("@/lib/queries/useMySystems", () => ({
  useMySystems: () => mine,
}));
vi.mock("@/lib/queries/useIndicators", async (original) => ({
  ...(await original<typeof import("@/lib/queries/useIndicators")>()),
  useIndicators: () => indicators,
}));

function renderRail() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Sidebar />
    </QueryClientProvider>,
  );
}

function railOrder(): string[] {
  return within(screen.getByRole("navigation", { name: "Main navigation" }))
    .getAllByRole("link")
    .map((link) => link.textContent?.replace(/\d+$/, "").trim() ?? "");
}

beforeEach(() => {
  pathname.value = "/";
  view.audience = "operator";
  view.isOperator = true;
  indicators.data = undefined;
  indicators.isPlaceholderData = false;
  targets.data = [];
  mine.data = [];
});

describe("the rail's stable structure", () => {
  // The prohibition: the previous sidebar injected a Drift section at the top
  // when its count went non-zero, pushing every other item down under the
  // operator's cursor mid-click.
  it("does not move a single row when counts go from zero to non-zero", () => {
    indicators.data = {
      pending_requests: 0,
      expiring_grants: 0,
      holds_due: 0,
      pending_propagation: 0,
      drift: 0,
      unconfirmed_revocations: 0,
    revocations_escalated: false,
    zitadel_reachable: true,
    };
    view.audience = "operator";
    const { unmount } = renderRail();
    const quiet = railOrder();
    unmount();

    indicators.data = {
      pending_requests: 3,
      expiring_grants: 1,
      holds_due: 0,
      pending_propagation: 2,
      drift: 12,
      unconfirmed_revocations: 0,
    revocations_escalated: false,
    zitadel_reachable: false,
    };
    renderRail();
    expect(railOrder()).toEqual(quiet);
  });

  it("keeps a zero-count row in its seat with a hollow zero", () => {
    indicators.data = {
      pending_requests: 0,
      expiring_grants: 0,
      holds_due: 0,
      pending_propagation: 0,
      drift: 0,
      unconfirmed_revocations: 0,
    revocations_escalated: false,
    zitadel_reachable: true,
    };
    view.audience = "operator";
    renderRail();

    const drift = screen.getByRole("link", { name: /Drift/ });
    expect(drift).toBeInTheDocument();
    expect(drift.textContent).toContain("0");
  });

  // A read that never lands leaves the query's placeholder zeros in place. They
  // are not readings: a hollow 0 would say "nothing waiting" about a count nobody has.
  it("shows no badge, not a zero, while the counts are placeholders", () => {
    indicators.data = {
      pending_requests: 0,
      expiring_grants: 0,
      holds_due: 0,
      pending_propagation: 0,
      drift: 0,
      unconfirmed_revocations: 0,
      revocations_escalated: false,
      zitadel_reachable: true,
    };
    indicators.isPlaceholderData = true;
    view.audience = "operator";
    renderRail();

    expect(screen.getByRole("link", { name: /Drift/ })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Drift/ }).textContent).not.toContain("0");
  });

  // The Basic view was retired on 2 Jan 2027 (owner): an operator's rail is the whole nav, in its
  // order, with nothing folded and no view to switch.
  it("draws every operator row, in order, with no view control", () => {
    const { container } = renderRail();
    expect(railOrder()).toEqual(navLeaves(OPERATOR_NAV).map((leaf) => leaf.label));
    expect(container.querySelector(".unfold")).toBeNull();
    expect(screen.queryByRole("radiogroup")).toBeNull();
    expect(screen.queryByText(/^(Basic|Advanced)$/)).toBeNull();
  });

  // N18 (3a, 13 Oct 2026): Insights, Bundles and Automatic rules are top level
  // and Changes is its own group. The boards' older shells draw an AUTOMATION
  // group with an Access map; that is the superseded shape.
  it("draws the Changes group and no Automation group or Access map", () => {
    view.audience = "operator";
    renderRail();
    const order = railOrder();

    expect(order.slice(order.indexOf("Bundles"), order.indexOf("Drift"))).toEqual([
      "Bundles",
      "Automatic rules",
      "Insights",
      "Pending changes",
      "Change history",
      "Roles that wait",
    ]);
    expect(screen.getByText("Changes")).toBeInTheDocument();
    expect(screen.queryByText("Automation")).toBeNull();
    expect(screen.queryByText("Access map")).toBeNull();
  });

  it("shows a member three destinations and never the operator rows", () => {
    view.audience = "member";
    view.isOperator = false;
    renderRail();

    expect(railOrder()).toEqual(["My access", "Requests", "Network storage"]);
    expect(screen.queryByText("Bundles")).toBeNull();
    expect(screen.queryByText("Member")).toBeNull();
  });

  // addon-contract 3.10: one row per connected system Syndra has read whose
  // kind is not storage, alphabetical, after the three. Storage folds into
  // Network storage; a system not read yet is the operators' alone.
  it("gives a member one row per read system that is not storage, alphabetical, last", () => {
    view.audience = "member";
    view.isOperator = false;
    mine.data = [
      { target: "lathe", name: "big laser", kind: "machine" },
      { target: "nas", name: "TrueNAS", kind: "storage" },
      { target: "etage", name: "Étage", kind: "access" },
      { target: "door", name: "Door" },
      { target: "anvil", name: "Anvil", kind: "inventory" },
    ];
    renderRail();
    expect(railOrder()).toEqual(["My access", "Requests", "Network storage", "Anvil", "big laser", "Étage"]);
    expect(screen.getByRole("link", { name: "Étage" })).toHaveAttribute("href", "/systems/etage");
  });

  it("does not move a member's rows when counts go from zero to non-zero", () => {
    view.audience = "member";
    view.isOperator = false;
    mine.data = [{ target: "lathe", name: "Big laser", kind: "machine" }];
    indicators.data = { pending_requests: 0, expiring_grants: 0, holds_due: 0, pending_propagation: 0, drift: 0, unconfirmed_revocations: 0, revocations_escalated: false, zitadel_reachable: true };
    const { unmount } = renderRail();
    const quiet = railOrder();
    unmount();
    indicators.data = { pending_requests: 4, expiring_grants: 2, holds_due: 1, pending_propagation: 3, drift: 9, unconfirmed_revocations: 1, revocations_escalated: true, zitadel_reachable: false };
    renderRail();
    expect(railOrder()).toEqual(quiet);
  });
});

// 9.14 — the rail carries a row for every registered add-on regardless of what
// this operator's data looks like, and the retired bridge's row is gone.
describe("the rail's target rows", () => {
  it("renders a row per registered add-on and none for the retired bridge", () => {
    view.audience = "operator";
    view.isOperator = true;
    targets.data = [{ target: "truenas", name: "TrueNAS" }, { target: "unifi", name: "UniFi Access" }];
    renderRail();

    expect(screen.getByText("TrueNAS")).toBeInTheDocument();
    expect(screen.getByText("UniFi Access")).toBeInTheDocument();
    expect(screen.queryByText("Hardware sync")).toBeNull();
  });

  it("renders those rows with no data of any kind behind them", () => {
    view.audience = "operator";
    view.isOperator = true;
    targets.data = [{ target: "truenas", name: "TrueNAS" }];
    // No indicators, no inventory, nobody bound. The row is a deployment fact.
    indicators.data = undefined;
    renderRail();

    expect(screen.getByText("TrueNAS")).toBeInTheDocument();
  });
});

describe("the rail's active row", () => {
  it("marks the current page and nothing else", () => {
    pathname.value = "/users/u_2f81";
    renderRail();

    const people = screen.getByRole("link", { name: "People" });
    expect(people).toHaveAttribute("aria-current", "page");
    expect(screen.getByRole("link", { name: "Home" })).not.toHaveAttribute("aria-current");
  });

  it("marks Roles, not Projects, on a role detail route", () => {
    pathname.value = "/projects/pLaser/roles/trained";
    renderRail();

    expect(screen.getByRole("link", { name: "Roles" })).toHaveAttribute("aria-current", "page");
    expect(screen.getByRole("link", { name: "Projects" })).not.toHaveAttribute("aria-current");
  });
});

// A-24 Q5: the mark says the room only where this rail's own reading proves it.
describe("the mark in the rail", () => {
  const quiet: Indicators = {
    pending_requests: 0,
    expiring_grants: 0,
    holds_due: 0,
    pending_propagation: 0,
    drift: 0,
    unconfirmed_revocations: 0,
    revocations_escalated: false,
    zitadel_reachable: true,
  };
  const room = () => document.querySelector(".syndra-mark")?.getAttribute("data-room");

  it("is amber and breathing while Zitadel isn't answering", () => {
    indicators.data = { ...quiet, zitadel_reachable: false };
    renderRail();
    expect(room()).toBe("waiting");
    expect(document.querySelector(".syndra-mark-dot")).toHaveClass("breathe");
  });

  it("watches (the lamp breathes) on a live reading, and is still without one and for a member (A-25 moment 3)", () => {
    indicators.data = { ...quiet, pending_requests: 2 };
    const answering = renderRail();
    expect(room()).toBe("watch");
    // The dot itself never moves: only the glow behind it breathes.
    expect(document.querySelector(".syndra-mark-dot")).not.toHaveClass("breathe");
    // The wordmark paints over the glow beside it.
    expect(screen.getByText("Syndra", { selector: "span.font-display" })).toHaveClass("relative");
    answering.unmount();
    indicators.data = { ...quiet, zitadel_reachable: false };
    indicators.isPlaceholderData = true;
    const placeholder = renderRail();
    expect(room()).toBeNull();
    placeholder.unmount();
    indicators.isPlaceholderData = false;
    view.isOperator = false;
    view.audience = "member";
    renderRail();
    expect(room()).toBeNull();
  });
});
