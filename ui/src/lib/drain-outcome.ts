import { drainUnknownNext, UPDATE_THEN_WAITED, type ActionOutcome, type AutoRetry, type OutcomeKind } from "@/lib/outcome";
import { formatWhen } from "@/lib/format";
import type { DrainResult } from "@/lib/queries/usePropagation";

export type DrainTone = "success" | "warning" | "error" | "info";

export interface DrainOutcome {
  tone: DrainTone;
  /** One scannable line. */
  message: string;
  /** The nuance behind it, when there is any. */
  detail?: string;
  /** What is left goes on its own: no "send it" step for the reader. */
  sendsItself?: boolean;
  /** The step left, when it is not the kind's default. */
  next?: string;
}

/**
 * What one send actually did, said in a sentence.
 *
 * A send has five outcomes, not two. `applied` and `failed` are terminal;
 * `requeued` and `errored` are not, and neither needs the operator: a row
 * Zitadel didn't take is sent again on its own at its next try (each row on
 * Pending changes says when), and a row whose outcome could not be written
 * down is reclaimed the same way. `halted` means the pass stopped early and
 * everything behind that point is untouched.
 *
 * Reporting only the two terminal numbers turns every non-terminal outcome into
 * silence on an HTTP 200: an operator reads "0 sent, 0 failed" after a pass
 * that requeued eight changes and concludes the queue is idle.
 */
/** `nameOf` is the roster's name for a system (useSystemNames): the one path for names. */
export function describeDrain(
  result: DrainResult | undefined,
  nameOf: (target: string) => string,
  auto: AutoRetry = true,
): DrainOutcome {
  const applied = result?.applied ?? 0;
  const failed = result?.failed ?? 0;
  const requeued = result?.requeued ?? 0;
  const errored = result?.errored ?? 0;
  const exhausted = result?.exhausted ?? 0;

  const parts: string[] = [];
  if (applied) parts.push(`${applied} sent`);
  if (failed) parts.push(`${failed} failed`);
  if (requeued) parts.push(`${requeued} to be sent again`);
  if (errored) parts.push(`${errored} not recorded`);
  const counts = parts.join(" · ");

  // A send runs one pass per connected system, and the passes fail
  // independently — so "halted" no longer means "nothing happened". A Zitadel
  // outage stops Zitadel's pass and leaves a reachable NAS's queue moving, and
  // telling an operator nothing was sent when nine changes landed is the worse
  // half of that to get wrong.
  const halted = (result?.passes ?? []).filter((pass) => pass.halted);
  const whose = result?.halted_target ?? halted[0]?.target;
  const stalled =
    halted.length > 0
      ? halted.map((pass) => nameOf(pass.target)).join(", ")
      : whose
        ? nameOf(whose)
        : undefined;

  // Only when the response actually says whose pass stopped. A single-system
  // send carries no `passes`, and "undefined was skipped" is worse than the
  // reason-shaped sentence below.
  // How many the skipped systems left waiting, when every halted pass said
  // (browser pass, 8 Nov). A system with nothing of its own to send is not
  // halted at all, so it is never named here.
  const left =
    halted.length && halted.every((pass) => typeof pass.waiting === "number")
      ? halted.reduce((n, pass) => n + (pass.waiting ?? 0), 0)
      : undefined;

  if (result?.halted && counts && stalled) {
    // One clause per system, in the fold's order (A-22 §3.5): who got theirs, then who didn't answer.
    const wentTo = (result.passes ?? []).filter((pass) => !pass.halted && pass.applied > 0).map((pass) => nameOf(pass.target));
    const went = applied ? (wentTo.length ? `${applied} reached ${wentTo.join(" and ")}` : `${applied} sent`) : "";
    const rest = parts.filter((part) => !part.endsWith(" sent"));
    const still = left ? `its ${left}` : "its changes";
    return {
      tone: "warning",
      message: `${[went, ...rest].filter(Boolean).join(". ")}. ${halted
        .map((pass) => `${nameOf(pass.target)} ${maintenance(pass.reason) ?? busy(pass) ?? "didn't answer"}`)
        .join(" and ")}, so ${still} ${left === 1 ? "is" : "are"} still here.`,
      detail: haltDetail(result.reason, stalled, left || undefined, auto),
    };
  }

  if (result?.halted) {
    switch (result.reason) {
      case "drain_in_progress":
        return {
          tone: "info",
          message: "Another send is already running.",
          detail: "This one did nothing, so no change was sent twice.",
        };
      case "zitadel_offline":
        return {
          tone: "error",
          message: "Zitadel is not answering. Nothing was sent.",
          detail:
            auto === null
              ? "Nothing counts against the retry limit. Everything stays in Pending changes until it reaches Zitadel."
              : auto
                ? "Nothing counts against the retry limit. Revocations, and changes Zitadel didn't take before, go again on their own once it answers; the rest wait for you to send."
                : "Nothing counts against the retry limit. This Syndra server doesn't send anything again on its own, so everything waits for you to press Send once Zitadel answers.",
        };
      case "read_only":
      case "draining":
        return {
          tone: "warning",
          message: `${stalled ?? "The connected system"} ${maintenance(result.reason)}. Nothing was sent.`,
          detail: MAINTENANCE_DETAIL,
          next: maintenanceNext(auto),
        };
      case "busy":
        return {
          tone: "warning",
          message: `${stalled ?? "The connected system"} ${busy(result)}; nothing was sent.`,
          detail: "Nothing counts against the retry limit.",
          next: busyNext(auto, stalled),
        };
      // Design §13.1: who is not answering, the add-on or the system behind it, never one word.
      case "addon_unreachable":
      case "app_unreachable":
        return {
          tone: "error",
          message: `${notAnswering(result.reason, stalled)} Nothing was sent.`,
          detail:
            "Syndra checked once before sending anything, so nothing counts against the retry limit. Everything is still waiting for you to send.",
        };
      // No "max_retries_exceeded": a spent row is made terminal and the pass
      // carries on (propagation/drain.go processRow), so no pass halts on one.
      default:
        return {
          tone: "error",
          message: counts ? `${counts}. Stopped early.` : "Stopped early.",
        };
    }
  }

  if (!counts) {
    return { tone: "info", message: "Nothing was waiting." };
  }

  // Given up is terminal and nobody will try again, so it outranks the "send
  // again" advice below — sending again does nothing for these rows.
  if (exhausted) {
    return {
      tone: "warning",
      message: `${counts}. Syndra stopped sending ${exhausted === 1 ? "one change" : `${exhausted} changes`}.`,
      detail: "Those changes will not be tried again; the rest of the queue kept moving.",
      next: STOPPED_NEXT,
    };
  }

  // Neither of these is terminal, and both are invisible unless said out loud.
  if (requeued || errored) {
    // A change the add-on held for its version check is counted on its row's `held_by` (`held`, a subset
    // of `requeued`, design-version-check §14): it waits for an add-on update, never for an answer.
    const passes = result?.passes ?? [];
    const held = result?.held ?? 0;
    const heldBy = passes.filter((pass) => (pass.held ?? 0) > 0).map((pass) => nameOf(pass.target));
    const unanswered = requeued - held;
    // Whose answer was missing: the systems whose passes put changes back. A send that names none (a
    // single-system send carries no `passes`) names no system, never Zitadel by default.
    const who = passes
      .filter((pass) => pass.requeued - (pass.held ?? 0) > 0)
      .map((pass) => nameOf(pass.target))
      .join(" and ");
    const notAnswered = `${who || "The connected system"} didn't answer for ${unanswered === 1 ? "one change" : `${unanswered} changes`}.`;
    const heldSaid = held ? heldLine(heldBy.join(" and ") || undefined, held) : "";
    // With the background drain on, Syndra sends every requeued change again on its own, held ones
    // included (`deferUnsent` sets `not_before`, `ClaimDueRetries` takes them), except a change that
    // waits for staff (`role_waits`, `manual`), which each row says (owner, 5 Nov 2026; PR 282 fix
    // round 3). Off or unknown, each kind names its own step.
    const again = requeued === 1
      ? "Syndra sends it again on its own, unless it waits for you; the change below says whether."
      : "Syndra sends them again on its own, except any change that waits for you; each change below says which.";
    const waits = auto
      ? [heldSaid, unanswered ? notAnswered : "", requeued ? again : ""]
      : [
          held ? `${heldSaid} ${heldNext(auto)}` : "",
          unanswered
            ? auto === null
              ? `${notAnswered.slice(0, -1)}, so ${unanswered === 1 ? "it is" : "they are"} still in Pending changes.`
              : `${notAnswered} ${sendsNext(auto, who && `${who} answers`)}`
            : "",
        ];
    const waitsSaid = waits.filter(Boolean).join(" ");
    if (auto === null) {
      // Not known yet whether the background drain is on (N3): no promise.
      return {
        tone: "warning",
        sendsItself: true,
        message: `${counts}.`,
        detail: errored
          ? ["Syndra could not record how a change went. It stays in Pending changes until it is settled.", waitsSaid].filter(Boolean).join(" ")
          : waitsSaid,
        next: drainUnknownNext(passes.filter((pass) => pass.requeued || pass.errored).map((pass) => nameOf(pass.target)).join(" and ") || "the connected system"),
      };
    }
    // A held change still needs the update: never "Nothing for you to do." (drain off says it in the detail).
    const update = auto && held ? { next: UPDATE_THEN_WAITED } : {};
    if (errored) {
      // The held and unanswered rows of the same send stay in the summary beside the unrecorded one.
      return auto
        ? {
            tone: "warning",
            sendsItself: true,
            ...update,
            message: `${counts}.`,
            detail: ["Syndra could not record how a change went. It settles it on its own at the next try; each change below says when.", waitsSaid]
              .filter(Boolean)
              .join(" "),
          }
        : {
            tone: "warning",
            message: `${counts}.`,
            detail: [
              "Syndra could not record how a change went. This Syndra server doesn't settle it on its own, so press Send on Pending changes to try again.",
              waitsSaid,
            ]
              .filter(Boolean)
              .join(" "),
          };
    }
    return {
      tone: "warning",
      ...(auto ? { sendsItself: true } : {}),
      ...update,
      message: `${counts}.`,
      detail: waitsSaid,
    };
  }

  // A failed row is terminal: Send won't move it, so the step is not "send it"
  // (re-audit (c): the "Waiting for you to send" link was drawn here).
  return failed
    ? { tone: "warning", message: `${counts}.`, detail: "Zitadel refused what failed, so it is not sent again.", next: STOPPED_NEXT }
    : { tone: "success", message: `${counts}.` };
}

/**
 * What to do about a change Syndra stopped sending. Its record is gone, so the
 * person's page has nothing to revoke: a revocation still held in Zitadel is
 * raised in Drift by the next check, and revoked there; a give is given again.
 */
export const STOPPED_NEXT =
  "Each is listed under Syndra stopped sending, on Pending changes. Give a role again from the person's page; a revocation shows in Drift after Syndra's next check, to revoke there.";

/**
 * The same send, in the vocabulary every other action reports in.
 *
 * `describeDrain` keeps its own tones because they carry a distinction the
 * five outcome words do not: `info` is "this pass was a no-op", which is
 * neither applied nor failed. The mapping is where that judgement is spent:
 *
 *  - a pass that moved changes and stopped nothing is **applied**
 *  - a pass that left work outstanding — requeued, unrecorded, or one system's
 *    pass halted while others went through — is **queued**, because that is
 *    exactly what it is: recorded here, not yet at the system
 *  - a pass that sent nothing is **failed**
 *  - a pass with nothing to do is **no change**, which is a fact about the
 *    queue and not an achievement
 *
 * Warning becomes `queued` rather than `failed` deliberately. "Send again" is
 * not a failure, and an operator who reads it as one goes looking for a broken
 * machine instead of pressing the button again.
 */
export function outcomeFromDrain(
  result: DrainResult | undefined,
  nameOf: (target: string) => string,
  auto: AutoRetry = true,
  total?: number,
): ActionOutcome & { word: string } {
  const { tone, message, detail, sendsItself, next } = describeDrain(result, nameOf, auto);
  const kind: OutcomeKind =
    tone === "success" ? "applied" : tone === "warning" ? "queued" : tone === "error" ? "failed" : "no_change";
  return { kind, message, detail, ...(sendsItself ? { sendsItself } : {}), ...(next ? { next } : {}), word: drainWord(result, total) };
}

/**
 * The result word of a send, one table for Pending changes and Home (A-22
 * §3.5, G29): it counts changes and says the whole when some did not go.
 * "Sent 7 of 9" when some are still here, "Sent 9" when all went, "Not sent"
 * when none did (a halted pass, or another send already running), "Nothing to
 * send" when nothing was waiting. `total` is the queue as it stood at the press.
 */
export function drainWord(result: DrainResult | undefined, total?: number): string {
  const applied = result?.applied ?? 0;
  const seen = applied + (result?.failed ?? 0) + (result?.requeued ?? 0) + (result?.errored ?? 0);
  if (result?.halted && result.reason === "drain_in_progress") return "Not sent";
  if (!result?.halted && seen === 0) return "Nothing to send";
  if (applied === 0) return "Not sent";
  const whole = Math.max(total ?? 0, seen);
  return applied < whole ? `Sent ${applied} of ${whole}` : `Sent ${applied}`;
}

/**
 * Why one system's pass did not run, said in the plural send's voice.
 *
 * Separate from the single-reason switch above because the sentence is
 * different when other passes DID work: the operator is not being told the
 * send failed, they are being told which part of it is still outstanding.
 */
/** Which side is down, named (design §13.1): the add-on itself, or the system its add-on can't reach. */
function notAnswering(reason: string, system: string | undefined): string {
  const name = system ?? "The connected system";
  return reason === "addon_unreachable" ? `${name}'s add-on isn't answering.` : `${name}'s add-on is running but can't reach ${system ?? "it"}.`;
}

function haltDetail(reason: string | undefined, system: string | undefined, waiting: number | undefined, auto: AutoRetry): string {
  const its = waiting === undefined ? "Its changes are" : waiting === 1 ? "Its 1 change is" : `Its ${waiting} changes are`;
  switch (reason) {
    case "zitadel_offline":
      return `Zitadel is not answering. ${its} still waiting for you to send, in order; the rest went through.`;
    case "addon_unreachable":
    case "app_unreachable":
      return `${notAnswering(reason, system)} ${its} still waiting for you to send, and nothing counts against the retry limit.`;
    case "drain_in_progress":
      return "Another send was already running for it.";
    case "read_only":
    case "draining":
      return `${its} still waiting, and nothing counts against the retry limit. ${maintenanceNext(auto)}`;
    case "busy":
      return `${its} still waiting, and nothing counts against the retry limit. ${busyNext(auto, system)}`;
    default:
      return "The rest of the queue went through.";
  }
}

/**
 * A pass halted on the operator's maintenance switch (backend
 * propagation.haltReason: the add-on's lifecycle), in the Maintenance card's
 * words (TargetOverview stateLabel). undefined for any other reason.
 */
function maintenance(reason: string | undefined): string | undefined {
  if (reason === "read_only") return "is set to read-only";
  if (reason === "draining") return "is set to finish up";
  return undefined;
}

/**
 * A pass halted because its system has answered busy for over half an hour
 * (backend propagation busyHaltAfter): not down, and nothing was sent.
 * undefined for any other reason.
 */
function busy(pass: { reason?: string; busy_since?: string }): string | undefined {
  return pass.reason === "busy" ? `has been busy since ${formatWhen(pass.busy_since)}` : undefined;
}

/**
 * Changes the add-on held because their system changed functions they need (design-version-check §14):
 * nothing in them was sent, and they wait for an add-on update, never for the system to answer.
 */
const heldLine = (system: string | undefined, n: number | undefined) =>
  `${system ?? "The connected system"} is waiting for an add-on update, so ${
    n === undefined ? "its changes were" : n === 1 ? "one change was" : `${n} changes were`
  } not sent.`;
const heldNext = (auto: AutoRetry): string => sendsNext(auto, "the add-on is updated");

const MAINTENANCE_DETAIL = "It refuses every change until it is active again, so Syndra holds them. Nothing counts against the retry limit.";
/**
 * Who sends a held change next, once `when` (one source for maintenance, busy
 * and the target page). With the background drain on, revocations go again on
 * their own and the rest are the reader's to send (a halt leaves them
 * untouched, and a change held for the reader is never sent on its own); with
 * it off or unknown, every change is. No `when` (the system is not named):
 * the step alone, never "once it answers".
 */
export function sendsNext(auto: AutoRetry, when?: string): string {
  const step = auto ? "revocations go on their own; send the rest again." : "press Send on Pending changes to try again.";
  return when ? `Once ${when}, ${step}` : step.charAt(0).toUpperCase() + step.slice(1);
}

/**
 * The step after a busy halt, one source for the toast, the pass detail and
 * the target page. Busy is not down: the system answered, so the wait is for
 * it to be free, never for it to answer.
 */
export const busyNext = (auto: AutoRetry, system?: string): string => sendsNext(auto, system && `${system} is free`);

/** The step back from maintenance: make it active, then who sends next. */
const maintenanceNext = (auto: AutoRetry): string =>
  `Press Make active under Maintenance on its page. ${sendsNext(auto, "it is active")}`;
