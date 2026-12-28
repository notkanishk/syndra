import { describe, expect, it } from "vitest";

import { refusal } from "@/components/actions/copy";
import { ApiError } from "@/lib/api-client";
import {
  NOTHING_TO_DO,
  failureMessage,
  OUTCOME_LABEL,
  OUTCOME_TONE,
  PLAN_EFFECT_LABEL,
  nextStepOf,
  outcomeFromError,
  outcomeFromExtend,
  sentence,
  statesNothingChanged,
  waitsForSend,
} from "@/lib/outcome";

describe("the outcome vocabulary", () => {
  // The single most consequential rule in the product's reporting: everything
  // Syndra sends to an add-on is queued and dispatched later, and the response
  // literally reports `succeeded: 0` so a client cannot default it into
  // success. If queued ever wears the accent tone it reads as done, and a UI
  // that says done about a door that still opens is the failure the whole
  // queue design exists to prevent.
  it("never lets queued wear the tone of applied", () => {
    expect(OUTCOME_TONE.queued).not.toBe(OUTCOME_TONE.applied);
    expect(OUTCOME_TONE.queued).toContain("warn");
    expect(OUTCOME_LABEL.queued).toBe("Waiting for you to send");
  });

  // Past tense for results, future tense for plans. A plan says what would
  // happen; collapsing the two is how "will change" gets reported as though it
  // already had.
  it("keeps the plan's future tense out of the result vocabulary", () => {
    expect(PLAN_EFFECT_LABEL.apply).toBe("Will change");
    expect(Object.keys(OUTCOME_LABEL)).not.toContain("apply");
  });

  it("forecasts a queued change in the future tense, the result keeps the operator's words", () => {
    expect(PLAN_EFFECT_LABEL.queued).toBe("Will wait for you to send");
    expect(OUTCOME_LABEL.queued).toBe("Waiting for you to send");
  });

  it("labels every outcome it can carry", () => {
    for (const kind of ["applied", "queued", "no_change", "refused", "failed"] as const) {
      expect(OUTCOME_LABEL[kind], `${kind} needs a word`).toBeTruthy();
      expect(OUTCOME_TONE[kind], `${kind} needs a tone`).toBeTruthy();
    }
  });
});

describe("an error becomes an outcome", () => {
  // Refused and failed send an operator to different places: a refusal is
  // Syndra declining for a reason somebody wrote and can be acted on, a
  // failure is the machinery not answering and can only be quoted.
  it("reads a 4xx as a refusal, carrying the reason", () => {
    const outcome = outcomeFromError(
      new ApiError(409, { message: "That plan is no longer current.", error: "PLAN_STALE" }),
    );
    expect(outcome.kind).toBe("refused");
    expect(outcome.message).toBe("That plan is no longer current.");
  });

  it("reads an ended session as a refusal that says the work is still there, without repeating Nothing was changed", () => {
    const outcome = outcomeFromError(new ApiError(401, { message: "Signed out", error: "SESSION_ENDED" }));
    expect(outcome.kind).toBe("refused");
    expect(outcome.detail).toBe(
      "What you were doing is still here. Sign in again, then press the same button once more.",
    );
    // ActionOutcome appends NOTHING_CHANGED to refusals; saying it here too would print it twice.
    expect(outcome.detail).not.toMatch(/Nothing was changed/);
  });

  it("reads a 5xx as a failure", () => {
    expect(outcomeFromError(new ApiError(503, { message: "upstream unavailable" })).kind).toBe(
      "failed",
    );
  });

  it("reads a transport error, which carries no status, as a failure", () => {
    expect(outcomeFromError(new TypeError("Failed to fetch")).kind).toBe("failed");
  });

  it("carries the request id when the backend sent one", () => {
    const outcome = outcomeFromError(
      new ApiError(500, { message: "boom", details: { request_id: "req_9c14e" } }),
    );
    expect(outcome.requestId).toBe("req_9c14e");
  });

  it("says the two things an operator already knows in the product's words", () => {
    expect(outcomeFromError(new ApiError(403, { message: "nope" })).message).toBe(
      "You don't have permission to do this.",
    );
    expect(outcomeFromError(new ApiError(404, { message: "nope" })).message).toBe(
      "That item no longer exists. Someone may have removed it.",
    );
  });

  // The sentence an operator most needs after something went wrong is that the
  // state they were looking at is the state that still holds.
  it("requires 'Nothing was changed.' on exactly the two outcomes that did not change anything", () => {
    expect(statesNothingChanged("refused")).toBe(true);
    expect(statesNothingChanged("failed")).toBe(true);
    expect(statesNothingChanged("applied")).toBe(false);
    expect(statesNothingChanged("queued")).toBe(false);
    expect(statesNothingChanged("no_change")).toBe(false);
  });
});

describe("sentence", () => {
  it("closes a fragment so it does not run into the next one", () => {
    expect(sentence("Nothing answered")).toBe("Nothing answered.");
  });

  it("leaves punctuation the backend already wrote", () => {
    expect(sentence("Is that plan still current?")).toBe("Is that plan still current?");
  });

  it("returns nothing for nothing, rather than a bare full stop", () => {
    expect(sentence("   ")).toBe("");
  });
});

// Extending is a ledger edit (task 1.2a): Zitadel has no end dates, so nothing
// is sent and nothing waits. It is done when the write answers, never queued.
describe("outcomeFromExtend", () => {
  it("is done, with the plan's sentence and the row's closing line", () => {
    expect(outcomeFromExtend(90, "Keeps Member in Laser Lab until 3 Dec 2026.", "It leaves on the next read.")).toEqual({
      kind: "applied",
      message: "Extended by 90 days",
      detail: "Keeps Member in Laser Lab until 3 Dec 2026. It leaves on the next read.",
    });
  });

  it("never waits for Send, so it ends on nothing for you to do", () => {
    const o = outcomeFromExtend(90);
    expect(o).toEqual({ kind: "applied", message: "Extended by 90 days" });
    expect(waitsForSend(o)).toBe(false);
    expect(nextStepOf(o)).toBe(NOTHING_TO_DO);
  });
});

describe("an operation the system declares but cannot perform now", () => {
  it("is said in the member refusal ACTION_UNAVAILABLE's words and step, never the add-on's raw error", () => {
    const error = new ApiError(409, { error: "OPERATION_UNAVAILABLE", message: 'addon truenas: operation "function.retry" is unavailable: not declared' }, "POST");
    const outcome = outcomeFromError(error);
    const member = refusal("ACTION_UNAVAILABLE")!;
    expect(outcome).toMatchObject({ kind: "refused", message: sentence(member.message), next: member.next });
    expect(failureMessage(error)).not.toContain("addon truenas");
    // The member's 404 for an operation the system does not list keeps its own words.
    expect(refusal("NO_SUCH_ACTION")).toEqual({ message: "This system does not offer that", next: "Reload the page to see what it offers now." });
  });
});
