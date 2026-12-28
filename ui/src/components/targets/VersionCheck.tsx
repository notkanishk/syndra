"use client";

import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState, type ReactNode, type RefObject } from "react";

import { copyLine, cooldownLine, READ_AGAIN, READING, OPERATOR, whyLine } from "@/components/results/copy";
import * as copy from "@/components/targets/versionCopy";
import { ActionOutcome, outcomeLines } from "@/components/ui/ActionOutcome";
import { Mono, StatusDot } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { CopyableValue } from "@/components/ui/CopyableValue";
import { CardRow, STATUS_COL } from "@/components/ui/Card";
import { Modal, ModalFooter, ModalHeader, mountedWhileOpen } from "@/components/ui/Modal";
import { Notice } from "@/components/ui/Notice";
import { StatusSeat } from "@/components/ui/StatusSeat";
import { ApiError } from "@/lib/api-client";
import { formatClockOn, formatRelative, versionLabel } from "@/lib/format";
import { personOr } from "@/lib/names";
import { cooldownNext, failureMessage, outcomeFromError, sentence, type ActionOutcome as Outcome } from "@/lib/outcome";
import { SETTLE_MS, stillMotion, TINT_MS, Unfold } from "@/lib/motion";
import { cooldownOf, useCountdown } from "@/lib/queries/fresh";
import { useAutoRetry } from "@/lib/queries/useIndicators";
import { useNameResolver } from "@/lib/queries/useNameResolver";
import { dataOf, notRead, whyOf, type Answered } from "@/lib/queries/read";
import { targetHealthKey, useRetryFunction, type ObservedRecord, type TargetHealth, type TargetHealthReply, type VersionCheck, type VersionFunction } from "@/lib/queries/useTargets";
import { sortByName } from "@/lib/sort";

/**
 * The version check on the system page (addon-contract slice 9h, option B; design-version-check §9, §14):
 * a Notice that says who still has access and what to do, and in Advanced the health report's own row,
 * "Functions Syndra uses", whose button opens every function in a dialog. Calm at rest: an `unchanged`
 * check, on any version, draws no notice, no word and no dot.
 */

/** Stopped after it misbehaved in use (9j), from `observed` alone: a record not narrowed to one account stands. */
const isStopped = (f: VersionFunction) => f.observed?.some((r) => !r.narrowed) ?? false;
/** Changed (9h), from the schema's own verdict alone (design-version-check §12.2, owner 28 Dec 2026). */
const isChanged = (f: VersionFunction) => f.verdict === "changed" || f.verdict === "missing";

/**
 * What the read says about the check, counted once: the functions A to Z, those changed or missing, those
 * stopped, those off (either, once each), and every record. A function can be both. `held` is 9h's hold, the
 * check's own `state`: `changed` exactly when some verdict is (§12.2), and said even by a report that lists no
 * function. `halts` is the backend's `VersionCheck.Halts()`: held, or a function's own record stands.
 * One notice per function (owner, 28 Dec 2026): 9h's notice speaks of the changed functions nothing stopped
 * (`unstopped`, §19's {m}), drawn exactly when `versionNotice`; a function both is 9j's notice's alone.
 */
export function checkOf(check: VersionCheck | undefined) {
  const functions = sortByName(check?.functions ?? [], (f) => f.name.toLowerCase(), (f) => f.name);
  const stopped = functions.filter(isStopped);
  const changed = functions.filter(isChanged);
  const unstopped = changed.filter((f) => !stopped.includes(f));
  const off = functions.filter((f) => isStopped(f) || isChanged(f));
  const records = functions.flatMap((f) => (f.observed ?? []).map((r) => ({ ...r, fn: f.name, changed: isChanged(f) })));
  const held = check?.state === "changed";
  return {
    functions,
    changed,
    stopped,
    off,
    unstopped,
    records,
    held,
    halts: held || stopped.length > 0,
    // A held check that names no changed function still says so (fails safe).
    versionNotice: held && (changed.length === 0 || unstopped.length > 0),
  };
}

/** The product and its short version, as the page's own meta line says them. */
function productOf(said: TargetHealth | undefined, name: string) {
  const product = said?.product || name;
  const version = versionLabel(product, said?.version_check?.version ?? said?.product_version) || undefined;
  return { product, version };
}

type HealthAgain = { press: () => Promise<TargetHealthReply>; pending: boolean; error: unknown; errorAt?: number };

/**
 * What a fresh read found: judged on the read's own reply, never on the page's copy, which lands later.
 * `stopped`: the check still holds, but only for functions 9j's notice says (both changed and stopped), so
 * 9h's says nothing and closes (owner, 28 Dec 2026). "Checked fine" only once nothing is held.
 */
function foundIn(reply: TargetHealthReply) {
  if (notRead(reply.addon)) return "not_read" as const;
  const { held, versionNotice } = checkOf(dataOf(reply.addon)?.version_check);
  return versionNotice ? ("held" as const) : held ? ("stopped" as const) : ("cleared" as const);
}

/**
 * Whether focus is free to move: on nothing, or still inside `within` (the part folding away under it). Focus
 * the reader put anywhere else is never taken (WCAG 2.4.3, 3.2.5).
 */
const focusFree = (within: Element | null | undefined) => {
  const at = document.activeElement;
  return !at || at === document.body || Boolean(within?.contains(at));
};

/** The first Try again under `root` that can be pressed, else the first. */
const firstTry = (root: ParentNode | null | undefined) =>
  root?.querySelector<HTMLElement>("[data-try]:not([aria-disabled])") ?? root?.querySelector<HTMLElement>("[data-try]");

/**
 * The notice, above the two cards. Danger while someone whose access was revoked still has it, warn
 * otherwise; drawn while the check holds work, or while Syndra's own record says revocations wait and
 * the add-on did not answer. A read that does not answer leaves it as the last answered check drew it
 * (SPEC: "Not read: Notice unchanged"). It stays mounted and folds when the hold ends (`Unfold` keeps
 * the words it showed). After a Read again of yours that finds nothing held, the seat holds the
 * outcome instead, until the page is left.
 */
export function VersionNotice({ name, health, again }: { name: string; health: TargetHealthReply | undefined; again: HealthAgain }) {
  const auto = useAutoRetry();
  // The last check the add-on answered, kept while a read does not answer.
  const answered = health && !notRead(health.addon) ? dataOf(health.addon) : undefined;
  const [last, setLast] = useState<TargetHealth | undefined>(answered);
  if (answered && answered !== last) setLast(answered);
  const said = answered ?? last;
  const { unstopped, records, versionNotice } = checkOf(said?.version_check);
  const people = health?.waiting_removals;
  const show = versionNotice || (health !== undefined && !said && (people ?? 0) > 0);
  const { product, version } = productOf(said, name);
  const words = copy.versionNotice(
    said
      ? { system: name, product, version, changed: unstopped.length, people, stopped: records.length > 0, auto }
      : { system: name, people, auto },
  );

  // What a press of mine found, set by the press itself: never by a clock, so a re-render or a poll
  // never replays it.
  const [found, setFound] = useState<"held" | "stopped" | "cleared" | "not_read" | null>(null);
  const cleared = found === "cleared" && !versionNotice;
  const row = useRef<HTMLDivElement>(null);
  // Said nothing: the button this press was on folds away with the notice, so focus goes to 9j's Try again,
  // which may open a render later (as Modal finds its result's Close): watched for until it is there, until
  // the reader has put focus somewhere of their own, or for a second at most, so a later click on blank
  // <body> stays the reader's own (WCAG 2.4.3, 3.2.5).
  useEffect(() => {
    if (found !== "stopped") return;
    const hand = () => {
      if (!focusFree(row.current)) return true;
      const to = firstTry(document);
      to?.focus();
      return Boolean(to);
    };
    if (hand()) return;
    const watch = new MutationObserver(() => hand() && watch.disconnect());
    watch.observe(document.body, { childList: true, subtree: true });
    const bound = setTimeout(() => watch.disconnect(), 1000); // not-motion: how long a focus hand-off is watched for
    return () => {
      clearTimeout(bound);
      watch.disconnect();
    };
  }, [found]);

  const cooldown = cooldownOf(again.error, again.errorAt);
  const left = useCountdown(cooldown?.retry_after, cooldown?.since);
  const line = again.pending ? (
    copy.readingNow(name)
  ) : cooldown && left > 0 ? (
    cooldownLine(name, left)
  ) : again.error && !cooldown ? (
    <>
      <strong className="font-semibold">Not read.</strong> {sentence(failureMessage(again.error))}
    </>
  ) : found === "not_read" && health && notRead(health.addon) ? (
    <>
      <strong className="font-semibold">Not read.</strong> {whyLine(health.addon.why, name, OPERATOR, said?.product)}
    </>
  ) : found === "held" ? (
    copy.stillHeld(product, unstopped.length)
  ) : (
    ""
  );

  const outcome = copy.clearedOutcome(product, version, auto, { stands: records.length > 0 });
  return (
    <>
      <Notice open={show && !cleared} tone={words.tone} title={words.title} next={words.next}>
        {words.body}
        {/* A block of its own: a button is never inside the Notice's sentence (D-1 §4). Its words are said
            by the Notice's own live region. */}
        <div ref={row} className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1">
          <Button
            variant="outline"
            size="sm"
            keepFocus
            isPending={again.pending}
            disabled={left > 0}
            onClick={() => {
              setFound(null);
              again.press().then((reply) => setFound(foundIn(reply)), () => {});
            }}
          >
            {/* One width for both words, so the pressed button never moves or resizes. */}
            <span className="grid">
              <span aria-hidden className="invisible [grid-area:1/1]">
                {READ_AGAIN}
              </span>
              <span className="[grid-area:1/1]">{again.pending ? READING : READ_AGAIN}</span>
            </span>
          </Button>
          <span data-version-said className="text-small text-muted">
            {line}
          </span>
        </div>
      </Notice>
      {cleared && <Answer from={row} word={outcome.word} outcome={{ kind: "applied", message: outcome.message, next: outcome.next }} />}
    </>
  );
}

/**
 * What a press of yours found once the notice it was pressed in has gone (9h's Read again, 9j's Try again):
 * one form for both, as the boards draw it, with no box: the dot and its light, the words at the card's
 * inset. It takes focus as it lands, since the button that was pressed went with the notice: only while focus
 * is free (on nothing, or still `from`, the notice's part it was pressed in), never from where the reader put it.
 */
function Answer({ word, outcome, from }: { word: string; outcome: Outcome; from: RefObject<HTMLElement | null> }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (focusFree(from.current)) ref.current?.focus();
    // Once, as it lands.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return (
    <div ref={ref} tabIndex={-1} data-answer className="px-(--card-x)">
      <ActionOutcome placement="block" bare word={word} outcome={outcome} />
    </div>
  );
}

/**
 * The reach card's row while the add-on has not finished its check (`unread`): neutral, never a notice,
 * and once the send has halted on it (`busySince`), the busy row in its own words.
 */
export function uncheckedReach(check: VersionCheck | undefined, product: string, busySince: string | undefined, time: (iso: string) => string) {
  if (check?.state !== "unread") return undefined;
  return busySince
    ? { tone: "warn" as const, label: copy.cannotCheck(product), body: copy.cannotCheckWhy(time(busySince)) }
    : { tone: "neutral" as const, label: copy.stillChecking(product), body: copy.stillCheckingWhy(product) };
}

/**
 * "Functions Syndra uses", the last row of what the system reports (Advanced only). Not a button: its
 * seat holds one, which opens the dialog, and the seat keeps its width when there is none (`unread`).
 */
export function FunctionsRow({ name, health, labelOf }: {
  name: string;
  health: TargetHealthReply | undefined;
  /** An operation id in What it can do's words, so a held operation is never said as its id. */
  labelOf: (id: string) => string;
}) {
  const [open, setOpen] = useState(false);
  // Once the reader has opened the dialog, a read with no report keeps the last one until the next report:
  // the dialog never unmounts under their focus, and closing it returns focus to its button, never to
  // <body> (PR 282 fix round 2). A row never opened is not drawn without a report.
  // Held in state, adjusted while rendering (React's "storing information from previous renders"), never
  // a ref written during render (PR 282 fix round 3).
  const reported = health && dataOf(health.addon)?.version_check;
  const [last, setLast] = useState(health);
  const [kept, setKept] = useState(open);
  const keep = reported ? open : kept || open;
  if (keep !== kept) setKept(keep);
  if (reported && last !== health) setLast(health);
  const shown = reported ? health : keep ? last : undefined;
  const check = shown ? dataOf(shown.addon)?.version_check : undefined;
  if (!shown || !check) return null;
  const { functions, changed, stopped, off, records } = checkOf(check);
  const unread = check.state === "unread";
  // Accounts stopped on their own (9j): the function works, so it is counted as checked fine.
  const accounts = new Set(records.filter((r) => r.narrowed).map((r) => r.subject)).size;
  // An add-on whose report lists no function: no count and no list to open, so no claim over nothing.
  const none = functions.length === 0;
  const seat = copy.seatOf({ stopped: stopped.length, changed: changed.length, off: off.length, total: functions.length, accounts });
  return (
    <CardRow
      top
      seat="default"
      action={
        unread || none ? undefined : (
          <Button variant="outline" size="sm" aria-haspopup="dialog" onClick={() => setOpen(true)}>
            {copy.SHOW_THE_LIST}
          </Button>
        )
      }
    >
      <span className="flex min-w-[140px] flex-1 flex-col gap-0.5">
        <span className="text-body">{copy.FUNCTIONS}</span>
        {off.length > 0 && <Mono className="text-small [overflow-wrap:anywhere]">{off.map((f) => f.name).join(", ")}</Mono>}
      </span>
      {unread ? (
        <span className={`${STATUS_COL} text-small text-muted`}>{copy.NOT_CHECKED_YET}</span>
      ) : none ? (
        <span className={STATUS_COL} />
      ) : seat ? (
        <span className={STATUS_COL}>
          <StatusSeat tone="warn" word={seat} />
        </span>
      ) : (
        <span className={`${STATUS_COL} text-body`}>{functions.length}</span>
      )}
      <FunctionsDialog open={open} onClose={() => setOpen(false)} name={name} health={shown} labelOf={labelOf} />
    </CardRow>
  );
}

const FunctionsDialog = mountedWhileOpen(function FunctionsDialog({
  onClose,
  name,
  health,
  labelOf,
}: {
  open: boolean;
  onClose: () => void;
  name: string;
  health: TargetHealthReply;
  labelOf: (id: string) => string;
}) {
  // Read from the reply each render: a read that lands while it is open redraws the list in place.
  const said = dataOf(health.addon as Answered<TargetHealth>);
  const check = said?.version_check;
  const { functions, unstopped, records, held, versionNotice } = checkOf(check);
  const { product, version } = productOf(said, name);
  const nameOf = useSubjectName();
  const people = health.waiting_removals;
  // As the notices: 9h's lede for a changed function nothing stopped; then, for what is stopped (9j), the
  // notice's own title and step. The people are said once, by the first.
  const lede = [
    versionNotice || !records.length ? copy.dialogLede({ system: name, product, version, changed: unstopped.length, people, held }) : "",
    records.length
      ? copy.stoppedLede({ records: records.map((r) => ({ ...r, name: nameOf(r.subject) })), product, version, system: name, people: versionNotice ? undefined : people })
      : "",
  ]
    .filter(Boolean)
    .join(" ");
  const waiting = health.waiting_by_function ?? {};
  const takenAt = health.addon.state === "now" || health.addon.state === "kept" ? health.addon.takenAt : undefined;
  const readLine = takenAt ? `${copyLine(name, formatRelative(takenAt))}.` : "";
  const note = [check?.checked_at ? copy.checkedAt(formatClockOn(check.checked_at)) : "", readLine].filter(Boolean).join(" ");
  return (
    <Modal open onClose={onClose} size="md">
      <ModalHeader
        title={copy.FUNCTIONS}
        lede={lede}
      />
      <ul data-functions className="px-6" aria-label={`${copy.FUNCTIONS} on ${product}`}>
        {functions.map((f) => (
          <FunctionItem key={f.name} f={f} product={product} labelOf={labelOf} waiting={waiting[f.name]} nameOf={nameOf} />
        ))}
      </ul>
      <p className="px-6 pt-3 text-fine text-faint">{copy.caption(product)}</p>
      <ModalFooter note={note || undefined}>
        <Button variant="outline" onClick={onClose}>
          {copy.CLOSE}
        </Button>
      </ModalFooter>
    </Modal>
  );
});

/** One function: its name, Read or Write, the verdict; under a changed, missing or stopped one, what the read says about it. */
function FunctionItem({ f, product, labelOf, waiting, nameOf }: {
  f: VersionFunction;
  product: string;
  labelOf: (id: string) => string;
  waiting?: number;
  nameOf: (subject: string) => string | undefined;
}) {
  // One stopped for accounts only is checked fine; one both stopped and changed says both.
  const stopped = isStopped(f);
  const changed = isChanged(f);
  const off = stopped || changed;
  const verdict = copy.VERDICT[f.verdict] ?? f.verdict;
  const holds = (f.holds ?? []).map(labelOf);
  const records = ownFirst((f.observed ?? []).map((r) => ({ ...r, name: nameOf(r.subject) })));
  return (
    <li className="row-divider grid grid-cols-[minmax(0,1fr)_44px_96px] items-baseline gap-x-3 py-2.5 first:border-t-0 tablet:grid-cols-[minmax(0,1fr)_64px_150px]">
      <Mono className="min-w-0 text-small [overflow-wrap:anywhere]">{f.name}</Mono>
      <span className="text-small text-faint">{copy.EFFECT[f.effect] ?? f.effect}</span>
      <span className={`inline-flex items-center gap-2 text-small ${off ? "font-semibold text-warn-text" : "text-muted"}`}>
        {off && <StatusDot tone="warn" />}
        {stopped ? copy.stoppedVerdict(changed ? verdict : undefined) : verdict}
      </span>
      {(off || records.length > 0) && (
        <span className="col-span-3 flex flex-col gap-1 pt-1 text-small text-muted">
          {records.map((r) => (
            <span key={r.subject} className="flex flex-col gap-0.5 [&:not(:first-child)]:mt-1.5">
              <RecordLine r={r} />
              <Mono className="[overflow-wrap:anywhere]">{r.detail}</Mono>
            </span>
          ))}
          {changed && (f.verdict === "missing" ? <span>{copy.missingWhy(product)}</span> : f.detail?.trim() ? <Mono className="[overflow-wrap:anywhere]">{f.detail}</Mono> : null)}
          {off && holds.length > 0 && <span>{stopped ? copy.stoppedBecause(holds) : copy.heldBecause(holds)}</span>}
          {off && waiting !== undefined && waiting > 0 && <span className="text-ink">{copy.waitOnIt(waiting)}</span>}
        </span>
      )}
    </li>
  );
}

/** One record's line in the list: an account's own in warn; the function's own in ink, the name alone in bold. */
function RecordLine({ r }: { r: { name?: string; narrowed: boolean; seen_at: string } }) {
  const line = copy.recordLine({ name: r.name, narrowed: r.narrowed, when: formatClockOn(r.seen_at) });
  if (r.narrowed) return <span className="text-warn-text">{line}</span>;
  const who = personOr(r.name, true);
  return (
    <span className="text-ink">
      <strong className="font-semibold">{who}</strong>
      {line.slice(who.length)}
    </span>
  );
}

/**
 * Records in one order wherever they are listed: the function's own first (its seat never moves when it is
 * rewritten for another account), then each account's A to Z by name.
 */
function ownFirst<R extends { name?: string; narrowed: boolean; subject: string }>(records: R[]): R[] {
  const sorted = sortByName(records, (r) => personOr(r.name), (r) => r.subject);
  return [...sorted.filter((r) => !r.narrowed), ...sorted.filter((r) => r.narrowed)];
}

/** A subject's display name, or undefined: the words say a person Syndra can't name, never the id. */
function useSubjectName() {
  const resolver = useNameResolver();
  return (subject: string) => resolver.resolveUser(subject).value?.display_name;
}

type Stopped = ObservedRecord & { fn: string; changed: boolean; name?: string };
/** One record's seat: a function's own record is one per function, an account's is keyed by its subject. */
const seatKey = (r: { fn: string; narrowed: boolean; subject: string }) => `${r.fn}\u0000${r.narrowed ? r.subject : ""}`;

/**
 * What the last press of yours found: set by the press, never by a clock. `seenAt` is the pressed record's
 * time as the read after the press showed it, so the answer stays with that record and never attaches to a
 * newer one a later read brings; with none, the answer stands above the records. `seat`: the read after the
 * press showed no record, so the answer is the seat's, decided once as it lands; a later poll never moves it.
 */
type Found = { key: string; seenAt?: string; seat: boolean; word: string; outcome: Outcome };

/** Try again's own words, as an outcome: the sentence, and the step when there is one. */
const outcomeOf = (w: copy.RetryWords, kind: Outcome["kind"]): Pick<Found, "word" | "outcome"> => ({
  word: w.word,
  // An empty step stays empty: the sentence itself says where to look ("it's shown below as it is now").
  outcome: { kind, message: w.text || w.step, next: w.step },
});

/**
 * Any other failure, as every write says it (`outcomeFromError`, whole: its countdown, its detail, its
 * reference). Only a write that may have gone through (`partial`: a lost reply, a fault after the send) is
 * "Not confirmed"; Syndra's own fault before the send (500 `RETRY_FAILED`) and 503 `NOTHING_SENT` sent nothing.
 */
function faultOf(error: unknown): Pick<Found, "word" | "outcome"> {
  const outcome = outcomeFromError(error);
  return { word: outcome.partial ? "Not confirmed" : "Nothing was sent", outcome };
}

/** A check's records, named and in the list's one order. */
const recordsOf = (check: VersionCheck | undefined, nameOf: (subject: string) => string | undefined): Stopped[] =>
  ownFirst(checkOf(check).records.map((r) => ({ ...r, name: nameOf(r.subject) })));

/**
 * A function the add-on stopped after it misbehaved in use (addon-contract slice 9j, option A; design-version-check
 * §12.4, §12.5): the reason, the step and Try again sit in this one Notice. Each record has its own Try again; its
 * question opens on its own line under it, and the answer lands beside it. Once no record stands, the seat shows
 * the outcome, as 9h's does after Read again. A function whose shape changed and that nothing stopped is 9h's
 * notice alone; one both changed and stopped keeps its Try again, its step saying to update the add-on first.
 */
export function StoppedNotice(props: { target: string; name: string; health: TargetHealthReply | undefined }) {
  // Mounted from the first read that shows a record, and kept for this visit, so its close and its outcome
  // play out; a page that never had one asks for no part of Try again.
  const has = Boolean(props.health && !notRead(props.health.addon) && checkOf(dataOf(props.health.addon)?.version_check).records.length);
  const [seen, setSeen] = useState(has);
  if (has && !seen) setSeen(true);
  return seen ? <StoppedNoticeBody {...props} /> : null;
}

function StoppedNoticeBody({ target, name, health }: { target: string; name: string; health: TargetHealthReply | undefined }) {
  const nameOf = useSubjectName();
  const retry = useRetryFunction(target);
  const client = useQueryClient();
  // The last check the add-on answered, kept while a read does not answer (as VersionNotice keeps it).
  const answered = health && !notRead(health.addon) ? dataOf(health.addon) : undefined;
  const [last, setLast] = useState<TargetHealth | undefined>(answered);
  if (answered && answered !== last) setLast(answered);
  const said = answered ?? last;
  const { versionNotice } = checkOf(said?.version_check);
  const records = recordsOf(said?.version_check, nameOf);
  const { product, version } = productOf(said, name);
  // While 9h's notice is drawn it leads with the people; the people are said once.
  const words = records.length
    ? copy.stoppedNotice({ records, product, version, system: name, people: versionNotice ? undefined : health?.waiting_removals })
    : undefined;

  const [asking, setAsking] = useState<string | null>(null);
  // The record being sent, set by the press and cleared with its answer: one send at a time, and the pressed
  // controls stay focusable (keepFocus) while it runs, so focus is never dropped to <body>.
  const [sending, setSending] = useState<string | null>(null);
  const [found, setFound] = useState<Found | null>(null);
  const pressed = found?.seenAt ? records.find((r) => seatKey(r) === found.key && r.seen_at === found.seenAt) : undefined;
  const above = found && !found.seenAt && !found.seat ? found : null;
  // The seat speaks only while no record stands, as 9h's does: its own answer, or, once a later read empties
  // the records under an answer said beside or above them, that nothing is stopped now, so focus, lost with
  // the button it was on, lands on words.
  const done = !found || records.length ? null : found.seat ? found : outcomeOf(copy.retryRefused("none", false, name), "no_change");

  // A read that removes the record whose question is open, or says its function changed (the add-on refuses
  // Try again on it), closes it, decided here as it renders; focus, lost with it, goes to that question's own
  // Try again while its record stands (now off), else to the first that can be pressed, else the first, unless
  // a send runs, whose answer places focus as it lands. A new object per close, so each one moves focus once.
  const [lost, setLost] = useState<{ key: string } | null>(null);
  if (asking && !records.some((r) => seatKey(r) === asking && !r.changed)) {
    setAsking(null);
    if (!sending) setLost({ key: asking });
  }

  const box = useRef<HTMLDivElement>(null);
  const tryButton = (key: string) => [...(box.current?.querySelectorAll<HTMLButtonElement>("[data-try]") ?? [])].find((el) => el.dataset.try === key);
  useEffect(() => {
    // The question folds away under the focus: focus goes to the Try again it was asked from, as that record
    // stands now, else to the first one left. The seat's answer takes focus itself (`Answer`).
    if (!found || done) return;
    (tryButton(found.key) ?? firstTry(box.current))?.focus();
    // Once per answer: `found` is new for each press.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [found]);
  useEffect(() => {
    if (lost && focusFree(box.current)) (tryButton(lost.key) ?? firstTry(box.current))?.focus();
    // Once per close: `lost` is new for each.
  }, [lost]);

  const send = (r: Stopped) => {
    const key = seatKey(r);
    const pressedAt = Date.now();
    setSending(key);
    setFound(null);
    // Where the answer lands is read from the read the press waited on (the hook refetches before it resolves),
    // never from this render's records, which that read has not reached yet. A refetch that failed left the
    // read from before the press: that is no answer, as one the add-on did not give.
    const afterRead = () => {
      const at = targetHealthKey(target);
      if ((client.getQueryState(at)?.dataUpdatedAt ?? 0) < pressedAt) return undefined;
      const read = client.getQueryData<TargetHealthReply>(at);
      return read && !notRead(read.addon) ? recordsOf(dataOf(read.addon)?.version_check, nameOf) : undefined;
    };
    const land = (rest: Pick<Found, "word" | "outcome">, beside: boolean) => {
      const now = afterRead() ?? records;
      setSending(null);
      setAsking(null);
      setFound({ ...rest, key, seenAt: beside ? now.find((x) => seatKey(x) === key)?.seen_at : undefined, seat: now.length === 0 });
    };
    retry.mutateAsync({ fn: r.fn, subject: r.subject, seenAt: r.seen_at }).then(
      (reply) => {
        const w = copy.tryAgainSaid({
          ending: reply.ending,
          narrowed: reply.narrowed,
          name: nameOf(reply.subject),
          product,
          system: name,
          why: reply.why ? whyOf(reply.why) : undefined,
          versionChanged: reply.version_changed,
        });
        land(outcomeOf(w, reply.ending === "took" ? "applied" : "no_change"), true);
      },
      (error) => {
        if (!(error instanceof ApiError && error.code === "RETRY_REFUSED")) return land(faultOf(error), true);
        // A refusal is said above the records, by what the read after it shows: the pressed record as it was
        // (the add-on refused), another or none, or no answer at all.
        const now = afterRead();
        const shown = !now ? "unread" : !now.length ? "none" : now.some((x) => seatKey(x) === key && x.seen_at === r.seen_at) ? "addon" : "changed";
        land(outcomeOf(copy.retryRefused(shown, r.narrowed, name), "no_change"), false);
      },
    );
  };

  return (
    <>
      <Notice
        open={records.length > 0}
        tone={words?.tone ?? "warn"}
        title={words?.title ?? ""}
        next={words?.next ?? ""}
        after={
          <div ref={box} className="mt-1.5 flex flex-col">
            {/* Said politely by itself: the Notice's live region holds its words only. */}
            <div data-stopped-gone aria-live="polite" className={`measure text-small text-muted [text-wrap:pretty] ${above ? "mb-3" : ""}`}>
              {above && <Said f={above} />}
            </div>
            {records.map((r) => (
              <StoppedRecordRow
                key={seatKey(r)}
                r={r}
                said={pressed === r ? <Said f={found!} /> : null}
                asking={asking === seatKey(r)}
                sending={sending}
                onTry={() => setAsking((a) => (a === seatKey(r) ? null : seatKey(r)))}
                onNotNow={() => {
                  setAsking(null);
                  tryButton(seatKey(r))?.focus();
                }}
                onSend={() => send(r)}
              />
            ))}
          </div>
        }
      >
        {words?.body}
      </Notice>
      {done && <Answer from={box} word={done.word} outcome={done.outcome} />}
    </>
  );
}

/** An answer on its line: the word, then the outcome's lines as every outcome composes them (a cooldown's step counts down); a fault's reference, to quote. */
function Said({ f }: { f: Found }) {
  const o = f.outcome;
  const left = useCountdown(o.retryAfter);
  const { said, detail, next } = outcomeLines(o.retryAfter === undefined ? o : { ...o, next: cooldownNext(left) }, f.word);
  return (
    <>
      <strong className="font-semibold text-ink">{f.word}.</strong> {[said, detail, next].filter(Boolean).join(" ")}
      {o.requestId && <CopyableValue value={o.requestId} label="Reference" className="mt-1" />}
    </>
  );
}

/** One record: who, the add-on's reason as written, its Try again with the answer beside it, and the question under it. */
function StoppedRecordRow({ r, said, asking, sending, onTry, onNotNow, onSend }: {
  r: Stopped;
  said: ReactNode;
  asking: boolean;
  /** The record being sent, if any. */
  sending: string | null;
  onTry: () => void;
  onNotNow: () => void;
  onSend: () => void;
}) {
  const fold = useId();
  const who = useId();
  const mine = sending === seatKey(r);
  const question = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!asking) return;
    // On a phone the question can open under the tab bar: brought into view once it has opened. The page's
    // scroller ends where the tab bar begins, so "nearest" clears it, and moves nothing when it is in view.
    const t = setTimeout(() => question.current?.scrollIntoView?.({ block: "nearest", behavior: stillMotion() ? "auto" : "smooth" }), TINT_MS + SETTLE_MS);
    return () => clearTimeout(t);
  }, [asking]);
  return (
    <div data-stopped-record className="row-divider py-3.5 first-of-type:border-t-0 first-of-type:pt-0 last:pb-0">
      <p className="flex flex-wrap items-baseline gap-x-2.5 gap-y-0.5">
        <span id={who} data-stopped-who className="font-semibold text-ink">
          {personOr(r.name, true)}
        </span>
        <Mono className="text-small text-muted [overflow-wrap:anywhere]">{r.detail}</Mono>
      </p>
      {/* A block of its own: a button is never inside a sentence (D-1 §4). */}
      <div className="mt-2.5 flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <Button
          variant="outline"
          size="sm"
          keepFocus
          data-try={seatKey(r)}
          aria-expanded={asking}
          aria-controls={asking ? fold : undefined}
          aria-describedby={who}
          // The add-on refuses Try again on a function whose shape changed (owner, 28 Dec 2026).
          disabled={mine || r.changed}
          reason={r.changed ? copy.UPDATE_FIRST : undefined}
          onClick={onTry}
        >
          {copy.TRY_AGAIN}
        </Button>
        <div data-stopped-said aria-live="polite" className="min-w-0 flex-[1_1_240px] text-small text-muted [text-wrap:pretty]">
          {said}
        </div>
      </div>
      {/* The question opens on its own line under the control, which keeps its seat. */}
      <Unfold open={asking}>
        <div ref={question} id={fold} className="pt-3">
          <p className="measure text-body text-ink [text-wrap:pretty]">{copy.askOf(r.narrowed, r.name)}</p>
          <div className="mt-2.5 flex flex-wrap gap-2">
            <Button variant="ghost" size="sm" keepFocus disabled={mine} onClick={onNotNow}>
              {copy.NOT_NOW}
            </Button>
            <Button variant="accent" size="sm" keepFocus isPending={mine} disabled={sending !== null} reason={sending !== null && !mine ? copy.ANOTHER_SENDING : undefined} onClick={onSend}>
              {/* One width for both words, so the pressed button never moves or resizes. */}
              <span className="grid">
                <span aria-hidden className="invisible [grid-area:1/1]">
                  {copy.SEND_ONE}
                </span>
                <span className="[grid-area:1/1]">{mine ? copy.SENDING : copy.SEND_ONE}</span>
              </span>
            </Button>
          </div>
        </div>
      </Unfold>
    </div>
  );
}
