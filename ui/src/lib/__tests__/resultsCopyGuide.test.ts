import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

import {
  ALSO_SAYS,
  NO_LIMIT,
  OPERATOR,
  TRY_AGAIN,
  couldntShow,
  tryAgainNext,
  RECORD_HEADS,
  RECORD_SORT_BY,
  UNAUDITED_TITLE,
  UNCOVERED_GUIDANCE,
  administersLine,
  dueDate,
  emptyEvents,
  emptyMeters,
  emptyRecords,
  noMoreLines,
  notReadableNext,
  ofLimit,
  passwordWaiting,
  passwordWaitingNext,
  passwordWho,
  sinceDate,
  unauditedLine,
  uncoveredNote,
  usageUnread,
  usageUnreadBody,
  type Reader,
} from "@/components/results/copy";
import { NOTHING_CHANGED, NOTHING_TO_DO } from "@/lib/outcome";

/**
 * The copy guide's section 12 and the read renderers' sentences say the same
 * words. If one moves the other fails, so the guide is never last month's copy.
 */
const guide = readFileSync(resolve(__dirname, "../../../../openspec/changes/plain-language-copy/design.md"), "utf8");
const section = guide.slice(guide.indexOf("## 12. What an add-on says about a person"));

const N = "{name}";
const OP: Reader = { audience: "operator", person: "{person}" };
const MEMBER: Reader = { audience: "member" };
const PLACES = [["{place}"], ["{place}", "{place}"]];
const SAID = [
  emptyRecords(N, MEMBER),
  emptyRecords(N, OP),
  emptyMeters(N),
  emptyEvents(N),
  notReadableNext(MEMBER),
  notReadableNext(OP),
  usageUnread(N, true),
  usageUnread(N, false),
  usageUnreadBody(true),
  usageUnreadBody(false),
  NO_LIMIT,
  ofLimit("{limit}"),
  sinceDate("{date}"),
  dueDate("{date}"),
  ...Object.values(RECORD_HEADS),
  ...Object.values(RECORD_SORT_BY),
  ALSO_SAYS,
  noMoreLines(0).replace("0", "{n}"),
  ...[MEMBER, OP].flatMap((who) => PLACES.map((places) => uncoveredNote(places, who))),
  UNCOVERED_GUIDANCE,
  ...[MEMBER, OP].flatMap((who) => [false, true].map((fresh) => passwordWaiting(N, who, fresh))),
  passwordWho(MEMBER),
  passwordWho(OP),
  passwordWaitingNext(MEMBER),
  passwordWaitingNext(OP),
  UNAUDITED_TITLE,
  ...PLACES.map((places) => unauditedLine(places, N)),
  administersLine("{system}"),
];

/** Section 8 carries what a system's part says when it throws while drawing (SystemBoundary). */
const errors = guide.slice(guide.indexOf("## 8. Errors and system failures"), guide.indexOf("## 9. "));
const SAID_ON_A_THROW = [couldntShow(N), couldntShow(), NOTHING_CHANGED, tryAgainNext(MEMBER), tryAgainNext(OPERATOR)];

describe("the copy guide's errors section on a part that couldn't be shown", () => {
  for (const sentence of SAID_ON_A_THROW) {
    it(`carries: ${sentence}`, () => {
      expect(errors).toContain(`| ${sentence} |`);
    });
  }

  it("names the button its next step tells you to press, in plain words", () => {
    for (const s of SAID_ON_A_THROW) expect(s).not.toMatch(/[—!]/);
    for (const who of [MEMBER, OPERATOR]) expect(tryAgainNext(who)).toContain(`Press ${TRY_AGAIN}.`);
  });
});

describe("the copy guide's section on what an add-on says", () => {
  it("is in the guide", () => {
    expect(section.length).toBeGreaterThan(0);
    expect(guide).toContain("## 12. What an add-on says about a person");
  });

  for (const sentence of SAID) {
    it(`carries: ${sentence}`, () => {
      expect(section).toContain(`| ${sentence} |`);
    });
  }

  it("ends every empty state on a next step, and says each in plain words (no em dash, no exclamation)", () => {
    for (const s of [emptyRecords(N, MEMBER), emptyRecords(N, OP), emptyMeters(N), emptyEvents(N)]) expect(s.endsWith(NOTHING_TO_DO)).toBe(true);
    for (const s of SAID) expect(s).not.toMatch(/[—!]/);
  });
});
