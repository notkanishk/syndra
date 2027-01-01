import { formatList } from "@/lib/format";
import { NOTHING_TO_DO } from "@/lib/outcome";
import { sortNames } from "@/lib/sort";
import { displayLocale } from "@/lib/locale";
import { REASON, type Why } from "@/lib/queries/read";

/**
 * Every sentence the generic read renderers say, in one place, so the copy
 * guide (`plain-language-copy/design.md` sections 12 and 13) and a test can hold
 * them to the same words. Each outcome ends on a next step or "Nothing for you to do."
 * A sentence that differs by who is reading takes the reader.
 */

/** Who is reading: a member about themselves, or an operator about `person`. */
export type Reader = { audience: "member" } | { audience: "operator"; person: string };
export const MEMBER: Reader = { audience: "member" };
/** An operator reading about a system rather than a person. */
export const OPERATOR: Reader = { audience: "operator", person: "" };

/** A readable list with nothing in it. "Records" means things held or done, so the sentence fits any shape. */
export const emptyRecords = (name: string, who: Reader) =>
  `${name} lists nothing for ${who.audience === "member" ? "you" : who.person}. ${NOTHING_TO_DO}`;
export const emptyMeters = (name: string) => `${name} reports no usage. ${NOTHING_TO_DO}`;
export const emptyEvents = (name: string) => `No recorded activity on ${name}. ${NOTHING_TO_DO}`;

/** The next step beside a read that did not come back, by who is reading. */
export const notReadableNext = (who: Reader) =>
  who.audience === "member"
    ? "Try again in a minute. If it keeps failing, ask makerspace staff."
    : "Try again in a minute. If it keeps failing, check the add-on's health on its system page.";

/** Usage the add-on could not read, whole or in part. */
export const usageUnread = (name: string, some: boolean) => (some ? `Some usage could not be read from ${name}.` : `Usage could not be read from ${name}.`);
export const usageUnreadBody = (some: boolean) => (some ? "The usage above is what was read." : "This is not a claim that nothing is used.");

export const NO_LIMIT = "no limit";
export const ofLimit = (limit: string) => `of ${limit}`;
export const sinceDate = (date: string) => `Since ${date}`;
export const dueDate = (date: string) => `Due ${date}`;
/** The records list's column headings: each sorts the list (the default is Due, soonest first). */
export const RECORD_HEADS = { record: "Record", since: "Since", due: "Due" } as const;
/** What a screen reader hears after "Sort by" on each of those headings. */
export const RECORD_SORT_BY = { record: "name", since: "date held", due: "due date" } as const;
export const ALSO_SAYS = "What the add-on also says";
export const noMoreLines = (n: number) => `…and ${n} more`;

/**
 * Places that were not recording the person: a quiet list is not proof. The
 * person is named ("you" for a member), one place or many; an operator is told
 * what to do, a member that there is nothing for them to do.
 */
export const uncoveredNote = (places: string[], who: Reader) => {
  const whom = who.audience === "member" ? "you" : who.person;
  const them = places.length === 1 ? "that place" : "those places";
  return `${formatList(places)} did not record ${whom}, so nothing from ${them} appears here, whether or not it happened. ${
    who.audience === "member" ? NOTHING_TO_DO : "Switch recording on there."
  }`;
};

/**
 * The account can administer the system itself (`administers`, addon-contract 11.1). The owner's words,
 * 29 Dec 2026, said alike by every kind: the storage card's account row uses it too.
 */
export const administersLine = (system: string) => `This account is a ${system} admin: it can do more than this card shows.`;

/**
 * The system waits on the person's password (`needs_password`, or `needs_new_password` after access was
 * given back): said to the reader, with who acts. Only the person can set it, so an operator has nothing to do.
 */
export const passwordWaiting = (name: string, who: Reader, fresh: boolean) =>
  `${name} is waiting for ${who.audience === "member" ? "you" : who.person} to set a ${fresh ? "new " : ""}password.`;
export const passwordWho = (who: Reader) => `Only ${who.audience === "member" ? "you" : who.person} can set it.`;
export const passwordWaitingNext = (who: Reader) => (who.audience === "member" ? "Ask makerspace staff where to set it." : NOTHING_TO_DO);

/**
 * Places the system keeps no audit log for (`unaudited_resources`), said where the operator reads health, for
 * any kind but storage (which names its shares and where to switch it on, `kinds/storage/readings.tsx`).
 */
export const UNAUDITED_TITLE = "Auditing is off";
export const unauditedLine = (places: string[], name: string) => {
  const one = places.length === 1;
  const it = one ? "it" : "them";
  return `${formatList(sortNames(places))} ${one ? "has" : "have"} auditing off, so a member's activity report on ${it} comes back empty whether or not they used ${it}. Switch auditing on for ${it} in ${name}.`;
};

/** Under an empty activity list: an empty list that is not the same as nothing having happened. */
export const UNCOVERED_GUIDANCE = "Some places were not recording this account, so this is not the same as nothing having happened. See below.";

/**
 * How fresh a read is (copy guide section 13). The first is a copy the add-on
 * kept, the next a "Read again" pressed inside its cooldown, the last a system
 * that cannot be reached; each draws beside the control that is its next step,
 * and the last one says its own. The words on the control are fixed.
 */
export const READ_AGAIN = "Read again";
export const READING = "Reading";
export const copyLine = (name: string, age: string) => `${name} was read ${age}`;
/** `age` is the kept rows' own ("3 min ago"); with none, the read just made. */
export const cooldownLine = (name: string, seconds: number, age = "moments ago") => `${name} was read ${age}; you can read again in ${seconds} s`;
/** "Check now" or a removal the cooldown refused, going again by itself once the count ends (useRetryOnce); STOP_WAITING stops it. */
export const retryingLine = (name: string, seconds: number) => `${name} was read moments ago; trying again by itself in ${seconds} s`;
export const STOP_WAITING = "Stop waiting";
/** A read that hit its cap, in the same words wherever it is said: the strip's clause and the reconcile line's. */
export const FIRST_PART_READ = "only the first part was read";
/** "Check now"'s step once a skipped pass is not going again by itself: while its count runs, and after. */
export const checkAgainNext = (seconds: number) =>
  seconds > 0 ? "Press Check now again when the count ends." : "Press Check now again.";
export const unreachableLine = (name: string, time: string, who: Reader) =>
  `${name} can't be reached right now; this is what it said at ${time}. ${notReadableNext(who)}`;

/**
 * A read the add-on made through a function its app changed (`unchecked`, design-version-check §6.1):
 * shown, never acted on or counted. An operator is told why and what to do; a member that it may be
 * incomplete and that there is nothing for them to do. No Read again: reading again cannot help.
 */
export const uncheckedLine = (product: string, system: string, who: Reader) =>
  who.audience === "member"
    ? `${system} was updated, so this may be incomplete. ${NOTHING_TO_DO}`
    : `${product} changed how it answers this. Syndra shows it but doesn't act on it or count it. Update the add-on.`;

/** The cause the backend gives an `addon_outdated` read made through a changed function. */
export const CAUSE_UNCHECKED = "unchecked";

/**
 * Why a system was not read (addon-contract design §13.1; copy guide section 19),
 * ending in its next step. A member reads one sentence for both outages, since
 * which box is down is not theirs to fix; an operator is told which side is
 * down and what to check, and the add-on's own words come first where it is the
 * one that knows (its app down, its refusal). The backend writes the same
 * sentences into a 503's `message`, which is said as it came; both ends are
 * held to the guide's table by a test each.
 */
export function whyLine(why: Why, system: string, who: Reader, product = system): string {
  if (why.message) return why.message;
  const { reason, cause, detail, retryAfter } = why;
  if (reason === REASON.cooldown) return `${system} was read moments ago. Read it again in ${Math.max(1, retryAfter ?? 1)} s.`;
  // Not an outage: the add-on's queue or the app was busy (TARGET_BUSY). A member reads the system's name.
  if (reason === REASON.busy) return `${who.audience === "member" ? system : product} is busy right now. Try again in ${Math.max(1, retryAfter ?? 1)} s.`;
  if (who.audience === "member") {
    return reason === REASON.addonUnreachable || reason === REASON.appUnreachable
      ? `${system} can't be read right now. ${NOTHING_TO_DO}`
      : `${system} can't be read right now. Ask makerspace staff.`;
  }
  const said = detail?.trim();
  if (said && (reason === REASON.appUnreachable || reason === REASON.readRefused)) return said.endsWith(".") ? said : `${said}.`;
  switch (reason) {
    case REASON.addonUnreachable: {
      const again = retryAfter && retryAfter > 0 ? ` Syndra tries again in ${retryAfter} s.` : "";
      switch (cause) {
        case "wrong_host":
          return `Something answered at ${system}'s add-on address, but it isn't the add-on registered here. Check the address and the shared secret, then restart the add-on.${again}`;
        case "timeout":
          return `${system}'s add-on started answering and stopped. Syndra keeps trying to reach it. If it lasts, read the add-on's log.${again}`;
        case "fault":
          return `${system}'s add-on answered with an error it didn't explain. Read the add-on's log.${again}`;
        case "no_key":
          return `Syndra can't load ${system}'s shared secret. Check Syndra's secret file.${again}`;
        default:
          return `Syndra can't reach ${system}'s add-on. Check that its container is running. Syndra keeps trying to reach it.${again}`;
      }
    }
    case REASON.appUnreachable:
      return `${system}'s add-on is running but can't reach ${product}. Check that ${product} is on.`;
    case REASON.addonOutdated:
      // Read through a function the app changed; or the add-on named the functions it is behind on. Never
      // their names here: this sentence can reach a member, and they appear in the operator's list only (Q6).
      if (cause === CAUSE_UNCHECKED) return `${product} changed how it answers this, so Syndra won't use it. Update the add-on.`;
      if (said) return `${product} answers differently from what ${system}'s add-on expects. Update the add-on.`;
      return `${system}'s add-on doesn't offer this. Update the add-on.`;
    case REASON.readRefused:
      if (cause === "not_configured") return `Syndra's configuration names no add-on for ${system}. Check Syndra's add-on configuration.`;
  }
  return `${system}'s add-on didn't take this. Read the add-on's log.`;
}

/**
 * What happened, without the step after it: {@link whyLine}'s first sentence, split by the platform's
 * own sentence rules (`Intl.Segmenter`), so a version ("26.04.0") or a unit ("3 s.") is never a break.
 */
export function whySaid(why: Why, system: string, who: Reader, product = system): string {
  const line = whyLine(why, system, who, product);
  const [first] = new Intl.Segmenter(displayLocale(), { granularity: "sentence" }).segment(line);
  return first ? first.segment.trim() : line;
}

/**
 * One system's part of a page that threw while drawing (SystemBoundary): said
 * in its own place, in the page-wide boundary's voice, so the rest stands.
 */
export const couldntShow = (name?: string) => (name ? `Couldn't show ${name}.` : "Couldn't show this part.");
export const TRY_AGAIN = "Try again";
/** Whom to ask when Try again keeps failing: a member asks staff, staff ask the server's keeper (guide §7, §8). */
export const tryAgainNext = (who: Reader) =>
  who.audience === "member"
    ? "Press Try again. If it keeps happening, ask makerspace staff."
    : "Press Try again. If it keeps failing, ask whoever runs the Syndra server.";
