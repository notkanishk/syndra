// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { MEMBER } from "@/components/results/copy";
import { ReadFreshness } from "@/components/ui/ReadFreshness";
import type { Read } from "@/lib/queries/read";

/**
 * A kept read marked `unchecked` (slice 9h): read through a function the add-on's app changed, so it
 * is shown and never acted on. Its own line, the ring a copy that can't be confirmed wears, and no
 * Read again, which cannot help: only an add-on update can.
 */
const unchecked: Read<unknown> = {
  state: "kept",
  data: {},
  takenAt: new Date().toISOString(),
  why: { reason: "unchecked" },
};

describe("an unchecked read", () => {
  it("says so to an operator, with a ring and no Read again", () => {
    const { container } = render(
      <ReadFreshness read={unchecked} subject="Ringside NAS" product="TrueNAS" onRefresh={() => {}} />,
    );
    expect(screen.getByText("TrueNAS changed how it answers this. Syndra shows it but doesn't act on it or count it. Update the add-on.")).toBeTruthy();
    expect(container.querySelector("[data-freshness-dot]")?.getAttribute("data-ring")).not.toBeNull();
    expect(screen.queryByRole("button", { name: /Read again/ })).toBeNull();
  });

  it("names the system, never the strip's subject, when no product is given", () => {
    render(<ReadFreshness read={unchecked} subject="What each group opens" system="Ringside NAS" />);
    expect(screen.getByText("Ringside NAS changed how it answers this. Syndra shows it but doesn't act on it or count it. Update the add-on.")).toBeTruthy();
  });

  it("tells a member it may be incomplete and asks nothing of them", () => {
    render(<ReadFreshness read={unchecked} subject="Ringside NAS" product="TrueNAS" reader={MEMBER} onRefresh={() => {}} />);
    expect(screen.getByText("Ringside NAS was updated, so this may be incomplete. Nothing for you to do.")).toBeTruthy();
  });
});
