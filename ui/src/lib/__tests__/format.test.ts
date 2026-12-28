import { describe, it, expect, vi } from "vitest";
import {
  expiryLabel,
  formatAgoShort,
  askLengthForMember,
  askLengthForOperator,
  formatShortDate,
  lengthWords,
  formatWhen,
  formatClock,
  formatClockOn,
  formatRelative,
  humanizeKey,
  moment,
  personLine,
  roleLabel,
  versionLabel,
} from "@/lib/format";

describe("expiryLabel", () => {
  // Local noon, so calendar-day maths does not depend on the runner's time zone.
  const now = new Date(2026, 9, 27, 12, 0, 0);
  const at = (days: number, hour = 9) => new Date(2026, 9, 27 + days, hour, 0, 0).toISOString();

  it("never says '-2 days', '1 days' or '0 days left'", () => {
    for (const form of ["short", "left", "long"] as const) {
      for (let d = -5; d <= 40; d++) {
        const label = expiryLabel(at(d), form, now)!;
        expect(label, `${form} ${d}`).not.toMatch(/-\d|\b1 days|\b0 days/);
      }
    }
  });

  it("says ended for anything already past, even by minutes", () => {
    expect(expiryLabel(at(-2), "long", now)).toBe("Ended");
    expect(expiryLabel(at(0, 11), "left", now)).toBe("Ended");
    expect(expiryLabel(at(0, 11), "short", now)).toBe("Ended");
  });

  it("counts calendar days: later today is today, the next day is tomorrow", () => {
    expect(expiryLabel(at(0, 23), "long", now)).toBe("Ends today");
    expect(expiryLabel(at(0, 23), "left", now)).toBe("Ends today");
    expect(expiryLabel(at(0, 23), "short", now)).toBe("Today");
    // Eleven hours away but on tomorrow's date, which is how the date beside it reads.
    expect(expiryLabel(at(1, 6), "long", now)).toBe("Ends tomorrow");
  });

  it("pluralises, in each form", () => {
    expect(expiryLabel(at(1), "short", now)).toBe("1 day");
    expect(expiryLabel(at(1), "left", now)).toBe("1 day left");
    expect(expiryLabel(at(3), "short", now)).toBe("3 days");
    expect(expiryLabel(at(3), "left", now)).toBe("3 days left");
    expect(expiryLabel(at(3), "long", now)).toBe("Ends in 3 days");
  });

  it("is null when there is no end to say", () => {
    expect(expiryLabel(null)).toBeNull();
    expect(expiryLabel(undefined)).toBeNull();
    expect(expiryLabel("not a date")).toBeNull();
  });
});

describe("personLine", () => {
  it("reads title · team", () => {
    expect(personLine({ title: "Student", team: "Operations" })).toBe("Student · Operations");
  });

  it("leaves out an empty half, never a dash", () => {
    expect(personLine({ title: "Student", team: "" })).toBe("Student");
    expect(personLine({ title: "  ", team: "Operations" })).toBe("Operations");
    expect(personLine({ title: "", team: undefined })).toBe("");
  });
});

describe("roleLabel", () => {
  it("names a role as the pair it is", () => {
    expect(roleLabel("3D Lab", "member", "Member")).toBe("3D Lab / Member");
  });

  it("humanizes the key when the role has no display name", () => {
    expect(roleLabel("Door Access", "lab_pin")).toBe("Door Access / Lab Pin");
    expect(roleLabel("Door Access", "lab_pin", "")).toBe("Door Access / Lab Pin");
  });

  it("keeps the same key distinct across projects", () => {
    expect(roleLabel("3D Lab", "admin", "Administrator")).not.toBe(
      roleLabel("Metal Shop", "admin", "Administrator"),
    );
  });
});

describe("humanizeKey", () => {
  it("converts snake_case to Title Case at word boundaries", () => {
    expect(humanizeKey("lab_pin")).toBe("Lab Pin");
    expect(humanizeKey("door-staff_entry")).toBe("Door Staff Entry");
  });
  it("returns empty for empty input", () => {
    expect(humanizeKey("")).toBe("");
  });
});

describe("formatShortDate", () => {
  // Noon UTC keeps the local calendar day the same in any timezone a test runs in.
  const now = new Date("2026-10-17T12:00:00Z");

  it("leaves the year off a date in this year", () => {
    expect(formatShortDate("2026-08-02T12:00:00Z", now)).toBe("2 Aug");
  });

  it("names the year of a date next year", () => {
    expect(formatShortDate("2027-01-18T12:00:00Z", now)).toBe("18 Jan 2027");
  });

  it("names the year of a date last year", () => {
    expect(formatShortDate("2025-12-18T12:00:00Z", now)).toBe("18 Dec 2025");
  });

  it("stays a dash for nothing", () => {
    expect(formatShortDate(null, now)).toBe("—");
    expect(formatShortDate("not a date", now)).toBe("—");
  });

  it("never dates Go's zero time, the read_at of a read that never happened", () => {
    const zero = "0001-01-01T00:00:00Z";
    expect(moment(zero)).toBeNull();
    for (const said of [formatShortDate(zero, now), formatClock(zero), formatWhen(zero, now), formatRelative(zero, now)]) {
      expect(said).toBe("—");
    }
    expect(moment("2026-08-02T12:00:00Z")).not.toBeNull();
    // Everything at or before the epoch is blanked, as ReadFreshness does; the moment after it is not.
    expect(moment("1970-01-01T00:00:00Z")).toBeNull();
    expect(moment("1970-01-01T00:00:01Z")).not.toBeNull();
  });

  it("carries the year into a feed stamp too", () => {
    expect(formatWhen("2027-01-18T12:00:00Z", now)).toMatch(/^18 Jan 2027 /);
  });
});

describe("a pending ask's length", () => {
  const now = new Date("2026-10-17T12:00:00Z");

  it("says the common lengths as words", () => {
    expect(lengthWords(7)).toBe("a week");
    expect(lengthWords(30)).toBe("a month");
    expect(lengthWords(45)).toBe("45 days");
    expect(lengthWords(1)).toBe("1 day");
  });

  it("tells the member the length only, never a date", () => {
    expect(askLengthForMember(30)).toBe("For a month, from when it's approved.");
    expect(askLengthForMember(7)).toBe("For a week, from when it's approved.");
    expect(askLengthForMember(0)).toBe("With no end date.");
  });

  it("tells the operator the length and the date approving now would end it", () => {
    expect(askLengthForOperator(30, now)).toBe("For a month · until 16 Nov");
    expect(askLengthForOperator(null, now)).toBe("With no end date");
  });

  it("names the date the ask itself named, not one counted from now", () => {
    // Approved late, an "until the end of term" ask still ends on the term's last day.
    expect(askLengthForOperator(60, now, "2026-12-31T00:00:00Z")).toBe("For 60 days · until 31 Dec");
  });

  it("names the year when that date falls in the next one", () => {
    expect(askLengthForOperator(90, now)).toBe("For 90 days · until 15 Jan 2027");
  });
});

describe("formatAgoShort", () => {
  const now = new Date("2026-10-17T12:00:00Z");
  it("is as short as a note seat needs", () => {
    expect(formatAgoShort("2026-10-17T11:59:40Z", now)).toBe("just now");
    expect(formatAgoShort("2026-10-17T11:30:00Z", now)).toBe("30m ago");
    expect(formatAgoShort("2026-10-17T10:00:00Z", now)).toBe("2h ago");
    expect(formatAgoShort("2026-10-14T12:00:00Z", now)).toBe("3d ago");
    expect(formatAgoShort("2026-08-01T12:00:00Z", now)).toBe("1 Aug");
    expect(formatAgoShort(undefined, now)).toBe("");
  });
});

// The version is stripped of the PRODUCT's name, never the system's: an
// operator may name a system anything ("Laser (big"), and that is data, not a
// pattern, so it can neither break the page nor leave the product doubled.
describe("versionLabel", () => {
  it("strips the product's own name off its version", () => {
    expect(versionLabel("TrueNAS", "TrueNAS-25.10.5")).toBe("25.10.5");
    expect(versionLabel("TrueNAS", "25.10.5")).toBe("25.10.5");
  });

  it("strips the whole product name when the version starts with it", () => {
    expect(versionLabel("TrueNAS", "TrueNAS-SCALE-24.04.0")).toBe("SCALE-24.04.0");
    expect(versionLabel("truenas", "TrueNAS 25.04.1")).toBe("25.04.1");
    expect(versionLabel("TrueNAS", "TrueNAS")).toBe("TrueNAS");
    expect(versionLabel("TrueNAS", "25.04.1")).toBe("25.04.1");
    expect(versionLabel("TrueNAS", "TrueNAS - 25.1")).toBe("25.1");
  });

  it("strips the product only as a whole word", () => {
    expect(versionLabel("True", "TrueNAS-25.10.5")).toBe("TrueNAS-25.10.5");
    expect(versionLabel("Laser", "Laser2 1.0")).toBe("Laser2 1.0");
  });

  it("keeps the version when the product is empty", () => {
    expect(versionLabel("", "TrueNAS-25.10.5")).toBe("TrueNAS-25.10.5");
    expect(versionLabel("", "25.10.5")).toBe("25.10.5");
  });

  it("reads a product with pattern characters as text", () => {
    expect(() => versionLabel("Laser (big", "Laser (big 2.1")).not.toThrow();
    expect(versionLabel("Laser (big", "Laser (big 2.1")).toBe("2.1");
    expect(versionLabel("A.B", "AxB 1.0")).toBe("AxB 1.0");
    expect(versionLabel("A.B", "A.B-1.0")).toBe("1.0");
    expect(versionLabel("(", "( 1.0")).toBe("1.0");
    expect(versionLabel("(", "(1.0")).toBe("(1.0");
  });
});

describe("a moment said with its day", () => {
  const now = new Date("2026-12-28T12:00:00Z");

  it("says the clock on its day, today too, as the functions dialog's rows and note read (9j)", () => {
    expect(formatClockOn("2026-12-27T08:35:00Z", now)).toMatch(/^\d\d:\d\d on 27 Dec$/);
    expect(formatClockOn("2026-12-28T12:00:00Z", now)).toMatch(/^\d\d:\d\d on 28 Dec$/);
    expect(formatClockOn(null, now)).toBe("—");
  });

  it("says UTC once, at the end, while the server's zone is unknown", async () => {
    vi.resetModules();
    const fresh = await import("@/lib/format");
    const day = "2026-12-27T08:35:00Z";
    // A fresh module also forgets the display locale, so only the tag is held here: once, last.
    for (const said of [fresh.formatClockOn(day, now), fresh.formatWhen(day, now), fresh.formatAt(day, now), fresh.formatWhen("2026-12-28T09:00:00Z", now)]) {
      expect(said.match(/UTC/g), said).toHaveLength(1);
      expect(said).toMatch(/ UTC$/);
    }
    expect(fresh.formatClockOn(day, now)).toMatch(/^08:35 on /);
  });
});
