// @vitest-environment jsdom
import { describe, expect, it } from "vitest";

import { starvedShares } from "@/test-utils/layout";

const row = (classes: string) => {
  const root = document.createElement("div");
  root.innerHTML = `<div data-card-row><div class="${classes}">words</div></div>`;
  return root;
};

describe("starvedShares", () => {
  it.each([
    "flex-1",
    "grow",
    "min-w-0",
    "min-w-0 flex-1",
    "tablet:flex-1",
    "flex-1 tablet:min-w-[180px]",
    "flex-1 tablet:truncate",
    "flex-1 tablet:basis-full",
    "flex-1 basis-0",
    "flex-[2]",
    "flex-[2_1_0%]",
  ])("finds %s", (classes) => expect(starvedShares(row(classes))).toHaveLength(1));

  it.each([
    "flex-1 min-w-[180px]",
    "flex-1 min-w-[0.5rem]",
    "flex-1 min-w-40",
    "flex-1 min-w-fit",
    "min-w-0 truncate",
    "flex-1 basis-full",
    "flex-[1_1_220px]",
    "w-[66px] shrink-0",
  ])("passes %s", (classes) => expect(starvedShares(row(classes))).toEqual([]));
});
