import { OPERATOR, whySaid } from "@/components/results/copy";
import { personOr } from "@/lib/names";
import { NOTHING_TO_DO, UPDATE_THEN_SEND, UPDATE_THEN_WAITED, type AutoRetry } from "@/lib/outcome";
import type { Why } from "@/lib/queries/read";
import { sortByName } from "@/lib/sort";

/**
 * Every sentence a version hold says on the system page (addon-contract slice 9h, design-version-check
 * §9, §14), in one place, so the copy guide's section 19 block and `versionCheckCopyGuide.test.ts` hold
 * them to the same words. The notice and the dialog's lede come from one helper each, built from the
 * same sentences, so the two cannot drift. Function names never appear here: they are TrueNAS's words,
 * drawn in mono only in the operator's list.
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
/**
 * The line that leads while someone whose access was revoked still has it (`waiting_removals` > 0), or
 * undefined: the one place that decides it, for 9h's notice and lede and 9j's.
 */
const peopleLead = (k: number | undefined, system: string) =>
  !k || k <= 0
    ? undefined
    : k === 1
      ? `1 person whose access was revoked still has it on ${system}.`
      : `${k} people whose access was revoked still have it on ${system}.`;

/**
 * True only because the hold is per change (design-version-check §14): a change that needs none of the named
 * functions is sent. With no function named there is nothing to say it of, so it is not said.
 */
const ELSE_WORKS = "Everything else works.";
const elseWorks = (changed: number, stopped: boolean) => (changed > 0 && !stopped ? ` ${ELSE_WORKS}` : "");

export interface VersionFacts {
  system: string;
  /** Absent when the add-on did not answer this read: the notice then says only what Syndra's own record knows. */
  product?: string;
  version?: string;
  /** Functions changed or missing (`m`). */
  changed?: number;
  /** `waiting_removals`: absent is unknown, never 0. */
  people?: number;
  /** Something stands stopped (9j): then not everything else works, so it is not said. */
  stopped?: boolean;
}

/**
 * The notice: a person who still has access leads (danger), otherwise what changed (warn). Its next
 * step names who sends next, as the background drain decides (`useAutoRetry`; null is not known yet).
 */
export function versionNotice({ system, product, version, changed = 0, people, stopped = false, auto }: VersionFacts & { auto: AutoRetry }): {
  tone: "danger" | "warn";
  title: string;
  body: string;
  next: string;
} {
  const one = people === 1;
  const lead = peopleLead(people, system);
  if (lead) {
    const body =
      product === undefined
        ? one
          ? `That revocation waits unsent until ${system}'s add-on is updated. It is listed under Unfinished revocations.`
          : `Their revocations wait unsent until ${system}'s add-on is updated. They are listed under Unfinished revocations.`
        : `${changedSentence(product, version, changed).slice(0, -1)}, so ${
            one ? "that revocation waits unsent. It is listed" : "their revocations wait unsent. They are listed"
          } under Unfinished revocations.${elseWorks(changed, stopped)}`;
    const next = auto === null ? UPDATE : auto ? `${UPDATE} Syndra then sends their revocations by itself.` : UPDATE_THEN_SEND;
    return { tone: "danger", title: lead, body, next };
  }
  return {
    tone: "warn",
    title: changedSentence(product ?? system, version, changed),
    body: `Changes that need ${changed === 1 ? "it" : "them"} wait unsent.${elseWorks(changed, stopped)}`,
    next: UPDATE_THEN_WAITED,
  };
}

/** The dialog's lede: the notice's title sentences again (an open dialog covers the notice), then the step. */
export function dialogLede({ system, product, version, changed = 0, people, held }: VersionFacts & { product: string; held: boolean }): string {
  if (!held) return `${named(product, version)} answers every function Syndra uses the way its add-on expects. ${NOTHING_TO_DO}`;
  return [peopleLead(people, system), changedSentence(product, version, changed), UPDATE].filter(Boolean).join(" ");
}

/** Read again's said line, and the outcome when it found nothing held. */
export const readingNow = (system: string) => `Reading ${system} now.`;
export const stillHeld = (product: string, m: number) =>
  `Read just now: ${product} still answers ${m === 1 ? "it" : "them"} differently. Update the add-on, then read again.`;
/**
 * Read again re-reads the report and recounts (9h-a); it sends nothing. What waited goes at its own next
 * try, by the background drain when it is on, except a change that waits for staff (`role_waits`, `manual`);
 * with the drain off every change is the reader's to send. While a stopped record stands (9j) what waited
 * may still wait on it, so nothing is promised: the step that only points at what still waits.
 */
export const clearedOutcome = (product: string, version: string | undefined, auto: AutoRetry, { stands }: { stands: boolean }) => ({
  word: "Checked fine",
  message: `${named(product, version)} answers every function Syndra uses the way its add-on expects.`,
  next:
    auto && !stands
      ? "Syndra sends what waited on its own, except any change that waits for you in Pending changes."
      : auto === false && !stands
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

/**
 * Slice 9j: a function the add-on stopped after it misbehaved in use (design-version-check §12; copy guide
 * §19, "When a function stopped after it misbehaved"). People read "stopped", never "held". Syndra's own
 * sentences name no function: its name is only in the add-on's reason, shown as written. `name` is a
 * person's display name; with none, the one phrase for a person Syndra can't name, never an id.
 */
export const TRY_AGAIN = "Try again";
export const NOT_NOW = "Not now";
export const SEND_ONE = "Send one change";
export const SENDING = "Sending";
/** Under a Send that is off while another record's change is sending: one send at a time (owner, 28 Dec 2026). */
export const ANOTHER_SENDING = "Syndra sends one change at a time. This one can go when the other answers.";
/** Under a Try again that is off because its function's shape changed: the add-on refuses it (owner, 28 Dec 2026). */
export const UPDATE_FIRST = "Update the add-on first; then Try again works.";
export const STOPPED = "Stopped";
/** The list's verdict for a stopped function; one whose shape changed too says both: "Stopped, changed". */
export const stoppedVerdict = (changed?: string) => (changed ? `${STOPPED}, ${changed.toLowerCase()}` : STOPPED);

/** One stored record, as the words need it. `changed`: its function's shape changed too (9h's verdict). */
export interface StoppedRecord {
  name?: string;
  narrowed: boolean;
  changed?: boolean;
}

/**
 * What is stopped, without the people: the function's own record leads; else one account, else a count. The
 * step says to update the add-on first only where the records it speaks of are on a function whose shape
 * changed too (owner, 28 Dec 2026); the function's own record, stopped and changed, says that change too.
 */
function stoppedWords(records: StoppedRecord[], product: string, version?: string) {
  const own = records.find((r) => !r.narrowed);
  const press = records.length > 1 ? "then press its Try again." : "then press Try again.";
  const update = (changed: boolean) => (changed ? `Update the add-on, ${press}` : undefined);
  if (own)
    return {
      own: true,
      title: `${product} accepted a change twice and didn't make it.`,
      body: "Syndra has stopped using that function, so it can't repeat this. Changes that need it wait unsent.",
      too: own.changed ? ` ${named(product, version)} changed that function too.` : "",
      next: update(Boolean(own.changed)) ?? `Check ${personOr(own.name)}'s account in ${product}, ${press}`,
    };
  if (records.length === 1) {
    const who = personOr(records[0].name);
    return {
      own: false,
      title: `${product} isn't making a change for ${who}.`,
      body: `It accepted the change twice and didn't make it. Syndra has stopped sending that change for ${who} only. Everyone else's changes go out.`,
      too: "",
      next: update(Boolean(records[0].changed)) ?? `Check that account in ${product}, ${press}`,
    };
  }
  return {
    own: false,
    title: `${product} isn't making a change for ${records.length} accounts.`,
    body: "It accepted each change twice and didn't make it. Syndra has stopped sending those changes for these accounts only. Everyone else's changes go out.",
    too: "",
    next: update(records.every((r) => r.changed)) ?? `Check each account in ${product}, ${press}`,
  };
}

type StoppedFacts = { records: StoppedRecord[]; product: string; version?: string; system: string; people?: number };

/**
 * The notice: while someone whose access was revoked still has it, that leads, in danger, whatever kind
 * of record stands (owner, 28 Dec 2026); otherwise what is stopped leads, in warn.
 */
export function stoppedNotice({ records, product, version, system, people }: StoppedFacts) {
  const w = stoppedWords(records, product, version);
  const lead = peopleLead(people, system);
  if (!lead) return { tone: "warn" as const, title: w.title, body: `${w.body}${w.too}`, next: w.next };
  return {
    tone: "danger" as const,
    title: lead,
    body: w.own
      ? `${product} accepted a change twice and didn't make it. Syndra has stopped using that function so it can't repeat this, and their revocations wait unsent. They are listed under Unfinished revocations.${w.too}`
      : `${w.title} ${w.body} Their revocations are listed under Unfinished revocations.`,
    next: w.next,
  };
}

/** The functions dialog's lede for what is stopped: the people's line when it leads, the title (an open dialog covers the notice), then its step. */
export function stoppedLede({ records, product, version, system, people }: StoppedFacts) {
  const w = stoppedWords(records, product, version);
  return [peopleLead(people, system), w.title, w.next].filter(Boolean).join(" ");
}

/** The question that opens under Try again. */
export const askOf = (narrowed: boolean, name?: string) =>
  narrowed
    ? `Send ${personOr(name)}'s change to see if it takes now? Syndra sends that one change and nothing else.`
    : "Send one change to see if it works now? Syndra sends one waiting change and nothing else.";

/** Every ending that leaves the reader where the page now shows things stand, after the read Try again waits on. */
const STANDS_NOW = "Where things stand now is shown on this page.";

/** The route's endings (design-version-check §12.5's table). */
export type Ending = "took" | "other" | "same" | "untested" | "already" | "unsent" | "no_row" | "unproved";
export interface RetryWords {
  word: string;
  text: string;
  step: string;
}

/** What happened, without its own step or its full stop: the why's first sentence, as results/copy says it. */
const whyFirst = (why: Why | undefined, system: string, product: string) =>
  why ? whySaid(why, system, OPERATOR, product).replace(/\.$/, "") : `${system} didn't answer`;

/**
 * What Try again found: a word, a sentence and a step, picked by the route's `ending` alone. `name` is
 * the account the route's `subject` names; `narrowed` is the pressed record's.
 */
export function tryAgainSaid({ ending, narrowed, name, product, system, why, versionChanged }: {
  ending: Ending;
  narrowed: boolean;
  name?: string;
  product: string;
  system: string;
  why?: Why;
  versionChanged?: boolean;
}): RetryWords {
  const who = personOr(name);
  const NOT_SENT = "Nothing was sent";
  switch (ending) {
    case "took":
      return narrowed
        ? { word: "Works again", text: `${product} made ${who}'s change this time. Syndra sends their changes as usual again.`, step: NOTHING_TO_DO }
        : { word: "Works again", text: `${product} made the change this time. Syndra uses that function again and is sending what waited.`, step: NOTHING_TO_DO };
    case "other":
      return {
        word: "It took for another account",
        text: `Syndra is sending what waited. ${personOr(name, true)}'s account is the one that still doesn't take the change.`,
        step: `Check that account in ${product}, then press Try again.`,
      };
    case "same":
      return { word: "Still the same", text: `${product} accepted ${who}'s change twice and didn't make it. Nothing else was sent.`, step: `Check ${product}, or update the add-on.` };
    case "already":
      if (narrowed)
        return {
          word: "Nothing was tested",
          text: `${personOr(name, true)} is already as Syndra wants it, so nothing was sent and their changes stay stopped.`,
          step: "When their access next changes, that change stops here. Press Try again then and it is sent.",
        };
    // A function's own record: the trial changed nothing, so it tested nothing, as untested.
    // falls through
    case "untested":
      return { word: "Nothing was tested", text: "The change Syndra sent didn't touch what failed, so nothing was proved.", step: "Press Try again to send the next one." };
    case "unsent":
      // The owner's words (28 Dec 2026); the step is the next-step rule's.
      if (why?.reason === "row_settled") return { word: NOT_SENT, text: "That change was settled before it went out.", step: NOTHING_TO_DO };
      if (why?.reason === "drain_in_progress")
        return { word: NOT_SENT, text: "Another send was running, so nothing was tested.", step: "Press Try again in a moment." };
      // Owner-approved (28 Dec 2026): another Try again's check held the lock.
      if (why?.reason === "check_in_progress")
        return { word: NOT_SENT, text: "Another check was running, so nothing was tested.", step: "Press Try again in a moment." };
      return { word: NOT_SENT, text: `${whyFirst(why, system, product)}, so nothing was tested.`, step: `Press Try again when ${system} answers.` };
    case "no_row":
      return { word: NOT_SENT, text: `${whyFirst(why, system, product)}. Nothing was tested.`, step: `Press Try again once ${system} answers.` };
    case "unproved":
      // The owner's words (28 Dec 2026): it ends on what stands, read just after.
      if (versionChanged)
        return { word: "Not confirmed", text: `Syndra couldn't confirm the change took, and ${product} changed version meanwhile.`, step: STANDS_NOW };
      return narrowed
        ? { word: "Not confirmed", text: `Syndra sent ${who}'s change and couldn't confirm it took, so nothing was proved and their changes stay stopped.`, step: "Press Try again." }
        : { word: "Not confirmed", text: "Syndra sent one change and couldn't confirm it took, so nothing was proved and that function is still stopped.", step: "Press Try again." };
  }
}

/**
 * Try again refused (409 `RETRY_REFUSED`), picked by the code and by what the read after it shows (owner,
 * 28 Dec 2026), never by the backend's prose: the pressed record as it was (`addon`: the add-on refused, it
 * has nothing stopped there), another record or none in its place (`changed`), nothing stopped at all
 * (`none`), or no answer to that read (`unread`), which claims nothing about what is shown. Neutral, never grave.
 */
export function retryRefused(shown: "addon" | "changed" | "none" | "unread", narrowed: boolean, system: string): RetryWords {
  switch (shown) {
    case "addon":
      return { word: "Nothing was sent", text: `The add-on has nothing stopped for this ${narrowed ? "account" : "function"}.`, step: NOTHING_TO_DO };
    case "changed":
      return { word: "Nothing was sent", text: `Something changed on ${system} after this page loaded; it's shown below as it is now.`, step: "" };
    case "none":
      return { word: "Nothing is stopped now", text: "", step: NOTHING_TO_DO };
    case "unread":
      return { word: "Nothing was sent", text: `Something changed on ${system} after this page loaded, and it isn't answering right now.`, step: "This page updates when it does." };
  }
}

/** The list: one record under its function. `when` is the record's `seen_at`, as the dialog's note says a time. */
export const recordLine = ({ name, narrowed, when }: StoppedRecord & { when: string }) =>
  narrowed ? `Not for ${personOr(name)}, since ${when}` : `${personOr(name, true)}'s account, ${when}`;
export const stoppedBecause = (labels: string[]) => `Stopped because of it: ${sortByName(labels, (l) => l, (l) => l).join("; ")}.`;

/**
 * The functions row's seat, in its one order: functions stopped (off, with a changed one too; `off` counts a
 * function both stopped and changed once), else 9h's changed count, else accounts stopped on their own;
 * undefined when nothing is off, for the plain count.
 */
export function seatOf({ stopped, changed, off, total, accounts }: { stopped: number; changed: number; off: number; total: number; accounts: number }) {
  if (stopped > 0) return `${off} of ${total} ${changed > 0 ? "off" : "stopped"}`;
  if (changed > 0) return changedOf(changed, total);
  if (accounts > 0) return accounts === 1 ? "Not for 1 account" : `Not for ${accounts} accounts`;
  return undefined;
}
