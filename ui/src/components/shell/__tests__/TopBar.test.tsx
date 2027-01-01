// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { TopBar } from "@/components/shell/TopBar";
import type { SessionUser } from "@/lib/session";

vi.mock("next/navigation", () => ({ usePathname: () => "/users" }));
vi.mock("@/lib/page-crumb", () => ({ usePageCrumb: () => ({ crumb: null }) }));
vi.mock("@/lib/queries/useFieldSchema", async () => (await import("@/lib/__fixtures__/field-schema-mock")).fieldSchemaMock);
vi.mock("@/lib/viewer", () => ({ useViewer: () => ({ audience: "operator", isOperator: true }) }));
vi.mock("@/components/shell/AccountSheet", () => ({ AccountSheet: () => <span>account</span> }));
vi.mock("@/components/shell/ThemeToggle", () => ({ ThemeToggle: () => <span>theme</span> }));
// The rail's read, as the Sidebar tests stand it in: a live reading, so the lamp watches (A-25 moment 3).
vi.mock("@/lib/queries/useIndicators", async (original) => ({
  ...(await original<typeof import("@/lib/queries/useIndicators")>()),
  useIndicatorsRead: () => ({
    data: { pending_requests: 0, expiring_grants: 0, holds_due: 0, pending_propagation: 0, drift: 0, unconfirmed_revocations: 0, revocations_escalated: false, zitadel_reachable: true },
    isPlaceholderData: false,
    isError: false,
    fetchStatus: "idle",
  }),
}));

const session = { id: "u1", name: "Dexter Lumis", email: "dexter@example.edu" } as SessionUser;

// The Basic view was retired on 2 Jan 2027 (owner): the console has one view, so the header has no switch.
describe("the header", () => {
  it("draws no view switch for an operator", () => {
    render(<TopBar session={session} />);

    expect(screen.queryByRole("radiogroup")).toBeNull();
    expect(screen.queryByText(/^(Basic|Advanced)$/)).toBeNull();
    expect(screen.getByRole("navigation", { name: "Where you are" })).toHaveTextContent("People");
  });
});
