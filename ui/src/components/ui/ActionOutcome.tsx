"use client";

import { Fragment, useState, type ReactNode } from "react";
import { StatusDot, type StatusTone } from "@/components/ui/Badge";
import { ARROW_LINK } from "@/components/ui/ArrowLink";
import { CopyableValue } from "@/components/ui/CopyableValue";
import { NextStep } from "@/components/ui/NextStep";
import { UnfoldOnArrival, useUnfoldOpening } from "@/lib/motion";
import { useCountdown } from "@/lib/queries/fresh";
import {
  NOTHING_CHANGED,
  cooldownNext,
  nextStepOf,
  sentence,
  statesNothingChanged,
  waitsForSend,
  type ActionOutcome as Outcome,
} from "@/lib/outcome";

/**
 * What happened, reported by the surface that made it happen.
 *
 * The rule this component exists to keep: a result never travels. A row
 * reports in the row, a sheet becomes its own result, a plan reports on its
 * result step. A corner toast broke that rule by definition — it reported
 * every action in the same place regardless of where the operator was looking,
 * covered the value they had just acted on, and then removed the only account
 * of what happened after four seconds.
 *
 * Two placements, one vocabulary:
 *
 *  - `inline` sits in a row's own corner. The row keeps its seat and dims; it
 *    leaves on the next read, never on the tap, because a row that vanishes
 *    under a thumb takes its own evidence with it.
 *  - `block` is a sheet or panel becoming its result, with room for the
 *    request id and the sentence that follows a refusal.
 *  - `seat` takes the slot a row's buttons held (proposed/ActionOutcome-seat.md):
 *    a dot and the decision in the row's own word, then where it went. The
 *    caller sets it in a `Crossfade`, so the words change in place on tint; it
 *    blooms only when something went well.
 *
 * Queued is never a pill. It is the step left, said where it was taken: the
 * one link "Waiting for you to send →", with the message saying what happened
 * ("Given in Syndra") and the detail saying why it waits.
 */
const SEAT_DOT: Record<Outcome["kind"], StatusTone> = {
  applied: "healthy",
  queued: "warn",
  no_change: "neutral",
  refused: "danger",
  failed: "danger",
};

/**
 * The first 100ms (A-19 P2): the seat forecasts in the plan's own tense while
 * the write is in flight: an amber breathing dot and "Will be extended", no
 * link and no arrow, because nothing is waiting for the reader yet. Swapped
 * for the true word by a Crossfade when the server answers; it never blooms
 * (only a true "Done" does), and an error is the honest error, not a rollback.
 */
export function ActionForecast({ word, className = "" }: { word: string; className?: string }) {
  return (
    <span role="status" className={`inline-flex items-center gap-2 text-small font-semibold text-ink ${className}`}>
      <StatusDot tone="warn" className="breathe" />
      {word}
    </span>
  );
}

/** The dot a result wears. Queued is amber unless it sends itself, which has no step left. */
function dotTone(outcome: Outcome): StatusTone {
  return outcome.sendsItself ? "neutral" : SEAT_DOT[outcome.kind];
}

/**
 * The last line every result ends on: its next step, or that there is none
 * (owner, 5 Nov 2026; copy guide §2). Null only where it is already drawn: as
 * the "Waiting for you to send →" link, or inside a sentence already shown.
 */
function nextLine(outcome: Outcome, shown: (string | undefined)[]): string | null {
  if (waitsForSend(outcome)) return null;
  const next = nextStepOf(outcome);
  return shown.some((text) => text?.includes(next)) ? null : next;
}

/**
 * The lines an outcome says under its word, composed once for every form that says them in full (the block
 * here, the version check's answer on its line): what happened, with "Nothing was changed." where a refusal
 * has not already said so (in its sentence or its word), the detail, then the step. An empty `next` is no step:
 * its sentence already says where to look.
 */
export function outcomeLines(outcome: Outcome, word = ""): { said: string; detail?: string; next: string | null } {
  // Said once: a refusal whose own words already say it is not told twice (re-audit R20). A refusal Syndra
  // already recorded changed Syndra, so it is never "Nothing was changed." (N1).
  const told = statesNothingChanged(outcome.kind) && !outcome.partial && !outcome.recorded && !/nothing (was (changed|sent)|went out)/i.test(`${word} ${outcome.message}`);
  return {
    said: `${sentence(outcome.message)}${told ? ` ${NOTHING_CHANGED}` : ""}`,
    detail: outcome.detail,
    next: outcome.next === "" ? null : nextLine(outcome, [outcome.message, outcome.detail]),
  };
}

export function ActionOutcome({
  outcome: given,
  placement = "block",
  word,
  person,
  trail,
  bare = false,
  className = "",
}: {
  outcome: Outcome;
  placement?: "inline" | "block" | "seat";
  /**
   * The decision in the act's own vocabulary ("Approved", "Given", "Given to 12 people").
   * Required (A-17 G4): the result is dot + word + one sentence + one faint line (A-04 §11),
   * never a generic "Applied" for something the reader did in their own words.
   */
  word: string;
  /** The person this change is about: "Waiting for you to send →" opens Pending changes narrowed to them. */
  person?: string;
  /**
   * The change's trail (A-24 §5), inside the result as A-25 draws it (owner, 20 Nov 2026): under what
   * happened and above what to do next. The card is its light's room (`data-trail-room`). Block only.
   */
  trail?: ReactNode;
  /**
   * Block with no box: the answer on a page whose notice it replaces (the version check's Read again and
   * Try again, 9h and 9j boards). Dot and word at the caller's inset, the lines under them at the word.
   */
  bare?: boolean;
  className?: string;
}) {
  // A refusal inside the add-on's cooldown counts down in its own next step.
  const left = useCountdown(given.retryAfter);
  const outcome = given.retryAfter === undefined ? given : { ...given, next: cooldownNext(left) };
  const grave = outcome.kind === "failed" || outcome.kind === "refused";
  // Already opening inside a region that is itself unfolding: not opened twice.
  // Frozen at mount, as Notice does: when the parent settles this must not become a second opening.
  const opening = useUnfoldOpening();
  const [inOpening] = useState(opening);

  if (placement === "seat") {
    const said = grave ? sentence(outcome.message) : outcome.detail ?? (outcome.sendsItself ? outcome.message : undefined);
    const next = nextLine(outcome, [said]);
    return (
      <span
        role={grave ? "alert" : "status"}
        className={`flex flex-col gap-1 ${className}`}
      >
        <span className="isolate inline-flex items-center gap-2 text-small font-semibold text-ink">
          {/* It went well, because of you, and you are looking: the one dot that blooms (S4). */}
          <StatusDot tone={dotTone(outcome)} glow={outcome.kind === "applied"} />
          {word}
        </span>
        {/* Queued: why it waits, then the step left — the word above already
            wears the amber dot, so the link doesn't repeat it (route-requests). */}
        {said && <span className="pl-(--dot-indent) text-fine leading-[1.45] text-faint">{said}</span>}
        {next && <span className="pl-(--dot-indent) text-fine leading-[1.45] text-faint">{next}</span>}
        {waitsForSend(outcome) && <NextStep dot={false} person={person} className="pl-(--dot-indent)" />}
        {outcome.kind === "failed" && outcome.requestId && (
          <CopyableValue value={outcome.requestId} label="Reference" className="pl-(--dot-indent)" />
        )}
      </span>
    );
  }

  if (placement === "inline") {
    return (
      <span
        // `status`, not `alert`: an outcome the operator caused by tapping is
        // not an interruption, and an alert would talk over what they are
        // already reading. Failures get `alert` in the block form below, where
        // the operator may have looked away.
        role="status"
        className={`tint-in inline-flex flex-wrap items-center gap-x-2.5 gap-y-1 ${className}`}
      >
        {waitsForSend(outcome) ? (
          <NextStep person={person} />
        ) : (
          <span className="isolate inline-flex items-center gap-2 text-small font-semibold text-ink">
            <StatusDot tone={dotTone(outcome)} />
            {word}
          </span>
        )}
        <span className="text-small text-muted">{sentence(outcome.message)}</span>
        {(() => {
          const next = nextLine(outcome, [outcome.message]);
          return next && <span className="text-small text-faint">{next}</span>;
        })()}
      </span>
    );
  }

  // Done now lifts and blooms once (S6). Everything else appears in place and
  // stays steady: a failure is under control, and a queued change has not
  // happened yet, so neither celebrates.
  const celebrates = outcome.kind === "applied";
  // It opens its own space as it arrives, so what is below settles instead of being pushed (D-1 M6).
  const Opens = inOpening ? Fragment : UnfoldOnArrival;
  const lines = outcomeLines(outcome);
  return (
    <Opens>
    <div
      role={grave ? "alert" : "status"}
      data-trail-room={trail ? "" : undefined}
      // With a trail, the card is its light's layer: the pool sits under every line in it (`isolate`).
      className={`${celebrates ? "lift-in" : "tint-in"} ${trail ? "isolate" : ""} flex flex-col ${
        bare ? "gap-1 [&>:not(:first-child)]:pl-(--dot-indent)" : `gap-2.5 rounded-inner border px-5 py-4 ${grave ? "border-danger-line bg-surface-1" : "border-line-strong bg-surface-1"}`
      } ${className}`}
    >
      <div className={`isolate flex items-center ${bare ? "gap-2" : "gap-2.5"}`}>
        <StatusDot tone={dotTone(outcome)} glow={celebrates} />
        <span className="font-display text-title text-ink">
          {word}
        </span>
      </div>
      <p className="text-body leading-[1.55] text-ink">{lines.said}</p>
      {lines.detail && <p className="text-small leading-[1.5] text-faint">{lines.detail}</p>}
      {trail}
      {lines.next && <p className="text-small leading-[1.5] text-faint">{lines.next}</p>}
      {waitsForSend(outcome) && <NextStep dot={false} person={person} />}
      {outcome.sessionEnded && <SignInAgain />}
      {outcome.requestId && <QuoteThis id={outcome.requestId} />}
    </div>
    </Opens>
  );
}

/** N21, 21b: sign in again without leaving this tab, so the plan, the reason typed and the dialog itself are all still here after. */
function SignInAgain() {
  return (
    <div className="flex flex-col gap-1">
      <a
        href="/auth/zitadel?then=close"
        target="_blank"
        rel="noopener"
        className={`${ARROW_LINK} self-start`}
      >
        Sign in again in a new tab <span aria-hidden>→</span>
      </a>
      <p className="text-fine text-faint">
        This tab stays as it is. Come back here when you&rsquo;re signed in.
      </p>
    </div>
  );
}

/**
 * Labelled, because an operator pasting this into a message needs to say what
 * it is, and a bare hex string in a chat window is a riddle for whoever
 * receives it.
 */
function QuoteThis({ id }: { id: string }) {
  return (
    <div className="flex flex-col gap-1.5">
      <span className="type-label">Quote this if you ask for help</span>
      <CopyableValue value={id} label="Reference" />
    </div>
  );
}
