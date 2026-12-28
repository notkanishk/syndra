"use client";

import Link from "next/link";
import React from "react";

/**
 * Pill buttons. Semantic roles only, and one rule that is not negotiable:
 *
 *   `danger` is an OUTLINE. A solid destructive fill appears only on the
 *   confirming button inside a dialog (`dangerConfirm`) — a solid red button
 *   sitting in a table row is one stray click from an outage on the laser
 *   cutter.
 *
 * Disabled controls state their reason in visible copy, never only in a
 * title: hover does not exist on touch and does not survive a screenshot sent
 * to a colleague. Pass `reason` and it renders beneath the button.
 *
 * G1: a button on its own is outline sm; ghost is only the quieter half of a
 * pair beside a primary (Cancel, Discard). G16: inside a card or row a button is
 * sm; md only in a page header and a dialog footer.
 */

type Variant = "accent" | "outline" | "ghost" | "danger" | "dangerConfirm";
type Size = "sm" | "md";

interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant;
  size?: Size;
  isPending?: boolean;
  /** Visible explanation rendered under a disabled control. */
  reason?: string;
  /**
   * Off without leaving the tab order: `aria-disabled` and a press that does nothing, rather than
   * `disabled`, which drops a focused control's focus to <body> (WAI-ARIA APG, "Focusability of
   * disabled controls"). For a control that turns itself off under the hand that pressed it.
   */
  keepFocus?: boolean;
  /** While pending, the label itself says the work ("Sending"), so the breathing dot is left off. */
  labelSaysPending?: boolean;
}

/**
 * The pill metric, exported because several controls are this box and are not
 * this component: the view switch, the sound switch, the "how long" choice on a
 * request, `FilterPills`, `Tabs`. Each carries its own semantics — a radiogroup,
 * a switch, a pressed state — and forcing them through `Button` would mean props
 * only they use. What they must not each carry is their own idea of the numbers.
 *
 * They did. Across the product the same pill was px-3.5 or px-4, 13px or 13.5px
 * or 14.5px, and py-1.5 or py-[7px], so a row containing a filter, a tab and a
 * button showed three heights. Importing this is what stops that recurring;
 * `one-control-surface.test.ts` is what stops somebody typing it out again.
 *
 * The 44px floor holds through the tablet range on purpose — 720–1080 is a
 * tablet, which is still a thumb — and lifts above the desktop breakpoint,
 * where the control returns to its dense size.
 *
 * That size is a token (D-1 §3: --control-sm 30, --control-md 36), never
 * padding plus border, so an outline and an accent button of one size are one
 * height. A floor rather than a fixed height, so a label that has to wrap
 * grows its pill instead of spilling out of it.
 */
export const PILL: Record<Size, string> = {
  sm: "min-h-[var(--tap)] px-3.5 text-small desktop:min-h-(--control-sm)",
  md: "min-h-[var(--tap)] px-4 text-small desktop:min-h-(--control-md)",
};

/** Every label on this control is 13–13.5px, which is small text by WCAG at
 *  any weight — so a filled variant takes the dense accent, not the bright
 *  one. `--accent` under `--accent-ink` is 4.18:1 and fails; `--accent-dense`
 *  is 5.2:1 and passes. */
const VARIANTS: Record<Variant, string> = {
  accent: "bg-accent-dense text-accent-ink hover:brightness-110",
  outline: "border border-line-strong text-ink hover:bg-[var(--hover)]",
  ghost: "text-muted hover:text-ink hover:bg-[var(--hover)]",
  danger: "border border-danger-line text-danger-text hover:bg-danger-soft",
  dangerConfirm: "bg-danger text-danger-ink hover:brightness-110",
};

/** The light under your hand (A-25 moment 2, option A): each variant's edge, lit where the hand is
 *  nearest. Never on a destructive button, and never on a disabled one: neither answers a hand. */
const RIM: Record<Variant, string> = {
  accent: "rim rim-filled",
  outline: "rim rim-outline",
  ghost: "rim",
  danger: "",
  dangerConfirm: "",
};

/** A blocked control keeps the semantic colour it would otherwise carry, at
 *  reduced alpha — it must still read as the destructive action it is. */
const DISABLED: Record<Variant, string> = {
  accent: "bg-accent-dense/25 text-accent-ink/50",
  outline: "border border-line text-faint",
  ghost: "text-faint",
  danger: "border border-danger/[.16] bg-danger/[.06] text-danger-text/40",
  dangerConfirm: "bg-danger/[.14] text-danger-text/40",
};

/** A control at work under the hand that pressed it: its own colours at rest, no hover, the label still
 *  readable (at least 4.5:1 on its own fill in both themes; `contrast.test.ts`, "a button at work", holds
 *  it). Not the faded disabled look, which reads as "you can't". */
const PENDING: Record<Variant, string> = {
  accent: "bg-accent-dense text-accent-ink/90",
  outline: "border border-line-strong text-muted",
  ghost: "text-muted",
  danger: "border border-danger-line text-danger-text",
  dangerConfirm: "bg-danger text-danger-ink",
};

export function Button({
  variant = "outline",
  size = "md",
  isPending = false,
  reason,
  disabled,
  keepFocus = false,
  labelSaysPending = false,
  onClick,
  className = "",
  type = "button",
  children,
  ...props
}: ButtonProps) {
  const isDisabled = disabled || isPending;
  // The reason is the button's description (WAI-ARIA aria-describedby), so a screen reader on the
  // control hears why it is off, not only someone looking below it.
  const reasonId = React.useId();
  const describedBy = [props["aria-describedby"], reason ? reasonId : undefined].filter(Boolean).join(" ") || undefined;

  const button = (
    <button
      type={type}
      disabled={isDisabled && !keepFocus}
      aria-disabled={(isDisabled && keepFocus) || undefined}
      // Off under keepFocus is still a button in a form: its press must not submit it either.
      onClick={isDisabled ? (keepFocus ? (e) => e.preventDefault() : undefined) : onClick}
      aria-busy={isPending || undefined}
      // A destructive confirm never takes a dialog's first focus, wherever the footer places Cancel (Q1).
      data-skip-initial-focus={variant === "dangerConfirm" || undefined}
      className={buttonClasses({ variant, size, disabled: isDisabled, pending: isPending, className })}
      {...props}
      aria-describedby={describedBy}
    >
      {/* A dot on the product's one licensed loop, not a spinner: `breathe` already means "this is still
          happening" everywhere else (A-08). Seated in the button's own left padding, out of the flow, so
          the label sits where it sat before the dot came. */}
      {isPending && !labelSaysPending && (
        <span aria-hidden className="breathe absolute left-1 top-1/2 -mt-1 h-2 w-2 flex-none rounded-pill bg-current" />
      )}
      {children}
    </button>
  );

  // ONE render root, whether or not there is a reason.
  //
  // Returning the bare button in one case and a wrapped one in the other
  // changes the element type at this position, so React unmounts the button
  // and mounts a new one the instant a reason appears or clears — which is
  // exactly when somebody is typing into the form that control belongs to.
  // The DOM node they were on is destroyed mid-interaction: keyboard focus is
  // lost, and any pending press is dropped.
  //
  // It surfaced as four tests that had to re-query the button after every
  // state change, each one working around the remount rather than reporting
  // it. Now the wrapper is always there and only the sentence comes and goes.
  return (
    <span className="inline-flex flex-col items-start gap-1.5">
      {button}
      {reason && (
        <span id={reasonId} data-reason className="measure text-fine leading-[1.5] text-faint">
          {reason}
        </span>
      )}
    </span>
  );
}

/**
 * A navigation that looks like a button.
 *
 * Wrapping `<Button>` in a `<Link>` would nest a native `<button>` inside an
 * `<a>` — invalid HTML, two overlapping interactive elements, and unreliable
 * keyboard and screen-reader behaviour. Something that navigates is a link and
 * must be exactly one element; only the styling is shared.
 */
export function ButtonLink({
  href,
  variant = "outline",
  size = "md",
  className = "",
  children,
  ...props
}: Omit<React.AnchorHTMLAttributes<HTMLAnchorElement>, "href"> & {
  href: string;
  variant?: Variant;
  size?: Size;
}) {
  return (
    <Link href={href} className={buttonClasses({ variant, size, className })} {...props}>
      {children}
    </Link>
  );
}

/** The shared surface, so a link and a button are visually one control. */
export function buttonClasses({
  variant,
  size,
  disabled = false,
  pending = false,
  className = "",
}: {
  variant: Variant;
  size: Size;
  disabled?: boolean;
  pending?: boolean;
  className?: string;
}): string {
  // Every button in the product clears 44px until the desktop breakpoint, and
  // returns to its dense size above it. This is the single highest-leverage
  // line in the touch work: `sm` rendered about 30px tall and `md` about 32,
  // so without it every control in Syndra — approve, revoke, refresh, resume —
  // was a target a finger misses, and fixing them individually would be
  // several hundred edits that the next new button would not inherit.
  //
  // The floor stays up through the tablet range deliberately. 720–1080 is a
  // floor operator holding a tablet, which is still a thumb.
  const sizeClass = PILL[size];
  // `press`, and a 3% scale-down rather than a translate, so the button stays
  // under the finger. Destructive buttons behave identically — muscle memory
  // must never depend on what a button does.
  return `inline-flex items-center justify-center gap-2 relative rounded-pill font-semibold control press-scale disabled:cursor-not-allowed aria-disabled:cursor-not-allowed ${sizeClass} ${
    pending ? PENDING[variant] : disabled ? DISABLED[variant] : `${VARIANTS[variant]} ${RIM[variant]}`
  } ${className}`;
}
