// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { OPEN_GO_TO } from "@/components/shell/GoToHost";
import { TopBar } from "@/components/shell/TopBar";
import type { SessionUser } from "@/lib/session";

const view = vi.hoisted(() => ({ audience: "basic" as string, isOperator: true }));

vi.mock("next/navigation", () => ({ usePathname: () => "/users" }));
vi.mock("@/lib/page-crumb", () => ({ usePageCrumb: () => ({ crumb: null }) }));
vi.mock("@/lib/queries/useFieldSchema", async () => (await import("@/lib/__fixtures__/field-schema-mock")).fieldSchemaMock);
vi.mock("@/lib/ui-view", () => ({
  useUiView: () => ({
    audience: view.audience,
    view: view.audience === "advanced" ? "advanced" : "basic",
    isOperator: view.isOperator,
    setView: () => {},
  }),
}));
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
vi.mock("@/components/shell/GoToHost", () => ({ OPEN_GO_TO: "syndra:open-go-to" }));

const session = { id: "u1", name: "Dexter Lumis", email: "dexter@example.edu" } as SessionUser;

beforeEach(() => {
  view.audience = "basic";
  view.isOperator = true;
});

/** A-20 P6: the phone's bar holds the mark at left and Go to at right, and no fifth tab. */
describe("the phone's top bar", () => {
  const mark = (c: HTMLElement) => c.querySelector(".syndra-mark");
  const goTo = () => screen.queryByRole("button", { name: /^Go to/ });

  it.each(["basic", "advanced"])("shows the mark and Go to to an operator in %s", (audience) => {
    view.audience = audience;
    const { container } = render(<TopBar session={session} />);
    expect(mark(container)).toBeTruthy();
    expect(goTo()).toBeTruthy();
    // Phone only: both leave at the tablet breakpoint, where the rail holds the mark.
    expect(mark(container)!.parentElement!.className).toMatch(/tablet:hidden/);
    expect(goTo()!.className).toMatch(/tablet:hidden/);
    // The phone's lamp is the rail's: on a live reading it watches (A-25 moment 3), and the words
    // beside it paint over its glow.
    expect(mark(container)).toHaveAttribute("data-room", "watch");
    expect(screen.getByRole("navigation", { name: "Where you are" })).toHaveClass("relative");
  });

  it("shows a member the mark, and no Go to (three pages need no jump)", () => {
    view.audience = "member";
    view.isOperator = false;
    const { container } = render(<TopBar session={session} />);
    expect(mark(container)).toBeTruthy();
    expect(goTo()).toBeNull();
    // A member's lamp is still until their reading is proven.
    expect(mark(container)).not.toHaveAttribute("data-room");
  });

  it("asks the one Go to to open, by event", () => {
    render(<TopBar session={session} />);
    const asked = vi.fn();
    window.addEventListener(OPEN_GO_TO, asked);
    fireEvent.click(goTo()!);
    window.removeEventListener(OPEN_GO_TO, asked);
    expect(asked).toHaveBeenCalledTimes(1);
  });

  it("is a button with the tap floor by token, never a tab", () => {
    render(<TopBar session={session} />);
    expect(goTo()!.className).toMatch(/min-h-\[var\(--tap\)\]/);
    expect(screen.queryByRole("tab")).toBeNull();
  });

  // jsdom lays nothing out: this pins the classes; the layout check at 320 measures them.
  it("closes up its spacing under 360px, so the account button stays on screen", () => {
    render(<TopBar session={session} />);
    expect(screen.getByRole("banner")).toHaveClass("max-[22.5rem]:gap-1.5", "max-[22.5rem]:pr-2.5");
  });

  it.each([
    ["basic", true, true],
    ["advanced", true, false],
    ["member", false, false],
  ])("under 360px leaves the crumb unpainted only where it has no room (%s)", (audience, operator, unpainted) => {
    view.audience = audience;
    view.isOperator = operator;
    render(<TopBar session={session} />);
    const crumb = screen.getByRole("navigation", { name: "Where you are" });
    expect(crumb.classList.contains("max-[22.5rem]:opacity-0")).toBe(unpainted);
  });
});
