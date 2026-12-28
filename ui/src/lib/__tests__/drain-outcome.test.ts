import { describe, expect, it } from "vitest";

import { outcomeFromDrain, describeDrain } from "@/lib/drain-outcome";
import { nextStepOf, waitsForSend } from "@/lib/outcome";
import type { DrainResult } from "@/lib/queries/usePropagation";
import { truenasName } from "@/lib/__fixtures__/field-schema-mock";

/** A send names each system by the roster's name (useSystemNames). */
const named = (r: DrainResult | undefined, auto: boolean | null = true) => describeDrain(r, truenasName, auto);

function result(overrides: Partial<DrainResult> = {}): DrainResult {
  return { applied: 0, failed: 0, requeued: 0, errored: 0, halted: false, ...overrides };
}

describe("describeDrain", () => {
  it("celebrates only a clean pass", () => {
    const outcome = describeDrain(result({ applied: 12 }), truenasName);
    expect(outcome.tone).toBe("success");
    expect(outcome.message).toBe("12 sent.");
  });

  // The regression this exists for: a pass that requeued eight changes used to
  // report "0 sent, 0 failed" and read as an idle queue.
  // And, since the background drain retries them (owner, 5 Nov 2026), it
  // never tells the operator to send again: Syndra does, at each row's next try,
  // except a change that waits for staff, which each row says (PR 282 fix round 2).
  it("never reports a requeue as success, nor as the operator's to resend", () => {
    const outcome = describeDrain(result({ requeued: 8 }), truenasName);
    expect(outcome.tone).toBe("warning");
    expect(outcome.message).toContain("8 to be sent again");
    expect(outcome.message).not.toMatch(/Send again|waiting for you/);
    expect(outcome.detail).toMatch(/Syndra sends them again on its own, except any change that waits for you; each change below says which\.$/);
    expect(outcome.sendsItself).toBe(true);
    expect(outcomeFromDrain(result({ requeued: 8 }), truenasName)).toMatchObject({ kind: "queued", sendsItself: true });
  });

  it("says a decided-but-unrecorded change is settled at its next try", () => {
    const outcome = describeDrain(result({ applied: 3, errored: 1 }), truenasName);
    expect(outcome.tone).toBe("warning");
    expect(outcome.message).toBe("3 sent · 1 not recorded.");
    expect(outcome.detail).toMatch(/could not record/);
  });

  it("reports every non-zero count, in a fixed order", () => {
    const outcome = describeDrain(result({ applied: 1, failed: 2, requeued: 3, errored: 4 }), truenasName);
    expect(outcome.message).toBe("1 sent · 2 failed · 3 to be sent again · 4 not recorded.");
  });

  it("does not celebrate a terminal failure", () => {
    expect(describeDrain(result({ applied: 5, failed: 1 }), truenasName).tone).toBe("warning");
  });

  it("distinguishes the three halt reasons", () => {
    expect(describeDrain(result({ halted: true, reason: "drain_in_progress" }), truenasName)).toMatchObject({
      tone: "info",
    });
    const offline = describeDrain(result({ halted: true, reason: "zitadel_offline" }), truenasName);
    expect(offline.tone).toBe("error");
    expect(offline.message).toMatch(/Nothing was sent/);
    // No pass halts on a spent row any more (drain.go processRow), so the
    // reason has no words of its own: it reads as any early stop.
    const other = describeDrain(result({ halted: true, reason: "max_retries_exceeded", applied: 4 }), truenasName);
    expect(other.message).toBe("4 sent. Stopped early.");
  });

  // Given up is the one outcome sending again cannot fix, so the sentence has
  // to say what does — and never use the mechanism's words for it. Some went,
  // so it is not "failed" (whose result would add "Nothing was changed").
  it("tells the reader what to do about a change that was given up on", () => {
    const outcome = describeDrain(result({ applied: 2, failed: 1, exhausted: 1 }), truenasName);
    expect(outcome.tone).toBe("warning");
    expect(outcome.message).toBe("2 sent · 1 failed. Syndra stopped sending one change.");
    expect(outcome.next).toMatch(/Syndra stopped sending, on Pending changes/);
    expect(outcome.next).toMatch(/Drift/);
    expect(`${outcome.detail} ${outcome.next}`).not.toMatch(/resum|drain|retries/i);
  });

  // A refused row is terminal: Send won't move it, so the result never ends
  // on the "Waiting for you to send" link (re-audit (c)).
  it("a refused change ends on where it is, not on Send", () => {
    const outcome = outcomeFromDrain(result({ applied: 2, failed: 1 }), truenasName);
    expect(outcome).toMatchObject({ kind: "queued", next: expect.stringMatching(/Syndra stopped sending/) });
    expect(waitsForSend(outcome)).toBe(false);
  });

  it("says so when there was nothing to do", () => {
    expect(describeDrain(result(), truenasName)).toMatchObject({ tone: "info", message: "Nothing was waiting." });
    expect(describeDrain(undefined, truenasName).tone).toBe("info");
  });
});

/**
 * A send runs one pass per connected system and the passes fail
 * independently. The summary has to survive that: "halted" beside "9 sent" is
 * now an ordinary result, and an operator told "nothing was sent" when nine
 * changes landed has been told the wrong half.
 */
describe("a send with more than one connected system", () => {
  it("names which system was skipped, by its name, rather than calling the whole pass a failure", () => {
    const out = named(
      result({
        applied: 9,
        halted: true,
        reason: "zitadel_offline",
        halted_target: "zitadel",
        passes: [
          { target: "zitadel", applied: 0, failed: 0, requeued: 0, abandoned: 0, errored: 0, halted: true, reason: "zitadel_offline" },
          { target: "truenas", applied: 9, failed: 0, requeued: 0, abandoned: 0, errored: 0, halted: false },
        ],
      }),
    );

    expect(out.message).toContain("9 reached TrueNAS");
    expect(out.message).toContain("Zitadel didn't answer");
    // Not an error: most of the work went through, and the part that did not is
    // named and still waiting.
    expect(out.tone).toBe("warning");
    expect(out.detail).toMatch(/waiting for you to send/i);
  });

  // 8b fix round 2: an add-on set to read-only is not one that didn't answer.
  // The halt names the operator's switch and the step back.
  it("a system in maintenance is named by its switch, never as not answering", () => {
    const passes = [
      { target: "zitadel", applied: 3, failed: 0, requeued: 0, abandoned: 0, errored: 0, halted: false },
      { target: "truenas", applied: 0, failed: 0, requeued: 0, abandoned: 0, errored: 0, halted: true, reason: "read_only", waiting: 2 },
    ];
    const both = named(result({ applied: 3, halted: true, reason: "read_only", halted_target: "truenas", passes }));
    expect(both.message).toContain("TrueNAS is set to read-only, so its 2 are still here.");
    expect(both.message).not.toContain("didn't answer");
    expect(both.detail).toMatch(/Make active under Maintenance/);
    const alone = named(result({ halted: true, reason: "draining", halted_target: "truenas", passes: [passes[1]] }));
    expect(alone.message).toBe("TrueNAS is set to finish up. Nothing was sent.");
    expect(alone.next).toMatch(/Make active under Maintenance/);
  });

  // 8g fix round 3: a system busy for over half an hour halts its send as
  // busy, not down, and says since when. Who sends next is said only when
  // true (PR 261 review): revocations on their own with the drain on, the
  // reader's Send for everything with it off.
  it("a system busy past the limit is named busy since, never as not answering", () => {
    const since = "2026-11-22T10:00:00Z";
    const passes = [
      { target: "zitadel", applied: 3, failed: 0, requeued: 0, abandoned: 0, errored: 0, halted: false },
      { target: "truenas", applied: 0, failed: 0, requeued: 1, abandoned: 0, errored: 0, halted: true, reason: "busy", busy_since: since },
    ];
    const both = named(result({ applied: 3, halted: true, reason: "busy", halted_target: "truenas", busy_since: since, passes }));
    expect(both.message).toMatch(/TrueNAS has been busy since .+, so its changes are still here\./);
    expect(both.message).not.toContain("didn't answer");
    expect(both.detail).toContain("Once TrueNAS is free, revocations go on their own; send the rest again.");
    expect(named(result({ applied: 3, halted: true, reason: "busy", halted_target: "truenas", busy_since: since, passes }), false).detail).toContain(
      "Once TrueNAS is free, press Send on Pending changes to try again.",
    );
    const alone = result({ halted: true, reason: "busy", halted_target: "truenas", busy_since: since, passes: [passes[1]] });
    expect(named(alone).message).toMatch(/^TrueNAS has been busy since .+; nothing was sent\.$/);
    expect(named(alone).sendsItself).toBeUndefined();
    expect(named(alone, true).next).toBe("Once TrueNAS is free, revocations go on their own; send the rest again.");
    expect(named(alone, false).next).toBe("Once TrueNAS is free, press Send on Pending changes to try again.");
    // PR 262 review: no system named, no "once it answers"; the step alone.
    const nameless = result({ halted: true, reason: "busy", busy_since: since });
    expect(named(nameless, false).next).toBe("Press Send on Pending changes to try again.");
    expect(named(nameless, true).next).toBe("Revocations go on their own; send the rest again.");
  });

  // 8b fix round 3: revocations go again on their own once the switch is
  // active, so "send again" is said only of what the reader must send.
  it("the step back from maintenance leaves revocations to the background drain", () => {
    const halt = result({ halted: true, reason: "read_only", halted_target: "truenas" });
    expect(named(halt, true).next).toBe(
      "Press Make active under Maintenance on its page. Once it is active, revocations go on their own; send the rest again.",
    );
    expect(named(halt, false).next).toBe(
      "Press Make active under Maintenance on its page. Once it is active, press Send on Pending changes to try again.",
    );
  });

  // Browser pass, 8 Nov: TrueNAS switched off with nothing of its own queued.
  // The send now reports its pass as not halted, and the outcome is one true
  // card: sent, nothing waiting, no system named as skipped.
  it("a system that did not answer but had nothing waiting is not skipped", () => {
    const res = result({
      applied: 3,
      halted: false,
      passes: [
        { target: "zitadel", applied: 3, failed: 0, requeued: 0, abandoned: 0, errored: 0, halted: false },
        { target: "truenas", applied: 0, failed: 0, requeued: 0, abandoned: 0, errored: 0, halted: false },
      ],
    });
    const out = named(res);
    expect(out).toEqual({ tone: "success", message: "3 sent." });
    expect(outcomeFromDrain(res, truenasName, true).kind).toBe("applied");
  });

  it("a skipped system with changes of its own says how many it left waiting", () => {
    const pass = { target: "truenas", applied: 0, failed: 0, requeued: 0, abandoned: 0, errored: 0, halted: true, reason: "addon_unreachable" };
    const res = (waiting: number) =>
      result({
        applied: 3,
        halted: true,
        reason: "addon_unreachable",
        halted_target: "truenas",
        passes: [
          { target: "zitadel", applied: 3, failed: 0, requeued: 0, abandoned: 0, errored: 0, halted: false },
          { ...pass, waiting },
        ],
      });
    expect(named(res(2))).toEqual({
      tone: "warning",
      message: "3 reached Zitadel. TrueNAS didn't answer, so its 2 are still here.",
      detail: "TrueNAS's add-on isn't answering. Its 2 changes are still waiting for you to send, and nothing counts against the retry limit.",
    });
    expect(named(res(1)).detail).toMatch(/^TrueNAS's add-on isn't answering\. Its 1 change is still waiting/);
  });

  it("says nothing was sent when the only pass that could run did not", () => {
    const out = named(
      result({
        halted: true,
        reason: "addon_unreachable",
        halted_target: "truenas",
        passes: [
          { target: "truenas", applied: 0, failed: 0, requeued: 0, abandoned: 0, errored: 0, halted: true, reason: "addon_unreachable" },
        ],
      }),
    );

    expect(out.tone).toBe("error");
    expect(out.message).toMatch(/TrueNAS's add-on isn't answering/);
    // The pre-flight is the point: an outage costs one probe, not a retry
    // budget per row.
    expect(out.detail).toMatch(/nothing counts against the retry limit/i);
  });

  // Design §13.1: the app down is its own sentence, never the add-on's.
  it("names the system behind the add-on when only the app is down", () => {
    const out = named(
      result({
        halted: true,
        reason: "app_unreachable",
        halted_target: "truenas",
        passes: [{ target: "truenas", applied: 0, failed: 0, requeued: 0, abandoned: 0, errored: 0, halted: true, reason: "app_unreachable" }],
      }),
    );
    expect(out.message).toBe("TrueNAS's add-on is running but can't reach TrueNAS. Nothing was sent.");
  });
});

// Owed by 9h (PR 269 review): a requeued add-on row was blamed on Zitadel, and a version hold read as
// a system that didn't answer.
describe("a send that put an add-on system's changes back", () => {
  const pass = { applied: 0, failed: 0, errored: 0, abandoned: 0, halted: false };
  it("names the system whose changes went back, never Zitadel", () => {
    const out = named(result({ requeued: 2, passes: [{ target: "truenas", ...pass, requeued: 2 }] }));
    expect(out.detail).toMatch(/^TrueNAS didn't answer for 2 changes\./);
  });

  // Keyed on the rows' `held_by` (`held`), never a halt: the hold is per change (design-version-check §14).
  it("says a version hold waits for an add-on update, with who sends next", () => {
    const r = result({ requeued: 1, held: 1, passes: [{ target: "truenas", ...pass, requeued: 1, held: 1 }] });
    expect(named(r).detail).toBe(
      "TrueNAS is waiting for an add-on update, so one change was not sent. Syndra sends it again on its own, unless it waits for you; the change below says whether.",
    );
    // With the drain on, a held row sends itself (`not_before`, ClaimDueRetries): PR 282 fix round 3.
    expect(named(r).sendsItself).toBe(true);
    expect(named(r, false).sendsItself).toBeUndefined();
    expect(named(r, false).detail).toBe(
      "TrueNAS is waiting for an add-on update, so one change was not sent. Once the add-on is updated, press Send on Pending changes to try again.",
    );
  });

  it("ends a held send with the add-on update, never nothing to do", () => {
    const r = result({ requeued: 1, held: 1, passes: [{ target: "truenas", ...pass, requeued: 1, held: 1 }] });
    const step = "Update the add-on. What waited is then sent, or waits for you in Pending changes.";
    expect(nextStepOf(outcomeFromDrain(r, truenasName, true))).toBe(step);
    expect(nextStepOf(outcomeFromDrain({ ...r, errored: 1 }, truenasName, true))).toBe(step);
  });

  it("leaves a held send with the drain off as the Send link", () => {
    const r = result({ requeued: 1, held: 1, passes: [{ target: "truenas", ...pass, requeued: 1, held: 1 }] });
    expect(waitsForSend(outcomeFromDrain(r, truenasName, false))).toBe(true);
  });

  it("says held and unanswered changes apart, each with its own step", () => {
    const r = result({ requeued: 3, held: 2, passes: [{ target: "truenas", ...pass, requeued: 3, held: 2 }] });
    expect(named(r).detail).toBe(
      "TrueNAS is waiting for an add-on update, so 2 changes were not sent. TrueNAS didn't answer for one change. Syndra sends them again on its own, except any change that waits for you; each change below says which.",
    );
  });

  it("keeps the held changes in the summary when one change went unrecorded", () => {
    const r = result({ requeued: 1, held: 1, errored: 1, passes: [{ target: "truenas", ...pass, requeued: 1, held: 1, errored: 1 }] });
    expect(named(r).detail).toBe(
      "Syndra could not record how a change went. It settles it on its own at the next try; each change below says when. TrueNAS is waiting for an add-on update, so one change was not sent. Syndra sends it again on its own, unless it waits for you; the change below says whether.",
    );
    expect(named(r, false).detail).toMatch(/TrueNAS is waiting for an add-on update, so one change was not sent\. Once the add-on is updated, press Send on Pending changes to try again\.$/);
  });
});

// Fix round 1 on PR 282: a requeue says who sends next through `sendsNext`, so a change that waits for
// staff (`role_waits`, `manual`) is never promised to go by itself, and no system is guessed.
describe("a requeue's next step", () => {
  const pass = { applied: 0, failed: 0, errored: 0, abandoned: 0, halted: false };
  it("names no system it does not know, never Zitadel", () => {
    const out = named(result({ requeued: 2 }));
    expect(out.detail).not.toMatch(/Zitadel/);
    expect(out.detail).toBe(
      "The connected system didn't answer for 2 changes. Syndra sends them again on its own, except any change that waits for you; each change below says which.",
    );
  });

  it("says who sends next, with the sender on and off", () => {
    const r = result({ requeued: 1, passes: [{ target: "truenas", ...pass, requeued: 1 }] });
    expect(named(r).detail).toBe("TrueNAS didn't answer for one change. Syndra sends it again on its own, unless it waits for you; the change below says whether.");
    expect(named(r).sendsItself).toBe(true);
    expect(named(r, false).detail).toBe("TrueNAS didn't answer for one change. Once TrueNAS answers, press Send on Pending changes to try again.");
  });


  it("names no system, never Zitadel, when a send with no passes can't say which (switch unknown)", () => {
    expect(named(result({ requeued: 1 }), null).next).toBe("Open Pending changes to see what has not reached the connected system yet.");
  });

  it("points only at the systems whose changes are still waiting (switch unknown)", () => {
    const passes = [{ ...pass, target: "zitadel", applied: 1, requeued: 0 }, { ...pass, target: "truenas", requeued: 1 }];
    expect(named(result({ applied: 1, requeued: 1, passes }), null).next).toBe("Open Pending changes to see what has not reached TrueNAS yet.");
  });
});
