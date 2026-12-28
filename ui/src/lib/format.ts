// Display helpers for role and project references. The backend speaks in
// `project_id:role_key` pairs; the UI surfaces those to non-technical staff
// who recognize project names better than internal keys. This module
// centralizes the human-readable formatting so every view does it the same way.

import { displayLocale, formatDecimal } from "@/lib/locale";
import { humanizeKey, roleName } from "@/lib/names";
import { civilDay, makerspaceZone, zoneTag, daysFromToday, endAfterDaysISO, isSameDay } from "@/lib/time";

export { humanizeKey };

/**
 * How a role reads in a SENTENCE — a toast, a dialog lede, a warning banner.
 *
 * A role is never named alone. `admin` in Printing Lab and `admin` in Metal
 * Shop are two different roles, so a sentence that says "now holds admin" has
 * not said which grant was written. The project is not decoration here; it is
 * half of the identity.
 *
 * Prose gets the role's human name ("Trained operator"), not its key: a
 * sentence is read, and `laser_trained` is not a word. Rows want the opposite
 * — see <RoleRef/>, which shows the key in monospace because a table is
 * scanned for identifiers rather than read.
 */
export function roleLabel(projectName: string, roleKey: string, roleDisplayName?: string): string {
  return `${projectName} / ${roleName(roleDisplayName, roleKey)}`;
}

/**
 * How long an ask is for, in the words people use for it: "a week", "a month",
 * else "N days". The dialog offers a week, a month and the end of term, so the
 * common lengths read as the choice that was made rather than as arithmetic.
 */
export function lengthWords(days: number): string {
  if (days === 7) return "a week";
  if (days === 14) return "two weeks";
  if (days >= 28 && days <= 31) return "a month";
  return `${days} ${days === 1 ? "day" : "days"}`;
}

/**
 * A pending ask's length, as the person who asked reads it (A-06 §2): the
 * length only, never a date. Approving starts it from the moment it is
 * approved, so a date here would be wrong by however long the ask waits.
 */
export function askLengthForMember(days: number | null | undefined): string {
  if (!days || days < 1) return "With no end date.";
  return `For ${lengthWords(days)}, from when it's approved.`;
}

/**
 * The same ask, as the person deciding reads it: the length and the date that
 * approving it now would end it. "For a month · until 17 Nov". Approval starts
 * it now, so that date is what Approve will do.
 */
export function askLengthForOperator(
  days: number | null | undefined,
  now: Date = new Date(),
  askedUntil?: string | null,
): string {
  if (!days || days < 1) return "With no end date";
  // An ask that named its end ("until the end of term") is granted to that date, however late it is decided.
  const end = askedUntil ?? endAfterDaysISO(days, now);
  return `For ${lengthWords(days)} · until ${formatShortDate(end, now)}`;
}

/**
 * The moment an ISO time names, or null when it names none: absent, unparseable, or at or before the
 * Unix epoch, which holds Go's zero time (0001-01-01, the `time.Time` of a read that never happened)
 * and a JavaScript 0. Syndra dates nothing that early, so every formatter below goes through here and
 * none of them ever says "1 Jan 1" or "1 Jan 1970".
 */
export function moment(iso: string | null | undefined): Date | null {
  const date = iso ? new Date(iso) : null;
  return date && date.getTime() > 0 ? date : null;
}

/**
 * "4h ago" / "2d ago" — the relative stamp list rows use. Deliberately coarse:
 * on a work queue the difference between 4 and 5 hours changes nothing, and a
 * precise timestamp invites reading it as an SLA.
 */
export function formatRelative(iso: string | null | undefined, now: Date = new Date()): string {
  const then = moment(iso)?.getTime();
  if (then === undefined) return "—";

  const seconds = Math.max(0, Math.round((now.getTime() - then) / 1000));
  if (seconds < 60) return "just now";
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours} ${hours === 1 ? "hour" : "hours"} ago`;
  const days = Math.round(hours / 24);
  if (days < 30) return `${days} ${days === 1 ? "day" : "days"} ago`;
  return formatShortDate(iso, now);
}

/**
 * When someone last signed in (A-10 §6): "10 min ago" or "3 hours ago" under a
 * day, then the date, "2 Oct", with the year only when it isn't this year.
 */
export function formatSignIn(iso: string | null | undefined, now: Date = new Date()): string {
  const then = moment(iso)?.getTime();
  if (then === undefined) return "—";
  return now.getTime() - then < 24 * 60 * 60 * 1000 ? formatRelative(iso, now) : formatShortDate(iso, now);
}

/**
 * "2h ago": the short stamp a note seat has room for (A-04 §10). Past a month it
 * is the date, the year only when it isn't this year.
 */
export function formatAgoShort(iso: string | null | undefined, now: Date = new Date()): string {
  const then = moment(iso)?.getTime();
  if (then === undefined) return "";
  const minutes = Math.max(0, Math.round((now.getTime() - then) / 60_000));
  if (minutes < 1) return "just now";
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.round(hours / 24);
  if (days < 30) return `${days}d ago`;
  return formatShortDate(iso, now);
}

/**
 * Dates are formatted in the DEPLOYMENT's locale (LOCALE, lib/locale.ts), the
 * same on the server and in the browser: a date rendered in one locale and
 * re-rendered in another is a hydration mismatch, and the operator sees the
 * value flicker. The design speaks en-GB ("2 Aug", not "Aug 2"); a deployment
 * that wants that sets LOCALE=en-GB.
 */

/** Every date and clock is read in the makerspace's zone, never the browser's (lib/time.ts). */
const inZone = () => ({ timeZone: makerspaceZone() });

/**
 * "2 Aug" — the form a deadline is spoken in. The year appears only when the
 * date is not in this year ("2 Aug 2027"): a year on every date is noise, and
 * a missing year on a date a year away is a false statement (A-04 §7.9).
 */
export function formatShortDate(
  iso: string | null | undefined,
  now: Date = new Date(),
): string {
  const date = moment(iso);
  if (!date) return "—";
  return dayOf(date, now) + zoneTag(); // " UTC" only while the server's zone is unknown: the day may be a day off, and it says so
}

/** The day and the clock without the zone tag, so a string that holds both says " UTC" once, at its end. */
const dayOf = (date: Date, now: Date) =>
  date.toLocaleDateString(displayLocale(), {
    ...inZone(),
    day: "numeric",
    month: "short",
    ...(civilDay(date).slice(0, 4) === civilDay(now).slice(0, 4) ? {} : { year: "numeric" }),
  });
const clockOf = (date: Date) => date.toLocaleTimeString(displayLocale(), { ...inZone(), hour: "2-digit", minute: "2-digit", hour12: false });

/**
 * "14:32" — the time of day, for a feed already grouped under its date. Fixed
 * to a 24-hour clock so a row never renders "2:05" ambiguously between morning
 * and afternoon in an audit trail.
 */
export function formatClock(iso: string | null | undefined): string {
  const date = moment(iso);
  if (!date) return "—";
  return clockOf(date) + zoneTag();
}

/**
 * "14:32" when the moment is today, otherwise "10 Sept 14:32". For a feed that
 * is NOT grouped under its date: a bare clock beside a day-old entry reads as
 * today, which is a false statement about when something happened.
 */
export function formatWhen(iso: string | null | undefined, now: Date = new Date()): string {
  const date = moment(iso);
  if (!date) return "—";
  const clock = clockOf(date);
  return (isSameDay(date, now) ? clock : `${dayOf(date, now)} ${clock}`) + zoneTag();
}

/**
 * "08:35 on 27 Dec": a moment said as a clock on its day, every time, for a list whose rows are
 * read against one another and a note under it (the functions dialog, 9j). The day is never dropped
 * for today, so two rows never read in two shapes.
 */
export function formatClockOn(iso: string | null | undefined, now: Date = new Date()): string {
  const date = moment(iso);
  if (!date) return "—";
  return `${clockOf(date)} on ${dayOf(date, now)}${zoneTag()}`;
}

/**
 * "at 09:41 today" or "on 2 Nov at 18:05": when something was sent, as the
 * middle of a sentence (A-09 §4, A-13 §4).
 */
export function formatAt(iso: string | null | undefined, now: Date = new Date()): string {
  const date = moment(iso);
  if (!date) return "";
  const clock = clockOf(date);
  return (isSameDay(date, now) ? `at ${clock} today` : `on ${dayOf(date, now)} at ${clock}`) + zoneTag();
}

/** "09:41:02": seconds only where the gap between two sends is the point (A-13 §4). */
export function formatClockSeconds(iso: string | null | undefined): string {
  const date = moment(iso);
  if (!date) return "—";
  return (
    date.toLocaleTimeString(displayLocale(), { ...inZone(), hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false }) +
    zoneTag()
  );
}

/** "Friday 31 July" — the line under a greeting. */
export function formatWeekday(date: Date = new Date()): string {
  // Short month, matching formatShortDate everywhere else. "Saturday 19
  // September" beside a feed of "18 Sept" rows is the same product speaking
  // two dialects on one screen.
  return date.toLocaleDateString(displayLocale(), {
    ...inZone(),
    weekday: "long",
    day: "numeric",
    month: "short",
  }) + zoneTag();
}

/**
 * Whole calendar days from today to an expiry's day (the makerspace's days),
 * the same count expiryLabel says; null when there isn't one.
 */
export function daysUntil(iso: string | null | undefined, now: Date = new Date()): number | null {
  if (!iso) return null;
  const target = new Date(iso);
  if (Number.isNaN(target.getTime())) return null;
  return daysFromToday(civilDay(target), now);
}

/**
 * When an access ends, said once for every screen that says it (no "-2 days",
 * "1 days" or "0 days left"). Counts calendar days, the way the date beside it
 * reads: a grant ending tonight ends "today", not in "1 day".
 *
 *   short  "3 days"        a column that sits under its own heading
 *   left   "3 days left"   beside a date
 *   long   "Ends in 3 days" a sentence on its own
 *
 * `null` when there is no end (or it is unreadable); the caller owns that case.
 */
export function expiryLabel(
  iso: string | null | undefined,
  form: "short" | "left" | "long" = "long",
  now: Date = new Date(),
): string | null {
  if (!iso) return null;
  const end = new Date(iso);
  if (Number.isNaN(end.getTime())) return null;
  if (end.getTime() <= now.getTime()) return "Ended";
  const days = daysUntil(iso, now) ?? 0;
  if (days <= 0) return form === "short" ? "Today" : "Ends today";
  if (days === 1 && form === "long") return "Ends tomorrow";
  const n = `${days} ${days === 1 ? "day" : "days"}`;
  return form === "short" ? n : form === "left" ? `${n} left` : `Ends in ${n}`;
}

/**
 * Bytes, in the units the division actually produces.
 *
 * Divides by 1024 and says so. Two copies of this used to live in components
 * and they disagreed: one divided by 1024 and labelled the result KB/MB/GB,
 * which names a quantity 2.4% smaller than the one it printed by the time it
 * reaches terabytes. Binary steps get binary names.
 *
 * The unit is picked after rounding, so one byte short of 1 MiB is "1.0 MiB",
 * never "1024.0 KiB". `upToGiB` is a used amount beside a limit: it stops at
 * the limit's largest unit, so the pair reads in one, and
 * ungrouped, as the limit beside it is.
 */
export function formatBytes(bytes: number, { upToGiB = false }: { upToGiB?: boolean } = {}): string {
  return sayBytes(bytes, upToGiB, false);
}

/**
 * An amount someone set, the add-on's way (`humanBytes`, addons/truenas/home.go):
 * whole when exact, no unit above GiB and no grouping. Say a limit through
 * `formatLimit` (lib/fields.ts), its one caller.
 */
export function limitBytes(bytes: number): string {
  return sayBytes(bytes, true, true);
}

function sayBytes(bytes: number, upToGiB: boolean, wholeWhenExact: boolean): string {
  const units = upToGiB ? ["B", "KiB", "MiB", "GiB"] : ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let value = bytes;
  let unit = 0;
  while (Math.round(value * 10) >= 10240 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  // One decimal place above bytes; nobody needs "1.0 B".
  const said =
    wholeWhenExact && Number.isInteger(value)
      ? String(value)
      : unit === 0
        ? String(Math.round(value))
        : formatDecimal(value, 1, { useGrouping: !upToGiB });
  return `${said} ${units[unit]}`;
}

/**
 * Names in a sentence, with the conjunction people actually write.
 *
 * `join(", ")` gives "gitlab_data, main", which reads as a truncated list. The
 * JSX side of this problem is separate — a component interleaving <Mono> can't
 * use a string helper — but the failure is the same one, and it has already
 * shipped once as two share names run together into one.
 */
export function formatList(items: string[]): string {
  if (items.length <= 1) return items[0] ?? "";
  if (items.length === 2) return `${items[0]} and ${items[1]}`;
  return `${items.slice(0, -1).join(", ")} and ${items[items.length - 1]}`;
}

/**
 * Who someone is, in a picker (People everywhere 1): "title · team", read
 * before the email under it. Team is free-text Zitadel metadata, so either
 * half may be missing; an empty line is "", never "—" — the em dash belongs
 * to People's own Team column, where a seat holds its place.
 */
export function personLine(user: { title?: string | null; team?: string | null }): string {
  return [user.title, user.team]
    .map((part) => part?.trim())
    .filter(Boolean)
    .join(" · ");
}

/**
 * Why the last pass concluded nothing, in words.
 *
 * The reason is a closed vocabulary the backend writes to a row
 * (`db/target_reconciliation.go`), and this card printed the value itself —
 * `target_unreachable`, in the smallest grey type on the dashboard, under a
 * sentence written for somebody who has never read the schema. The whole point
 * of the entry is that the operator's next move differs by reason: there is
 * nothing to reach for, or there is something to fix.
 *
 * An unrecognised value is said in a general sentence, never as its code: the
 * code is the machine's word and reached a page unchanged once already.
 */
export function whyNotChecked(reason: string, system?: string): string {
  const said = reasonWords(reason);
  // "It" is the system; where the sentence stands alone, with no system before it, the name replaces it.
  return system ? said.replace(/^It /, `${system} `).replace(/^Its /, `${system}'s `) : said;
}

function reasonWords(reason: string): string {
  switch (reason) {
    // Who was not answering (design §13.1): the add-on, or the app behind it. A row from before
    // the two were told apart keeps the word it was written with.
    case "addon_unreachable":
      return "Its add-on did not answer when Syndra last tried. Check that the add-on is running.";
    case "app_unreachable":
      return "Its add-on answered and could not reach the system behind it. Check that the system is on.";
    case "target_unreachable":
      return "It did not answer when Syndra last tried.";
    case "read_refused":
      return "It answered and would not serve the read: something to fix rather than wait out.";
    case "read_stale":
      return "It served an older copy of itself, which cannot be compared against what Syndra expects.";
    case "read_truncated":
      return "The read hit its safety limit, so what is missing cannot be told from what is absent.";
    case "findings_unrecorded":
      return "The pass ran and its findings could not be written down.";
    case "addon_outdated":
      return "Its add-on is older than this Syndra, so Syndra stopped checking it. Update the add-on from the same release as Syndra.";
    // A version hold (design-version-check §6.1, §14): the app changed under its add-on, which is not old.
    case "addon_held":
      return "It changed functions Syndra uses, so Syndra can't check it. Update the add-on.";
    default:
      // Never the code: a reason nobody has worded yet is still said in words.
      return "It could not be checked, and Syndra has no words for why.";
  }
}

/**
 * Some add-ons report `product_version` already carrying the product name
 * ("TrueNAS-25.10.5"), which doubled the name wherever it was shown beside
 * one ("TrueNAS TrueNAS-25.10.5"). Stripped once, here, so every caller gets
 * a plain version number: the words before the number go when the product's
 * name starts with them ("TrueNAS SCALE" beside "TrueNAS-24.10.2"), or the
 * whole product name when the version starts with it ("TrueNAS-SCALE-24.04.0"
 * beside "TrueNAS" leaves "SCALE-24.04.0"), and only as a whole word ("True"
 * beside "TrueNAS-25.10.5" strips nothing). Compared as text, never built
 * into a pattern: the name is the add-on's data. The head is cut from the
 * version itself, so a case change that alters a string's length cannot
 * move the cut.
 */
export function versionLabel(product: string, productVersion?: string): string {
  if (!productVersion) return "";
  const head = productVersion.slice(0, product.length);
  const next = productVersion.charAt(product.length);
  if (product && head.toLowerCase() === product.toLowerCase() && (next === "" || /[-\s]/.test(next))) {
    return productVersion.slice(product.length).replace(/^[-\s]+/, "") || productVersion;
  }
  const [, lead, number] = /^(\D*?)[-\s]+(\d.*)$/.exec(productVersion) ?? [];
  return lead && product.toLowerCase().startsWith(lead.toLowerCase()) ? number : productVersion;
}
