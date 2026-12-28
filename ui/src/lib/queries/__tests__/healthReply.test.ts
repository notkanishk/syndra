import { describe, expect, it } from "vitest";

import { healthReplyOf } from "@/lib/queries/useTargets";

/**
 * A version hold's own records (9h) are Syndra's, outside `read`: they survive a read that did not
 * happen, and never land inside the add-on's part, where a `none` read drops them.
 */
describe("healthReplyOf keeps Syndra's own hold records", () => {
  const body = { waiting_removals: 3, waiting_by_function: { "user.update": 5 } };

  it("keeps them when the add-on was not read", () => {
    const reply = healthReplyOf({ read: { state: "none", reason: "addon_unreachable" }, ...body });
    expect(reply.waiting_removals).toBe(3);
    expect(reply.waiting_by_function).toEqual({ "user.update": 5 });
  });

  it("keeps them out of the add-on's part when it was", () => {
    const reply = healthReplyOf({ read: { state: "now", taken_at: new Date().toISOString() }, reachable: true, ...body });
    expect(reply.waiting_removals).toBe(3);
    expect(reply.addon.state === "now" && "waiting_removals" in reply.addon.data).toBe(false);
  });

  it("leaves them absent when the reply does not carry them: unknown, never 0", () => {
    const reply = healthReplyOf({ read: { state: "now", taken_at: new Date().toISOString() }, reachable: true });
    expect(reply.waiting_removals).toBeUndefined();
    expect(reply.waiting_by_function).toBeUndefined();
  });
});
