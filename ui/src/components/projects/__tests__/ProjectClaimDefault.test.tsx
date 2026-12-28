// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ProjectClaimDefault } from "@/components/projects/ProjectClaimDefault";
import type { ProjectClaimShape } from "@/lib/queries/useClaimShape";
import { gapSettled } from "@/test-utils/leaving";
import { motionInTests } from "@/test-utils/motion";

/**
 * The project default's one write place (A-14 §7). A-08 §5: Discard is a
 * change in place, so nothing arrives. Untouched rows hold still, edited
 * values crossfade back in their seats, a claim added since fades and its gap
 * settles, and one removed since opens its gap and tints in.
 */

const saveProject = vi.fn();

const shape: ProjectClaimShape = {
  project_id: "pLaser",
  project_name: "Laser Lab",
  configured: true,
  default: {
    claim_name: "syndra.laser.roles",
    format_type: "array",
    attribute_claims: { "syndra.laser.email": "email", "syndra.laser.team": "team" },
    static_claims: {},
  },
  profile: { claims: [], include_new: true, lands: "both" },
  applications: [
    { application_id: "a1", name: "Bookings", source: "project_default" },
    { application_id: "a2", name: "Badge Reader", source: "app", version: 2 },
  ],
};

vi.mock("@/lib/queries/useClaimShape", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/queries/useClaimShape")>();
  return {
    ...actual,
    useClaimVocabulary: () => ({
      data: { attributes: ["user_id", "email", "team"], formats: ["array", "csv", "space_delimited"] },
    }),
    useProjectClaimShape: () => query,
    useSaveProjectClaimProfile: () => ({ mutateAsync: saveProject, isPending: false }),
  };
});

// One query object for the whole test, as the page's own read is: a profile that is a new
// object on every render would be a different profile on every render.
const query = { data: shape, isLoading: false, error: null, refetch: vi.fn() };

function setup() {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <ProjectClaimDefault projectId="pLaser" />
    </QueryClientProvider>,
  );
}

const keys = () => screen.getAllByLabelText("Claim name") as HTMLInputElement[];
const rowOf = (input: HTMLElement) => input.closest(".leave-row")!;
const discard = () => fireEvent.click(screen.getByRole("button", { name: "Discard changes" }));

beforeEach(() => motionInTests());

describe("the project's default shape", () => {
  it("names the apps it reaches: only those with no shape of their own", () => {
    setup();
    expect(screen.getByText(/It reaches Bookings today\./)).toBeInTheDocument();
    expect(screen.queryByText(/Badge Reader/)).toBeNull();
  });

  // jsdom has no layout: a flat 240px ran past the card at 320, so the class is the rule.
  it("lets the claim name's seat shrink with a narrow card", () => {
    setup();
    expect(screen.getByPlaceholderText("syndra.laser.roles").closest(".flex-1")).toHaveClass("min-w-[min(240px,100%)]");
  });

  it("saves the claim name and format an operator typed, and nothing until then", () => {
    saveProject.mockClear();
    setup();
    expect(screen.getByRole("button", { name: "Save the default" })).toBeDisabled();
    fireEvent.change(screen.getByPlaceholderText("syndra.laser.roles"), { target: { value: "laser.roles.v2" } });
    fireEvent.click(screen.getByRole("radio", { name: "csv" }));
    fireEvent.click(screen.getByRole("button", { name: "Save the default" }));
    expect(saveProject).toHaveBeenCalledWith(expect.objectContaining({ claim_name: "laser.roles.v2", format_type: "csv" }));
  });
});

describe("the default shape's result", () => {
  // A-22 §3.20: Saved / Not saved, and the slot clears on the first edit after a result.
  it("says Saved, then clears on the first edit", async () => {
    saveProject.mockReset().mockResolvedValue({});
    setup();
    fireEvent.change(screen.getByPlaceholderText("syndra.laser.roles"), { target: { value: "laser.roles.v2" } });
    fireEvent.click(screen.getByRole("button", { name: "Save the default" }));
    expect(await screen.findByText("Saved")).toBeInTheDocument();

    fireEvent.change(screen.getByPlaceholderText("syndra.laser.roles"), { target: { value: "laser.roles.v3" } });
    expect(screen.queryByText("Saved")).toBeNull();
  });

  it("says Not saved when the write fails, and the next press replaces it", async () => {
    saveProject.mockReset().mockRejectedValueOnce(new Error("first trouble")).mockRejectedValueOnce(new Error("second trouble"));
    setup();
    fireEvent.change(screen.getByPlaceholderText("syndra.laser.roles"), { target: { value: "laser.roles.v2" } });
    fireEvent.click(screen.getByRole("button", { name: "Save the default" }));
    expect(await screen.findByText("Not saved")).toBeInTheDocument();
    expect(screen.queryByText("Saved")).toBeNull();
    expect(document.body.textContent).toMatch(/first trouble/);

    fireEvent.click(screen.getByRole("button", { name: "Save the default" }));
    await waitFor(() => expect(document.body.textContent).toMatch(/second trouble/));
    expect(document.body.textContent).not.toMatch(/first trouble/);
  });
});

describe("Discard in the default shape", () => {
  it("holds the rows that were never touched: the same elements, nothing arriving", () => {
    setup();
    const [email, team] = keys();
    fireEvent.change(team, { target: { value: "syndra.laser.group" } });
    discard();

    // Same element, same seat. Nothing opened and nothing tinted in on it.
    expect(screen.getByDisplayValue("syndra.laser.email")).toBe(email);
    expect(rowOf(email)).not.toHaveAttribute("data-opens");
    expect(rowOf(email)).not.toHaveAttribute("data-fresh");
    expect(rowOf(email)).not.toHaveAttribute("data-leaving");
    expect(email.closest("[inert]")).toBeNull();
    // The row that was edited is the same row too: its words were put back, it did not leave.
    const edited = rowOf(screen.getByDisplayValue("syndra.laser.team"));
    expect(edited).not.toHaveAttribute("data-leaving");
    expect(edited).not.toHaveAttribute("data-opens");
  });

  it("crossfades an edited value back in its seat, and only that seat", () => {
    setup();
    const [email, team] = keys();
    fireEvent.change(team, { target: { value: "syndra.laser.group" } });
    discard();

    // The saved words are in the seat, and what was typed is still readable, going, over them.
    const back = screen.getByDisplayValue("syndra.laser.team");
    expect(back.closest("[inert]")).toBeNull();
    const going = screen.getByDisplayValue("syndra.laser.group");
    expect(going.closest("[inert]")).not.toBeNull();
    expect(going.closest("[aria-hidden]")).not.toBeNull();
    // A seat nobody edited has nothing to crossfade: one layer, and it is the same element.
    expect(email.closest("[inert]")).toBeNull();
    expect(screen.getByDisplayValue("syndra.laser.email")).toBe(email);
    expect(screen.getAllByDisplayValue("syndra.laser.email")).toHaveLength(1);
  });

  it("crossfades the roles claim when that was what was edited", () => {
    setup();
    const claim = screen.getByPlaceholderText("syndra.laser.roles");
    fireEvent.change(claim, { target: { value: "laser.roles.v2" } });
    discard();
    expect(screen.getByDisplayValue("syndra.laser.roles").closest("[inert]")).toBeNull();
    expect(screen.getByDisplayValue("laser.roles.v2").closest("[inert]")).not.toBeNull();
  });

  it("fades a claim the reader added, then settles its gap", () => {
    setup();
    fireEvent.click(screen.getByRole("button", { name: "Add a claim" }));
    const added = keys()[2];
    discard();

    const row = rowOf(added);
    expect(row).toHaveAttribute("data-leaving");
    expect(row).toHaveAttribute("data-closing");
    expect(row).toHaveAttribute("aria-hidden", "true");
    // The two the form opened with hold still.
    expect(rowOf(keys()[0])).not.toHaveAttribute("data-leaving");

    gapSettled(row);
    expect(keys()).toHaveLength(2);
  });

  it("opens the gap of a claim the reader removed, then tints it in", () => {
    setup();
    const [email] = keys();
    fireEvent.click(screen.getAllByRole("button", { name: /^Remove / })[1]);
    const gone = rowOf(keys().find((input) => input.value === "syndra.laser.team")!);
    gapSettled(gone);
    expect(keys()).toHaveLength(1);

    discard();
    const back = keys().find((input) => input.value === "syndra.laser.team")!;
    expect(rowOf(back)).toHaveAttribute("data-opens");
    // The one that stayed held still through all of it.
    expect(keys()[0]).toBe(email);
    expect(rowOf(email)).not.toHaveAttribute("data-opens");
    expect(screen.queryByRole("button", { name: "Discard changes" })).not.toBeInTheDocument();
  });

  it("turns a claim round if it is brought back while it is still fading out", () => {
    setup();
    fireEvent.click(screen.getAllByRole("button", { name: /^Remove / })[1]);
    const fading = keys().find((input) => input.value === "syndra.laser.team")!;
    expect(rowOf(fading)).toHaveAttribute("data-leaving");

    discard();
    // The same element, no longer leaving, and not replayed as an arrival.
    expect(keys().find((input) => input.value === "syndra.laser.team")).toBe(fading);
    expect(rowOf(fading)).not.toHaveAttribute("data-leaving");
    expect(rowOf(fading)).not.toHaveAttribute("data-opens");
  });

  it("is simply back in reduced motion: no layer, no fade", () => {
    motionInTests(false);
    setup();
    const [, team] = keys();
    fireEvent.change(team, { target: { value: "syndra.laser.group" } });
    discard();
    expect(screen.getByDisplayValue("syndra.laser.team")).toBeInTheDocument();
    expect(screen.queryByDisplayValue("syndra.laser.group")).toBeNull();
  });
});
