"use client";

import { useEffect, useRef, useState } from "react";

import { copyLine, cooldownLine, READ_AGAIN, READING, whyLine, type Reader } from "@/components/results/copy";
import * as copy from "@/components/targets/versionCopy";
import { ActionOutcome } from "@/components/ui/ActionOutcome";
import { Mono, StatusDot } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { CardRow, STATUS_COL } from "@/components/ui/Card";
import { Modal, ModalFooter, ModalHeader, mountedWhileOpen } from "@/components/ui/Modal";
import { Notice } from "@/components/ui/Notice";
import { StatusSeat } from "@/components/ui/StatusSeat";
import { formatAt, formatRelative, versionLabel } from "@/lib/format";
import { failureMessage, sentence } from "@/lib/outcome";
import { cooldownOf, useCountdown } from "@/lib/queries/fresh";
import { useAutoRetry } from "@/lib/queries/useIndicators";
import { dataOf, notRead, type Answered } from "@/lib/queries/read";
import type { TargetHealth, TargetHealthReply, VersionCheck, VersionFunction } from "@/lib/queries/useTargets";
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
  const changed = functions.filter((f) => f.verdict === "changed" || f.verdict === "missing");
  return { functions, changed, held: check?.state === "changed" };
}

/** The product and its short version, as the page's own meta line says them. */
function productOf(said: TargetHealth | undefined, name: string) {
  const product = said?.product || name;
  const version = versionLabel(product, said?.version_check?.version ?? said?.product_version) || undefined;
  return { product, version };
}

type HealthAgain = { press: () => Promise<TargetHealthReply>; pending: boolean; error: unknown; errorAt?: number };

const OPERATOR: Reader = { audience: "operator", person: "" };

/** What a fresh read found: judged on the read's own reply, never on the page's copy, which lands later. */
const foundIn = (reply: TargetHealthReply) =>
  notRead(reply.addon) ? ("not_read" as const) : checkOf(dataOf(reply.addon)?.version_check).held ? ("held" as const) : ("cleared" as const);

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
  const { changed, held } = checkOf(said?.version_check);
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
  const { functions, changed, held } = checkOf(check);
  const unread = check.state === "unread";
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
        {held && changed.length > 0 && <Mono className="text-small [overflow-wrap:anywhere]">{changed.map((f) => f.name).join(", ")}</Mono>}
      </span>
      {unread ? (
        <span className={`${STATUS_COL} text-small text-muted`}>{copy.NOT_CHECKED_YET}</span>
      ) : none ? (
        <span className={STATUS_COL} />
      ) : held ? (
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
  const { functions, changed, held } = checkOf(check);
  const { product, version } = productOf(said, name);
  const waiting = health.waiting_by_function ?? {};
  const takenAt = health.addon.state === "now" || health.addon.state === "kept" ? health.addon.takenAt : undefined;
  const readLine = takenAt ? `${copyLine(name, formatRelative(takenAt))}.` : "";
  const note = [check?.checked_at ? copy.checkedAt(formatAt(check.checked_at)) : "", readLine].filter(Boolean).join(" ");
  return (
    <Modal open onClose={onClose} size="md">
      <ModalHeader
        title={copy.FUNCTIONS}
        lede={copy.dialogLede({ system: name, product, version, changed: changed.length, people: health.waiting_removals, held })}
      />
      <ul data-functions className="px-6" aria-label={`${copy.FUNCTIONS} on ${product}`}>
        {functions.map((f) => (
          <FunctionItem key={f.name} f={f} product={product} labelOf={labelOf} waiting={waiting[f.name]} />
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

/** One function: its name, Read or Write, the verdict; under a changed or missing one, what the read says about it. */
function FunctionItem({ f, product, labelOf, waiting }: { f: VersionFunction; product: string; labelOf: (id: string) => string; waiting?: number }) {
  const off = f.verdict === "changed" || f.verdict === "missing";
  const holds = (f.holds ?? []).map(labelOf);
  return (
    <li className="row-divider grid grid-cols-[minmax(0,1fr)_44px_96px] items-baseline gap-x-3 py-2.5 first:border-t-0 tablet:grid-cols-[minmax(0,1fr)_64px_150px]">
      <Mono className="min-w-0 text-small [overflow-wrap:anywhere]">{f.name}</Mono>
      <span className="text-small text-faint">{copy.EFFECT[f.effect] ?? f.effect}</span>
      <span className={`inline-flex items-center gap-2 text-small ${off ? "font-semibold text-warn-text" : "text-muted"}`}>
        {off && <StatusDot tone="warn" />}
        {copy.VERDICT[f.verdict] ?? f.verdict}
      </span>
      {off && (
        <span className="col-span-3 flex flex-col gap-1 pt-1 text-small text-muted">
          {f.verdict === "missing" ? <span>{copy.missingWhy(product)}</span> : f.detail?.trim() ? <Mono className="[overflow-wrap:anywhere]">{f.detail}</Mono> : null}
          {holds.length > 0 && <span>{copy.heldBecause(holds)}</span>}
          {waiting !== undefined && waiting > 0 && <span className="text-ink">{copy.waitOnIt(waiting)}</span>}
        </span>
      )}
    </li>
  );
}
