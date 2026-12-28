// @vitest-environment jsdom
import { describe, expect, it } from "vitest";

import { WHAT_COL } from "@/components/review/RowSeats";
import { starvedShares } from "@/test-utils/layout";

const row = (classes: string) => {
  const root = document.createElement("div");
  root.innerHTML = `<div data-card-row><div class="${classes}">words</div></div>`;
  return root;
};

describe("starvedShares", () => {
  it.each([
    "flex-1",
    "grow basis-0",
    "flex-1 min-w-[8px]",
    "flex-1 min-w-4",
    "flex-1 min-w-[89px]",
    "flex-1 min-w-22",
    "flex-1 min-w-min",
    "flex-1 min-w-[min-content]",
    "min-w-0 flex-1",
    "tablet:flex-1",
    "desktop:grow desktop:basis-0",
    "flex-1 min-w-auto",
    "flex-1 tablet:min-w-[180px]",
    "flex-1 max-tablet:min-w-[180px]",
    "flex-1 min-w-[180px] desktop:min-w-0",
    "flex-1 tablet:truncate",
    "flex-1 tablet:basis-full",
    "flex-1 basis-0",
    "hidden flex-1 tablet:block",
    "flex-[2]",
    "flex-2",
    "min-w-[120px] flex-1 tablet:min-w-0",
    "flex-[1_1_260px] tablet:flex-[1_1_0%]",
    "flex-[1.5_1_0%]",
  ])("finds %s", (classes) => expect(starvedShares(row(classes))).toHaveLength(1));

  it.each([
    "min-w-0",
    "grow",
    "desktop:grow-2",
    "flex-1 min-w-[90px]",
    "flex-1 min-w-25",
    "flex-1 min-w-[min(160px,100%)]",
    "grow-0",
    "flex-none",
    "flex-1 min-w-[180px]",
    "flex-1 min-w-[7rem]",
    "flex-1 min-w-40",
    "flex-1 min-w-fit",
    "min-w-0 flex-1 truncate",
    "flex-1 basis-full",
    "flex-[1.5_1_220px]",
    "flex-1 max-tablet:hidden tablet:min-w-[180px]",
    "tablet:flex-1 tablet:min-w-[180px]",
    "w-[66px] shrink-0",
    "w-full min-w-0 tablet:min-w-[140px] tablet:flex-1",
    "hidden tablet:block tablet:min-w-[160px] tablet:flex-[1_1_0%]",
    WHAT_COL,
  ])("passes %s", (classes) => expect(starvedShares(row(classes))).toEqual([]));

  it("passes an empty spacer, which has no words to starve", () => {
    const root = row("flex-1");
    root.querySelector("[data-card-row] > *")!.textContent = "";
    expect(starvedShares(root)).toEqual([]);
  });
});
