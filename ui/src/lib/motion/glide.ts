"use client";

import { flashOnce } from "./flash";
import { stillMotion } from "./still";

/** A CSS `cubic-bezier(a, b, c, d)` as a function of progress, or null if it can't be read. */
function bezier(css: string): ((t: number) => number) | null {
  const m = css.match(/cubic-bezier\(\s*([-\d.]+)\s*,\s*([-\d.]+)\s*,\s*([-\d.]+)\s*,\s*([-\d.]+)\s*\)/);
  if (!m) return null;
  const [x1, y1, x2, y2] = m.slice(1).map(Number);
  const at = (a: number, b: number, s: number) => 3 * a * (1 - s) ** 2 * s + 3 * b * (1 - s) * s ** 2 + s ** 3;
  return (x) => {
    let lo = 0;
    let hi = 1;
    for (let i = 0; i < 24; i++) {
      const mid = (lo + hi) / 2;
      if (at(x1, x2, mid) < x) lo = mid;
      else hi = mid;
    }
    return at(y1, y2, (lo + hi) / 2);
  };
}

/** A region marks the row that is its heading (`data-landing`); the landing flash is that row's, not the section's. */
const LANDING = "[data-landing]";

/** The landing heading's one wash. */
const flashLanding = (section: HTMLElement) => flashOnce(section.querySelector<HTMLElement>(LANDING) ?? section);

let gliding = 0;

/**
 * The one glide the page performs (Motion 8d): scrolls to `target` over
 * `--duration-glide` on settle's curve, then the heading flashes once. Still,
 * it jumps and the flash stays. Every jump to a section, from a chip, the
 * pill, a count or a revealed panel, goes through here. The shell's own
 * scroller where there is one, so a narrow page never moves sideways.
 * It lands where the browser's own jump to an anchor, or a focus, does: the scroller's computed
 * `scroll-padding-top` plus the target's computed `scroll-margin-top`, so the sticky section band
 * (globals.css) and a section's own `scroll-mt` are cleared the same way by a glide, a link and Tab.
 * Resolves true once it has landed (at once when still), false if a later jump took over.
 */
export function glideTo(target: HTMLElement): Promise<boolean> {
  const container = document.getElementById("app-scroll");
  const from = container ? container.scrollTop : window.scrollY;
  const base = container ? container.getBoundingClientRect().top : 0;
  // "auto" or nothing is 0: parseFloat reads the px the browser resolves a length to.
  const px = (value: string | null | undefined) => parseFloat(value ?? "") || 0;
  const room = px(container && getComputedStyle(container).scrollPaddingTop) + px(getComputedStyle(target).scrollMarginTop);
  const to = from + target.getBoundingClientRect().top - base - room;
  const go = (top: number) => (container ? container.scrollTo?.({ top }) : window.scrollTo?.({ top }));

  const root = getComputedStyle(document.documentElement);
  const ms = parseFloat(root.getPropertyValue("--duration-glide"));
  const ease = bezier(root.getPropertyValue("--ease-settle"));
  const token = gliding + 1;
  gliding = token;

  if (stillMotion() || !(ms > 0) || !ease) {
    go(to);
    flashLanding(target);
    return Promise.resolve(true);
  }
  return new Promise((resolve) => {
    const start = performance.now();
    const step = (now: number) => {
      if (gliding !== token) return resolve(false); // a later jump has taken over
      const t = Math.min(1, (now - start) / ms);
      go(t < 1 ? from + (to - from) * ease(t) : to);
      if (t < 1) requestAnimationFrame(step);
      else {
        flashLanding(target);
        resolve(true);
      }
    };
    requestAnimationFrame(step);
  });
}

/**
 * Glides to the panel with this id and moves focus there, so a reader who pressed a button that moved
 * the page continues from the panel it showed, not from a button that has scrolled away. A panel that
 * is not focusable by itself takes tabindex -1 (focusable by script, not a Tab stop).
 */
export function revealPanel(panelId: string) {
  const target = document.getElementById(panelId);
  if (!target) return;
  void glideTo(target).then((landed) => {
    if (!landed) return;
    if (!target.matches("a[href], button, input, select, textarea, [tabindex]")) target.tabIndex = -1;
    target.focus({ preventScroll: true });
  });
}
