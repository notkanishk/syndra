"use client";

import { useEffect, useId, useRef, useState, type ReactNode } from "react";

import { copyLine, cooldownLine, READ_AGAIN, READING, OPERATOR, whyLine } from "@/components/results/copy";
import * as copy from "@/components/targets/versionCopy";
import { ActionOutcome } from "@/components/ui/ActionOutcome";
import { Mono, StatusDot } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { CardRow, STATUS_COL } from "@/components/ui/Card";
import { Modal, ModalFooter, ModalHeader, mountedWhileOpen } from "@/components/ui/Modal";
import { Notice } from "@/components/ui/Notice";
import { StatusSeat } from "@/components/ui/StatusSeat";
import { ApiError } from "@/lib/api-client";
import { formatAt, formatRelative, formatWhen, versionLabel } from "@/lib/format";
import { Unfold } from "@/lib/motion";
import { personOr } from "@/lib/names";
import { failureMessage, nextStepOf, outcomeFromError, sentence, type ActionOutcome as Outcome } from "@/lib/outcome";
import { cooldownOf, useCountdown } from "@/lib/queries/fresh";
import { useAutoRetry } from "@/lib/queries/useIndicators";
import { useNameResolver } from "@/lib/queries/useNameResolver";
import { dataOf, notRead, whyOf, type Answered } from "@/lib/queries/read";
import { useRetryFunction, type ObservedRecord, type TargetHealth, type TargetHealthReply, type VersionCheck, type VersionFunction } from "@/lib/queries/useTargets";
import { sortByName } from "@/lib/sort";

/**
 * The version check on the system page (addon-contract slice 9h, option B; design-version-check §9, §14):
 * a Notice that says who still has access and what to do, and in Advanced the health report's own row,
 * "Functions Syndra uses", whose button opens every function in a dialog. Calm at rest: an `unchanged`
 * check, on any version, draws no notice, no word and no dot.
 */

/** What the read says about the check, counted once: the functions A to Z, and those changed or missing (§19's {m}). */
export function checkOf(check: VersionCheck | undefined) {
  const functions = sortByName(check?.functions ?? [], (f) => f.name.toLowerCase(), (f) => f.name);
  // Stopped after it misbehaved in use (9j): the function's own record stands. Its shape did not change.
  const stopped = functions.filter((f) => f.observed?.some((r) => !r.narrowed));
  const changed = functions.filter((f) => (f.verdict === "changed" || f.verdict === "missing") && !stopped.includes(f));
  const records = functions.flatMap((f) => (f.observed ?? []).map((r) => ({ ...r, fn: f.name })));
  const held = check?.state === "changed";
  // 9h's hold: work waits on a function whose shape changed, not only on a stopped one.
  return { functions, changed, stopped, records, held, drift: held && (changed.length > 0 || stopped.length === 0) };
}

/** The product and its short version, as the page's own meta line says them. */
function productOf(said: TargetHealth | undefined, name: string) {
  const product = said?.product || name;
  const version = versionLabel(product, said?.version_check?.version ?? said?.product_version) || undefined;
  return { product, version };
}

type HealthAgain = { press: () => Promise<TargetHealthReply>; pending: boolean; error: unknown; errorAt?: number };


/** What a fresh read found: judged on the read's own reply, never on the page's copy, which lands later. */
const foundIn = (reply: TargetHealthReply) =>
  notRead(reply.addon) ? ("not_read" as const) : checkOf(dataOf(reply.addon)?.version_check).drift ? ("held" as const) : ("cleared" as const);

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
  const { changed, drift: held } = checkOf(said?.version_check);
  const people = health?.waiting_removals;
  const show = held || (health !== undefined && !said && (people ?? 0) > 0);
  const { product, version } = productOf(said, name);
  const words = copy.versionNotice(
    said ? { system: name, product, version, changed: changed.length, people, auto } : { system: name, people, auto },
  );

  // What a press of mine found, set by the press itself: never by a clock, so a re-render or a poll
  // never replays it.
  const [found, setFound] = useState<"held" | "cleared" | "not_read" | null>(null);
  const cleared = found === "cleared" && !held;

  const outcomeRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // The button it was pressed on folds away with the notice: focus goes to what replaced it.
    if (cleared) outcomeRef.current?.focus();
  }, [cleared]);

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
    copy.stillHeld(product, changed.length)
  ) : (
    ""
  );

  const outcome = copy.clearedOutcome(product, version, auto);
  return (
    <>
      <Notice open={show && !cleared} tone={words.tone} title={words.title} next={words.next}>
        {words.body}
        {/* A block of its own: a button is never inside the Notice's sentence (D-1 §4). Its words are said
            by the Notice's own live region. */}
        <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1">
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
      {cleared && (
        <div ref={outcomeRef} tabIndex={-1} className="px-(--card-x)">
          <ActionOutcome placement="block" word={outcome.word} outcome={{ kind: "applied", message: outcome.message, next: outcome.next }} />
        </div>
      )}
    </>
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
  const { functions, changed, stopped, records, drift } = checkOf(check);
  const unread = check.state === "unread";
  // Accounts stopped on their own (9j): the function works, so it is counted as checked fine.
  const accounts = new Set(records.filter((r) => r.narrowed).map((r) => r.subject)).size;
  const off = functions.filter((f) => (drift && changed.includes(f)) || f.observed);
  // An add-on whose report lists no function: no count and no list to open, so no claim over nothing.
  const none = functions.length === 0;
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
      ) : stopped.length > 0 || accounts > 0 ? (
        <span className={STATUS_COL}>
          <StatusSeat tone="warn" word={copy.seatOf({ stopped: stopped.length, changed: drift ? changed.length : 0, total: functions.length, accounts })} />
        </span>
      ) : drift ? (
        <span className={STATUS_COL}>
          <StatusSeat tone="warn" word={copy.changedOf(changed.length, functions.length)} />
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
  const { functions, changed, records, drift } = checkOf(check);
  const { product, version } = productOf(said, name);
  const nameOf = useSubjectName();
  const people = health.waiting_removals;
  // 9h's lede for a changed function; then, for what is stopped (9j), the notice's own title and step.
  const lede = [
    drift || !records.length ? copy.dialogLede({ system: name, product, version, changed: changed.length, people, held: drift }) : "",
    records.length ? copy.stoppedLede({ records: records.map((r) => ({ ...r, name: nameOf(r.subject) })), product, system: name, people: drift ? undefined : people }) : "",
  ]
    .filter(Boolean)
    .join(" ");
  const waiting = health.waiting_by_function ?? {};
  const takenAt = health.addon.state === "now" || health.addon.state === "kept" ? health.addon.takenAt : undefined;
  const readLine = takenAt ? `${copyLine(name, formatRelative(takenAt))}.` : "";
  const note = [check?.checked_at ? copy.checkedAt(formatAt(check.checked_at)) : "", readLine].filter(Boolean).join(" ");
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
  // Stopped after it misbehaved (9j): its own record stands. One stopped for accounts only is checked fine.
  const stopped = f.observed?.some((r) => !r.narrowed) ?? false;
  const off = stopped || f.verdict === "changed" || f.verdict === "missing";
  const holds = (f.holds ?? []).map(labelOf);
  const records = sortByName(
    (f.observed ?? []).map((r) => ({ ...r, name: nameOf(r.subject) })),
    (r) => personOr(r.name),
    (r) => r.subject,
  );
  return (
    <li className="row-divider grid grid-cols-[minmax(0,1fr)_44px_96px] items-baseline gap-x-3 py-2.5 first:border-t-0 tablet:grid-cols-[minmax(0,1fr)_64px_150px]">
      <Mono className="min-w-0 text-small [overflow-wrap:anywhere]">{f.name}</Mono>
      <span className="text-small text-faint">{copy.EFFECT[f.effect] ?? f.effect}</span>
      <span className={`inline-flex items-center gap-2 text-small ${off ? "font-semibold text-warn-text" : "text-muted"}`}>
        {off && <StatusDot tone="warn" />}
        {stopped ? copy.STOPPED : (copy.VERDICT[f.verdict] ?? f.verdict)}
      </span>
      {(off || records.length > 0) && (
        <span className="col-span-3 flex flex-col gap-1 pt-1 text-small text-muted">
          {records.map((r) => (
            <span key={r.subject} className="flex flex-col gap-0.5 [&:not(:first-child)]:mt-1.5">
              <span className={r.narrowed ? "text-warn-text" : "text-ink"}>{copy.recordLine({ name: r.name, narrowed: r.narrowed, when: formatWhen(r.seen_at) })}</span>
              <Mono className="[overflow-wrap:anywhere]">{r.detail}</Mono>
            </span>
          ))}
          {!stopped && off && (f.verdict === "missing" ? <span>{copy.missingWhy(product)}</span> : f.detail?.trim() ? <Mono className="[overflow-wrap:anywhere]">{f.detail}</Mono> : null)}
          {off && holds.length > 0 && <span>{stopped ? copy.stoppedBecause(holds) : copy.heldBecause(holds)}</span>}
          {off && waiting !== undefined && waiting > 0 && <span className="text-ink">{copy.waitOnIt(waiting)}</span>}
        </span>
      )}
    </li>
  );
}

/** A subject's display name, or undefined: the words say a person Syndra can't name, never the id. */
function useSubjectName() {
  const resolver = useNameResolver();
  return (subject: string) => resolver.resolveUser(subject).value?.display_name;
}

type Stopped = ObservedRecord & { fn: string; name?: string };
/** One record's seat: a function's own record is one per function, an account's is keyed by its subject. */
const seatKey = (r: { fn: string; narrowed: boolean; subject: string }) => `${r.fn}\u0000${r.narrowed ? r.subject : ""}`;

/** What the last press of yours found, and the record it was pressed on: set by the press, never by a clock. */
type Found = { fn: string; subject: string; own: boolean; said: ReactNode; seat: { word: string; outcome: Outcome } };

/** A refusal or a failure, in the backend's words, ending on its step. */
function refusedLine(error: unknown): Found["seat"] & { line: string } {
  const message = sentence(failureMessage(error));
  // 409 RETRY_REFUSED and 422 say what happened as the backend wrote it. The add-on's own refusal names no
  // step, so the step for "what was pressed changed since this page was read" follows it.
  const refused = error instanceof ApiError && (error.status === 409 || error.status === 422);
  const next = refused ? (/\bPress\b/.test(message) ? "" : "Press Read again.") : nextStepOf(outcomeFromError(error));
  return {
    line: [message, next].filter(Boolean).join(" "),
    word: "Nothing was sent",
    outcome: { kind: "refused", message, next: next || undefined },
  };
}

/**
 * A function the add-on stopped after it misbehaved in use (addon-contract slice 9j, option A; design-version-check
 * §12.4, §12.5): the reason, the step and Try again sit in this one Notice. Each record has its own Try again; its
 * question opens on its own line under it, and the answer lands beside it. Once no record stands, the seat shows
 * the outcome, as 9h's does after Read again. A function whose shape changed is 9h's notice and has no Try again:
 * one more try would be sent blind.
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
  // The last check the add-on answered, kept while a read does not answer (as VersionNotice keeps it).
  const answered = health && !notRead(health.addon) ? dataOf(health.addon) : undefined;
  const [last, setLast] = useState<TargetHealth | undefined>(answered);
  if (answered && answered !== last) setLast(answered);
  const said = answered ?? last;
  const { records: raw, drift } = checkOf(said?.version_check);
  const records: Stopped[] = sortByName(
    raw.map((r) => ({ ...r, name: nameOf(r.subject) })),
    (r) => personOr(r.name),
    (r) => r.subject,
  );
  const { product } = productOf(said, name);
  // With a changed function too, 9h's notice leads with the people; the people are said once.
  const words = records.length
    ? copy.stoppedNotice({ records, product, system: name, people: drift ? undefined : health?.waiting_removals })
    : undefined;

  const [asking, setAsking] = useState<string | null>(null);
  const [found, setFound] = useState<Found | null>(null);
  // Where the answer lands: beside the record it was pressed on, as that record stands now (rewritten for
  // another account, or narrowed to its own); above the records when it is gone and others stand.
  const pressed = found
    ? ((found.own ? records.find((r) => r.fn === found.fn && !r.narrowed) : undefined) ??
      records.find((r) => r.fn === found.fn && r.subject === found.subject))
    : undefined;
  const done = found && !records.length ? found : null;

  const box = useRef<HTMLDivElement>(null);
  const outcomeRef = useRef<HTMLDivElement>(null);
  const tryButton = (key: string) => [...(box.current?.querySelectorAll<HTMLButtonElement>("[data-try]") ?? [])].find((el) => el.dataset.try === key);
  useEffect(() => {
    // The question folds away under the focus: focus goes to the Try again it was asked from, as that record
    // stands now, or to the outcome that replaced the notice.
    if (!found) return;
    if (done) outcomeRef.current?.focus();
    else (tryButton(pressed ? seatKey(pressed) : "") ?? box.current?.querySelector<HTMLButtonElement>("[data-try]"))?.focus();
    // Once per answer: `found` is new for each press.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [found]);

  const send = (r: Stopped) => {
    setFound(null);
    const base = { fn: r.fn, subject: r.subject, own: !r.narrowed };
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
        setAsking(null);
        setFound({
          ...base,
          said: (
            <>
              <strong className="font-semibold text-ink">{w.word}.</strong> {w.text} {w.step}
            </>
          ),
          seat: { word: w.word, outcome: { kind: reply.ending === "took" ? "applied" : "no_change", message: w.text, next: w.step } },
        });
      },
      (error) => {
        const { line, ...seat } = refusedLine(error);
        setAsking(null);
        setFound({ ...base, said: line, seat });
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
            {found && !pressed && records.length > 0 && (
              <p data-stopped-gone className="measure mb-3 text-small text-muted [text-wrap:pretty]">
                {found.said}
              </p>
            )}
            {records.map((r) => (
              <StoppedRecordRow
                key={seatKey(r)}
                r={r}
                said={pressed === r ? found!.said : ""}
                asking={asking === seatKey(r)}
                sending={retry.isPending}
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
      {done && (
        <div ref={outcomeRef} tabIndex={-1} className="px-(--card-x)">
          <ActionOutcome placement="block" word={done.seat.word} outcome={done.seat.outcome} />
        </div>
      )}
    </>
  );
}

/** One record: who, the add-on's reason as written, its Try again with the answer beside it, and the question under it. */
function StoppedRecordRow({ r, said, asking, sending, onTry, onNotNow, onSend }: {
  r: Stopped;
  said: ReactNode;
  asking: boolean;
  sending: boolean;
  onTry: () => void;
  onNotNow: () => void;
  onSend: () => void;
}) {
  const fold = useId();
  return (
    <div data-stopped-record className="row-divider py-3.5 first:border-t-0 first:pt-0 last:pb-0">
      <p className="flex flex-wrap items-baseline gap-x-2.5 gap-y-0.5">
        <span data-stopped-who className="font-semibold text-ink">
          {personOr(r.name, true)}
        </span>
        <Mono className="text-small text-muted [overflow-wrap:anywhere]">{r.detail}</Mono>
      </p>
      {/* A block of its own: a button is never inside a sentence (D-1 §4). The answer beside it is said by the
          Notice's own live region. */}
      <div className="mt-2.5 flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <Button variant="outline" size="sm" data-try={seatKey(r)} aria-expanded={asking} aria-controls={fold} disabled={sending} onClick={onTry}>
          {copy.TRY_AGAIN}
        </Button>
        <span data-stopped-said className="min-w-0 flex-[1_1_240px] text-small text-muted [text-wrap:pretty]">
          {said}
        </span>
      </div>
      {/* The question opens on its own line under the control, which keeps its seat. */}
      <Unfold open={asking}>
        <div id={fold} className="pt-3">
          <p className="measure text-body text-ink [text-wrap:pretty]">{copy.askOf(r.narrowed, r.name)}</p>
          <div className="mt-2.5 flex flex-wrap gap-2">
            <Button variant="ghost" size="sm" disabled={sending} onClick={onNotNow}>
              {copy.NOT_NOW}
            </Button>
            <Button variant="accent" size="sm" keepFocus isPending={sending} onClick={onSend}>
              {/* One width for both words, so the pressed button never moves or resizes. */}
              <span className="grid">
                <span aria-hidden className="invisible [grid-area:1/1]">
                  {copy.SEND_ONE}
                </span>
                <span className="[grid-area:1/1]">{sending ? copy.SENDING : copy.SEND_ONE}</span>
              </span>
            </Button>
          </div>
        </div>
      </Unfold>
    </div>
  );
}
