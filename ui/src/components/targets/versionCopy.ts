import { sortByName } from "@/lib/sort";
import { NOTHING_TO_DO, type AutoRetry } from "@/lib/outcome";

/**
 * Every sentence a version hold says on the system page (addon-contract slice 9h, design-version-check
 * §9, §14), in one place, so the copy guide's section 19 block and `versionCheckCopyGuide.test.ts` hold
 * them to the same words. The notice and the dialog's lede come from one helper each, built from the
 * same sentences, so the two cannot drift. Function names never appear here: they are TrueNAS's words,
 * drawn in mono only in Advanced's list.
 */

export const FUNCTIONS = "Functions Syndra uses";
export const SHOW_THE_LIST = "Show the list";
export const NOT_CHECKED_YET = "Not checked yet";
export const CLOSE = "Close";
export const UPDATE = "Update the add-on.";
export const changedOf = (m: number, t: number) => `${m} of ${t} changed`;

/** "TrueNAS 26.04.0" when the version is known, the product alone when not. */
const named = (product: string, version?: string) => (version ? `${product} ${version}` : product);
/** With no function named (an add-on whose report lists none), the number is not made up. */
const changedSentence = (product: string, version: string | undefined, m: number) =>
  `${named(product, version)} changed ${m === 1 ? "a function" : m === 0 ? "functions" : `${m} functions`} Syndra uses.`;
const peopleSentence = (k: number, system: string) =>
  k === 1
    ? `1 person whose access was revoked still has it on ${system}.`
    : `${k} people whose access was revoked still have it on ${system}.`;

/**
 * True only because the hold is per change (design-version-check §14): a change that needs none of the named
 * functions is sent. With no function named there is nothing to say it of, so it is not said.
 */
const ELSE_WORKS = "Everything else works.";

export interface VersionFacts {
  system: string;
  /** Absent when the add-on did not answer this read: the notice then says only what Syndra's own record knows. */
  product?: string;
  version?: string;
  /** Functions changed or missing (`m`). */
  changed?: number;
  /** `waiting_removals`: absent is unknown, never 0. */
  people?: number;
}

/**
 * The notice: a person who still has access leads (danger), otherwise what changed (warn). Its next
 * step names who sends next, as the background drain decides (`useAutoRetry`; null is not known yet).
 */
export function versionNotice({ system, product, version, changed = 0, people, auto }: VersionFacts & { auto: AutoRetry }): {
  tone: "danger" | "warn";
  title: string;
  body: string;
  next: string;
} {
  const one = people === 1;
  if (people && people > 0) {
    const body =
      product === undefined
        ? one
          ? `That revocation waits unsent until ${system}'s add-on is updated. It is listed under Unfinished revocations.`
          : `Their revocations wait unsent until ${system}'s add-on is updated. They are listed under Unfinished revocations.`
        : `${changedSentence(product, version, changed).slice(0, -1)}, so ${
            one ? "that revocation waits unsent. It is listed" : "their revocations wait unsent. They are listed"
          } under Unfinished revocations.${changed > 0 ? ` ${ELSE_WORKS}` : ""}`;
    const next = auto === null ? UPDATE : auto ? `${UPDATE} Syndra then sends their revocations by itself.` : "Update the add-on, then press Send on Pending changes.";
    return { tone: "danger", title: peopleSentence(people, system), body, next };
  }
  return {
    tone: "warn",
    title: changedSentence(product ?? system, version, changed),
    body: `Changes that need ${changed === 1 ? "it" : "them"} wait unsent.${changed > 0 ? ` ${ELSE_WORKS}` : ""}`,
    next: `${UPDATE} What waited is then sent, or waits for you in Pending changes.`,
  };
}

/** The dialog's lede: the notice's title sentences again (an open dialog covers the notice), then the step. */
export function dialogLede({ system, product, version, changed = 0, people, held }: VersionFacts & { product: string; held: boolean }): string {
  if (!held) return `${named(product, version)} answers every function Syndra uses the way its add-on expects. ${NOTHING_TO_DO}`;
  const lede = `${changedSentence(product, version, changed)} ${UPDATE}`;
  return people && people > 0 ? `${peopleSentence(people, system)} ${lede}` : lede;
}

/** Read again's said line, and the outcome when it found nothing held. */
export const readingNow = (system: string) => `Reading ${system} now.`;
export const stillHeld = (product: string, m: number) =>
  `Read just now: ${product} still answers ${m === 1 ? "it" : "them"} differently. Update the add-on, then read again.`;
/**
 * Read again re-reads the report and recounts (9h-a); it sends nothing. What waited goes at its own next
 * try, by the background drain when it is on, except a change that waits for staff (`role_waits`, `manual`);
 * with the drain off every change is the reader's to send.
 */
export const clearedOutcome = (product: string, version: string | undefined, auto: AutoRetry) => ({
  word: "Checked fine",
  message: `${named(product, version)} answers every function Syndra uses the way its add-on expects.`,
  next: auto
    ? "Syndra sends what waited on its own, except any change that waits for you in Pending changes."
    : auto === false
      ? "What waited is in Pending changes: press Send to send it."
      : "What waited is in Pending changes. Open it to see what still waits.",
});

/** The reach card while the add-on has not finished its check, and once the send has halted on it. */
export const stillChecking = (product: string) => `Still checking ${product}`;
export const stillCheckingWhy = (product: string) =>
  `Syndra's add-on hasn't finished checking ${product} yet. Changes wait, and it checks again by itself. ${NOTHING_TO_DO}`;
export const cannotCheck = (product: string) => `Syndra's add-on can't check ${product}`;
export const cannotCheckWhy = (time: string) => `It has been trying since ${time}, and no change was sent. Read the add-on's log.`;

/** The list. */
export const EFFECT = { read: "Read", write: "Write" } as const;
export const VERDICT = { unchanged: "Checked fine", changed: "Changed", missing: "Missing", unread: NOT_CHECKED_YET } as const;
export const missingWhy = (product: string) => `${product} no longer lists it for Syndra's key.`;
/** `labels` are What it can do's own words, sorted here A to Z; parted by semicolons, as a label may hold a comma. */
export const heldBecause = (labels: string[]) => `Held because of it: ${sortByName(labels, (l) => l, (l) => l).join("; ")}.`;
export const waitOnIt = (n: number) => (n === 1 ? "1 change waits on it." : `${n} changes wait on it.`);
export const caption = (product: string) => `The add-on compares these with the ${product} it was built for, every time it connects.`;
export const checkedAt = (when: string) => `Checked ${when}.`;
