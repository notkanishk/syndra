/**
 * A row's share with no minimum starves: flex breaks the line on each part's basis held to its
 * min-width, so `flex-1` alone reports 0 and its words are squeezed beside the next column
 * (staging, 28 Dec: "Ends 31 Dec" in 14px at 1100). A truncated name gives up its end by design.
 * Run after every Home test (test-setup.ts); jsdom has no layout, so the classes are the rule.
 */
export function starvedShares(root: Element): string[] {
  const found: string[] = [];
  for (const part of Array.from(root.querySelectorAll("[data-card-row] > *"))) {
    const classes = (part.getAttribute("class") ?? "").split(/\s+/);
    // A share under any breakpoint counts; only a minimum that also holds on a phone (no prefix) excuses it.
    const share = classes
      .map((c) => c.replace(/^(?:[a-z-]+:)+/, ""))
      .some((c) => c === "min-w-0" || c === "flex-1" || c === "grow" || /^flex-\[(?!0[_\]])[\d.]/.test(c));
    if (!share) continue;
    if (
      classes.some(
        (c) =>
          c === "truncate" ||
          (c.startsWith("basis-") && c !== "basis-0") ||
          /^flex-\[[\d.]+_[\d.]+_(?!0(?:%|px)?\])/.test(c) ||
          (c.startsWith("min-w-") && c !== "min-w-0"),
      )
    )
      continue;
    found.push(`a row's flexing column with no minimum: [${part.getAttribute("class")}] "${(part.textContent ?? "").slice(0, 60)}"`);
  }
  return found;
}
