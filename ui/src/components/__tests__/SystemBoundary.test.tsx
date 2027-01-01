// @vitest-environment jsdom
import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { StoragePage } from "@/components/kinds/storage/StoragePage";
import { SystemsSection } from "@/components/people/PersonSystems";
import { Region } from "@/components/targets/Region";
import type { MyTargetView, PersonTargetView } from "@/lib/queries/useMyStorage";

/**
 * Each system fails alone (addon-contract, P2): a card that throws while it
 * draws is caught where it stands, names its system, and leaves its neighbours
 * and the page around it standing. Try again draws it afresh.
 */
const state = vi.hoisted(() => ({ broken: new Set<string>() }));

function Card({ view }: { view: { target: string; name: string } }) {
  if (state.broken.has(view.target)) throw new Error(`drawing ${view.target}`);
  return <p>Card for {view.name}</p>;
}

const base = { entitled: true, credential: { set: false }, health: "answering" as const, kind: "storage", entitlement_schema: [] };
const nas: MyTargetView = { ...base, target: "nas", name: "Steel cage" };
const bad: MyTargetView = { ...base, target: "bad", name: "Hell in a cell" };

vi.mock("@/components/kinds/storage/MyStorage", () => ({ StorageMemberCard: Card }));
vi.mock("@/components/usage/UsageCard", () => ({ ViewUsage: () => null }));
vi.mock("@/lib/queries/useMyStorage", () => ({
  useMyStorage: () => ({ data: [nas, bad], isLoading: false, error: null, refetch: () => {} }),
  useMyStorageAgain: () => ({ press: async () => {}, pending: false, error: null }),
  usePersonTargets: () => ({ data: [nas, bad], error: null, refetch: () => {} }),
  usePersonTargetsAgain: () => ({ press: async () => {}, pending: false, error: null }),
}));
vi.mock("@/lib/queries/useTargets", () => ({ useTargets: () => ({ data: [] }) }));

beforeEach(() => {
  state.broken = new Set(["bad"]);
  vi.spyOn(console, "error").mockImplementation(() => {});
});

const MEMBER_NEXT = "Press Try again. If it keeps happening, ask makerspace staff.";
const STAFF_NEXT = "Press Try again. If it keeps failing, ask whoever runs the Syndra server.";

/**
 * The fallback in the broken card's place, naming what failed and whom this
 * reader asks, and Try again drawing it afresh once it can.
 */
function expectsOneFailsAlone(title: string, next: string) {
  const fallback = screen.getByRole("alert");
  const notice = fallback.closest("[data-notice]") as HTMLElement;
  expect(within(fallback).getByText(title)).toBeInTheDocument();
  expect(within(fallback).getByText("Nothing was changed.")).toBeInTheDocument();
  expect(within(notice).getByText(next)).toBeInTheDocument();
  expect(within(notice).queryByText(next === MEMBER_NEXT ? STAFF_NEXT : MEMBER_NEXT)).not.toBeInTheDocument();
  expect(screen.getByText("Card for Steel cage")).toBeInTheDocument();

  state.broken.clear();
  fireEvent.click(within(notice).getByRole("button", { name: "Try again" }));
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(screen.getByText("Card for Hell in a cell")).toBeInTheDocument();
}

describe("each system fails alone", () => {
  it("on a member's page, a card that throws leaves the page and the other card standing", () => {
    render(<StoragePage />);
    expect(screen.getByRole("heading", { level: 1 })).toBeInTheDocument();
    expectsOneFailsAlone("Couldn't show Hell in a cell.", MEMBER_NEXT);
  });

  it("on the person page, a card that throws leaves the section and the other card standing", () => {
    render(
      <SystemsSection
        label="Network storage"
        userId="u1"
        name="Rey"
        pick={() => true}
        noun="storage"
        card={(view: PersonTargetView) => <Card view={view} />}
      />,
    );
    expect(screen.getByRole("region", { name: "Network storage" })).toBeInTheDocument();
    expectsOneFailsAlone("Couldn't show Hell in a cell.", STAFF_NEXT);
  });

  // On the system's own page every region is that system, so the fallback
  // names its part, which the heading above it already names (guide §10).
  it("on the target page, a region whose body throws keeps its heading and its neighbour", () => {
    render(
      <>
        <Region id="land" title="Whether changes can land">
          <Card view={bad} />
        </Region>
        <Region id="stats" title="Usage">
          <Card view={nas} />
        </Region>
      </>,
    );
    expect(screen.getByRole("heading", { name: "Whether changes can land" })).toBeInTheDocument();
    expect(screen.queryByText("Couldn't show Hell in a cell.")).not.toBeInTheDocument();
    expectsOneFailsAlone("Couldn't show this part.", STAFF_NEXT);
  });
});
