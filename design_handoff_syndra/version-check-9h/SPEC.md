# SPEC — version check 9h: the notice, the function list, an unchecked read

**Status:** proposed 25 Dec 2026; the owner answered Q1 to Q9 on 27 Dec 2026; revised 28 Dec 2026 for
his Q7 answer. He chose option B, and for the function list a dialog: "B, but the modal can have all
the information about the functions - if there are more contextual information to show as well".
So the row "Functions Syndra uses" opens a dialog, not a fold. Nothing here is built.

Second revision, 28 Dec 2026, for his answers to Q10 (yes) and Q11 (no: he wants, per function, a
count of waiting changes and the time it was last checked, and accepts the backend and add-on work).
Both are now drawn, each as what it honestly is: see [What the two new values
mean](#what-the-two-new-values-mean). The shape of each is his to confirm, as Q12 and Q13.

Third revision, 28 Dec 2026, for Q12 (yes: one check time) and Q13 (no: "B, this gives more control
and safeguards to streamline and secure the processes. make it elegant and not overengineered").
Each function now shows its own count. The count is not forecast: it is the add-on's own refusals,
recorded per change, which needs the hold to be decided per change. That alters design-version-check
§6 and §7, so it is **proposed** there as §13 and asked here as Q14. Until his yes, the UI in this
file is buildable and the hold rule is not.

Read alongside `openspec/changes/addon-contract/design-version-check.md` (§6, §7, §9) and
`openspec/changes/addon-contract/tasks.md` §9h with its three "Owed by 9h" notes. Where this file
and those disagree on behaviour, they win and this file is wrong: say so. Copy quoted here is
verbatim and normative once the owner says yes.

| File | What it is |
| --- | --- |
| `design/version-check-9h-prototype.html` | The four options on the real page, every state, both views, both themes, reduced motion. Every switch is a URL parameter (listed in the file's first comment). How the owner judges. |
| `design/version-check-9h.dc.html` | The board: 15 static frames in four groups. Local only; not on the canvas. **Stale for the function list:** it still draws the fold (frames with the list open). Until it is redrawn, the prototype is the comp for the row and its dialog. |
| `SPEC.md` | This file. |

---

## The surface in three lines

- **Who:** makerspace staff on TrueNAS's system page (`ui/src/app/system/targets/[target]/page.tsx`, `TargetOverview`). Members only ever meet the unchecked read, on their own storage and system pages.
- **The job:** after TrueNAS changes, know at a glance whether anyone still has access they should have lost, what to do, and, one step away, exactly what changed.
- **Frequency:** the held state is Rare (a TrueNAS upgrade, a few times a year) and it is a failure, so it gets exactness and no celebration (CRAFT §0.4). The page at rest is Frequent, so it gets nothing.

## Facts this rests on

Read in the working tree on `feat/addon-contract`. "Scout" means a Sonnet scout read it and I did not re-read it.

| Fact | Where |
| --- | --- |
| Today's version line is a `Reading` row inside the reach card, drawn only while `health.reachable`, with a `ponytail:` note saying 9h replaces it | `ui/src/components/targets/TargetOverview.tsx:1077-1086`, `:1038` |
| The `land` region stacks `ReachNotice`, one anchor `Notice` with `open`, then `CardGrid(ReachCard, SystemHealth)` | `TargetOverview.tsx:222-277` |
| A button inside a Notice is its own block under the sentence, with a said line beside it | `HealthTryAgain`, `TargetOverview.tsx:882-907` |
| The reach card says "Accepting changes. Nothing is in flight." whenever nothing faults | `TargetOverview.tsx:971-972` |
| Held and withdrawn operations already show `Not available: {unavailable_reason}` under "What it can do" | `TargetOverview.tsx:1174-1180` |
| A kept copy with an unknown reason falls back to `cached`: a neutral dot and a Read again that cannot help | `ui/src/components/ui/ReadFreshness.tsx:63`, `:77`, `:457` |
| A read that is not current classifies as `provisional`, drawn as an amber ring | `ReadFreshness.tsx:88-89`, `:431-436` |
| `NotReadLine` already hides Read again for `addon_outdated` | `ReadFreshness.tsx:361` |
| `version_check` is typed as `{state, note}` only; `waiting_removals` is read nowhere in `ui/src` and lands in the add-on's part through a rest spread, so it is dropped when the read is `none` | scout: `ui/src/lib/queries/useTargets.ts:124`, `:175` |
| `unchecked` is not one of the UI's reasons | scout: `ui/src/lib/queries/read.ts:52` |
| The backend sends `version_check {state, version, note, functions[{name, effect, verdict, detail, holds}]}` and `waiting_removals` (int, omitted when zero) on the health route, with or without an add-on answer | scout: `backend/internal/addons/read.go:827-845`, `backend/internal/handlers/targets.go:304` |
| The send summary blames Zitadel for any re-queued row | scout: `ui/src/lib/drain-outcome.ts:170/181/190` |
| A recorded revocation says "when {system} answers" | scout: `backend/internal/handlers/revocation.go:200-206` |
| `unchecked` reads as `addon_outdated` with no detail, so Rehearse and the dormant list say "{system}'s add-on doesn't offer this." | scout: `backend/internal/addons/read_state.go:44-49`, `backend/internal/handlers/not_read.go:147` |
| A function on the wire is `{name, effect, verdict, detail?, holds?}` and nothing else, in the add-on and in the backend | `addons/truenas/server.go:236-242`, `backend/internal/addons/read.go:849-855` |
| `effect` comes from the add-on's `readMethods`; `holds` names the writes held or withdrawn because of that function (operation ids, and `apply`), from `server.unavailable` | `design-version-check.md:475-478`, `addons/truenas/nas.go:647`, `addons/truenas/server.go:165` |
| The add-on knows which functions each operation needs (`methodsFor`), but sends it only as `holds`, on functions that hold work | `addons/truenas/server.go:166` |
| The add-on's health carries `checked_at`, the time of that health reply; the backend's view of health carries `last_read_at` and no check time | `addons/truenas/server.go:303`, `backend/internal/addons/read.go:873`, `:886` |
| A check's verdicts are `unchanged`, `changed`, `missing`, `unread` | `addons/truenas/compat/check.go:76-81` |
| A hold stops the whole send to that system, not single rows: the monitor keeps one flag, "the last answer's `version_check` holds `apply`", and the drain halts the add-on's pass on it as `addon_outdated` | `backend/internal/addons/health_monitor.go:67-71`, `:139`; `backend/internal/services/propagation/drain.go:298-314` |
| The backend already counts a system's unresolved rows, and the people among them whose rows only take access away; the health route sends the second as `waiting_removals`, Syndra's own record, outside `read` | `backend/internal/db/propagations.go:596`, `:609`; `services/propagation/addon.go:422`; `handlers/targets.go:241-277` |
| The comparison is designed to run once per connection, in `ensureProbed`, and its finished report is swapped in whole, as one pointer. A reconnect sets it back to `unread`. So every function in one report was compared at the same moment | `design-version-check.md:135-148` |
| In this tree the add-on still answers `version_check` from the old whole-version gate, with no functions: 9d's per-function report is not built here | `addons/truenas/server.go:244-259` |
| `user.delete` is checked on its own session at purge time and is not in `version_check` | `design-version-check.md:163-183` |
| `Modal` is the one dialog: focus-trapped, Esc and the scrim close it, the app behind is `inert`, focus returns to the opener; below the tablet breakpoint it is a sheet with a grabber. `md` is `max-w-[520px]`, takes its content's height, and stops 96px short of the top on a phone | `ui/src/components/ui/Modal.tsx:70-74`, `:139-222`, `:332-421` |
| `ModalHeader` takes `title` and `lede`; `ModalFooter` takes the act (after a result, one outline Close) and a `note`, and is sticky | `Modal.tsx:645-666`, `:676-713` |
| `CardRow` is a button only when it has a `disclosure` and `onToggle`. Otherwise it is a `div` that takes a button in its `action` seat, and `seat` keeps that seat's width when it is empty | `ui/src/components/ui/Card.tsx:133-200` |

**UNVERIFIED**, each a check for the builder before the words that depend on it ship:

1. That every person in `waiting_removals` appears on Withdrawn access (`/governance/unconfirmed-revocations`). If not, the Notice loses "They are listed under Withdrawn access."
2. Which rows send themselves once a hold ends. The Notice's next line is worded to be true either way; the send summary's is not (it mirrors the busy step).
3. What `wait_reason` a version-held add-on row carries on Pending changes (the page falls back to "The send stopped at {time}").
4. What Home's "Systems Syndra could not check" block says during a hold. Today's `addon_outdated` sentence ("older than this Syndra … from the same release as Syndra") would be false: the add-on is the same release.
5. Whether a fresh health read (`?fresh=true`) updates the monitor's `HoldsApply`. If it does not, Read again cannot clear the hold and the backend needs that first.
6. The function names drawn are illustrative. The real list is the add-on's `deps` table.
7. That the wire's `verdict` sends `missing` as its own value. `compat/check.go:79` has it; design-version-check §7's example shows only `changed` and `unchanged`. If a missing function arrives as `changed`, the Missing word and its sentence are drawn from `detail` instead.
8. Which value the dialog's "was read {age}" reads. It must be the same one the page's own read strip shows (`ReadFreshness` on the health read), never a second clock. Not traced in this revision.
12. That `decide` (`apply.go:1040`) and the create path between them determine every function an apply calls, before its first write. Read this revision: `converge` sends `user.update` (`:1145`) and the quota call (`home.go:146`), with reads `group.query`, `filesystem.stat`, `pool.dataset.get_quota` and the `user.query` read-back; the create path sends `group.create` (`:1291`) and `user.create` (`:1342`). Not read: the rest of the create path, the withdrawal path, and whether `/plan` uses the same `decide`.
16. How a refusal's `details.functions` reaches the drain: `resp` on the apply branch (`propagation/addon.go:282`), and the why of a plan read through a changed function (`fingerprintFor`, `:613-618`, which today records an error and leaves the row claimable). Both must end in the one deferral with the functions named.
17. Every statement that returns an outbox row to `pending`, and what `wait_reason` each writes: the count is only true if no other path leaves a version hold's reason on a row it did not hold.
18. That nothing but the drain's halt reads `HoldsApply` (`health_monitor.go:71`), so removing the halt removes the flag; and what Home and the send summary read in its place (UNVERIFIED 4).
19. That 9j's pick of "one waiting change" (design-version-check §12.4) can read the same record. Not designed here.
13. Whether 9d is built on `feat/addon-contract` when this starts. This tree says no (`server.go:244-259`). `checked_at` is set where 9d swaps the report in, so it belongs to 9d if 9d is open, and to its own small slice if 9d has shipped.
14. Which existing helper says a past moment in the configured zone as "{time} on {date}", and whether the backend holds `checked_at` to the reply's clock as it does `last_read_at` (`dated`, `read.go:267`). No new formatter.
15. That a fresh health read also recounts `waiting_by_function` (it is counted on the route, so it should; UNVERIFIED 5's seam is the same one).
9. That `Button` passes `aria-haspopup` through to its `<button>`.
10. What 9d puts in `version_check.note`. It is not drawn in the dialog until that is known.
11. The caption's "every time it connects" against the add-on's code as 9d ships it.

---

## Options

Four structures for the same facts. Each is calm at rest: nothing shows when `version_check.state` is `unchanged`, on any version, in every option. Drawn side by side in the prototype (`?o=A|B|C|D`) and on the board, group 2.

| | What it is | After | Honest trade-off |
| --- | --- | --- | --- |
| **A** | **One Notice, the list folds inside it.** The revocations line, the sentence, the step, Read again, and a "Show what changed" button that opens the function list inside the Notice. | Carbon's inline notification with a details link (CRAFT §7.5, carbondesignsystem.com/patterns/notification-pattern). RULES: "Every dysfunction is one Notice." | One place to look. But a table inside a tinted box, two buttons side by side in a warning, and Advanced has nothing to open at rest. |
| **B** ★ | **The Notice says who and what to do; the report's own row holds the list.** A Notice with one sentence about people, one step, one control. The function list is a row of "What TrueNAS reports" that opens itself, in Advanced, always in its seat. | Terraform's plan, the gist then the evidence (CRAFT §6.1, developer.hashicorp.com/terraform/cli/commands/plan). NN/g, two levels of disclosure and never a consequence behind one (§7.1). | People first, nothing said twice, no new part, and the row exists at rest so structure never moves. The cost: the evidence is a card away from the sentence it supports. |
| **C** | **A ledger card, no Notice.** A card "Held for an add-on update" with one row per thing that stopped, the function as its reason in Advanced. | 1Password Watchtower, problems by cause with one fix each (CRAFT §8.7, support.1password.com/watchtower). Terraform's "forces replacement" beside the surprise (§6.2). | The richest read: cause and effect on one row. But a card that appears with data, no Notice for a dysfunction, it repeats "What it can do", and in Basic the rows lose their reasons. |
| **D** | **In the reach card, where it is today.** Two `Reading` rows; names inline in Advanced; the list under a button in the card. | Primer's degraded experiences: say it inline, beside the part it affects (CRAFT §7.4, primer.style/product/ui-patterns/degraded-experiences). | No new part and the calmest page. But people who still hold revoked access read at the weight of "API key expiry not recorded", and the rows draw only while the add-on answers, though the count does not depend on it. |

**Recommendation: B.** The one state here where someone holds access they should not is said as a title, in the part the page already uses for what is wrong. The evidence is where it came from (the health report) and one deliberate step away, fully technical when opened. Nothing is boxed inside a box.

**Decided, 27 Dec 2026: B, with the list in a dialog.** The table above describes B as first drawn, where the row opened itself. The owner's Q7 answer replaces that: the row keeps its seat and its button opens a dialog holding every function and everything the health read says about each. The honest cost: an open dialog covers the Notice it supports (Carbon: no dialog when the needed information sits outside it, CRAFT §8.3), so the dialog's first lines say the Notice's sentences again. This replaces his 23 Nov "no dialog" for this row only.

**The one delight** (all options): after your own Read again finds the add-on updated, the seat becomes the outcome. It lifts 6px and its dot answers once, the movement success already has. Nothing else moves or glows. A visit that finds everything fine shows nothing at all.

---

## Recurring values (stated once)

Everything is an existing part and an existing token. No new token, colour, radius or duration.

| Thing | Value |
| --- | --- |
| Notice | `components/ui/Notice.tsx`. `tone="danger"` when `waiting_removals > 0`, else `tone="warn"`. Never `live` (nothing is pulsing), never `blocking`. `open` drives it, so it stays mounted and folds. |
| Read again block | The shape of `HealthTryAgain`: `Button variant="outline" size="sm" keepFocus`, then a `text-small text-muted` said line. Its own block under the sentence, `mt-2`. The button reserves one width for "Read again" and "Reading". |
| Functions row | `CardRow` with `top`, `seat` and `action`, the last row of `SystemHealth`, inside `AdvancedOnly`. The row is not a button (`Card.tsx:194-200`). Its parts: the label, with the changed names in `Mono` under it while held; the state (the count in the 110px number seat at rest, `StatusSeat tone="warn"` while held); and in the action seat `Button variant="outline" size="sm" aria-haspopup="dialog"`, "Show the list". `seat` is passed in every state, so with no button (`unread`) the words keep their place. |
| Functions dialog | `Modal size="md"` through `mountedWhileOpen`, not `still`, `pinned` or `glass`. `ModalHeader` with `title` and `lede`; the list; the caption; `ModalFooter` holding one `Button variant="outline"`, "Close", and a `note`. `md` because twelve short rows at `lg`'s 760px leave each name far from its verdict, and 520px holds every line to about the measure. Judged by eye in the captures: `lg` only if the held rows read cramped there. |
| Function list | Inside the dialog, a `<ul>`. One line per function: name in `Mono`, "Read" or "Write" in `text-small text-faint`, the verdict. Columns `minmax(0,1fr) 64px 150px`; a changed or missing function's detail and held work on lines under it spanning all three. Rows are parted by `--divider` hairlines; no card inside the dialog. The waiting sentence is the function's last line, `text-small text-ink` with tabular numerals; the detail and held-work lines above it stay `text-muted`. Then the caption, `text-fine text-faint`. "Checked {when}." opens the footer's `note`. |
| Unchecked strip | `ReadFreshness`, the `provisional` dot (`StatusDot tone="warn" ring`), `text-warn-text`, no `ReadAgainButton`. The card is `Card stale`. |
| Outcome | `ActionOutcome placement="block"`, success. Inset `--card-x` so its word starts where a card's does. |
| Tokens | `--warn*`, `--danger*`, `--healthy`, `--muted`, `--faint`, `--divider`, `--line-strong`, `--radius-panel`, `--text-title/body/small/fine`, `--measure`, `--card-x`, `--row-y`, `--duration-fold`, `--duration-settle`, `--duration-flash`, `--ease-settle`, `--ease-flash`. The dialog brings only what `Modal` already wears: `--surface-2`, `--scrim`, `--shadow-dialog`, `--layer-dialog`, `--text-heading`, `--duration-tint`, `--ease-tint`, `--light-lead`, `--tap`. |

---

## States (option B)

| State | When | The Notice seat | Reach card | Functions row (Advanced only) |
| --- | --- | --- | --- | --- |
| Loading | no health read yet | nothing | its skeleton, as today | not drawn until health is read |
| At rest | `state: unchanged`, any version | nothing | as today | "Functions Syndra uses" · `{t}` · **Show the list** |
| Held | `state: changed`, `waiting_removals` absent or 0 | warn Notice | word, pips, faint line. No "Accepting changes." | names in mono under the label · "{m} of {t} changed" · **Show the list** |
| Held, people waiting | `waiting_removals > 0` | danger Notice, people as the title | the same | the same |
| Held, add-on not answering | read is `none`, `waiting_removals > 0` | danger Notice (short body), above the outage Notice | the outage, as today | row not drawn (no report) |
| Still checking | `state: unread` | nothing | one neutral `Reading` row, "Still checking {product}" | "Not checked yet"; no button, the seat kept empty |
| Still checking, 30 min | `unread` and `busy_since` set | nothing | the busy row, reworded (copy below) | "Not checked yet" |
| Reading | Read again pressed | Notice unchanged; button "Reading", off; said line "Reading {system} now." | — | — |
| Still held | the fresh read is still `changed` | Notice unchanged; said line "Read just now: …" | — | — |
| Not read | the fresh read failed | Notice unchanged; **Not read**, then the failure's sentence (§13) | — | — |
| Cooldown | 429 `FRESH_READ_COOLDOWN` | Notice unchanged; §13's cooldown line; button off until the count ends | — | — |
| Cleared | the fresh read is `unchanged` | the outcome, until the page is left | "Accepting changes." again | the count and the button, as at rest |
| Phone (390) | — | Notice full width; the button block under the sentence; 44px hit area | cards stack | the state and the button wrap under the label, as `CardRow` wraps a seat; the dialog is a sheet |
| Reduced motion | — | no lift, no dot light; the outcome tints in (120ms) | — | the dialog appears and leaves with no travel, as `Modal` does |
| Forced colours | — | Notice keeps its border; dots keep their shape (fill, ring, hollow); no light | — | verdict is the word; the dialog keeps its border |

`unread` is not a dysfunction, so it is never a Notice. A missing function is amber like a changed one: amber is a broken assumption, red is a person losing or wrongly keeping access.

### The dialog

Opened by **Show the list**. It is a read: it changes nothing, asks nothing and holds one control, Close.

| State | Title | Lede | List | Footer |
| --- | --- | --- | --- | --- |
| At rest, and cleared | Functions Syndra uses | the checked-fine sentence, then "Nothing for you to do." | all `{t}`, A to Z, each "Checked fine" | "Checked {when}. {system} was read {age}." · **Close** |
| Held | the same | the notice's title sentence, then "Update the add-on." | all `{t}`, A to Z; the changed and missing ones marked where they stand, never moved up, each with its detail, its held work and its own count of the changes waiting on it | the same |
| No `checked_at` in the read (an add-on from before it) | — | — | — | "{system} was read {age}." alone: no time is made up |
| Held, people waiting | the same | the people line first, then the held lede | the same | the same |
| Loading, `unread`, add-on not answering | — | — | — | the dialog cannot be opened: there is no button |
| A read lands while it is open | — | — | the list redraws in place; the dialog stays open, focus stays on Close | the age follows the read |
| Phone (390) | — | — | a sheet from the bottom edge, its content's height, stopping 96px short of the top; it scrolls inside itself and Close stays in reach (the footer is sticky); the list keeps all three parts, columns `minmax(0,1fr) 44px 96px` | — |
| Reduced motion | — | — | no rise, no sink | — |
| Forced colours | — | — | the panel's border and the dots' shapes carry it | — |

**What each function shows, and where it comes from.** Everything the health read says about a function is drawn. Nothing is drawn that it does not say.

| Shown | Where | Source | Sure? |
| --- | --- | --- | --- |
| Product and version | the lede | `version_check.version`, shortened as the page's own meta line shortens it | read: `read.go:832` |
| How many changed | the lede; the row's seat | counted from `functions[]`: every verdict that is not `unchanged` | derived in the UI, one helper |
| People still holding revoked access | the lede's first sentence, only when above zero | `waiting_removals`, the backend's count, the same value the Notice reads | scout: `handlers/targets.go:304` |
| Name | the row, `Mono` | `functions[].name` | read: `read.go:850` |
| Read or Write | the row | `functions[].effect` (`read`, `write`) | read: `read.go:851` |
| Verdict | the row: Checked fine · Changed · Missing | `functions[].verdict` | read: `read.go:852`; `missing` on the wire is UNVERIFIED 7 |
| What changed | under a changed function, `Mono`, as written | `functions[].detail`, the add-on's own words, quoted and never trusted (`openspec/changes/addon-contract/design.md:1757`) | read: `read.go:853` |
| Why it is missing | under a missing function | Syndra's sentence (§19 below) | the verdict, as above |
| What it holds | under a changed or missing function: "Held because of it: …" | `functions[].holds`, each id said by `OPERATION_LABEL` as What it can do says it; `apply` is "Sends account changes"; an id with no label is said as What it can do says an unnamed one (`TargetOverview.tsx:1166`), never as the raw id | read: `read.go:854` |
| How many changes wait on it | under a changed or missing function, its own number: "{n} changes wait on it." Never under an unchanged one, and never "0" | `waiting_by_function`, new: per function, the unresolved changes the add-on last refused naming that function | to build, and it rests on Q14; UNVERIFIED 12, 15 to 18 |
| When the functions were checked | the footer's note, once: "Checked {when}." | `version_check.checked_at`, new: the moment the add-on finished the comparison this report holds | to build; UNVERIFIED 13, 14 |
| When Syndra read this report | the footer's note, after it | the health read's own time, the value the page's read strip shows | UNVERIFIED 8 |

### What the two new values mean

The owner asked for both per function (Q11, 28 Dec 2026). Each is drawn where it is true, and neither is repeated where it would only look like more than it is.

**Changes waiting.**

The owner's Q13 answer (28 Dec 2026): each waiting change records the functions it needs, and each function shows its own count. The shape below is the smallest one that keeps the number observed. It rests on Q14.

- *Who decides what a change needs.* The add-on, and only it: the backend knows no TrueNAS function, and the next add-on's are different. It decides **at each send attempt**, from the account as it is at that moment, with the same decision that drives its writes (`decide`, `apply.go:1040`, and the create path). Before its first write an apply checks the report for every function that decision will call, its reads and its read-back included. Any of them changed or missing: nothing is sent, and the answer is the code that exists for this, `TARGET_VERSION_UNSUPPORTED`, whose `details.functions` (already in the contract, design-version-check §7) names the changed ones it needs.
- *What is stored.* One column on the outbox row: the function names from that answer, written by the one path that already handles it (`deferUnsent`, from `propagation/addon.go:282`), with a wait reason of its own. Nothing is forecast at enqueue or at plan time, so nothing can go stale: a create that became an update by the next attempt is simply decided again. The record is the add-on's last answer about that change, at most one retry old.
- *What the count is.* Per function: the unresolved rows whose record names it. Each function has its own number. A change that needs two changed functions counts under both, which is now true of that change and not an artefact of the queue.
- *What shows nothing.* An unchanged function: nothing waits on it. A changed one no waiting change needs: no line, never "0", because a change queued a second ago has not been asked yet and zero would claim it had.
- *Why not a forecast.* A list of needs kept on the row from enqueue would have to predict create or update or quota before anyone has read the account; it would be a second copy of the add-on's decision, wrong whenever the account moved; and a system-made change is not planned until it is sent (`fingerprintFor`, `propagation/addon.go:567-593`), so the forecast would need an extra read per change only to count it.
- *People and changes are two numbers.* `waiting_removals` counts people whose access should already be gone, and leads the lede. The per-function counts are rows of every kind. The dialog never adds or compares them.

**The hold narrows, which is the safeguard (proposed; Q14).** Today's rule holds every send to a system when any function an apply could ever call has changed: `server.unavailable` judges `apply` on the widest set (design-version-check §6), `holds` then names `apply`, and the backend halts the whole pass on it (§7, `drain.go:306`). Deciding per change replaces that with one rule, in one place, the add-on's gate:

- a change that needs a changed function waits, exactly as now, without spending an attempt;
- a change that needs only unchanged functions **is sent**. If {product} changes how it sets a quota, a revocation, which locks the account through `user.update`, still lands that minute.

It is not a second hold rule beside the first: the pass halt for `holds: apply` and the monitor's flag are deleted, `apply` is never named in `holds` again, and `holds` keeps naming whole operations with a fixed set (a storage password). What the design already says makes this the reading it meant: "those functions are held; the rest carry on" (§8), "They stay off; everything else works." (§9), and the Notice's own "Everything else works.", which under the whole-send halt is false for every change that did not need the function. §12's narrowed holds answer with the same code, so the same record serves them.

What it costs: during a hold every waiting change is asked again each retry (the check's capped backoff, ten minutes) instead of the pass stopping at the first; each ask is a read and a refusal, nothing sent. And `waiting_removals` becomes the people whose removal the add-on actually refused, which is smaller and truer than "everyone in a halted queue".

**Checked.**

- *What it is.* The moment the add-on finished comparing the functions it uses with the {product} it was built for. That happens once per connection, and the report is swapped in whole (`design-version-check.md:135-140`), so all twelve share one moment.
- *Why it is said once.* Twelve rows carrying the same time say nothing twelve times, and suggest each function is checked on its own, which does not happen. It is one line in the footer's note, always in view because the footer is sticky: "Checked {when}."
- *Why a moment, not an age.* A connection can be days old. The moment is usually when {product} came back from its upgrade, which is the event an operator is matching it to.
- *What would make a row's time differ.* Only 9j: a function held on misbehaviour carries `observed` records, each seen at its own moment. When 9j lands, that row says its own time under its name, in 9j's words. Nothing in 9a to 9i checks a function alone: `sendWrite` reads the same report, and `user.delete`'s own check is not in `version_check`.
- *Not the health reply's time.* The add-on's `checked_at` on health itself (`server.go:303`) is when it answered, and the "was read" age already says that from Syndra's side.

**The smallest data path.**

| Value | Who records it | On the wire | Slice |
| --- | --- | --- | --- |
| `checked_at` | the add-on, at the one place the finished report is swapped in; absent while `unread` | `version_check.checked_at`, RFC 3339 in UTC, optional. One field on the report, none on `functions[]`. The backend's `VersionCheck` (`read.go:830`) gains it and passes it through. Contract: `health.json`, its fixtures, the kit, the reference add-on, `AUTHORING.md` | 9d if it is still open, else one small add-on and contract slice before 9h's UI (UNVERIFIED 13) |
| what a change needs | the add-on decides, each attempt; the backend records its answer on the row: `propagation_outbox.held_by text[]`, default empty, written with the row's version-hold wait reason by `deferUnsent` and by no other path | add-on to backend: nothing new, `TARGET_VERSION_UNSUPPORTED`'s `details.functions`. Add-on text, so held to a bound and matched against the report's own names before it is counted | the data slice below |
| the count per function | nobody stores it: the health route counts, beside `waiting_removals` | backend to UI: `waiting_by_function`, an object of function name to count, only names in the current report with a verdict that is not `unchanged`, omitted when empty; Syndra's own record, so outside `version_check` and present with or without an add-on answer | the data slice below |
| a row's own time | 9j, with `observed` | 9j's | 9j |

**The slice: one data slice before 9h's UI** (9h-a; the UI is 9h-b), on `feat/addon-contract`, built only after Q14's yes.

- *Add-on.* The apply's gate on its own decision's functions, replacing the gate on the widest set (if 9d is open this is how 9d builds it, UNVERIFIED 13); `apply` leaves `holds`; `checked_at` set where the report is swapped in. Contract: `health.json` (`checked_at`; `holds` never `apply`), fixtures, kit (its check "no available write appears in `holds`" stays true), reference add-on, `AUTHORING.md`.
- *Backend.* One migration (`held_by`). `deferUnsent` takes the functions; the plan-read refusal joins it (UNVERIFIED 16). `haltReason` loses its hold case and the monitor its flag (UNVERIFIED 18). `WaitingRemovals` counts people among removal rows that carry the version-hold reason, with no halt test. `WaitingByFunction` beside it. `VersionCheck.CheckedAt` passed through.
- *Tests, each red without its change.* Add-on, against a fake NAS serving an edited capture: with `pool.dataset.set_quota` changed, a lock of an existing account sends `user.update` and answers applied, and a change that owes a quota sends nothing and names `pool.dataset.set_quota`; with `user.update` changed the reverse; for every apply scenario the suite already has, the methods the fake NAS recorded are a subset of the functions the gate checked (*mutation:* drop one function from the decision's set, red); a held apply records no write at all, including `group.create` ahead of a held `user.create`. Backend: a row answered with the code is pending, attempt count unchanged, `held_by` as answered; the same row applied later has it empty; a row deferred for an outage after a hold carries no hold reason; two rows held by different functions give two different counts and a row held by both counts under both; a name not in the report is not counted; the pass does not halt and a row behind a held one is sent; `waiting_removals` counts one person once and only refused removals.
- *Not in it.* 9j's pick and Try again; "Used for" (Q10); any change to how `password.set` and other fixed operations are held.

**Still left out, because nothing sends it:**

- **What Syndra uses a function for, in plain words, on every function** (Q10: yes, a later slice). The read carries this only as `holds`, and only on a function that holds work. The add-on knows it (`methodsFor`, `server.go:192`); it does not send it. A label written in the UI per TrueNAS function name would be a second source, and wrong for the next add-on.
- `version_check.note` (UNVERIFIED 10) and `functions[].observed` (9j's).

---

## Copy — rows for copy guide §19

Add under §19 as a new block, **"When a system changed under its add-on (addon-contract slice 9h, design-version-check §9)"**. `{product}` TrueNAS, `{version}` the short version ("26.04.0"), `{system}` the system's name, `{m}` functions changed or missing, `{t}` functions checked, `{k}` people from `waiting_removals`. Function names are `{product}`'s own words: shown in `Mono`, in Advanced's row and its dialog and in the add-on's own sentences shown as written, never in a sentence Syndra writes for Basic, never to a member. `{age}` is the read strip's own age.

**Into the first table** (the why sentences, held by `whyCopyGuide.test.ts` and `TestTheCopyGuideSaysEverySection13Sentence`):

| Reader | Reason | Cause | Wait | Says |
| --- | --- | --- | --- | --- |
| operator | unchecked | — | — | {product} changed how it answers this, so Syndra won't use it. Update the add-on. |
| operator | addon_outdated | functions named | — | {product} answers differently from what {system}'s add-on expects. Update the add-on. |
| member read | unchecked | — | — | {system} can't be read right now. Ask makerspace staff. |
| member write | addon_outdated, a version hold | — | — | Nothing went out. {system} was updated and makerspace staff need to update Syndra first. Ask makerspace staff. |

**Into the second table** (where, says):

| Where | Says |
| --- | --- |
| The system page, the version check `unchanged` | Nothing. No notice, no word and no dot, on any version. In Advanced, the row Functions Syndra uses with its count, {t}, and its button; no word and no dot beside them. |
| The notice, nobody waiting: title | {product} {version} changed {m} functions Syndra uses. (One: {product} {version} changed a function Syndra uses.) |
| The same: body | Changes that need them wait unsent. Everything else works. (One: Changes that need it wait unsent.) |
| The same: next | Update the add-on. What waited is then sent, or waits for you in Pending changes. |
| The notice, revocations waiting: title | {k} people whose access was revoked still have it on {system}. (One: 1 person whose access was revoked still has it on {system}.) |
| The same: body | {product} {version} changed {m} functions Syndra uses, so their revocations wait unsent. They are listed under Withdrawn access. Everything else works. (One person: so that revocation waits unsent. It is listed under Withdrawn access.) |
| The same: body, when the add-on did not answer this read | Their revocations wait unsent until {system}'s add-on is updated. They are listed under Withdrawn access. |
| The same: next, the background drain on | Update the add-on. Syndra then sends their revocations by itself. |
| The same: next, the drain off, or a revocation held for you | Update the add-on, then press Send on Pending changes. |
| The same: next, not known yet whether the drain is on | Update the add-on. |
| The notice's control | **Read again**; **Reading** while it runs (§13's words). |
| Beside it, while it runs | Reading {system} now. |
| Beside it, still held | Read just now: {product} still answers them differently. Update the add-on, then read again. (One: still answers it differently.) |
| Beside it, refused or failed | §13's rows, unchanged: the cooldown line, or **Not read** and the failure's own sentence. |
| The seat, after Read again found nothing held: word, sentence, step | Checked fine · {product} {version} answers every function Syndra uses the way its add-on expects. · Syndra sends what waited, or it waits for you in Pending changes. |
| The reach card, `unread`: label, then sentence | Still checking {product} · Syndra's add-on hasn't finished checking {product} yet. Changes wait, and it checks again by itself. Nothing for you to do. |
| The same, once the send has halted (30 minutes): label, then sentence | Syndra's add-on can't check {product} · It has been trying since {time}, and no change was sent. Read the add-on's log. |
| The reach card's own sentence while held or `unread` | Nothing: the word, the pips and the faint line only. Never "Accepting changes." |
| The functions row: label; seat at rest, held, `unread` | Functions Syndra uses · {t} · {m} of {t} changed · Not checked yet |
| The functions row's button, the same words in every state | **Show the list** |
| The dialog: title | Functions Syndra uses |
| The dialog: lede, nothing held | {product} {version} answers every function Syndra uses the way its add-on expects. Nothing for you to do. |
| The dialog: lede, held | {product} {version} changed {m} functions Syndra uses. Update the add-on. (One: {product} {version} changed a function Syndra uses. Update the add-on.) |
| The dialog: lede, held, revocations waiting | {k} people whose access was revoked still have it on {system}. Then the held lede, unchanged. (One: 1 person whose access was revoked still has it on {system}.) |
| The dialog: its note | Checked {when}. Then the page's read strip, word for word: {system} was read {age}. (`{when}` is the moment the add-on compared, in the configured zone: "14:05 on 23 Dec". With no `checked_at`, the read strip's sentence alone.) |
| The dialog: its control | **Close** |
| The list, per function: the kind | Read · Write |
| The list, per function: the verdict | Checked fine · Changed, then the add-on's `detail` as written, in mono · Missing, then: {product} no longer lists it for Syndra's key. |
| The list, a changed function that holds work | Held because of it: {the operations' labels as What it can do says them, A to Z}. `apply`'s label is Sends account changes. |
| The list, a changed or missing function that waiting changes need: its own line, last | {n} changes wait on it. (One: 1 change waits on it.) Never drawn for none. With Q14's yes, `apply` is no longer in `holds`, so "Sends account changes" leaves the line above and this line says it with a number. |
| The list's caption | The add-on compares these with the {product} it was built for, every time it connects. |
| A read marked `unchecked`, to an operator (the read strip; no control) | {product} changed how it answers this. Syndra shows it but doesn't act on it or count it. Update the add-on. |
| The same, to a member | {system} was updated, so this may be incomplete. Makerspace staff know. Nothing for you to do. (Without Q4's yes: {system} was updated, so this may be incomplete. Nothing for you to do.) |
| Usage, days not counted | Not counted since {date}: {product} changed how it reports this. Update the add-on. |
| A revocation, on its reply, during a version hold | Recorded. Not yet applied on {system}: it waits for an add-on update. Until it is, the account there still works. Syndra applies it by itself once the add-on is updated. |
| Withdrawn access, a row still on its way, during a version hold | Recorded {date}. Not yet applied on {system}: it waits for an add-on update. Until it is, the account there still works. Syndra applies it by itself once the add-on is updated. (The drain off, or held for you: … Press Send on Pending changes once the add-on is updated.) |
| The send summary, rows held for the hold: the detail | {system} is waiting for an add-on update, so {n} changes were not sent. (One: so one change was not sent.) |
| The same: the step, the drain on (`sendsNext`) | Once the add-on is updated, revocations go on their own; send the rest again. |
| The same: the step, the drain off, or a change held for you | Once the add-on is updated, press Send on Pending changes to try again. |
| Pending changes, a row waiting for the hold | Waits for {system}'s add-on to be updated. |
| Home, a system not checked because of the hold | {product} changed functions Syndra uses, so Syndra stopped checking it. Update the add-on. |
| Check now, when the pass stops for the hold | The check stopped before it concluded anything. {product} changed how it answers, so Syndra won't use what it read. Update the add-on. Then check again. |

**Changed rows already in the guide:**

- §16, "The target page's untested-version notice": delete the row. The label "Untested {system} version" and its body go with the code.
- §19's revocation and Withdrawn access rows gain the two hold rows above; their "when {system} answers" endings stay for an outage, where they are true.
- design-version-check §9: "{k} people who left still have access" becomes the title above (Q3); "Syndra removes it by itself" becomes the three next lines above, through one ending.

The dialog's lede is built from sentences this block already has (the notice's two titles, the outcome's sentence, "Update the add-on.", "Nothing for you to do."), through the same helper that words the Notice, so the two cannot drift. "Show the list" is new: the builder checks it against the guide's verbs for a button that opens a dialog and, where the guide has one, uses the guide's.

**The guard.** A new `versionCheckCopyGuide.test.ts` reads this §19 block and fails when the notice, the row, its button, the dialog, the list and the outcome say anything else. `whyCopyGuide.test.ts`, `freshnessCopyGuide.test.ts` and the backend's `TestTheCopyGuideSaysEverySection13Sentence` each gain their rows. `plain-language.test.ts` already refuses an em dash, "refresh" and "expired".

**Checked against the guide's rules:** every sentence names who acts (§3.2); a number has its unit and referent (§3.8); the system is named (§3.10); every outcome ends on a step or on "Nothing for you to do."; "revoke" is the one word for losing access; no "please", "sorry" or exclamation; nothing is called "refused" (a held change waits unspent).

---

## Traced surfaces

Every place a version hold reaches, and what it must say. The rule: nothing says what does not happen.

| Surface | Today | With 9h |
| --- | --- | --- |
| System page, reach card | "Accepting changes. Nothing is in flight." while changes are held | no sentence while held or `unread` |
| System page, outage Notice | "Nothing is lost: Syndra sends what waits once it answers." | unchanged for the outage; the hold's own Notice sits above it when people wait |
| System page, "What it can do" | `Not available: {reason}` per operation | unchanged: this is where held work is already listed, so the Notice does not list it again |
| Check now | does not refresh the hold | the Notice's Read again does; Check now keeps its job |
| A revocation's reply, Withdrawn access | "when {system} answers" | the hold rows above |
| Pending changes, send summary | "Zitadel didn't answer for N changes" | its own case through `sendsNext` |
| Pending changes, a row | "The send stopped at {time}" (UNVERIFIED 3) | "Waits for {system}'s add-on to be updated." |
| Rehearse, the dormant list | "{system}'s add-on doesn't offer this." | `unchecked`'s own sentence |
| Every read strip (11 files) | neutral "was read {age}" with a Read again that cannot help | the unchecked line, amber ring, no control |
| Usage | no line for this cause | "Not counted since {date}: …" |
| Home | UNVERIFIED 4 | the Home row above |
| A member's storage and system pages | the cached line | the member line |

### Deferred to 9h-a

- `ui/src/lib/wait-reason.ts`: the hold's row line on Pending changes ("Waits for {system}'s add-on to be updated.") waits for 9h-a's own wait reason.
- Home's "older than this Syndra" line during a hold (UNVERIFIED 4): Home reads it from the drain's halt, which 9h-a removes.
- The notice's "Everything else works." under today's whole-version gate, and Read again refreshing the hold (UNVERIFIED 5): both wait on 9h-a narrowing the hold per change.

---

## For the build

- **Builder:** Opus — state from two reads, focus and live-region behaviour, one backend seam.
- **Branch:** `feat/addon-contract-9h-version-notice`, off `feat/addon-contract`; never to main alone · **replaces:** the `Reading key="version"` block and its `ponytail:` note (`TargetOverview.tsx:1077-1086`); copy guide §16's untested-version row.
- **The comp:** `design/version-check-9h-prototype.html?o=B` · board frames 1, 2, 3, 3p, 4, 5, 6, 7, 9, 10, 11, except wherever a frame draws the function list open: the board is stale there. For the row and its dialog the comp is the prototype, `?o=B&v=advanced&open=1` with `s=rest`, `s=held` and `s=removals`, at 1440 and at 390.
- **Files to touch:**
  - `ui/src/lib/queries/useTargets.ts` — type `version_check` whole (`version`, `checked_at?`, `functions[{name, effect, verdict, detail?, holds?}]`); lift `waiting_removals` and `waiting_by_function` out in `healthReplyOf` onto `TargetHealthReply`, beside `status` and `live`, so they survive a `none` read.
  - The data slice (9h-a), listed under [What the two new values mean](#what-the-two-new-values-mean), lands first. From it the UI reads `waiting_by_function` on the health reply, in both branches of `handlers/targets.go` (`:267`, `:277`), and `version_check.checked_at`.
  - `backend/internal/addons/read.go` — `VersionCheck.CheckedAt`, passed through. Add-on and contract, in 9d or the slice before this one (UNVERIFIED 13): `addons/truenas/server.go` `VersionCheck.CheckedAt`, set where the report is swapped in; `health.json`, its fixtures, the kit, the reference add-on, `AUTHORING.md`.
  - `ui/src/lib/queries/read.ts` — `REASON.unchecked`.
  - `ui/src/components/ui/ReadFreshness.tsx` — `STALE_OF` gains `unchecked`; the strip draws its line, the provisional dot, and no `ReadAgainButton`; `NotReadLine` hides the control for it as it does for `addon_outdated`.
  - `ui/src/components/results/copy.ts` — `uncheckedLine(product, system, reader)`; `whyLine`'s `unchecked` case.
  - `ui/src/components/targets/VersionCheck.tsx` (new) — `VersionNotice`, `FunctionsRow` and `FunctionsDialog` (through `mountedWhileOpen`); one helper that turns `version_check` and `waiting_removals` into the notice's words and the dialog's lede.
  - `ui/src/components/targets/TargetOverview.tsx` — remove `:1077-1086`; mount `VersionNotice` after `ReachNotice`; the reach card's `detail` is null while held or `unread`; the `unread` row in `ConnectionNotices`; `FunctionsRow` as `SystemHealth`'s last row inside `AdvancedOnly`; `OPERATION_LABEL.apply`.
  - `ui/src/lib/drain-outcome.ts` — a held case, with its step through `sendsNext`.
  - `ui/src/lib/wait-reason.ts` — the hold's row line.
  - `ui/src/components/usage/copy.ts`, `UsageCard.tsx` — the not-counted line for `unchecked`.
  - `openspec/changes/plain-language-copy/design.md` — the §19 block above; delete §16's row.
  - Backend, the builder confirms each against the code first: `handlers/revocation.go:200-206` (the hold's ending); `addons/read_state.go:44-49` and `handlers/not_read.go` (`unchecked` keeps its own reason and sentence); a fresh health read updates the monitor's hold (UNVERIFIED 5); the halt names its cause so Home can say it (UNVERIFIED 4).
- **Tokens:** existing only (listed under Recurring values) · new: none.
- **Layout:** at 1440 the Notice spans the content column above the two-card grid; its text holds to `--measure`; the functions row is the last row of the right-hand card, and the card never changes height: the list opens over the page, not inside it. The row's state and its button sit on the label's first line (`top`); the button's box is the same in every state. The dialog is `Modal size="md"`: a centred card, 520px at most, bounded by the viewport less 32px, scrolling inside itself with its footer sticky. Below the tablet breakpoint the cards stack, the button block sits under the Notice's sentence, the row's state and button wrap under its label, and the dialog is a sheet from the bottom edge that takes its content's height and stops 96px short of the top; its list keeps name, Read or Write and verdict on one line (`minmax(0,1fr) 44px 96px`) with each detail under its name; every press target is 44px.
- **States:** the two tables above, each with its words.
- **Keyboard:** Tab reaches Read again, then Show the list. Enter or Space on it opens the dialog. Focus lands on Close, the dialog's only control (the sheet's grabber is out of the tab order, as `Modal` has it); Tab and Shift+Tab stay on Close; the arrow keys and Page Down scroll the list from there, and the list itself holds nothing focusable. Esc, Close, a press on the scrim or, on a phone, the grabber close it, and focus returns to Show the list. All of that is `useDialogFocusTrap`'s: the builder adds no key handling. The dialog is never `busy`: nothing in it runs. Read again keeps focus while it reads. When the read clears the hold, focus moves to the outcome (`tabindex="-1"`), so it is not lost with the button. Nothing a key triggers animates beyond the dialog's own opening.
- **Motion:** the Notice opens and closes as `Notice open` does today (fades, then its space folds). The dialog: `Modal`'s own and nothing added. The scrim tints on `--duration-tint`; the card rises 8px from 98% on `--duration-settle`, `--light-lead` behind it; on a phone the sheet rises from the bottom edge and follows the finger on its grabber; leaving, the card fades and sinks 4px on tint and the scrim follows. The rows do not arrive one by one. The outcome: the existing success movement (lifts `6px` on `--duration-settle`, its dot answers once on `--duration-flash`), only when a press on this page caused it. Nothing else moves, and the page behind the dialog does not move at all. · reduced motion: no travel and no dot light; the dialog appears and leaves at once, as `Modal` does; the outcome tints in on `--duration-tint` · forced colours: borders and dot shapes carry it; no light drawn. No light anywhere in the dialog.
- **Words:** the §19 block above, exactly.
- **Never:**
  - a notice, a word or a dot when `state` is `unchanged`, whatever the version;
  - a Notice for `unread`;
  - a Trust control or a Try again control (Try again is 9j's);
  - any dialog but this row's: the Notice, Read again and the outcome open none;
  - the list folded open inside the card, or the row itself as a button;
  - a control in the dialog other than Close: no sort header, filter, search, copy control, Read again or link; and no second dialog from it;
  - a function moved out of its A to Z place because it changed;
  - a field nothing sends: a plain-words use on an unchanged function, a label for a function written in the UI;
  - a time on a function's own row (until 9j gives one that differs), or "Checked" built from the health reply's time or the read's age;
  - a count on an unchanged function, a "0", or a total made by adding the counts (a change that needs two functions is in both);
  - a count worked out in the UI, or from anything but the add-on's refusals: no forecast of what a change will call;
  - the per-function counts and `waiting_removals` added together or set against each other;
  - a raw operation id as the label of held work;
  - a function name in a sentence Syndra writes for Basic, or anywhere a member can read;
  - "Accepting changes." while anything is held;
  - a people count when `waiting_removals` is absent (unknown is not zero, and zero is the warn form);
  - Read again on an unchecked strip;
  - light on the Notice, a warn or danger dot, or a stale card.
- **Tests to add** (each fails without the change):
  - `state: unchanged` with version `TrueNAS-99.1` draws no notice and no version row in the reach card;
  - `state: changed` draws one warn Notice; with `waiting_removals: 3` it is danger and its title is the people line; with a `none` read and `waiting_removals: 3` it still draws;
  - in Basic the rendered page holds no function name outside "What it can do", and no Show the list; in Advanced the row holds the changed names while held, and the open dialog holds every function once, A to Z without regard to case, a changed one in its alphabetical place;
  - `TargetOverview.test.tsx`'s section ids stay identical in both views;
  - the reach card holds no "Accepting changes" while held or `unread`;
  - `healthReplyOf` keeps `waiting_removals` when `read.state` is `none`;
  - a `kept` read with reason `unchecked` draws the unchecked line, a ring, and no Read again, for an operator and for a member;
  - `drain-outcome`: a held add-on row never says "Zitadel";
  - the copy-guide tests above;
  - the functions row is not a button; Show the list is one, with `aria-haspopup="dialog"` and no `aria-expanded`; with `state: unread` the row draws no button;
  - pressing Show the list opens a dialog named "Functions Syndra uses" whose only control in the tab order is Close; Esc closes it and focus is back on Show the list;
  - the dialog's lede: nothing held ends on "Nothing for you to do."; held ends on "Update the add-on."; with `waiting_removals: 3` its first sentence is the people line, word for word the Notice's title;
  - a function with no `detail` and no `holds` draws one line and no empty label; a `holds` id with no label is never drawn as the id;
  - a `missing` function says its sentence and does not print an empty `detail`;
  - a health read that changes while the dialog is open redraws the list and leaves the dialog open;
  - with `waiting_by_function: {"user.update": 5, "pool.dataset.set_quota": 1}` each of the two says its own number, "5 changes wait on it." and "1 change waits on it."; a changed function absent from the object, a missing one and every unchanged one say no count; with the object absent nothing says a count, and never "0"; a name in the object that the report does not list is not drawn;
  - `healthReplyOf` keeps `waiting_by_function` when `read.state` is `none`;
  - the note says "Checked {when}" from `version_check.checked_at` in the configured zone, once, and no function row holds a time; with no `checked_at` the note is the read sentence alone;
  - the data slice's own tests are listed with it; in this slice: the health route sends `waiting_by_function` with a `none` read; the add-on's `checked_at` is absent while `unread`, set when a report lands, and moves on a reconnect.
- **Layout check:** add to the system page: the Read again button's box is the same before, during and after a press; the functions row's state and Show the list stay on the label's first line at 1440, and the button's box is the same at rest and held; the right-hand card's height is the same with the dialog open and closed; with the dialog open at 1440 and at 390, Close is inside the viewport and no row is clipped at either edge. The health read changes shape, so the gate is the staging run after deploy: say so in the PR.
- **Owner decisions this rests on:** Q1 to Q9, answered 27 Dec 2026 (below). Q1: option B. Q7, in his words: "B, but the modal can have all the information about the functions - if there are more contextual information to show as well", which is a dialog for this row and replaces his 23 Nov "no dialog" for this row only. Standing, already his: no notice at rest on any version, no Trust (23 Nov 2026); the removals line first and strongest (design §9), which is why it leads the dialog's lede too; steady under the hand (20 Nov 2026); elegance by subtraction (20 Nov 2026); lists of names A to Z (13 Nov 2026). Q10: yes, "Used for" comes in a later slice (28 Dec 2026). Q11: no, he wants a count of waiting changes and a last-checked time per function and accepts the backend and add-on work (28 Dec 2026). Q12: yes, one check time for the dialog (28 Dec 2026). Q13: no, in his words "B, this gives more control and safeguards to streamline and secure the processes. make it elegant and not overengineered": each waiting change records the functions it needs and each function shows its own count (28 Dec 2026). Open: Q14, the hold deciding per change, which is what makes that count observed. The UI can be built against the wire above; the data slice waits for Q14.

---

## Questions for the owner

Each is worded so "yes" accepts the recommendation.

**Answered 27 Dec 2026: Q1 to Q9.** Q1: yes, option B. Q7: "B, but the modal can have all the information about the functions - if there are more contextual information to show as well" (B was "a popup with the list", offered after his first reply, "wouldnt a popup modal be better?"). Q2 to Q6, Q8 and Q9: yes, marked on each by the session. **Answered 28 Dec 2026:** Q10 yes; Q11 no; Q12 yes; Q13 no. **Open: Q14.**

1. **Option B** (the Notice says who and what to do; the function list is a row of "What TrueNAS reports") is the one to build. Yes? **Answered: yes (27 Dec 2026).**
2. **At rest, Advanced keeps one quiet row**, "Functions Syndra uses · 12", that opens the full list; Basic shows nothing. The row is always in its seat so structure never moves, and it is the only thing at rest. Yes? (No means the list exists only while something is held.) **Answered: yes (27 Dec 2026).**
3. **The revocations line says whose access was revoked, not who left:** "3 people whose access was revoked still have it on TrueNAS." The count is people with a revocation waiting, and some of them may not have left; it also mirrors "Everyone whose access was revoked is out." Yes? (No keeps design §9's "3 people who left still have access to TrueNAS.") **Answered: yes (27 Dec 2026).**
4. **A member reads "Makerspace staff know."** only if Home shows the hold to staff, which the builder confirms first; otherwise the sentence is dropped and the line ends on "Nothing for you to do." Yes? **Answered: yes (27 Dec 2026).**
5. **The notice carries Read again**, the page's existing fresh read, and that read also refreshes the hold; Check now keeps its own job. This is how "Check now does not refresh the hold" is answered. Yes? (No means the notice lifts only at the monitor's next check, and says so.) **Answered: yes (27 Dec 2026).**
6. **Function names appear in Advanced only** (the list), plus wherever the add-on's own sentence is shown as written. The Basic notice says what waits in plain words and names no function, where design §9 put the names in the sentence. Yes? **Answered: yes (27 Dec 2026).**
7. **The function list is A to Z**, with the changed ones marked and never moved to the top; no sort headers on a list this short. Yes? **Answered: a dialog, with everything known about each function.** The order stands as asked: A to Z, marked in place, no sort headers.
8. **An unchecked read gets its own sentence** on Rehearse and the dormant list ("{product} changed how it answers this, so Syndra won't use it. Update the add-on."), not the function names read from health. The names live once, on the system page. Yes? **Answered: yes (27 Dec 2026).**
9. **"Update the add-on." stays the whole next step**, as design §9 has it. It assumes a newer add-on exists; when none does yet, the page has no more to say. Yes? (No means a second sentence for whoever runs the Syndra server, which needs his words.) **Answered: yes (27 Dec 2026).**
10. **9h ships the dialog with what the health read says today, and "what Syndra uses it for" on every function comes in a later slice.** Today a function says what it is used for only when it holds work ("Held because of it: Sends account changes"); an unchanged one says nothing, because the add-on does not send it. Showing it on all twelve needs one new field from the add-on (which operations use each function, which it already knows) and a contract change, and the dialog then gains one line per function, "Used for: …", in the words What it can do already uses. You get the dialog now and the fuller one after; you give up that line until then. Yes? (No holds 9h until the add-on sends it.) **Answered: yes (28 Dec 2026).** **Answered: yes (28 Dec 2026).**
11. **The dialog shows no count of waiting changes per function and no time each function was checked.** Nothing sends either. The page already says how many people wait (the notice) and lists the changes (Pending changes), and the dialog's last line says when Syndra read the report. A count per function needs the backend to sort waiting changes by the function that holds them; a check time needs the add-on to record when it compared. You give up those two figures in the dialog; you keep a dialog that says only what was observed. Yes? (No means two more backend and add-on changes, and the lines are added when they land.) **Answered: no (28 Dec 2026).** He wants both, per function, and accepts the backend and add-on work. Both are now drawn; Q12 and Q13 ask about their shape. **Answered: no, build them (28 Dec 2026); see 12 and 13.**
12. **The last-checked time is said once for the whole list, not on every function.** The add-on compares all the functions at the same moment, each time it connects to TrueNAS, so twelve rows would show the same time twelve times and would suggest each one is checked on its own. The dialog says it once, always in view at the bottom: "Checked 14:05 on 23 Dec." A function gets its own time only when it really has one, which first happens with 9j (a function held because it misbehaved). You get one true time; you give up a time on each row until a row's time can differ. Yes? (No draws the same time on all twelve rows.) **Answered: yes (28 Dec 2026).**
13. **The count of waiting changes is the send's, shown under each function that stops the send.** A changed function does not hold back particular changes: it stops the whole send to TrueNAS, and Syndra cannot tell which waiting change would have used which function. So a function that stops the send says "7 changes wait to be sent." under it; two such functions both say 7, because it is the same queue; a function that stops nothing says no number. You get a count that is observed and true beside the function that causes it; you give up a different number per function, which does not exist. Yes? (No means the count is said once, in the dialog's first lines, and not under any function.) **Answered: no (28 Dec 2026). In his words: "B, this gives more control and safeguards to streamline and secure the processes. make it elegant and not overengineered". Each waiting change records the functions it needs, so each function shows its own count.**
14. **A hold stops only the changes that need a changed function; every other change is sent.** Today, when TrueNAS changes any function Syndra's sends could use, every waiting change for TrueNAS stops, including ones that never touch it. To give each function its own count, the add-on has to say, for each change as it is about to be sent, which changed functions that change needs. Once it says that, holding the others is no longer necessary. So: a change that needs a changed function waits, as now; a change that does not is sent. You get revocations that still land when the function they use is fine, a count per function that is the add-on's own refusals and never a guess, and a notice whose "Everything else works." is true. You give up the one-line rule "a hold stops the whole send", and during a hold each waiting change is asked again every ten minutes or so, with nothing sent. This changes the hold rule you approved in design-version-check §6 and §7; it is written there as §13, proposed. Yes? **Recommended: yes.** (No keeps the whole send stopping. Each function's count then has to be forecast by planning every waiting change during the hold only to count it, and the number can be wrong when an account changes; I would then recommend one count for the send, as in Q13's first form.)

## Not checked

- Third 28 Dec revision: read for it, `propagation/addon.go:150-300` and `:560-630`, `addons/truenas/apply.go:628-667` and `:1037-1160`, `plan.go:196-255`, and design-version-check §6, §7, §8. Not read: §12 beyond its contract table, the create and withdrawal paths, `deferUnsent`, the outbox's settle statements, and `tasks.md`. Each is an UNVERIFIED item above (12, 13, 16 to 19). No cost was measured for asking every held change each retry.

- 28 Dec revision: the prototype's dialog was written and not rendered. Its captures (option B, Advanced, `open=1`, at rest, held and held with revocations, at 1440 and 390, both themes) and its four measurements are owed, and whether `md` or `lg` reads better is a judgement those captures decide.
- The board was not redrawn: its frames with the function list open still show the fold.
- `Unfold`, `StatusSeat`, `Button` and `ReadFreshness` sources were not opened in this revision; `Modal.tsx` and `Card.tsx:118-229` were.
- The copy guide's own text was not re-read for "Show the list" or for a rule on dialog titles.
- Second 28 Dec revision: the meaning of the two new values rests on code read at `drain.go:298-314`, `health_monitor.go:67-71` and `:139`, `propagations.go:596-617`, `addon.go:418-427`, `handlers/targets.go:240-277`, and on `design-version-check.md:135-183` for a check that is not built in this tree. How an outbox row is applied was not traced (UNVERIFIED 12), nor `tasks.md` for 9d's status (UNVERIFIED 13).
- The prototype's new lines (the count under a function, "Checked" in the note) were written and not rendered.
- The prototype and the board were not rendered: this call has no browser. The four measurements (contrast, steadiness, clipping, console errors) and the captures at 1440 and 390 in both themes are still owed, and I have not looked at any capture.
- The board's height (declared 7700) is an estimate from frame heights, not a measurement.
- Nothing was published: no artifact, nothing to the canvas.
- `FINAL.md` and A-25 were not re-read this call; light is used only as the existing success dot.
- `PRODUCT.md` and `DESIGN.md` were not loaded (the impeccable launcher needs a shell).
