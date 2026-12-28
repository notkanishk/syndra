import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

import { MEMBER, uncheckedLine, type Reader } from "@/components/results/copy";
import * as copy from "@/components/targets/versionCopy";
import { describeDrain } from "@/lib/drain-outcome";

/**
 * The copy guide's section 19 block for a system that changed under its add-on (slice 9h) and what
 * the system page says: the notice, the functions row, its button, the dialog, the list and the
 * outcome. If one moves the other fails.
 */
const guide = readFileSync(resolve(__dirname, "../../../../openspec/changes/plain-language-copy/design.md"), "utf8");
const block = guide.slice(guide.indexOf("### When a system changed under its add-on"), guide.indexOf("### When a function stopped after it misbehaved"));
const rows = block
  .split("\n")
  .filter((line) => line.startsWith("| ") && !line.startsWith("| Where"))
  .map((line) => line.split("|").slice(1, -1).map((cell) => cell.trim()) as [string, string]);
/** The nth row named `where` ("The same: body" names one row per notice). */
const cellOf = (where: string, nth = 0) => {
  const cell = rows.filter(([w]) => w === where)[nth]?.[1];
  if (cell === undefined) throw new Error(`the guide has no row "${where}"`);
  return cell;
};

const fill = (s: string) =>
  s
    .replaceAll("{product}", "TrueNAS")
    .replaceAll("{version}", "26.04.0")
    .replaceAll("{system}", "Ringside NAS")
    .replaceAll("{m}", "2")
    .replaceAll("{t}", "12")
    .replaceAll("{k}", "3")
    .replaceAll("{n}", "5");
/** A row's words: the main form, and the "(One: …)" form when it has one. */
const says = (where: string, nth = 0) => {
  const cell = cellOf(where, nth);
  const [, main, one] = /^(.*?)(?: \((?:One|One person): (.*)\))?$/.exec(cell) ?? [];
  return { main: fill(main), one: one && fill(one) };
};

const base = { product: "TrueNAS", version: "26.04.0", system: "Ringside NAS", changed: 2 } as const;
const OPERATOR: Reader = { audience: "operator", person: "" };

describe("section 19's block for a system that changed under its add-on", () => {
  it("is in the guide", () => expect(rows.length).toBeGreaterThan(20));

  it("words the notice with nobody waiting", () => {
    const n = copy.versionNotice({ ...base, auto: true });
    expect(n.title).toBe(says("The notice, nobody waiting: title").main);
    expect(n.body).toBe(says("The same: body").main);
    expect(n.next).toBe(says("The same: next").main);
    const one = copy.versionNotice({ ...base, changed: 1, auto: true });
    expect(one.title).toBe(says("The notice, nobody waiting: title").one);
    expect(one.body).toContain(says("The same: body").one!);
  });

  it("words the notice with revocations waiting, the people first", () => {
    const n = copy.versionNotice({ ...base, people: 3, auto: true });
    expect(n.tone).toBe("danger");
    expect(n.title).toBe(says("The notice, revocations waiting: title").main);
    expect(copy.versionNotice({ ...base, people: 1, auto: true }).title).toBe(says("The notice, revocations waiting: title").one);
    expect(copy.versionNotice({ ...base, people: 3, auto: true }).next).toBe(says("The same: next, the background drain on").main);
    expect(copy.versionNotice({ ...base, people: 3, auto: false }).next).toBe(says("The same: next, the drain off").main);
    expect(copy.versionNotice({ ...base, people: 3, auto: null }).next).toBe(says("The same: next, not known yet whether the drain is on").main);
  });

  it("words the people's body, answered and not", () => {
    const people = says("The same: body", 1);
    expect(copy.versionNotice({ ...base, people: 3, auto: true }).body).toBe(people.main);
    expect(copy.versionNotice({ ...base, people: 1, auto: true }).body).toContain(people.one!);
    const quiet = says("The same: body, when the add-on did not answer this read");
    expect(copy.versionNotice({ system: "Ringside NAS", people: 3, auto: true }).body).toBe(quiet.main);
    expect(copy.versionNotice({ system: "Ringside NAS", people: 1, auto: true }).body).toBe(quiet.one);
  });

  it("words Read again's lines and the outcome", () => {
    expect(copy.readingNow("Ringside NAS")).toBe(says("Beside it, while it runs").main);
    expect(copy.stillHeld("TrueNAS", 2)).toBe(says("Beside it, still held").main);
    expect(copy.stillHeld("TrueNAS", 1)).toContain(says("Beside it, still held").one!);
    const cleared = copy.clearedOutcome("TrueNAS", "26.04.0", true, { stands: false });
    expect(`${cleared.word} · ${cleared.message} · ${cleared.next}`).toBe(says("The seat, after Read again found nothing held: word, sentence, step").main);
    expect(copy.clearedOutcome("TrueNAS", "26.04.0", false, { stands: false }).next).toBe(says("The same: step, the drain off").main);
    const unknown = says("The same: step, not known yet whether the drain is on, or while a stopped record stands (slice 9j: what waited may still wait on it, so nothing is promised)").main;
    expect(copy.clearedOutcome("TrueNAS", "26.04.0", null, { stands: false }).next).toBe(unknown);
    // While a stopped record stands, what waited may still wait on it: no promise, whatever the drain.
    for (const auto of [true, false, null]) expect(copy.clearedOutcome("TrueNAS", "26.04.0", auto, { stands: true }).next).toBe(unknown);
    // "Everything else works." is never said while anything stands stopped.
    expect(copy.versionNotice({ ...base, auto: true, stopped: true }).body).not.toMatch(/Everything else works/);
    expect(copy.versionNotice({ ...base, people: 3, auto: true, stopped: true }).body).not.toMatch(/Everything else works/);
  });

  it("words the reach card while unread", () => {
    expect(`${copy.stillChecking("TrueNAS")} · ${copy.stillCheckingWhy("TrueNAS")}`).toBe(says("The reach card, `unread`: label, then sentence").main);
    expect(`${copy.cannotCheck("TrueNAS")} · ${copy.cannotCheckWhy("{time}")}`).toBe(says("The same, once the send has halted (30 minutes): label, then sentence").main);
  });

  it("words the functions row, its button and the dialog", () => {
    expect(`${copy.FUNCTIONS} · 12 · ${copy.changedOf(2, 12)} · ${copy.NOT_CHECKED_YET}`).toBe(says("The functions row: label; seat at rest, held, `unread`").main);
    expect(`**${copy.SHOW_THE_LIST}**`).toBe(says("The functions row's button, the same words in every state").main);
    expect(copy.FUNCTIONS).toBe(says("The dialog: title").main);
    expect(copy.dialogLede({ ...base, held: false })).toBe(says("The dialog: lede, nothing held").main);
    expect(copy.dialogLede({ ...base, held: true })).toBe(says("The dialog: lede, held").main);
    expect(copy.dialogLede({ ...base, changed: 1, held: true })).toBe(says("The dialog: lede, held").one);
    const people = says("The dialog: lede, held, revocations waiting");
    expect(copy.dialogLede({ ...base, people: 3, held: true })).toBe(`${people.main.replace(" Then the held lede, unchanged.", "")} ${says("The dialog: lede, held").main}`);
    expect(`**${copy.CLOSE}**`).toBe(says("The dialog: its control").main);
    expect(cellOf("The dialog: its note")).toContain(`${copy.checkedAt("{when}")} Then`);
  });

  it("words the list", () => {
    expect(`${copy.EFFECT.read} · ${copy.EFFECT.write}`).toBe(says("The list, per function: the kind").main);
    const verdict = says("The list, per function: the verdict").main;
    expect(verdict).toContain(copy.VERDICT.unchanged);
    expect(verdict).toContain(`${copy.VERDICT.changed}, then`);
    expect(verdict).toContain(`${copy.VERDICT.missing}, then: ${copy.missingWhy("TrueNAS")}`);
    expect(cellOf("The list, a changed function that holds work")).toBe(`${copy.heldBecause(["{the operations' labels as What it can do says them, A to Z}"])}`);
    expect(copy.waitOnIt(5)).toBe(says("The list, a changed or missing function that waiting changes need: its own line, last").main.replace(" Never drawn for none.", ""));
    expect(copy.waitOnIt(1)).toBe(says("The list, a changed or missing function that waiting changes need: its own line, last").one);
    expect(copy.caption("TrueNAS")).toBe(says("The list's caption").main);
  });

  it("words an unchecked read for an operator and a member", () => {
    expect(uncheckedLine("TrueNAS", "Ringside NAS", OPERATOR)).toBe(says("A read marked `unchecked`, to an operator (the read strip; no control)").main);
    expect(uncheckedLine("TrueNAS", "Ringside NAS", MEMBER)).toBe(says("The same, to a member").main);
  });

  // Keyed on the rows' `held_by` (`held`): the hold is per change and never halts a pass (§14).
  it("words the send summary's held changes through sendsNext", () => {
    const held = (auto: boolean) =>
      describeDrain(
        { applied: 1, failed: 0, requeued: 5, held: 5, errored: 0, halted: false, passes: [{ target: "ringside", applied: 0, failed: 0, requeued: 5, held: 5, errored: 0, halted: false, abandoned: 0 }, { target: "zitadel", applied: 1, failed: 0, requeued: 0, errored: 0, abandoned: 0, halted: false }] },
        (t) => (t === "zitadel" ? "Zitadel" : "Ringside NAS"),
        auto,
      );
    expect(held(true).detail).toBe(`${says("The send summary, rows held for the hold: the detail").main} ${says("The same: the step, the drain on (held rows send themselves at their next try, `not_before`; one sentence after every held and unanswered line of the send)").main}`);
    expect(held(false).detail).toBe(`${says("The send summary, rows held for the hold: the detail").main} ${says("The same: the step, the drain off, or a change held for you").main}`);
    expect(held(true).message).toBe("1 sent · 5 to be sent again.");
  });

  it("is said in plain words (no em dash, no exclamation, nothing refused)", () => {
    const said = [
      copy.versionNotice({ ...base, people: 3, auto: true }),
      copy.versionNotice({ ...base, auto: false }),
    ].flatMap((n) => [n.title, n.body, n.next]);
    for (const s of said) expect(s).not.toMatch(/[—!]|refused/i);
  });
});

/**
 * Slice 9j: the copy guide's section 19 block for a function stopped after it misbehaved, and what the
 * system page says for it: the notice, the question, its buttons and every after-Try-again line.
 */
const block9j = guide.slice(guide.indexOf("### When a function stopped after it misbehaved"));
const rows9j = block9j
  .slice(0, block9j.indexOf("\n## ") > 0 ? block9j.indexOf("\n## ") : undefined)
  .split("\n")
  .filter((line) => line.startsWith("| ") && !line.startsWith("| Where"))
  .map((line) => line.split("|").slice(1, -1).map((cell) => cell.trim()) as [string, string]);
/** A 9j row filled, with any "(Owner-pending …)" note dropped. */
const says9j = (where: string, nth = 0) => {
  const cell = rows9j.filter(([w]) => w === where)[nth]?.[1];
  if (cell === undefined) throw new Error(`the guide has no row "${where}"`);
  return fill(cell.replace(/ \(Owner(?:-pending)?,[^)]*\)$/, "")).replaceAll("{account}", "Rhea Ripley");
};
const line = (w: copy.RetryWords) => `**${w.word}** · ${w.text} · ${w.step}`;
const at = { product: "TrueNAS", system: "Ringside NAS", name: "Rhea Ripley" } as const;

describe("section 19's block for a function stopped after it misbehaved", () => {
  it("is in the guide", () => expect(rows9j.length).toBeGreaterThan(30));

  it("words the notice for the function, one account and several", () => {
    const own = copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: false }], ...at });
    expect(own.title).toBe(says9j("The notice, a function stopped: title"));
    expect(own.body).toBe(says9j("The same: body"));
    expect(own.next).toBe(says9j("The same: next"));
    const people = copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: false }], ...at, people: 3 });
    expect(people.tone).toBe("danger");
    expect(people.title).toBe(says9j("The notice, a function stopped and revocations waiting: title (9h's line, unchanged)"));
    expect(people.body).toBe(says9j("The same: body", 1));
    const one = copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: true }], ...at });
    expect(one.title).toBe(says9j("The notice, one account only: title"));
    expect(one.body).toBe(says9j("The same: body", 2));
    expect(one.next).toBe(says9j("The same: next", 1));
    const two = copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: true }, { name: "Bianca Belair", narrowed: true }], ...at });
    expect(two.title).toBe(says9j("The notice, several accounts: title").replace("5 accounts", "2 accounts"));
    expect(two.body).toBe(says9j("The same: body", 3));
    expect(two.next).toBe(says9j("The same: next", 2));
  });

  it("says a stopped function's own change of shape in its body, and the update step only for records on a changed function", () => {
    const too = says9j("A function stopped whose shape changed too: the body ends");
    const own = copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: false, changed: true }], ...at, version: "26.04.0" });
    expect(own.body).toBe(`${says9j("The same: body")} ${too}`);
    expect(copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: false, changed: true }], ...at, version: "26.04.0", people: 3 }).body).toBe(`${says9j("The same: body", 1)} ${too}`);
    // A changed function's account record beside an unchanged function's own: the step is the own record's.
    const mixed = copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: false }, { name: "Bianca Belair", narrowed: true, changed: true }], ...at });
    expect(mixed.next).not.toMatch(/Update the add-on/);
    expect(mixed.body).not.toContain(too);
    const accounts = copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: true, changed: true }, { name: "Bianca Belair", narrowed: true }], ...at });
    expect(accounts.next).not.toMatch(/Update the add-on/);
  });

  it("says to update the add-on first when a stopped function's shape changed too, for any kind of record", () => {
    const [one, several] = /^(.*?) \(Several records: (.*)\)$/.exec(says9j("Any of these, when a stopped function's shape changed too: next"))!.slice(1);
    expect(copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: false, changed: true }], ...at }).next).toBe(one);
    expect(copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: true, changed: true }], ...at }).next).toBe(one);
    expect(copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: false, changed: true }, { name: "Bianca Belair", narrowed: true }], ...at }).next).toBe(
      one.replace("then press Try again.", several),
    );
  });

  it("words the control, the question and its buttons", () => {
    expect(`**${copy.TRY_AGAIN}**`).toBe(says9j("Each record's control"));
    expect(copy.askOf(false)).toBe(says9j("The question, a function stopped"));
    expect(copy.askOf(true, "Rhea Ripley")).toBe(says9j("The question, one account"));
    expect(`${copy.NOT_NOW} · **${copy.SEND_ONE}** · ${copy.SENDING}`).toBe(says9j("Its two buttons; the second while it runs"));
    expect(copy.ANOTHER_SENDING).toBe(says9j("Under Send, off while another record's change is sending"));
    expect(copy.UPDATE_FIRST).toBe(says9j("Under Try again, off on a function whose shape changed (the add-on refuses it)"));
  });

  it("words every ending the route answers", () => {
    const said = (ending: copy.Ending, narrowed = false, more: Partial<Parameters<typeof copy.tryAgainSaid>[0]> = {}) =>
      line(copy.tryAgainSaid({ ending, narrowed, ...at, ...more }));
    expect(said("took")).toBe(says9j("After Try again, it took: word, sentence, step"));
    expect(said("took", true)).toBe(says9j("The same, an account's own"));
    expect(said("other")).toBe(says9j("After Try again, it took for another account"));
    expect(said("same")).toBe(says9j("After Try again, it didn't"));
    expect(said("untested")).toBe(says9j("After Try again, nothing was tested (`untested`; and `already` on a function's own record)"));
    expect(said("already")).toBe(says9j("After Try again, nothing was tested (`untested`; and `already` on a function's own record)"));
    expect(said("already", true)).toBe(says9j("The same, an account already as Syndra wants it (`already` on a narrowed record: the trial answered `no_change`, so nothing was sent)"));
    expect(said("unsent", false, { why: { reason: "drain_in_progress" } })).toBe(says9j("After Try again, another send was running (`unsent`, `why` `drain_in_progress`)"));
    expect(said("unsent", false, { why: { reason: "check_in_progress" } })).toBe(
      says9j("After Try again, another check was running (`unsent`, `why` `check_in_progress`: Try again's read waited for the monitor's own check and its wait ran out)"),
    );
    expect(said("unsent", false, { why: { reason: "row_settled" } })).toBe(says9j("After Try again, that change was settled (`unsent`, `why` `row_settled`)"));
    const busy = copy.tryAgainSaid({ ending: "unsent", narrowed: false, ...at, why: { reason: "busy", retryAfter: 3 } });
    expect(busy.text).toBe("TrueNAS is busy right now, so nothing was tested.");
    expect(`**${busy.word}** · {why}, so nothing was tested. · ${busy.step}`).toBe(
      says9j("After Try again, nothing was sent (busy, unreachable, changed under the read, the read before failed)").replace("§19's sentence for why, then: so", "{why}, so"),
    );
    const none = copy.tryAgainSaid({ ending: "no_row", narrowed: false, ...at, why: { reason: "addon_unreachable", cause: "no_answer" } });
    expect(none.text).toBe("Syndra can't reach Ringside NAS's add-on. Nothing was tested.");
    expect(`**${none.word}** · {why}. Nothing was tested. · ${none.step}`).toBe(
      says9j("After Try again, no change could be made (no accepted manifest)").replace("§19's sentence for why, then: Nothing", "{why}. Nothing"),
    );
    expect(said("unproved")).toBe(says9j("After Try again, any other ending (refused, a stale plan, in doubt, not confirmed)"));
    expect(said("unproved", true)).toBe(says9j("The same, an account's own", 1));
    expect(said("unproved", false, { versionChanged: true })).toBe(says9j("After Try again, TrueNAS changed version (`unproved` with `version_changed`; either record)"));
  });

  it("takes the why's first sentence by the platform's sentence rules, not by splitting on a full stop", () => {
    const w = copy.tryAgainSaid({ ending: "unsent", narrowed: false, ...at, why: { reason: "app_unreachable", detail: "TrueNAS refused it, e.g. the pool is busy. Read the log." } });
    expect(w.text).toBe("TrueNAS refused it, e.g. the pool is busy, so nothing was tested.");
  });

  it("words a refusal by what the read after it shows, never with a step to read again", () => {
    const words = (w: copy.RetryWords) => [`**${w.word}**`, w.text, w.step].filter(Boolean).join(" · ");
    const refused = (shown: Parameters<typeof copy.retryRefused>[0], narrowed = true) => words(copy.retryRefused(shown, narrowed, "Ringside NAS"));
    expect(refused("changed")).toBe(says9j("Try again refused (409 `RETRY_REFUSED`), the read after it shows another record or another time in the pressed one's place, above the records"));
    expect(refused("none")).toBe(says9j("Try again refused, nothing is stopped any more (the read after it), in the seat"));
    const addon = cellOf9j("Try again refused, the read after it shows the pressed record as it was (the add-on refused), above the records");
    expect(refused("addon")).toBe(addon.replace(/ \(A function's own record: for this function\.\)$/, ""));
    expect(refused("addon", false)).toBe(refused("addon").replace("for this account", "for this function"));
    expect(refused("unread")).toBe(says9j("Try again refused, the read after it did not answer (or failed, leaving the read from before the press), above the records"));
    expect(refused("none")).toBe(
      says9j("The same words, in the seat, when a later read empties the records under an answer said beside or above them (it takes focus, as the button it was on went with them)"),
    );
    for (const shown of ["changed", "none", "addon", "unread"] as const) expect(Object.values(copy.retryRefused(shown, true, "Ringside NAS")).join(" ")).not.toMatch(/Read again|\bPress\b/);
    // With no answer to the read after it, nothing on the page is claimed to be as it is now.
    expect(refused("unread")).not.toMatch(/shown below|as it is now/);
  });

  it("leads any kind of record with the people while revocations wait", () => {
    const one = copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: true }], ...at, people: 1 });
    expect(one.tone).toBe("danger");
    expect(one.title).toBe("1 person whose access was revoked still has it on Ringside NAS.");
    const plain = copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: true }], ...at });
    expect(one.body).toBe(`${plain.title} ${plain.body} Their revocations are listed under Unfinished revocations.`);
    expect(copy.stoppedLede({ records: [{ name: "Rhea Ripley", narrowed: true }], ...at, people: 1 })).toBe(`${one.title} ${plain.title} ${plain.next}`);
    expect(copy.stoppedNotice({ records: [{ name: "Rhea Ripley", narrowed: true }], ...at, people: 0 }).tone).toBe("warn");
  });

  it("ends every after-Try-again line on its next step", () => {
    const endings: copy.Ending[] = ["took", "other", "same", "untested", "already", "unsent", "no_row", "unproved"];
    const steps = rows9j.filter(([w]) => w.startsWith("After Try again") || w.startsWith("The same, an account")).map(([, c]) => c.replace(/ \(Owner(?:-pending)?,[^)]*\)$/, "").split(" · ").at(-1)!);
    for (const ending of endings)
      for (const narrowed of [false, true]) {
        const w = copy.tryAgainSaid({ ending, narrowed, ...at, why: { reason: "busy" } });
        expect(w.step, `${ending}${narrowed ? ", narrowed" : ""}`).toMatch(/^(Nothing for you to do\.|.*(Press|Check|Read again).*\.)$/);
        expect(steps.map(fill).map((s) => s.replaceAll("{account}", "Rhea Ripley"))).toContain(w.step);
      }
  });

  it("words the list's records and the row's seat", () => {
    expect(`${copy.STOPPED} · ${copy.recordLine({ name: "{account}", narrowed: false, when: "{when}" })}, then the add-on's reason as written, in mono`).toBe(
      cellOf9j("The list, a stopped function: verdict, then each record"),
    );
    expect(`${copy.VERDICT.unchanged} · ${copy.recordLine({ name: "{account}", narrowed: true, when: "{when}" })}, then the add-on's reason as written, in mono`).toBe(
      cellOf9j("The list, a function stopped for an account only"),
    );
    expect(cellOf9j("The list, a stopped function that holds work (the board's \"Held because of it\", in this section's word)")).toBe(
      copy.stoppedBecause(["{the operations' labels as What it can do says them, A to Z}"]),
    );
    const seat = (stopped: number, changed: number, accounts: number, off = stopped + changed) => copy.seatOf({ stopped, changed, off, total: 12, accounts });
    // A function both stopped and changed is one function off, counted once.
    expect(seat(1, 1, 0, 1)).toBe("1 of 12 off");
    expect(`${seat(2, 0, 0)} · with a changed function too: ${seat(1, 1, 0)} · a changed function beside accounts only: ${seat(0, 2, 3)} · accounts only: ${seat(0, 0, 5)} (one: ${seat(0, 0, 1)})`).toBe(
      fill(cellOf9j("The functions row: seat, in this order")).replace("{n}", "5"),
    );
  });

  it("is said in plain words (no em dash, no exclamation, never held or on hold)", () => {
    const all = (["took", "other", "same", "untested", "already", "unsent", "no_row", "unproved"] as copy.Ending[]).flatMap((ending) =>
      [false, true].map((narrowed) => copy.tryAgainSaid({ ending, narrowed, ...at, why: { reason: "drain_in_progress" } })),
    );
    for (const w of all) expect(`${w.word} ${w.text} ${w.step}`).not.toMatch(/[—!]|\bheld\b|on hold|user\./i);
  });
});

function cellOf9j(where: string) {
  const cell = rows9j.find(([w]) => w === where)?.[1];
  if (cell === undefined) throw new Error(`the guide has no row "${where}"`);
  return cell;
}
