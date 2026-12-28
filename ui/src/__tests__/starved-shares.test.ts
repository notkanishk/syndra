// @vitest-environment jsdom
import { describe, expect, it } from "vitest";

import { starvedShares } from "@/test-utils/layout";

// The guard itself, on small rows: what counts as a share, and what gives it a minimum at phone width.
const flagged = (classes: string) => {
  const root = document.createElement("div");
  root.innerHTML = `<div data-card-row><span class="${classes}">words</span></div>`;
  return starvedShares(root).length > 0;
};

describe("starvedShares", () => {
  it.each([
    "flex-1",
    "min-w-0 flex-1",
    "grow",
    "flex-[2_1_0%]",
    "flex-[2]",
    "flex-1 tablet:min-w-[120px]",
    "flex-1 tablet:truncate",
    "flex-1 tablet:basis-[200px]",
    "flex-1 basis-0",
    "flex-1 basis-[0px]",
    "flex-1 min-w-[0px]",
  ])("flags %s", (classes) => expect(flagged(classes)).toBe(true));

  it.each([
    "flex-1 min-w-[180px]",
    "flex-1 min-w-[0.5rem]",
    "flex-1 min-w-40",
    "flex-1 min-w-fit",
    "flex-1 min-w-min",
    "flex-1 min-w-xs",
    "flex-1 min-w-(--seat-status)",
    "flex-1 max-tablet:min-w-[120px]",
    "flex-1 truncate",
    "flex-1 basis-full",
    "flex-1 basis-[200px]",
    "flex-[2_1_200px]",
    "flex-[0_0_200px]",
    "shrink-0 w-[66px]",
  ])("passes %s", (classes) => expect(flagged(classes)).toBe(false));
});
