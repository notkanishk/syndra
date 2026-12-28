"use client";

import { useEffect, useState, type ReactNode } from "react";

import { Button } from "@/components/ui/Button";
import { CopyableValue } from "@/components/ui/CopyableValue";
import { NOTHING_TO_DO } from "@/lib/outcome";
import { FOLD_MS, TINT_MS, Unfold, UnfoldOnArrival, pageSettled, useExitPhase, useUnfoldOpening } from "@/lib/motion";

/**
 * The one way Syndra says something is wrong with what you are looking at
 * (proposed/Notice.md): data is stale or paused (warn), a read failed
 * (danger), or the system is out of reach and nothing is in doubt (neutral).
 *
 * One per card. `blocking` makes it an alert: the thing it is about can't be
 * used until it clears. Otherwise it is a status, read when reached.
 *
 * G7: it sits under the PageHeader, never above it, and a fact it states is not
 * restated by the card that holds it. `live` makes its dot breathe (the one
 * licensed loop) for as long as the condition is going on.
 */
const TONES = {
  warn: { box: "border-warn-line bg-warn-soft", dot: "bg-warn", title: "text-warn-text" },
  danger: { box: "border-danger-line bg-danger-soft", dot: "bg-danger", title: "text-danger-text" },
  neutral: {
    box: "border-line-strong bg-surface-2",
    dot: "border border-muted bg-transparent",
    title: "text-ink",
  },
} as const;

/**
 * True once the app has painted. A Notice that is part of its page's first
 * paint (the app's, or a page reached by a link) arrives with its page; one
 * that mounts after it (a read that failed, a state
 * that went stale) opens its space by Unfold and tints in behind it, still and
 * without a rise, so what is below settles rather than jumps (A-08 §5). It
 * leaves by fading, then folding: a caller that can drop it while the page is
 * open wraps it in `<Unfold open={…}>`, which also opens it, so one that
 * mounts as that Unfold opens is not opened twice. One that mounts later
 * inside an Unfold already open opens itself. Two frames after this module loads is past first paint and
 * before any later mount.
 */
let painted = false;
if (typeof window !== "undefined") {
  requestAnimationFrame(() =>
    requestAnimationFrame(() => {
      painted = true;
    }),
  );
}

/**
 * Owner, 6 Nov 2026: every outcome ends on a clear next step or an explicit
 * "nothing for you to do". A Notice states which, through its types: `next`
 * (what to do, or where to go, as a sentence or a link) or `nothingToDo` (why
 * there is nothing: "Syndra sends it again on its own."). Neither is a compile
 * error, so a caller cannot leave the reader at a dead end.
 */
export type NoticeNextStep =
  | { next: ReactNode; nothingToDo?: never }
  | { nothingToDo: string; next?: never };

export function Notice({
  tone,
  title,
  children,
  live = false,
  blocking = false,
  action,
  after,
  reference,
  className = "",
  open,
  next,
  nothingToDo,
}: NoticeNextStep & {
  tone: keyof typeof TONES;
  title: string;
  children: ReactNode;
  /** The dot breathes while the condition is still going on. */
  live?: boolean;
  blocking?: boolean;
  action?: { label: string; onClick: () => void };
  /** What the step acts on, under it: a list of items each with its own control (9j's records). */
  after?: ReactNode;
  /** A request id, shown copyable so it can be quoted. */
  reference?: string;
  className?: string;
  /**
   * Turned false by a caller whose condition has cleared: the Notice stays
   * mounted through its own close, fading (tint) and then folding its space
   * (fold), so what is below settles rather than jumps (D-1 M3).
   */
  open?: boolean;
}) {
  const t = TONES[tone];
  const opening = useUnfoldOpening();
  const [late] = useState(() => painted && pageSettled() && !opening);
  const exit = useExitPhase(open ?? true, TINT_MS + FOLD_MS);
  // A Notice that arrives late opens its space after its first render (as
  // UnfoldOnArrival does); one that is there from the first paint just is.
  const [arrived, setArrived] = useState(!late);
  useEffect(() => setArrived(true), []);
  const box = (
    <div
      data-notice
      // A Notice is not answered by light (A-25 moment 2): its buttons keep their built hover only.
      data-no-hand=""
      className={`flex items-start gap-3.5 rounded-panel border px-5 py-4 tablet:py-3.5 ${t.box} ${className}`}
    >
      <span
        aria-hidden
        className={`mt-[7px] h-2 w-2 flex-none rounded-pill ${t.dot} ${live ? "breathe" : ""}`}
      />
      <div className="flex min-w-0 flex-col gap-1.5">
        {/* The live region is the words alone: a list under them (`after`), with its own controls and
            answers, is never read out whole each time one of its lines changes. */}
        <div role={blocking ? "alert" : "status"} className="flex flex-col gap-1.5">
          <span className={`font-display text-title ${t.title}`}>{title}</span>
          <div className="measure text-body text-ink [text-wrap:pretty]">
            {children}
          </div>
          <p data-notice-next className="measure text-body font-semibold text-ink [text-wrap:pretty]">
            {nothingToDo !== undefined ? `${NOTHING_TO_DO} ${nothingToDo}` : next}
          </p>
        </div>
        {after}
        {(action || reference) && (
          <div className="mt-1.5 flex flex-wrap items-center gap-3">
            {action && (
              <Button variant="outline" size="sm" onClick={action.onClick}>
                {action.label}
              </Button>
            )}
            {reference && <CopyableValue value={reference} label="Reference" />}
          </div>
        )}
      </div>
    </div>
  );
  // A caller that never closes it passes no `open`, and gets the plain Notice.
  if (open === undefined) return late ? <UnfoldOnArrival>{box}</UnfoldOnArrival> : box;
  // The Unfold stays mounted whatever `open` says (it draws nothing while closed), so a condition that
  // arrives later opens its space rather than popping in.
  return (
    <div className="contents" data-closing={exit.leaving ? "" : undefined}>
      <Unfold open={open && arrived}>{box}</Unfold>
    </div>
  );
}
