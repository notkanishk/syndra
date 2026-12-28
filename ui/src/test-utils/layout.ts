const TIERS = [["", "max-tablet"], ["", "max-desktop", "tablet"], ["", "tablet", "desktop"]];

/**
 * A row's share with no minimum starves: flex breaks the line on each part's basis held to its
 * min-width, so `flex-1` alone reports 0 and its words are squeezed beside the next column
 * (staging, 28 Dec: "Ends 31 Dec" in 14px at 1100). A truncated name gives up its end by design.
 * Judged in each width tier: a tier's later prefix wins. Run after every Home test (test-setup.ts); jsdom has no layout, so the classes are the rule.
 */
export function starvedShares(root: Element): string[] {
  const found: string[] = [];
  for (const part of Array.from(root.querySelectorAll("[data-card-row] > *"))) {
    const classes = (part.getAttribute("class") ?? "").split(/\s+/).map((c) => c.match(/^(?:(.*):)?([^:]*)$/) ?? []);
    const starved = TIERS.some((tier) => {
      const at = (re: RegExp) =>
        tier.flatMap((prefix) => classes.filter(([, p = "", name]) => p === prefix && re.test(name))).pop()?.[2] ?? "";
      const grow = at(/^(flex-(1|auto|none|initial|\[.*\])|(flex-)?grow(-.+)?)$/);
      if (!/^(flex-(1|auto)|flex-\[(?!0[_\]])[\d.]+(_.*)?\]|(flex-)?grow(-(?!0$).+)?)$/.test(grow)) return false;
      if (at(/^(hidden|block|inline|inline-block|flex|inline-flex|grid|contents)$/) === "hidden") return false;
      if (at(/^truncate$/) || !/^(|min-w-(0|auto|\[0[a-z%]*\]|\(0\)))$/.test(at(/^min-w-/))) return false;
      const basis = at(/^basis-/) || at(/^flex-(1|auto|\[.*\])$/);
      return !/^(basis-(?!\[?0[a-z%]*\]?$)|flex-auto$|flex-\[[\d.]+_[\d.]+_(?!0[a-z%]*\]))/.test(basis);
    });
    if (starved)
      found.push(`a row's flexing column with no minimum: [${part.getAttribute("class")}] "${(part.textContent ?? "").slice(0, 60)}"`);
  }
  return found;
}
