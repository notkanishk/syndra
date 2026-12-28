/**
 * D-1's layout guards, read from the rendered tree. `test-setup.ts` runs them
 * after every test, over whatever that test rendered, so every page and part
 * the suite draws is checked, not a fixture built to pass.
 *
 * jsdom has no layout, so each rule is read from structure and class names.
 */

/**
 * An action a reader presses: a pill button, a link drawn as a pill, or an ArrowLink. Not a control
 * that belongs to the words beside it (`data-inline`: a value's copy, a line's retry).
 */
export const ACTIONS = ":is(button.rounded-pill, a.rounded-pill, a[data-arrow-link]):not([data-inline])";

/**
 * D-1 §4: an action is never inside a sentence. A sentence wraps, and an action
 * inside one moves with its words: to the end of a line one day, onto a line
 * of its own the next.
 *
 * In prose means a `<p>` ancestor, or text of its own (a non-blank text node)
 * in an inline element around the action or in the first block that holds
 * them: text running before or after it in one inline flow. A row keeps its
 * words in their own elements, so a seat beside a name passes, and
 * `In {where}. <ArrowLink>` and `{sentence}{" "}<Button>` fail.
 *
 * A link (never a button) inside a lede, a caption or a meta line is prose by
 * design (§4): the shared parts mark those `data-prose`.
 */
export function actionsInProse(root: Element): string[] {
  const found: string[] = [];
  for (const action of Array.from(root.querySelectorAll(ACTIONS))) {
    if (action.tagName === "A" && action.closest("[data-prose]")) continue;
    if (inProse(action, root)) found.push(`${describe(action)} in "${words(action.closest("p") ?? action.parentElement)}"`);
  }
  return found;
}

/** Elements that flow inline: text in one of them, or in the block that holds them, is one line with the action. */
const INLINE = new Set(["SPAN", "A", "STRONG", "EM", "B", "I", "SMALL", "LABEL", "CODE", "TIME", "ABBR"]);

function inProse(action: Element, root: Element): boolean {
  if (action.parentElement?.closest("p")) return true;
  // Up through the inline elements around the action, to the first block that holds them, and no further: a
  // block's text beside another block is another line.
  for (let node = action.parentElement; node && root.contains(node); node = node.parentElement) {
    if (Array.from(node.childNodes).some((child) => child.nodeType === 3 && child.textContent!.trim() !== "")) return true;
    if (!INLINE.has(node.tagName)) return false;
  }
  return false;
}

/**
 * D-1 §4 rule 5: a line under a status dot starts at the word, `--dot-indent`.
 * The dot's own line is the dot's parent; a later sibling of that line that
 * states a left padding states it as the token, never a number of its own.
 */
export function dotLinesOffIndent(root: Element): string[] {
  const found: string[] = [];
  for (const dot of Array.from(root.querySelectorAll("[data-dot]"))) {
    const line = dot.parentElement;
    for (let next = line?.nextElementSibling; next; next = next.nextElementSibling) {
      const padding = Array.from(next.classList).filter((c) => /^pl-/.test(c) && c !== "pl-(--dot-indent)");
      if (padding.length > 0) found.push(`"${words(next)}" under a status dot at ${padding.join(" ")}`);
    }
  }
  return found;
}

/**
 * D-1 §4 rules 1 and 6: in a row (CardRow's line, `data-card-row`), every action is
 * in the action seat, or in a form, which is its own row. An action anywhere
 * else in the row has a place that depends on the words beside it.
 */
export function actionsOutsideSeats(root: Element): string[] {
  const found: string[] = [];
  for (const row of Array.from(root.querySelectorAll("[data-card-row]"))) {
    for (const action of Array.from(row.querySelectorAll(ACTIONS))) {
      // A dialog's rows are A-22's, not D-1's. A fold's own toggle (`aria-expanded`, G3) belongs to the
      // row it opens, wherever the row puts it; in a sentence it is still caught (actionsInProse).
      if (action.matches("[aria-expanded]") || action.closest('[data-action-seat], form, [role="dialog"]')) continue;
      found.push(`${describe(action)} in a row, outside its seat: "${words(row)}"`);
    }
  }
  return found;
}

/**
 * D-1 §4 rule 7: a CardHeader's `note` is a short fact ("All read", a time);
 * a sentence is its `caption`. A long note sits right when it fits and drops
 * left when it does not, so where it lands depends on its words.
 */
export const NOTE_MAX = 48;

export function longNotes(root: Element): string[] {
  return Array.from(root.querySelectorAll("[data-card-note]"))
    .map((note) => words(note))
    .filter((text) => text.length > NOTE_MAX)
    .map((text) => `a CardHeader note of ${text.length} characters (use caption): "${text}"`);
}

/**
 * Cards side by side go through `CardGrid`, which top-aligns them: a grid built
 * by hand stretched a one-line card to the height of the list beside it (Home's
 * "Gaps", 370px; staging, 18 Nov). A grid that splits into columns and holds two
 * or more cards (directly, or each in one wrapper, as Home's folding blocks are)
 * is CardGrid's. A band of stat tiles (`data-stat-tile`) is equal tiles, not cards.
 */
export function cardGridsByHand(root: Element): string[] {
  const found: string[] = [];
  for (const grid of Array.from(root.querySelectorAll(".grid:not([data-card-grid])"))) {
    if (!/(?:^|\s)(?:[a-z]+:)?grid-cols-(?:2|\[repeat\(auto-fit)/.test(grid.getAttribute("class") ?? "")) continue;
    const cards = Array.from(grid.children).filter((cell) => {
      const card = cell.matches(".card") ? cell : cell.firstElementChild?.matches(".card") ? cell.firstElementChild : null;
      return card !== null && !card.matches("[data-stat-tile]");
    });
    if (cards.length >= 2) found.push(`${cards.length} cards side by side in a grid built by hand (use CardGrid): "${words(grid).slice(0, 60)}"`);
  }
  return found;
}

/**
 * D-1 §4 rule 2, and the column template: a table's headings and every row under
 * them are drawn on one column list (`Columns`, each part in its `data-col` box)
 * and one seat width, so a heading sits over its cells. A heading typed beside
 * its rows drifted on Drift (staging, 19 Nov): a column named over nothing, a
 * date out from under its label, no heading cell over the seat.
 *
 * For each CardColumns, every row after it in its card (a CardRow, or a row
 * drawing its parts through `Cells`) has the same boxes, class for class, and
 * the same seat, or none where the headings have none.
 */
export function headsOffRows(root: Element): string[] {
  const found: string[] = [];
  for (const head of Array.from(root.querySelectorAll("[data-card-columns]"))) {
    // A table that says where it ends (`role="table"`) is read to there: a card can hold other rows
    // after it (Insights' usage card, its spread under the people).
    const card = head.closest('[role="table"]') ?? head.closest(".card") ?? head.parentElement!;
    const rows = new Set([
      ...Array.from(card.querySelectorAll("[data-card-row]")),
      ...Array.from(card.querySelectorAll("[data-col]"), (cell) => cell.parentElement!),
    ]);
    const want = shape(head);
    for (const row of rows) {
      if (row === head || row.closest(".card") !== head.closest(".card")) continue;
      if (!(head.compareDocumentPosition(row) & Node.DOCUMENT_POSITION_FOLLOWING)) continue;
      const got = shape(row);
      if (got.cols !== want.cols) found.push(`a row off its headings' columns: [${got.cols}] under [${want.cols}]: "${words(row).slice(0, 60)}"`);
      if (got.seat !== want.seat) found.push(`a row's seat (${got.seat}) under a heading seat of ${want.seat}: "${words(row).slice(0, 60)}"`);
      if (got.wrap !== want.wrap) found.push(`a row that wraps ${got.wrap} under headings that wrap ${want.wrap}: "${words(row).slice(0, 60)}"`);
    }
  }
  return found;
}

/**
 * A header's or a row's column boxes, its seat's width ("none" without one), and
 * whether its line wraps at tablet and at desktop (the header is hidden below
 * tablet). A header that never wraps over rows that do ran past its edge where
 * the rows dropped their seat to a second line (Requests at 1024 and 1280).
 */
function shape(line: Element): { cols: string; seat: string; wrap: string } {
  const parts = Array.from(line.children);
  const seat = parts.find((part) => part.matches(".row-seat"));
  const classes = (line.getAttribute("class") ?? "").split(/\s+/);
  const wrapAt = (...prefixes: string[]) => {
    for (const prefix of prefixes) {
      if (classes.includes(`${prefix}flex-nowrap`)) return "no";
      if (classes.includes(`${prefix}flex-wrap`)) return "yes";
    }
    return "no";
  };
  return {
    cols: parts.filter((part) => part.matches("[data-col]")).map((cell) => cell.getAttribute("class") ?? "").join(" | "),
    seat: seat ? (seat.getAttribute("data-seat") ?? "default") : "none",
    wrap: `${wrapAt("tablet:", "")} at tablet, ${wrapAt("desktop:", "tablet:", "")} at desktop`,
  };
}

/**
 * Every column of a table states its size (`Columns`, Card.tsx): a fixed width (`w-*`), or a share
 * held to a minimum (`min-w-[N]` with N above 0). Flex breaks a line on each part's basis held to its
 * min-width, so a share with neither reported 0 and starved (a person's role row gave its source 36px
 * at 1100, under a 94px chip), and a column sized by its content wrapped its rows where its headings
 * did not (layout audit, 19 Nov 2026). Read from the headings, whose columns every row shares.
 */
export function unsizedColumns(root: Element): string[] {
  const found: string[] = [];
  for (const cell of Array.from(root.querySelectorAll("[data-card-columns] > [data-col]"))) {
    const classes = (cell.getAttribute("class") ?? "").split(/\s+/).map((c) => c.replace(/^[a-z]+:/, ""));
    if (classes.length === 1 && classes[0] === "hidden") continue;
    const sized = classes.some((c) => /^w-(\[|\()/.test(c) || /^min-w-\[(?!0)/.test(c) || /^min-w-\(/.test(c));
    if (!sized) found.push(`a column with no size (a width, or a min-width for one that flexes): [${cell.getAttribute("class")}] "${words(cell)}"`);
  }
  return found;
}

const TIERS = [["", "max-tablet"], ["", "max-desktop", "tablet"], ["", "tablet", "desktop"]];

/**
 * A `min-w-*` that holds words: not unset, `auto` or zero, and not a length under 90px. 90 is the narrowest
 * column the app gives words, the review queue's project · role (`WHAT_COL`, RowSeats.tsx, pinned in
 * RowSeatsBudget.test.ts). The guard can't tell names from sentences: a sentence wants ~180px.
 */
function holds(min: string): boolean {
  const value = min.replace(/^min-w-/, "");
  // `min` and `[min-content]` are a flex item's own `auto`.
  if (/^(|auto|px|\(0\)|min|\[min-content\])$/.test(value)) return false;
  const [, length, unit, steps] = value.match(/^(?:\[(?:min\()?([\d.]+)(px|rem)?|([\d.]+)$)/) ?? [];
  // A keyword or a variable (`fit`, `full`, `var(--tap)`) is taken at its word.
  return steps ? Number(steps) * 4 >= 90 : !length || Number(length) * (unit === "rem" ? 16 : 1) >= 90;
}

/**
 * A row's share with no minimum starves: flex breaks the line on each part's basis held to its
 * min-width: `flex-1` alone shrinks to its longest word, and to nothing with `min-w-0`, squeezed beside
 * the next column (staging, 28 Dec: "Ends 31 Dec" in 14px at 1100). Bare `grow` keeps its content's
 * basis, a truncated name gives up its end by design, and an empty spacer has no words.
 * Judged in each width tier: a tier's later prefix wins. Rows wrap at every width, so the minimum must hold at each.
 */
export function starvedShares(root: Element): string[] {
  const found: string[] = [];
  for (const part of Array.from(root.querySelectorAll("[data-card-row] > *"))) {
    if (part.matches("div:empty, span:empty")) continue;
    const classes = (part.getAttribute("class") ?? "").split(/\s+/).map((c) => c.match(/^(?:(.*):)?([^:]*)$/) ?? []);
    const starved = TIERS.some((tier) => {
      const at = (re: RegExp) =>
        tier.flatMap((prefix) => classes.filter(([, p = "", name]) => p === prefix && re.test(name))).pop()?.[2] ?? "";
      const grow = at(/^(flex-(\d+|auto|none|initial|\[.*\])|(flex-)?grow(-.+)?)$/);
      if (!/^(flex-([1-9]\d*|auto)|flex-\[(?!0[_\]])[\d.]+(_.*)?\]|(flex-)?grow(-(?!0$).+)?)$/.test(grow)) return false;
      if (at(/^(hidden|block|inline|inline-block|flex|inline-flex|grid|contents)$/) === "hidden") return false;
      if (at(/^truncate$/) || holds(at(/^min-w-/))) return false;
      const basis = at(/^basis-/) || at(/^flex-(\d+|auto|\[.*\])$/);
      // No basis stated is bare `grow`: the content's own width.
      return basis !== "" && !/^(basis-(?!\[?0[a-z%]*\]?$)|flex-auto$|flex-\[[\d.]+_[\d.]+_(?!0[a-z%]*\]))/.test(basis);
    });
    if (starved)
      found.push(`a row's flexing column with no minimum: [${part.getAttribute("class")}] "${(part.textContent ?? "").slice(0, 60)}"`);
  }
  return found;
}

/** The guards' findings in `root`. */
export function layoutFindings(root: Element): string[] {
  return [
    ...actionsInProse(root),
    ...dotLinesOffIndent(root),
    ...actionsOutsideSeats(root),
    ...longNotes(root),
    ...cardGridsByHand(root),
    ...headsOffRows(root),
    ...unsizedColumns(root),
    ...starvedShares(root),
  ];
}

function describe(action: Element): string {
  return `${action.tagName.toLowerCase()} "${words(action)}"`;
}

function words(node: Element | null): string {
  return (node?.getAttribute("aria-label") ?? node?.textContent ?? "").trim().replace(/\s+/g, " ").slice(0, 120);
}
