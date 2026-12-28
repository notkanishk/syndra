import { describe, expect, it } from "vitest";

import { TRUENAS_SCHEMA } from "@/lib/__fixtures__/truenas-schema";
import {
  accountField,
  fieldNoun,
  fieldsByRole,
  formatLimit,
  isLifecycleField,
  limitFields,
  limitWordsFor,
  mappingFields,
  mappedTo,
  oneMappedTo,
  roleOf,
  type EntitlementField,
} from "@/lib/fields";
import { formatBytes } from "@/lib/format";

// A door-access system: names that are nothing like TrueNAS's, same roles.
const ACCESS: EntitlementField[] = [
  { name: "policy", role: "membership", label: "Access policy" },
  { name: "active", role: "account" },
  { name: "after_hours", role: "channel", label: "After-hours entry" },
  { name: "guests", role: "limit", label: "Guests a day", unit: "count", unlimited: "-1" },
];

describe("fields are read by role", () => {
  it("groups a schema by role, every role present", () => {
    const by = fieldsByRole(ACCESS);
    expect(by.membership.map((f) => f.name)).toEqual(["policy"]);
    expect(by.channel.map((f) => f.name)).toEqual(["after_hours"]);
    expect(by.flag).toEqual([]);
    expect(fieldsByRole(undefined).account).toEqual([]);
  });

  it("finds the account whatever it is called", () => {
    expect(accountField(ACCESS)?.name).toBe("active");
    expect(accountField(TRUENAS_SCHEMA)?.name).toBe("enabled");
    expect(accountField([])).toBeUndefined();
  });

  it("lists limits and says which fields the resolver derives", () => {
    expect(limitFields(ACCESS).map((f) => f.name)).toEqual(["guests"]);
    expect(isLifecycleField(ACCESS, "active")).toBe(true);
    expect(isLifecycleField(ACCESS, "after_hours")).toBe(true);
    expect(isLifecycleField(ACCESS, "policy")).toBe(false);
    expect(isLifecycleField(ACCESS, "not_declared")).toBe(false);
    expect(roleOf(ACCESS, "guests")).toBe("limit");
  });

  it("finds a role mapping's fields without naming any", () => {
    expect(mappingFields(ACCESS)).toEqual({ membership: "policy", flag: undefined, limit: "guests" });
    expect(mappingFields(TRUENAS_SCHEMA)).toEqual({ membership: "group", flag: "home", limit: "home_quota" });
  });

  it("says a field in the add-on's label, lowercase, and a flag by what it gives", () => {
    expect(fieldNoun(ACCESS[0])).toBe("access policy");
    expect(fieldNoun(TRUENAS_SCHEMA[1])).toBe("home folder");
    expect(fieldNoun(undefined)).toBe("setting");
  });
});

describe("formatBytes (a used amount)", () => {
  it.each([
    [1023, "1023 B"],
    [1024 ** 2 - 1, "1.0 MiB"],
    [1024 ** 3, "1.0 GiB"],
    [1024 ** 4, "1.0 TiB"],
  ])("says %d bytes as %s", (bytes, said) => expect(formatBytes(bytes)).toBe(said));

  // Beside a limit it stops at GiB, as the limit does, so the pair reads in one unit.
  it("stops at GiB beside a limit", () => {
    expect(formatBytes(1536 * 1024 ** 3, { upToGiB: true })).toBe("1536.0 GiB");
  });
});

describe("formatLimit", () => {
  // The add-on's edges (addons/truenas/home.go humanBytes): the plan's detail
  // and this screen say the same limit in the same words.
  const KiB = 1024;
  const MiB = 1024 ** 2;
  const GiB = 1024 ** 3;
  it.each([
    [0, "0 B"],
    [1, "1 B"],
    [1023, "1023 B"],
    [KiB, "1 KiB"],
    [MiB - 1, "1.0 MiB"],
    [MiB, "1 MiB"],
    [GiB - 1, "1.0 GiB"],
    [GiB, "1 GiB"],
    [1.25 * GiB, "1.3 GiB"],
    [1023.5 * GiB, "1023.5 GiB"],
    [1.5 * GiB, "1.5 GiB"],
    [50 * GiB, "50 GiB"],
    [50 * GiB + 1, "50.0 GiB"],
    [1024 * GiB, "1024 GiB"],
  ])("says a limit of %d bytes as %s", (bytes, said) => {
    expect(formatLimit(bytes, "bytes")).toBe(said);
    expect(formatLimit(String(bytes), "bytes")).toBe(said);
  });

  it("says each unit in its own words", () => {
    expect(formatLimit(5400, "seconds")).toBe("90 minutes");
    expect(formatLimit(5461, "seconds")).toBe("5461 seconds");
    expect(formatLimit(7200, "seconds")).toBe("2 hours");
    expect(formatLimit(60, "seconds")).toBe("1 minute");
    expect(formatLimit(1, "items")).toBe("1 item");
    expect(formatLimit(3, "items")).toBe("3 items");
    expect(formatLimit(250, "grams")).toBe("250 g");
    expect(formatLimit(1500, "grams")).toBe("1.5 kg");
    expect(formatLimit(4, "count")).toBe("4");
  });

  it("returns what is not a number as it came", () => {
    expect(formatLimit("lots", "bytes")).toBe("lots");
  });

  it("says no limit for the field's own unlimited value", () => {
    const quota = TRUENAS_SCHEMA[2];
    expect(limitWordsFor(quota, "0")).toBe("no limit");
    expect(limitWordsFor(quota, undefined)).toBe("no limit");
    expect(limitWordsFor(quota, "21474836480")).toBe("20 GiB");
    expect(limitWordsFor(ACCESS[3], "-1")).toBe("no limit");
    expect(limitWordsFor(ACCESS[3], "0")).toBe("0");
  });
});

describe("what roles are mapped to, in a sentence", () => {
  it("says one of them in the singular without cutting a plural, and something on the system before it is read", () => {
    expect(mappedTo("TrueNAS", TRUENAS_SCHEMA)).toBe("TrueNAS groups");
    expect(oneMappedTo("TrueNAS", TRUENAS_SCHEMA)).toBe("one group on TrueNAS");
    expect(oneMappedTo("Front door", ACCESS)).toBe("one access policy on Front door");
    expect(oneMappedTo("TrueNAS", undefined)).toBe("something on TrueNAS");
  });
});
